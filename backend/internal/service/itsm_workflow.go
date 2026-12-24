package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kubedock/kubedock/internal/db"
	"github.com/kubedock/kubedock/internal/provider/notify"
	"github.com/kubedock/kubedock/internal/workflow"
	"k8s.io/client-go/kubernetes"
)

var (
	ErrWorkflowNotFound  = errors.New("workflow resource not found")
	ErrWorkflowInvalid   = errors.New("invalid workflow input")
	ErrWorkflowForbidden = errors.New("permission denied for workflow operation")
	ErrWorkflowConflict  = errors.New("workflow state conflict")

	validWorkflowCodeRe = regexp.MustCompile(`^[a-z][a-z0-9-]{1,60}$`)
)

const (
	wfStatusRunning         = "running"
	wfStatusWaitingApproval = "waiting_approval"
	wfStatusBlockedFreeze   = "blocked_by_freeze"
	wfStatusFailed          = "failed"
	wfStatusSucceeded       = "succeeded"
	wfStatusRejected        = "rejected"
	wfStatusWithdrawn       = "withdrawn"

	maxWorkflowAdvanceHops = 100
)

// WorkflowActionContext carries structured context into pluggable service_task callbacks
// (e.g. app_release or k8s_change integrations wired during platform merge).
type WorkflowActionContext struct {
	InstanceID int64          `json:"instance_id"`
	TicketNo   string         `json:"ticket_no"`
	NodeKey    string         `json:"node_key"`
	Action     string         `json:"action"`
	Actor      string         `json:"actor"`
	Requester  string         `json:"requester"`
	Params     map[string]any `json:"params"`
	Variables  map[string]any `json:"variables"`
}

// WorkflowActionCallback handles a service_task action (such as app_release or k8s_change)
// and returns structured output written to variables.steps.<nodeKey>.
type WorkflowActionCallback func(ctx context.Context, actCtx WorkflowActionContext) (map[string]any, error)

// workflowRuntime holds per-KubeDockService workflow state without modifying KubeDockService struct.
type workflowRuntime struct {
	mu           sync.RWMutex
	memStore     *db.MemoryWorkflowStore
	seededStores map[db.WorkflowStore]bool
	opsK8sClient kubernetes.Interface
	opsNamespace string
	scriptRunner OpsScriptRunnerFunc
	callbacks    map[string]WorkflowActionCallback
	runLinks     map[string]int64
}

var workflowRuntimes sync.Map // map[*KubeDockService]*workflowRuntime

func (s *KubeDockService) getWorkflowRuntime() *workflowRuntime {
	if existing, ok := workflowRuntimes.Load(s); ok {
		return existing.(*workflowRuntime)
	}
	rt := &workflowRuntime{
		memStore:     db.NewMemoryWorkflowStore(),
		seededStores: make(map[db.WorkflowStore]bool),
		callbacks:    make(map[string]WorkflowActionCallback),
		runLinks:     make(map[string]int64),
	}
	actual, _ := workflowRuntimes.LoadOrStore(s, rt)
	return actual.(*workflowRuntime)
}

// RegisterWorkflowActionCallback registers a pluggable executor callback for a service_task action
// (e.g. "app_release", "k8s_change").
func (s *KubeDockService) RegisterWorkflowActionCallback(action string, fn WorkflowActionCallback) {
	rt := s.getWorkflowRuntime()
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if fn == nil {
		delete(rt.callbacks, action)
		return
	}
	rt.callbacks[action] = fn
}

func (s *KubeDockService) workflowStore(ctx context.Context) (db.WorkflowStore, error) {
	rt := s.getWorkflowRuntime()
	s.mu.RLock()
	pgStore, hasPG := s.store.(db.WorkflowStore)
	s.mu.RUnlock()

	var store db.WorkflowStore = rt.memStore
	if hasPG && pgStore != nil {
		store = pgStore
	}

	rt.mu.RLock()
	seeded := rt.seededStores[store]
	rt.mu.RUnlock()
	if !seeded {
		if err := s.ensureWorkflowSeeds(ctx, rt, store); err != nil {
			return nil, err
		}
	}
	return store, nil
}

func (s *KubeDockService) ensureWorkflowSeeds(ctx context.Context, rt *workflowRuntime, store db.WorkflowStore) error {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.seededStores[store] {
		return nil
	}

	// 1. Seed 3 built-in ops scripts idempotently.
	for _, sc := range builtinOpsScripts() {
		_, found, err := store.GetScriptVersion(ctx, sc.Code, 0)
		if err != nil {
			return err
		}
		if found {
			continue
		}
		schemaBytes, _ := json.Marshal(sc.ParamsSchema)
		if _, err := store.CreateScriptVersion(ctx, db.OpsScriptRow{
			Code:             sc.Code,
			Name:             sc.Name,
			Language:         sc.Language,
			Image:            sc.Image,
			Content:          sc.Content,
			ParamsSchemaJSON: schemaBytes,
			TimeoutSec:       sc.TimeoutSec,
			Description:      sc.Description,
			CreatedBy:        "system",
			CreatedAt:        time.Now().UTC(),
		}); err != nil {
			return err
		}
	}

	// 2. Seed 5 built-in standard workflow definitions idempotently.
	for _, def := range builtinWorkflowDefinitions() {
		_, found, err := store.GetDefinitionVersion(ctx, def.Code, 0)
		if err != nil {
			return err
		}
		if found {
			continue
		}
		formBytes, _ := json.Marshal(def.FormSchema)
		graphBytes, _ := json.Marshal(def.Graph)
		if _, err := store.CreateDefinitionVersion(ctx, db.WorkflowDefinitionRow{
			Code:           def.Code,
			Name:           def.Name,
			Category:       def.Category,
			Description:    def.Description,
			RiskLevel:      def.RiskLevel,
			FormSchemaJSON: formBytes,
			GraphJSON:      graphBytes,
			SLAMinutes:     def.SLAMinutes,
			Enabled:        true,
			BuiltIn:        true,
			CreatedBy:      "system",
			CreatedAt:      time.Now().UTC(),
		}); err != nil {
			return err
		}
	}

	// 3. Seed 4 built-in trigger bindings idempotently (only when no bindings exist yet).
	existingBindings, err := store.ListTriggerBindings(ctx, "")
	if err != nil {
		return err
	}
	if len(existingBindings) == 0 {
		for _, tb := range builtinTriggerBindings() {
			condBytes, _ := json.Marshal(tb.MatchConditions)
			if _, err := store.CreateTriggerBinding(ctx, db.TriggerBindingRow{
				TriggerEvent:        tb.TriggerEvent,
				Name:                tb.Name,
				Priority:            tb.Priority,
				MatchConditionsJSON: condBytes,
				DefinitionCode:      tb.DefinitionCode,
				Enabled:             true,
				CreatedBy:           "system",
				UpdatedAt:           time.Now().UTC(),
			}); err != nil {
				return err
			}
		}
	}

	rt.seededStores[store] = true
	return nil
}

// --- Domain Models ---

type WorkflowDefinition struct {
	ID          int64                `json:"id"`
	Code        string               `json:"code"`
	Version     int                  `json:"version"`
	Name        string               `json:"name"`
	Category    string               `json:"category"`
	Description string               `json:"description"`
	RiskLevel   string               `json:"risk_level"`
	FormSchema  []workflow.FormField `json:"form_schema"`
	Graph       workflow.Graph       `json:"graph"`
	SLAMinutes  int                  `json:"sla_minutes"`
	Enabled     bool                 `json:"enabled"`
	BuiltIn     bool                 `json:"built_in"`
	CreatedBy   string               `json:"created_by"`
	CreatedAt   time.Time            `json:"created_at"`
}

type CreateWorkflowDefinitionRequest struct {
	Code        string               `json:"code"`
	Name        string               `json:"name"`
	Category    string               `json:"category,omitempty"`
	Description string               `json:"description,omitempty"`
	RiskLevel   string               `json:"risk_level,omitempty"`
	FormSchema  []workflow.FormField `json:"form_schema,omitempty"`
	Graph       workflow.Graph       `json:"graph"`
	SLAMinutes  int                  `json:"sla_minutes,omitempty"`
	Enabled     *bool                `json:"enabled,omitempty"`
}

type TriggerBinding struct {
	ID              int64          `json:"id"`
	TriggerEvent    string         `json:"trigger_event"`
	Name            string         `json:"name"`
	Priority        int            `json:"priority"`
	MatchConditions map[string]any `json:"match_conditions"`
	DefinitionCode  string         `json:"definition_code"`
	Enabled         bool           `json:"enabled"`
	CreatedBy       string         `json:"created_by"`
	UpdatedAt       time.Time      `json:"updated_at"`
}

type SaveTriggerBindingRequest struct {
	TriggerEvent    string         `json:"trigger_event"`
	Name            string         `json:"name"`
	Priority        int            `json:"priority,omitempty"`
	MatchConditions map[string]any `json:"match_conditions,omitempty"`
	DefinitionCode  string         `json:"definition_code"`
	Enabled         *bool          `json:"enabled,omitempty"`
}

type TriggerResolveResult struct {
	Matched           bool                `json:"matched"`
	TriggerEvent      string              `json:"trigger_event"`
	Binding           *TriggerBinding     `json:"binding,omitempty"`
	Definition        *WorkflowDefinition `json:"definition,omitempty"`
	MatchedConditions map[string]any      `json:"matched_conditions,omitempty"`
	Reason            string              `json:"reason,omitempty"`
}

type WorkflowVote struct {
	Actor    string    `json:"actor"`
	Decision string    `json:"decision"` // approve | reject
	Comment  string    `json:"comment,omitempty"`
	At       time.Time `json:"at"`
}

type WorkflowNodeExecution struct {
	ID           int64          `json:"id"`
	InstanceID   int64          `json:"instance_id"`
	NodeKey      string         `json:"node_key"`
	NodeType     string         `json:"node_type"`
	NodeName     string         `json:"node_name"`
	Status       string         `json:"status"`
	Assignees    []string       `json:"assignees"`
	Votes        []WorkflowVote `json:"votes"`
	Input        map[string]any `json:"input,omitempty"`
	Output       map[string]any `json:"output,omitempty"`
	LogsText     string         `json:"logs_text,omitempty"`
	ExternalRef  string         `json:"external_ref,omitempty"`
	ErrorMessage string         `json:"error_message,omitempty"`
	StartedAt    time.Time      `json:"started_at"`
	FinishedAt   *time.Time     `json:"finished_at,omitempty"`
}

type WorkflowActivity struct {
	ID         int64          `json:"id"`
	InstanceID int64          `json:"instance_id"`
	NodeKey    string         `json:"node_key,omitempty"`
	Actor      string         `json:"actor"`
	Action     string         `json:"action"`
	Content    string         `json:"content,omitempty"`
	Meta       map[string]any `json:"meta,omitempty"`
	CreatedAt  time.Time      `json:"created_at"`
}

type WorkflowInstance struct {
	ID                int64          `json:"id"`
	TicketNo          string         `json:"ticket_no"`
	DefinitionCode    string         `json:"definition_code"`
	DefinitionVersion int            `json:"definition_version"`
	TriggerEvent      string         `json:"trigger_event,omitempty"`
	Title             string         `json:"title"`
	Category          string         `json:"category"`
	Priority          string         `json:"priority"`
	RiskLevel         string         `json:"risk_level"`
	Environment       string         `json:"environment,omitempty"`
	Status            string         `json:"status"`
	CurrentNodeKeys   []string       `json:"current_node_keys"`
	Variables         map[string]any `json:"variables"`
	Requester         string         `json:"requester"`
	PlannedStartAt    *time.Time     `json:"planned_start_at,omitempty"`
	PlannedEndAt      *time.Time     `json:"planned_end_at,omitempty"`
	SLADueAt          *time.Time     `json:"sla_due_at,omitempty"`
	SLABreached       bool           `json:"sla_breached"`
	ErrorMessage      string         `json:"error_message,omitempty"`
	CreatedAt         time.Time      `json:"created_at"`
	UpdatedAt         time.Time      `json:"updated_at"`
	FinishedAt        *time.Time     `json:"finished_at,omitempty"`
}

type WorkflowInstanceDetail struct {
	WorkflowInstance
	DefinitionSnapshot WorkflowDefinition      `json:"definition_snapshot"`
	NodeExecutions     []WorkflowNodeExecution `json:"node_executions"`
	Activities         []WorkflowActivity      `json:"activities"`
}

type StartWorkflowInstanceRequest struct {
	DefinitionCode    string         `json:"definition_code,omitempty"`
	DefinitionVersion int            `json:"definition_version,omitempty"`
	TriggerEvent      string         `json:"trigger_event,omitempty"`
	TriggerContext    map[string]any `json:"trigger_context,omitempty"`
	Title             string         `json:"title,omitempty"`
	Priority          string         `json:"priority,omitempty"`
	Environment       string         `json:"environment,omitempty"`
	FormData          map[string]any `json:"form_data,omitempty"`
	PlannedStartAt    *time.Time     `json:"planned_start_at,omitempty"`
	PlannedEndAt      *time.Time     `json:"planned_end_at,omitempty"`
}

// --- Row Conversion Helpers ---

func workflowDefFromRow(r db.WorkflowDefinitionRow) WorkflowDefinition {
	var schema []workflow.FormField
	var graph workflow.Graph
	if len(r.FormSchemaJSON) > 0 {
		_ = json.Unmarshal(r.FormSchemaJSON, &schema)
	}
	if len(r.GraphJSON) > 0 {
		_ = json.Unmarshal(r.GraphJSON, &graph)
	}
	if schema == nil {
		schema = []workflow.FormField{}
	}
	if graph.Nodes == nil {
		graph.Nodes = []workflow.Node{}
	}
	if graph.Edges == nil {
		graph.Edges = []workflow.Edge{}
	}
	return WorkflowDefinition{
		ID:          r.ID,
		Code:        r.Code,
		Version:     r.Version,
		Name:        r.Name,
		Category:    r.Category,
		Description: r.Description,
		RiskLevel:   r.RiskLevel,
		FormSchema:  schema,
		Graph:       graph,
		SLAMinutes:  r.SLAMinutes,
		Enabled:     r.Enabled,
		BuiltIn:     r.BuiltIn,
		CreatedBy:   r.CreatedBy,
		CreatedAt:   r.CreatedAt,
	}
}

func triggerBindingFromRow(r db.TriggerBindingRow) TriggerBinding {
	conds := map[string]any{}
	if len(r.MatchConditionsJSON) > 0 {
		_ = json.Unmarshal(r.MatchConditionsJSON, &conds)
	}
	return TriggerBinding{
		ID:              r.ID,
		TriggerEvent:    r.TriggerEvent,
		Name:            r.Name,
		Priority:        r.Priority,
		MatchConditions: conds,
		DefinitionCode:  r.DefinitionCode,
		Enabled:         r.Enabled,
		CreatedBy:       r.CreatedBy,
		UpdatedAt:       r.UpdatedAt,
	}
}

func workflowNodeExecFromRow(r db.NodeExecutionRow) WorkflowNodeExecution {
	assignees := []string{}
	votes := []WorkflowVote{}
	input := map[string]any{}
	output := map[string]any{}
	if len(r.AssigneeListJSON) > 0 {
		_ = json.Unmarshal(r.AssigneeListJSON, &assignees)
	}
	if len(r.VotesJSON) > 0 {
		_ = json.Unmarshal(r.VotesJSON, &votes)
	}
	if len(r.InputJSON) > 0 {
		_ = json.Unmarshal(r.InputJSON, &input)
	}
	if len(r.OutputJSON) > 0 {
		_ = json.Unmarshal(r.OutputJSON, &output)
	}
	return WorkflowNodeExecution{
		ID:           r.ID,
		InstanceID:   r.InstanceID,
		NodeKey:      r.NodeKey,
		NodeType:     r.NodeType,
		NodeName:     r.NodeName,
		Status:       r.Status,
		Assignees:    assignees,
		Votes:        votes,
		Input:        input,
		Output:       output,
		LogsText:     r.LogsText,
		ExternalRef:  r.ExternalRef,
		ErrorMessage: r.ErrorMessage,
		StartedAt:    r.StartedAt,
		FinishedAt:   r.FinishedAt,
	}
}

func workflowActivityFromRow(r db.WorkflowActivityRow) WorkflowActivity {
	meta := map[string]any{}
	if len(r.MetaJSON) > 0 {
		_ = json.Unmarshal(r.MetaJSON, &meta)
	}
	return WorkflowActivity{
		ID:         r.ID,
		InstanceID: r.InstanceID,
		NodeKey:    r.NodeKey,
		Actor:      r.Actor,
		Action:     r.Action,
		Content:    r.Content,
		Meta:       meta,
		CreatedAt:  r.CreatedAt,
	}
}

func workflowInstanceFromRow(r db.WorkflowInstanceRow) (WorkflowInstance, WorkflowDefinition) {
	keys := []string{}
	vars := map[string]any{}
	var snap WorkflowDefinition
	if len(r.CurrentNodeKeysJSON) > 0 {
		_ = json.Unmarshal(r.CurrentNodeKeysJSON, &keys)
	}
	if len(r.VariablesJSON) > 0 {
		_ = json.Unmarshal(r.VariablesJSON, &vars)
	}
	if len(r.DefinitionSnapshotJSON) > 0 {
		_ = json.Unmarshal(r.DefinitionSnapshotJSON, &snap)
	}
	breached := false
	if r.SLADueAt != nil && r.FinishedAt == nil && time.Now().UTC().After(*r.SLADueAt) {
		breached = true
	}
	return WorkflowInstance{
		ID:                r.ID,
		TicketNo:          r.TicketNo,
		DefinitionCode:    r.DefinitionCode,
		DefinitionVersion: r.DefinitionVersion,
		TriggerEvent:      r.TriggerEvent,
		Title:             r.Title,
		Category:          r.Category,
		Priority:          r.Priority,
		RiskLevel:         r.RiskLevel,
		Environment:       r.Environment,
		Status:            r.Status,
		CurrentNodeKeys:   keys,
		Variables:         sanitizeVariablesForView(vars),
		Requester:         r.Requester,
		PlannedStartAt:    r.PlannedStartAt,
		PlannedEndAt:      r.PlannedEndAt,
		SLADueAt:          r.SLADueAt,
		SLABreached:       breached,
		ErrorMessage:      r.ErrorMessage,
		CreatedAt:         r.CreatedAt,
		UpdatedAt:         r.UpdatedAt,
		FinishedAt:        r.FinishedAt,
	}, snap
}

func sanitizeVariablesForView(vars map[string]any) map[string]any {
	if vars == nil {
		return map[string]any{}
	}
	raw, err := json.Marshal(vars)
	if err != nil {
		return vars
	}
	var cp map[string]any
	if err := json.Unmarshal(raw, &cp); err != nil {
		return vars
	}
	secretKeys := extractSecretKeys(cp)
	if len(secretKeys) > 0 {
		if formMap, ok := cp["form"].(map[string]any); ok {
			for _, k := range secretKeys {
				if _, exists := formMap[k]; exists {
					formMap[k] = "[REDACTED]"
				}
			}
		}
	}
	delete(cp, "__secret_keys")
	return cp
}

func extractSecretKeys(vars map[string]any) []string {
	raw, ok := vars["__secret_keys"]
	if !ok {
		return nil
	}
	switch v := raw.(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func extractSecretValues(vars map[string]any) []string {
	keys := extractSecretKeys(vars)
	if len(keys) == 0 {
		return nil
	}
	formMap, ok := vars["form"].(map[string]any)
	if !ok {
		return nil
	}
	vals := make([]string, 0, len(keys))
	for _, k := range keys {
		if v, exists := formMap[k]; exists && v != nil {
			s := fmt.Sprint(v)
			if s != "" {
				vals = append(vals, s)
			}
		}
	}
	return vals
}

// --- Workflow Definitions (Repository: Immutable Versioned Publishing) ---

func (s *KubeDockService) ValidateWorkflowGraph(g workflow.Graph) workflow.ValidationResult {
	return workflow.ValidateGraph(g)
}

func (s *KubeDockService) ListWorkflowDefinitions(ctx context.Context) ([]WorkflowDefinition, error) {
	store, err := s.workflowStore(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := store.ListLatestDefinitions(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]WorkflowDefinition, 0, len(rows))
	for _, r := range rows {
		out = append(out, workflowDefFromRow(r))
	}
	return out, nil
}

func (s *KubeDockService) ListWorkflowDefinitionVersions(ctx context.Context, code string) ([]WorkflowDefinition, error) {
	store, err := s.workflowStore(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := store.ListDefinitionVersions(ctx, strings.TrimSpace(code))
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrWorkflowNotFound
	}
	out := make([]WorkflowDefinition, 0, len(rows))
	for _, r := range rows {
		out = append(out, workflowDefFromRow(r))
	}
	return out, nil
}

func (s *KubeDockService) GetWorkflowDefinition(ctx context.Context, code string, version int) (WorkflowDefinition, error) {
	store, err := s.workflowStore(ctx)
	if err != nil {
		return WorkflowDefinition{}, err
	}
	row, found, err := store.GetDefinitionVersion(ctx, strings.TrimSpace(code), version)
	if err != nil {
		return WorkflowDefinition{}, err
	}
	if !found {
		return WorkflowDefinition{}, ErrWorkflowNotFound
	}
	return workflowDefFromRow(row), nil
}

func (s *KubeDockService) CreateWorkflowDefinition(ctx context.Context, req CreateWorkflowDefinitionRequest, actor string) (WorkflowDefinition, error) {
	code := strings.TrimSpace(req.Code)
	name := strings.TrimSpace(req.Name)
	if !validWorkflowCodeRe.MatchString(code) {
		return WorkflowDefinition{}, fmt.Errorf("%w: 流程编码 %q 不合法（需小写字母开头，2-61位字母/数字/-）", ErrWorkflowInvalid, req.Code)
	}
	if name == "" {
		return WorkflowDefinition{}, fmt.Errorf("%w: 流程名称不能为空", ErrWorkflowInvalid)
	}
	validation := workflow.ValidateGraph(req.Graph)
	if !validation.Valid {
		return WorkflowDefinition{}, fmt.Errorf("%w: 流程图校验未通过: %s", ErrWorkflowInvalid, strings.Join(validation.Errors, "; "))
	}
	category := strings.TrimSpace(req.Category)
	if category == "" {
		category = "general"
	}
	riskLevel := strings.ToLower(strings.TrimSpace(req.RiskLevel))
	if riskLevel == "" {
		riskLevel = "medium"
	}
	slaMinutes := req.SLAMinutes
	if slaMinutes <= 0 {
		slaMinutes = 1440
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	formBytes, err := json.Marshal(req.FormSchema)
	if err != nil {
		return WorkflowDefinition{}, err
	}
	graphBytes, err := json.Marshal(req.Graph)
	if err != nil {
		return WorkflowDefinition{}, err
	}
	store, err := s.workflowStore(ctx)
	if err != nil {
		return WorkflowDefinition{}, err
	}
	saved, err := store.CreateDefinitionVersion(ctx, db.WorkflowDefinitionRow{
		Code:           code,
		Name:           name,
		Category:       category,
		Description:    strings.TrimSpace(req.Description),
		RiskLevel:      riskLevel,
		FormSchemaJSON: formBytes,
		GraphJSON:      graphBytes,
		SLAMinutes:     slaMinutes,
		Enabled:        enabled,
		BuiltIn:        false,
		CreatedBy:      actor,
		CreatedAt:      time.Now().UTC(),
	})
	if err != nil {
		return WorkflowDefinition{}, err
	}
	out := workflowDefFromRow(saved)
	s.auditWorkflow(actor, "itsm.workflow.publish", fmt.Sprintf("itsm/workflow/%s/v%d", out.Code, out.Version), "allowed", fmt.Sprintf("发布流程定义 %s v%d", out.Name, out.Version))
	return out, nil
}

// --- Trigger Bindings ---

func (s *KubeDockService) ListTriggerBindings(ctx context.Context, triggerEvent string) ([]TriggerBinding, error) {
	store, err := s.workflowStore(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := store.ListTriggerBindings(ctx, strings.TrimSpace(triggerEvent))
	if err != nil {
		return nil, err
	}
	out := make([]TriggerBinding, 0, len(rows))
	for _, r := range rows {
		out = append(out, triggerBindingFromRow(r))
	}
	return out, nil
}

func (s *KubeDockService) CreateTriggerBinding(ctx context.Context, req SaveTriggerBindingRequest, actor string) (TriggerBinding, error) {
	row, err := s.validateTriggerBinding(ctx, req)
	if err != nil {
		return TriggerBinding{}, err
	}
	row.CreatedBy = actor
	row.UpdatedAt = time.Now().UTC()
	store, err := s.workflowStore(ctx)
	if err != nil {
		return TriggerBinding{}, err
	}
	saved, err := store.CreateTriggerBinding(ctx, row)
	if err != nil {
		return TriggerBinding{}, err
	}
	out := triggerBindingFromRow(saved)
	s.auditWorkflow(actor, "itsm.trigger_binding.create", fmt.Sprintf("itsm/trigger-binding/%d", out.ID), "allowed", fmt.Sprintf("创建触发绑定 %s (%s -> %s)", out.Name, out.TriggerEvent, out.DefinitionCode))
	return out, nil
}

func (s *KubeDockService) UpdateTriggerBinding(ctx context.Context, id int64, req SaveTriggerBindingRequest, actor string) (TriggerBinding, error) {
	if id <= 0 {
		return TriggerBinding{}, fmt.Errorf("%w: 无效的触发绑定 ID", ErrWorkflowInvalid)
	}
	row, err := s.validateTriggerBinding(ctx, req)
	if err != nil {
		return TriggerBinding{}, err
	}
	row.ID = id
	store, err := s.workflowStore(ctx)
	if err != nil {
		return TriggerBinding{}, err
	}
	saved, err := store.UpdateTriggerBinding(ctx, row)
	if err != nil {
		if errors.Is(err, db.ErrWorkflowNotFound) {
			return TriggerBinding{}, ErrWorkflowNotFound
		}
		return TriggerBinding{}, err
	}
	out := triggerBindingFromRow(saved)
	s.auditWorkflow(actor, "itsm.trigger_binding.update", fmt.Sprintf("itsm/trigger-binding/%d", out.ID), "allowed", fmt.Sprintf("更新触发绑定 %s (%s -> %s)", out.Name, out.TriggerEvent, out.DefinitionCode))
	return out, nil
}

func (s *KubeDockService) DeleteTriggerBinding(ctx context.Context, id int64, actor string) error {
	if id <= 0 {
		return fmt.Errorf("%w: 无效的触发绑定 ID", ErrWorkflowInvalid)
	}
	store, err := s.workflowStore(ctx)
	if err != nil {
		return err
	}
	if err := store.DeleteTriggerBinding(ctx, id); err != nil {
		if errors.Is(err, db.ErrWorkflowNotFound) {
			return ErrWorkflowNotFound
		}
		return err
	}
	s.auditWorkflow(actor, "itsm.trigger_binding.delete", fmt.Sprintf("itsm/trigger-binding/%d", id), "allowed", fmt.Sprintf("删除触发绑定 #%d", id))
	return nil
}

func (s *KubeDockService) validateTriggerBinding(ctx context.Context, req SaveTriggerBindingRequest) (db.TriggerBindingRow, error) {
	event := strings.TrimSpace(req.TriggerEvent)
	name := strings.TrimSpace(req.Name)
	defCode := strings.TrimSpace(req.DefinitionCode)
	if event == "" || name == "" || defCode == "" {
		return db.TriggerBindingRow{}, fmt.Errorf("%w: trigger_event、name、definition_code 不能为空", ErrWorkflowInvalid)
	}
	store, err := s.workflowStore(ctx)
	if err != nil {
		return db.TriggerBindingRow{}, err
	}
	if _, found, err := store.GetDefinitionVersion(ctx, defCode, 0); err != nil {
		return db.TriggerBindingRow{}, err
	} else if !found {
		return db.TriggerBindingRow{}, fmt.Errorf("%w: 目标流程定义 %q 不存在", ErrWorkflowInvalid, defCode)
	}
	priority := req.Priority
	if priority <= 0 {
		priority = 100
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	conds := req.MatchConditions
	if conds == nil {
		conds = map[string]any{}
	}
	if expr, ok := conds["expr"].(string); ok && strings.TrimSpace(expr) != "" {
		if err := workflow.ParseCondition(expr); err != nil {
			return db.TriggerBindingRow{}, fmt.Errorf("%w: 触发条件表达式无效: %v", ErrWorkflowInvalid, err)
		}
	}
	condBytes, err := json.Marshal(conds)
	if err != nil {
		return db.TriggerBindingRow{}, err
	}
	return db.TriggerBindingRow{
		TriggerEvent:        event,
		Name:                name,
		Priority:            priority,
		MatchConditionsJSON: condBytes,
		DefinitionCode:      defCode,
		Enabled:             enabled,
	}, nil
}

// ResolveTriggerBinding matches an incoming business event + context against enabled trigger bindings
// ordered by priority ASC and returns the winning binding and latest enabled workflow definition.
func (s *KubeDockService) ResolveTriggerBinding(ctx context.Context, triggerEvent string, contextMap map[string]any) (TriggerResolveResult, error) {
	event := strings.TrimSpace(triggerEvent)
	if event == "" {
		return TriggerResolveResult{}, fmt.Errorf("%w: trigger_event 不能为空", ErrWorkflowInvalid)
	}
	bindings, err := s.ListTriggerBindings(ctx, event)
	if err != nil {
		return TriggerResolveResult{}, err
	}
	if contextMap == nil {
		contextMap = map[string]any{}
	}
	for _, b := range bindings {
		if !b.Enabled {
			continue
		}
		if !matchesTriggerConditions(b.MatchConditions, contextMap) {
			continue
		}
		def, err := s.GetWorkflowDefinition(ctx, b.DefinitionCode, 0)
		if err != nil {
			continue
		}
		if !def.Enabled {
			continue
		}
		bindingCopy := b
		defCopy := def
		return TriggerResolveResult{
			Matched:           true,
			TriggerEvent:      event,
			Binding:           &bindingCopy,
			Definition:        &defCopy,
			MatchedConditions: b.MatchConditions,
			Reason:            fmt.Sprintf("命中绑定规则「%s」(优先级 %d) -> 流程 %s@v%d", b.Name, b.Priority, def.Code, def.Version),
		}, nil
	}
	return TriggerResolveResult{
		Matched:      false,
		TriggerEvent: event,
		Reason:       fmt.Sprintf("未找到匹配事件 %q 的启用触发绑定规则", event),
	}, nil
}

func matchesTriggerConditions(conds map[string]any, ctxMap map[string]any) bool {
	if len(conds) == 0 {
		return true
	}
	evalVars := map[string]any{
		"form":    ctxMap,
		"trigger": ctxMap,
	}
	for k, v := range ctxMap {
		if _, exists := evalVars[k]; !exists {
			evalVars[k] = v
		}
	}
	for k, expected := range conds {
		if k == "expr" {
			if exprStr, ok := expected.(string); ok && strings.TrimSpace(exprStr) != "" {
				okEval, err := workflow.EvaluateCondition(exprStr, evalVars)
				if err != nil || !okEval {
					return false
				}
			}
			continue
		}
		actual, exists := workflow.LookupPath(ctxMap, k)
		if !exists {
			actual, exists = workflow.LookupPath(evalVars, k)
		}
		if !exists {
			return false
		}
		switch exp := expected.(type) {
		case string:
			if exp == "*" || exp == "all" {
				continue
			}
			if !strings.EqualFold(fmt.Sprint(actual), exp) {
				return false
			}
		case []any:
			matched := false
			for _, item := range exp {
				if strings.EqualFold(fmt.Sprint(actual), fmt.Sprint(item)) {
					matched = true
					break
				}
			}
			if !matched {
				return false
			}
		case []string:
			matched := false
			for _, item := range exp {
				if strings.EqualFold(fmt.Sprint(actual), item) {
					matched = true
					break
				}
			}
			if !matched {
				return false
			}
		default:
			if fmt.Sprint(actual) != fmt.Sprint(expected) {
				return false
			}
		}
	}
	return true
}

// StartWorkflowByTrigger resolves a business trigger event and starts the matching workflow instance.
func (s *KubeDockService) StartWorkflowByTrigger(ctx context.Context, triggerEvent string, triggerCtx map[string]any, actor string) (*WorkflowInstanceDetail, error) {
	resolved, err := s.ResolveTriggerBinding(ctx, triggerEvent, triggerCtx)
	if err != nil {
		return nil, err
	}
	if !resolved.Matched || resolved.Definition == nil {
		return nil, fmt.Errorf("%w: %s", ErrWorkflowNotFound, resolved.Reason)
	}
	title := ""
	if t, ok := triggerCtx["title"].(string); ok {
		title = t
	}
	env := ""
	if e, ok := triggerCtx["env"].(string); ok {
		env = e
	}
	priority := ""
	if p, ok := triggerCtx["tier"].(string); ok {
		priority = p
	}
	return s.StartWorkflowInstance(ctx, StartWorkflowInstanceRequest{
		DefinitionCode:    resolved.Definition.Code,
		DefinitionVersion: resolved.Definition.Version,
		TriggerEvent:      triggerEvent,
		TriggerContext:    triggerCtx,
		Title:             title,
		Priority:          priority,
		Environment:       env,
		FormData:          triggerCtx,
	}, actor)
}

// --- Workflow Runtime Engine ---

// StartWorkflowInstance creates a new workflow ticket instance, freezes the workflow definition snapshot,
// validates dynamic form fields, and advances automatically until the first wait state or completion.
func (s *KubeDockService) StartWorkflowInstance(ctx context.Context, req StartWorkflowInstanceRequest, actor string) (*WorkflowInstanceDetail, error) {
	store, err := s.workflowStore(ctx)
	if err != nil {
		return nil, err
	}

	var def WorkflowDefinition
	triggerEvent := strings.TrimSpace(req.TriggerEvent)
	if strings.TrimSpace(req.DefinitionCode) != "" {
		def, err = s.GetWorkflowDefinition(ctx, req.DefinitionCode, req.DefinitionVersion)
		if err != nil {
			return nil, err
		}
	} else if triggerEvent != "" {
		ctxMap := req.TriggerContext
		if len(ctxMap) == 0 {
			ctxMap = req.FormData
		}
		resolved, err := s.ResolveTriggerBinding(ctx, triggerEvent, ctxMap)
		if err != nil {
			return nil, err
		}
		if !resolved.Matched || resolved.Definition == nil {
			return nil, fmt.Errorf("%w: %s", ErrWorkflowNotFound, resolved.Reason)
		}
		def = *resolved.Definition
	} else {
		return nil, fmt.Errorf("%w: 必须指定 definition_code 或 trigger_event", ErrWorkflowInvalid)
	}

	if !def.Enabled {
		return nil, fmt.Errorf("%w: 流程定义 %s 已停用", ErrWorkflowConflict, def.Code)
	}
	if valRes := workflow.ValidateGraph(def.Graph); !valRes.Valid {
		return nil, fmt.Errorf("%w: 流程图定义无效: %s", ErrWorkflowInvalid, strings.Join(valRes.Errors, "; "))
	}

	formInput := req.FormData
	if formInput == nil {
		formInput = map[string]any{}
	}
	normalizedForm, secretKeys, err := workflow.ValidateForm(def.FormSchema, formInput)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrWorkflowInvalid, err)
	}

	env := strings.TrimSpace(req.Environment)
	if env == "" {
		if fEnv, ok := normalizedForm["env"].(string); ok {
			env = strings.TrimSpace(fEnv)
		}
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		if fTitle, ok := normalizedForm["title"].(string); ok && strings.TrimSpace(fTitle) != "" {
			title = strings.TrimSpace(fTitle)
		} else {
			title = def.Name
			if appCode, ok := normalizedForm["app_code"].(string); ok && appCode != "" {
				title = fmt.Sprintf("%s · %s", def.Name, appCode)
			}
		}
	}
	priority := strings.TrimSpace(req.Priority)
	if priority == "" {
		if tier, ok := normalizedForm["tier"].(string); ok && tier != "" {
			priority = tier
		} else {
			priority = "P2"
		}
	}

	now := time.Now().UTC()
	var slaDue *time.Time
	if def.SLAMinutes > 0 {
		due := now.Add(time.Duration(def.SLAMinutes) * time.Minute)
		slaDue = &due
	}

	snapBytes, err := json.Marshal(def)
	if err != nil {
		return nil, err
	}
	triggerMap := req.TriggerContext
	if triggerMap == nil {
		triggerMap = map[string]any{}
	}
	variables := map[string]any{
		"form":          normalizedForm,
		"trigger":       triggerMap,
		"steps":         map[string]any{},
		"requester":     actor,
		"environment":   env,
		"__secret_keys": secretKeys,
	}
	varsBytes, _ := json.Marshal(variables)

	startNode, ok := def.Graph.StartNode()
	if !ok {
		return nil, fmt.Errorf("%w: 流程缺少 start 节点", ErrWorkflowInvalid)
	}

	row, err := store.CreateInstance(ctx, db.WorkflowInstanceRow{
		DefinitionCode:         def.Code,
		DefinitionVersion:      def.Version,
		DefinitionSnapshotJSON: snapBytes,
		TriggerEvent:           triggerEvent,
		Title:                  title,
		Category:               def.Category,
		Priority:               priority,
		RiskLevel:              def.RiskLevel,
		Environment:            env,
		Status:                 wfStatusRunning,
		CurrentNodeKeysJSON:    json.RawMessage(`[]`),
		VariablesJSON:          varsBytes,
		Requester:              actor,
		PlannedStartAt:         req.PlannedStartAt,
		PlannedEndAt:           req.PlannedEndAt,
		SLADueAt:               slaDue,
		CreatedAt:              now,
		UpdatedAt:              now,
	})
	if err != nil {
		return nil, err
	}

	// Inject generated ticket_no into variables.
	variables["ticket_no"] = row.TicketNo
	varsBytes, _ = json.Marshal(variables)
	row.VariablesJSON = varsBytes
	row, err = store.UpdateInstance(ctx, row)
	if err != nil {
		return nil, err
	}

	// Record start node execution as succeeded.
	startOutBytes, _ := json.Marshal(map[string]any{"form": sanitizeVariablesForView(variables)["form"]})
	startFin := time.Now().UTC()
	if _, err := store.CreateNodeExecution(ctx, db.NodeExecutionRow{
		InstanceID:  row.ID,
		NodeKey:     startNode.Key,
		NodeType:    string(startNode.Type),
		NodeName:    startNode.Name,
		Status:      wfStatusSucceeded,
		OutputJSON:  startOutBytes,
		StartedAt:   now,
		FinishedAt:  &startFin,
	}); err != nil {
		return nil, err
	}
	_, _ = store.AppendActivity(ctx, db.WorkflowActivityRow{
		InstanceID: row.ID,
		NodeKey:    startNode.Key,
		Actor:      actor,
		Action:     "submitted",
		Content:    fmt.Sprintf("发起工单 %s（流程 %s@v%d）", row.TicketNo, def.Code, def.Version),
		MetaJSON:   mustJSON(map[string]any{"definition_code": def.Code, "definition_version": def.Version, "trigger_event": triggerEvent}),
	})
	s.auditWorkflow(actor, "itsm.instance.create", fmt.Sprintf("itsm/instance/%s", row.TicketNo), "allowed", fmt.Sprintf("发起流程工单 %s (%s@v%d)", row.TicketNo, def.Code, def.Version))

	// Advance from start node's outgoing edge.
	outs := def.Graph.OutgoingEdges(startNode.Key)
	if len(outs) == 0 {
		fin := time.Now().UTC()
		row.Status = wfStatusSucceeded
		row.FinishedAt = &fin
		row.CurrentNodeKeysJSON = json.RawMessage(`[]`)
		_, _ = store.UpdateInstance(ctx, row)
		return s.GetWorkflowInstanceDetail(ctx, row.ID)
	}
	if err := s.advanceInstance(ctx, store, &row, &def, variables, outs[0].To, actor); err != nil {
		return nil, err
	}
	return s.GetWorkflowInstanceDetail(ctx, row.ID)
}

func (s *KubeDockService) ListWorkflowInstances(ctx context.Context, filter db.WorkflowInstanceFilter) ([]WorkflowInstance, error) {
	store, err := s.workflowStore(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := store.ListInstances(ctx, filter)
	if err != nil {
		return nil, err
	}
	out := make([]WorkflowInstance, 0, len(rows))
	for _, r := range rows {
		inst, _ := workflowInstanceFromRow(r)
		out = append(out, inst)
	}
	return out, nil
}

func (s *KubeDockService) GetWorkflowInstanceDetail(ctx context.Context, id int64) (*WorkflowInstanceDetail, error) {
	store, err := s.workflowStore(ctx)
	if err != nil {
		return nil, err
	}
	row, found, err := store.GetInstance(ctx, id)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrWorkflowNotFound
	}
	inst, snap := workflowInstanceFromRow(row)
	execRows, err := store.ListNodeExecutions(ctx, id)
	if err != nil {
		return nil, err
	}
	execs := make([]WorkflowNodeExecution, 0, len(execRows))
	for _, er := range execRows {
		execs = append(execs, workflowNodeExecFromRow(er))
	}
	actRows, err := store.ListActivities(ctx, id)
	if err != nil {
		return nil, err
	}
	acts := make([]WorkflowActivity, 0, len(actRows))
	for _, ar := range actRows {
		acts = append(acts, workflowActivityFromRow(ar))
	}
	return &WorkflowInstanceDetail{
		WorkflowInstance:   inst,
		DefinitionSnapshot: snap,
		NodeExecutions:     execs,
		Activities:         acts,
	}, nil
}

// advanceInstance drives the workflow state machine from nextNodeKey until a wait state,
// failure-pending-retry state, or terminal completion.
func (s *KubeDockService) advanceInstance(
	ctx context.Context,
	store db.WorkflowStore,
	row *db.WorkflowInstanceRow,
	def *WorkflowDefinition,
	vars map[string]any,
	nextNodeKey string,
	actor string,
) error {
	stepsMap, ok := vars["steps"].(map[string]any)
	if !ok || stepsMap == nil {
		stepsMap = map[string]any{}
		vars["steps"] = stepsMap
	}

	curKey := nextNodeKey
	for hop := 0; hop < maxWorkflowAdvanceHops; hop++ {
		if curKey == "" {
			fin := time.Now().UTC()
			row.Status = wfStatusSucceeded
			row.CurrentNodeKeysJSON = json.RawMessage(`[]`)
			row.ErrorMessage = ""
			row.FinishedAt = &fin
			row.VariablesJSON = mustJSON(vars)
			updated, err := store.UpdateInstance(ctx, *row)
			if err != nil {
				return err
			}
			*row = updated
			_, _ = store.AppendActivity(ctx, db.WorkflowActivityRow{
				InstanceID: row.ID,
				Actor:      "system",
				Action:     "completed",
				Content:    fmt.Sprintf("工单 %s 全部节点执行完成", row.TicketNo),
			})
			return nil
		}

		node, found := def.Graph.FindNode(curKey)
		if !found {
			return fmt.Errorf("%w: 节点 %q 不存在于冻结流程快照中", ErrWorkflowInvalid, curKey)
		}

		switch node.Type {
		case workflow.NodeEnd:
			fin := time.Now().UTC()
			_, _ = store.CreateNodeExecution(ctx, db.NodeExecutionRow{
				InstanceID: row.ID,
				NodeKey:    node.Key,
				NodeType:   string(node.Type),
				NodeName:   node.Name,
				Status:     wfStatusSucceeded,
				StartedAt:  fin,
				FinishedAt: &fin,
			})
			curKey = ""
			continue

		case workflow.NodeGateway:
			outs := def.Graph.OutgoingEdges(node.Key)
			selected, err := workflow.SelectGatewayEdge(outs, vars)
			if err != nil {
				return s.failInstanceAtNode(ctx, store, row, node, vars, err.Error())
			}
			outMap := map[string]any{
				"selected_target": selected.To,
				"condition":       selected.Condition,
				"is_default":      selected.IsDefault,
				"label":           selected.Label,
			}
			stepsMap[node.Key] = outMap
			fin := time.Now().UTC()
			_, _ = store.CreateNodeExecution(ctx, db.NodeExecutionRow{
				InstanceID: row.ID,
				NodeKey:    node.Key,
				NodeType:   string(node.Type),
				NodeName:   node.Name,
				Status:     wfStatusSucceeded,
				OutputJSON: mustJSON(outMap),
				StartedAt:  fin,
				FinishedAt: &fin,
			})
			_, _ = store.AppendActivity(ctx, db.WorkflowActivityRow{
				InstanceID: row.ID,
				NodeKey:    node.Key,
				Actor:      "system",
				Action:     "gateway_routed",
				Content:    fmt.Sprintf("条件网关「%s」路由至 %s（default=%v）", node.Name, selected.To, selected.IsDefault),
				MetaJSON:   mustJSON(outMap),
			})
			curKey = selected.To
			continue

		case workflow.NodeApproval:
			cfg := workflow.ApprovalConfig{Mode: "any"}
			if node.Approval != nil {
				cfg = *node.Approval
			}
			if cfg.Mode == "" {
				cfg.Mode = "any"
			}
			assignees := s.resolveApprovalCandidates(ctx, cfg, vars, row.Requester)
			if cfg.TimeoutHours > 0 {
				due := time.Now().UTC().Add(time.Duration(cfg.TimeoutHours) * time.Hour)
				row.SLADueAt = &due
			}
			_, err := store.CreateNodeExecution(ctx, db.NodeExecutionRow{
				InstanceID:       row.ID,
				NodeKey:          node.Key,
				NodeType:         string(node.Type),
				NodeName:         node.Name,
				Status:           wfStatusWaitingApproval,
				AssigneeListJSON: mustJSON(assignees),
				VotesJSON:        json.RawMessage(`[]`),
				InputJSON:        mustJSON(map[string]any{"mode": cfg.Mode, "forbid_self_approve": cfg.ForbidSelfApprove}),
				StartedAt:        time.Now().UTC(),
			})
			if err != nil {
				return err
			}
			row.Status = wfStatusWaitingApproval
			row.CurrentNodeKeysJSON = mustJSON([]string{node.Key})
			row.VariablesJSON = mustJSON(vars)
			row.ErrorMessage = ""
			updated, err := store.UpdateInstance(ctx, *row)
			if err != nil {
				return err
			}
			*row = updated
			_, _ = store.AppendActivity(ctx, db.WorkflowActivityRow{
				InstanceID: row.ID,
				NodeKey:    node.Key,
				Actor:      "system",
				Action:     "awaiting_approval",
				Content:    fmt.Sprintf("等待「%s」审批（模式=%s，候选人=%s）", node.Name, cfg.Mode, strings.Join(assignees, ",")),
				MetaJSON:   mustJSON(map[string]any{"assignees": assignees, "mode": cfg.Mode}),
			})
			if cfg.Notify {
				s.dispatchNotificationsAsync(notify.EventApprovalRequired, notify.Message{
					EventType:   notify.EventApprovalRequired,
					Title:       fmt.Sprintf("ITSM 待审批：%s", row.Title),
					Environment: row.Environment,
					Status:      wfStatusWaitingApproval,
					Actor:       row.Requester,
					Summary:     fmt.Sprintf("工单 %s 等待「%s」审批，候选审批人：%s", row.TicketNo, node.Name, strings.Join(assignees, ", ")),
					Timestamp:   time.Now().UTC(),
				})
			}
			return nil

		case workflow.NodeFreezeGate:
			cfg := workflow.FreezeGateConfig{EnvironmentExpr: "{{form.env}}", AllowEmergencyRollback: true}
			if node.FreezeGate != nil {
				cfg = *node.FreezeGate
			}
			targetEnv := strings.TrimSpace(workflow.RenderTemplate(cfg.EnvironmentExpr, vars))
			if targetEnv == "" {
				targetEnv = row.Environment
			}
			if targetEnv == "" {
				targetEnv = "prod"
			}
			isEmergency := isEmergencyRollbackVars(vars) && cfg.AllowEmergencyRollback
			freezeRes, err := s.CheckActiveFreeze(ctx, targetEnv, time.Now().UTC(), isEmergency)
			if err != nil {
				return err
			}
			if freezeRes.Blocked {
				outMap := map[string]any{
					"blocked":           true,
					"environment":       freezeRes.Environment,
					"reason":            freezeRes.Reason,
					"active_window_ids": freezeRes.ActiveWindowIDs,
				}
				_, err := store.CreateNodeExecution(ctx, db.NodeExecutionRow{
					InstanceID:   row.ID,
					NodeKey:      node.Key,
					NodeType:     string(node.Type),
					NodeName:     node.Name,
					Status:       wfStatusBlockedFreeze,
					OutputJSON:   mustJSON(outMap),
					ErrorMessage: freezeRes.Reason,
					StartedAt:    time.Now().UTC(),
				})
				if err != nil {
					return err
				}
				row.Status = wfStatusBlockedFreeze
				row.CurrentNodeKeysJSON = mustJSON([]string{node.Key})
				row.VariablesJSON = mustJSON(vars)
				row.ErrorMessage = freezeRes.Reason
				updated, err := store.UpdateInstance(ctx, *row)
				if err != nil {
					return err
				}
				*row = updated
				_, _ = store.AppendActivity(ctx, db.WorkflowActivityRow{
					InstanceID: row.ID,
					NodeKey:    node.Key,
					Actor:      "system",
					Action:     "freeze_blocked",
					Content:    fmt.Sprintf("命中封网门禁，流程已自动挂起：%s", freezeRes.Reason),
					MetaJSON:   mustJSON(outMap),
				})
				return nil
			}
			outMap := map[string]any{
				"blocked":     false,
				"environment": freezeRes.Environment,
			}
			stepsMap[node.Key] = outMap
			fin := time.Now().UTC()
			_, _ = store.CreateNodeExecution(ctx, db.NodeExecutionRow{
				InstanceID: row.ID,
				NodeKey:    node.Key,
				NodeType:   string(node.Type),
				NodeName:   node.Name,
				Status:     wfStatusSucceeded,
				OutputJSON: mustJSON(outMap),
				StartedAt:  fin,
				FinishedAt: &fin,
			})
			_, _ = store.AppendActivity(ctx, db.WorkflowActivityRow{
				InstanceID: row.ID,
				NodeKey:    node.Key,
				Actor:      "system",
				Action:     "freeze_passed",
				Content:    fmt.Sprintf("封网校验通过（环境 %s）", freezeRes.Environment),
			})
			curKey = firstOutgoingTarget(def.Graph, node.Key)
			continue

		case workflow.NodeScriptTask:
			okNext, err := s.runScriptNode(ctx, store, row, node, vars)
			if err != nil {
				return err
			}
			if !okNext {
				return nil
			}
			curKey = firstOutgoingTarget(def.Graph, node.Key)
			continue

		case workflow.NodeServiceTask:
			okNext, err := s.runServiceNode(ctx, store, row, node, vars, actor)
			if err != nil {
				return err
			}
			if !okNext {
				return nil
			}
			curKey = firstOutgoingTarget(def.Graph, node.Key)
			continue

		default:
			curKey = firstOutgoingTarget(def.Graph, node.Key)
		}
	}
	return fmt.Errorf("%w: 流程推进超过最大步数限制 (%d)", ErrWorkflowConflict, maxWorkflowAdvanceHops)
}

func (s *KubeDockService) runScriptNode(
	ctx context.Context,
	store db.WorkflowStore,
	row *db.WorkflowInstanceRow,
	node workflow.Node,
	vars map[string]any,
) (bool, error) {
	cfg := workflow.ScriptTaskConfig{}
	if node.ScriptTask != nil {
		cfg = *node.ScriptTask
	}
	var script OpsScript
	code := strings.TrimSpace(workflow.RenderTemplate(cfg.ScriptCode, vars))
	if code != "" {
		var err error
		script, err = s.GetOpsScript(ctx, code, cfg.ScriptVersion)
		if err != nil {
			return false, s.failInstanceAtNode(ctx, store, row, node, vars, fmt.Sprintf("加载脚本 %s 失败: %v", code, err))
		}
	} else {
		lang := cfg.Language
		if lang == "" {
			lang = "shell"
		}
		script = OpsScript{
			Code:       node.Key,
			Version:    1,
			Name:       node.Name,
			Language:   lang,
			Image:      cfg.Image,
			Content:    cfg.InlineContent,
			TimeoutSec: cfg.TimeoutSec,
		}
	}
	if cfg.Image != "" {
		script.Image = cfg.Image
	}

	renderedParams := workflow.RenderStringMap(cfg.Params, vars)
	// Also forward any extra form keys matching script ParamsSchema if not explicitly mapped.
	if formMap, ok := vars["form"].(map[string]any); ok {
		for _, pf := range script.ParamsSchema {
			if _, exists := renderedParams[pf.Key]; !exists {
				if v, ok := formMap[pf.Key]; ok && v != nil {
					renderedParams[pf.Key] = fmt.Sprint(v)
				} else if pf.Default != nil {
					renderedParams[pf.Key] = fmt.Sprint(pf.Default)
				}
			}
		}
		// Allow controlled simulate_fail parameter in form for dry-run / testing.
		if sf, ok := formMap["simulate_fail"]; ok && sf != nil {
			if _, exists := renderedParams["simulate_fail"]; !exists {
				renderedParams["simulate_fail"] = fmt.Sprint(sf)
			}
		}
	}

	secrets := extractSecretValues(vars)
	for _, pf := range script.ParamsSchema {
		if pf.Secret || pf.Type == "secret" {
			if val := renderedParams[pf.Key]; val != "" {
				secrets = append(secrets, val)
			}
		}
	}

	startedAt := time.Now().UTC()
	execRow, err := store.CreateNodeExecution(ctx, db.NodeExecutionRow{
		InstanceID: row.ID,
		NodeKey:    node.Key,
		NodeType:   string(node.Type),
		NodeName:   node.Name,
		Status:     wfStatusRunning,
		InputJSON:  mustJSON(map[string]any{"script_code": script.Code, "script_version": script.Version}),
		StartedAt:  startedAt,
	})
	if err != nil {
		return false, err
	}

	res, runErr := s.executeOpsScript(ctx, script, renderedParams, secrets, cfg.ClusterID, cfg.Namespace, cfg.TimeoutSec, row.TicketNo)
	fin := time.Now().UTC()

	outMap := map[string]any{
		"script_code":    script.Code,
		"script_version": script.Version,
		"mode":           res.Mode,
		"exit_code":      res.ExitCode,
		"last_output":    res.LastOutput,
		"output_json":    res.OutputJSON,
		"duration_ms":    res.DurationMS,
	}
	stepsMap, _ := vars["steps"].(map[string]any)
	if stepsMap == nil {
		stepsMap = map[string]any{}
		vars["steps"] = stepsMap
	}
	stepsMap[node.Key] = outMap

	execRow.OutputJSON = mustJSON(outMap)
	execRow.LogsText = res.LogsText
	execRow.ExternalRef = res.ExternalRef
	execRow.FinishedAt = &fin

	if runErr != nil || res.ExitCode != 0 {
		errMsg := fmt.Sprintf("脚本 %s@v%d 执行失败（exit_code=%d）", script.Code, script.Version, res.ExitCode)
		if runErr != nil {
			errMsg = fmt.Sprintf("脚本 %s@v%d 执行异常: %v", script.Code, script.Version, runErr)
		}
		execRow.Status = wfStatusFailed
		execRow.ErrorMessage = errMsg
		_, _ = store.UpdateNodeExecution(ctx, execRow)

		if cfg.FailurePolicy == workflow.FailurePolicyContinue {
			_, _ = store.AppendActivity(ctx, db.WorkflowActivityRow{
				InstanceID: row.ID,
				NodeKey:    node.Key,
				Actor:      "system",
				Action:     "script_failed_continued",
				Content:    errMsg + "（按策略继续执行）",
			})
			return true, nil
		}

		row.Status = wfStatusFailed
		row.CurrentNodeKeysJSON = mustJSON([]string{node.Key})
		row.VariablesJSON = mustJSON(vars)
		row.ErrorMessage = errMsg
		updated, err := store.UpdateInstance(ctx, *row)
		if err != nil {
			return false, err
		}
		*row = updated
		_, _ = store.AppendActivity(ctx, db.WorkflowActivityRow{
			InstanceID: row.ID,
			NodeKey:    node.Key,
			Actor:      "system",
			Action:     "script_failed",
			Content:    errMsg + "，支持单节点重试",
			MetaJSON:   mustJSON(outMap),
		})
		return false, nil
	}

	execRow.Status = wfStatusSucceeded
	_, _ = store.UpdateNodeExecution(ctx, execRow)
	_, _ = store.AppendActivity(ctx, db.WorkflowActivityRow{
		InstanceID: row.ID,
		NodeKey:    node.Key,
		Actor:      "system",
		Action:     "script_succeeded",
		Content:    fmt.Sprintf("脚本 %s@v%d 执行成功（mode=%s, exit_code=0）", script.Code, script.Version, res.Mode),
		MetaJSON:   mustJSON(map[string]any{"external_ref": res.ExternalRef, "exit_code": res.ExitCode}),
	})
	return true, nil
}

func (s *KubeDockService) runServiceNode(
	ctx context.Context,
	store db.WorkflowStore,
	row *db.WorkflowInstanceRow,
	node workflow.Node,
	vars map[string]any,
	actor string,
) (bool, error) {
	cfg := workflow.ServiceTaskConfig{}
	if node.ServiceTask != nil {
		cfg = *node.ServiceTask
	}
	params := workflow.RenderParams(cfg.Params, vars)
	startedAt := time.Now().UTC()
	execRow, err := store.CreateNodeExecution(ctx, db.NodeExecutionRow{
		InstanceID: row.ID,
		NodeKey:    node.Key,
		NodeType:   string(node.Type),
		NodeName:   node.Name,
		Status:     wfStatusRunning,
		InputJSON:  mustJSON(map[string]any{"action": cfg.Action, "params": params}),
		StartedAt:  startedAt,
	})
	if err != nil {
		return false, err
	}

	var outMap map[string]any
	var extRef string
	var actErr error

	switch cfg.Action {
	case workflow.ActionIAMTempBinding:
		outMap, extRef, actErr = s.execIAMTempBindingAction(ctx, row, params, actor)
	case workflow.ActionHTTPWebhook:
		outMap, extRef, actErr = s.execHTTPWebhookAction(ctx, params)
	case workflow.ActionNotify:
		outMap, extRef, actErr = s.execNotifyAction(row, params, actor)
	case workflow.ActionK8sChange, workflow.ActionAppRelease:
		outMap, extRef, actErr = s.execPluggableAction(ctx, row, node.Key, cfg.Action, params, vars, actor)
	default:
		actErr = fmt.Errorf("不支持的服务动作类型 %q", cfg.Action)
	}

	fin := time.Now().UTC()
	if outMap == nil {
		outMap = map[string]any{}
	}
	stepsMap, _ := vars["steps"].(map[string]any)
	if stepsMap == nil {
		stepsMap = map[string]any{}
		vars["steps"] = stepsMap
	}
	stepsMap[node.Key] = outMap

	execRow.OutputJSON = mustJSON(outMap)
	execRow.ExternalRef = extRef
	execRow.FinishedAt = &fin

	if actErr != nil {
		errMsg := fmt.Sprintf("动作 %s 执行失败: %v", cfg.Action, actErr)
		execRow.Status = wfStatusFailed
		execRow.ErrorMessage = errMsg
		_, _ = store.UpdateNodeExecution(ctx, execRow)
		if cfg.FailurePolicy == workflow.FailurePolicyContinue {
			_, _ = store.AppendActivity(ctx, db.WorkflowActivityRow{
				InstanceID: row.ID,
				NodeKey:    node.Key,
				Actor:      "system",
				Action:     "service_task_failed_continued",
				Content:    errMsg,
			})
			return true, nil
		}
		row.Status = wfStatusFailed
		row.CurrentNodeKeysJSON = mustJSON([]string{node.Key})
		row.VariablesJSON = mustJSON(vars)
		row.ErrorMessage = errMsg
		updated, err := store.UpdateInstance(ctx, *row)
		if err != nil {
			return false, err
		}
		*row = updated
		_, _ = store.AppendActivity(ctx, db.WorkflowActivityRow{
			InstanceID: row.ID,
			NodeKey:    node.Key,
			Actor:      "system",
			Action:     "service_task_failed",
			Content:    errMsg,
		})
		return false, nil
	}

	execRow.Status = wfStatusSucceeded
	_, _ = store.UpdateNodeExecution(ctx, execRow)
	_, _ = store.AppendActivity(ctx, db.WorkflowActivityRow{
		InstanceID: row.ID,
		NodeKey:    node.Key,
		Actor:      "system",
		Action:     "service_task_succeeded",
		Content:    fmt.Sprintf("自动动作 %s 执行成功", cfg.Action),
		MetaJSON:   mustJSON(outMap),
	})
	return true, nil
}

func (s *KubeDockService) execIAMTempBindingAction(ctx context.Context, row *db.WorkflowInstanceRow, params map[string]any, actor string) (map[string]any, string, error) {
	username := strings.TrimSpace(stringParam(params, "username"))
	if username == "" {
		username = strings.TrimSpace(stringParam(params, "target_username"))
	}
	if username == "" {
		username = row.Requester
	}
	roleID := strings.TrimSpace(stringParam(params, "role_id"))
	if roleID == "" {
		return nil, "", errors.New("iam_temp_binding 缺少 role_id")
	}
	scopeType := strings.TrimSpace(stringParam(params, "scope_type"))
	if scopeType == "" {
		scopeType = "global"
	}
	scopeRef := strings.TrimSpace(stringParam(params, "scope_ref"))
	ttlHours := floatParam(params, "ttl_hours", 4)
	if ttlHours <= 0 || ttlHours > 720 {
		return nil, "", errors.New("ttl_hours 必须在 (0, 720] 范围内")
	}
	reason := strings.TrimSpace(stringParam(params, "reason"))
	if reason == "" {
		reason = fmt.Sprintf("ITSM 工单 %s 临时授权", row.TicketNo)
	}
	expiresAt := time.Now().UTC().Add(time.Duration(ttlHours * float64(time.Hour)))
	grantedBy := actor
	if grantedBy == "" {
		grantedBy = "itsm-workflow"
	}

	// Real PostgreSQL IAM binding issuance when PostgreSQL IAM store is available.
	iamSt, err := s.iamStore(ctx)
	if err == nil {
		subjectType := strings.TrimSpace(stringParam(params, "subject_type"))
		if subjectType == "" {
			subjectType = "user"
		}
		subjectID := strings.TrimSpace(stringParam(params, "subject_id"))
		if subjectType == "user" && subjectID == "" {
			var uid int64
			if qErr := iamSt.IAMQueries().QueryRow(ctx, "SELECT id FROM iam_users WHERE username = $1", username).Scan(&uid); qErr != nil {
				return nil, "", fmt.Errorf("未在 IAM 用户表中找到目标用户 %q: %w", username, qErr)
			}
			subjectID = strconv.FormatInt(uid, 10)
		}
		saved, createErr := s.CreateIAMBinding(ctx, IAMBinding{
			SubjectType: subjectType,
			SubjectID:   subjectID,
			RoleID:      roleID,
			ScopeType:   scopeType,
			ScopeRef:    scopeRef,
			ExpiresAt:   &expiresAt,
			Reason:      fmt.Sprintf("[%s] %s", row.TicketNo, reason),
		}, grantedBy)
		if createErr != nil {
			return nil, "", fmt.Errorf("签发 IAM 临时绑定失败: %w", createErr)
		}
		out := map[string]any{
			"mode":         "iam_postgres",
			"binding_id":   saved.ID,
			"subject_type": saved.SubjectType,
			"subject_id":   saved.SubjectID,
			"username":     username,
			"role_id":      saved.RoleID,
			"scope_type":   saved.ScopeType,
			"scope_ref":    saved.ScopeRef,
			"expires_at":   expiresAt.Format(time.RFC3339),
			"granted_by":   grantedBy,
		}
		return out, fmt.Sprintf("iam-binding:%d", saved.ID), nil
	}

	// Graceful fallback when running without PostgreSQL (local memory dev mode).
	out := map[string]any{
		"mode":         "memory_fallback",
		"binding_id":   0,
		"subject_type": "user",
		"username":     username,
		"role_id":      roleID,
		"scope_type":   scopeType,
		"scope_ref":    scopeRef,
		"expires_at":   expiresAt.Format(time.RFC3339),
		"granted_by":   grantedBy,
		"note":         "PostgreSQL IAM 未连接，已记录内存级临时授权输出",
	}
	return out, fmt.Sprintf("iam-memory:%s:%s", username, roleID), nil
}

func (s *KubeDockService) execHTTPWebhookAction(ctx context.Context, params map[string]any) (map[string]any, string, error) {
	rawURL := strings.TrimSpace(stringParam(params, "url"))
	if rawURL == "" {
		return nil, "", errors.New("http_webhook 缺少 url 参数")
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || parsed.Fragment != "" ||
		(strings.ToLower(parsed.Scheme) != "http" && strings.ToLower(parsed.Scheme) != "https") {
		return nil, "", errors.New("无效的 Webhook URL（仅支持不含凭据的 http/https 地址）")
	}

	method := strings.ToUpper(strings.TrimSpace(stringParam(params, "method")))
	if method == "" {
		method = http.MethodPost
	}
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		return nil, "", fmt.Errorf("不支持的 HTTP 方法 %q", method)
	}

	var bodyReader io.Reader
	if rawBody, exists := params["body"]; exists && rawBody != nil {
		switch b := rawBody.(type) {
		case string:
			bodyReader = strings.NewReader(b)
		default:
			enc, err := json.Marshal(b)
			if err != nil {
				return nil, "", fmt.Errorf("编码请求体失败: %w", err)
			}
			bodyReader = bytes.NewReader(enc)
		}
	}

	client := &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	if !strings.EqualFold(os.Getenv("KUBEDOCK_ALLOW_PRIVATE_WEBHOOKS"), "true") {
		client.Transport = iamPublicTransport()
	}

	req, err := http.NewRequestWithContext(ctx, method, rawURL, bodyReader)
	if err != nil {
		return nil, "", err
	}
	if bodyReader != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("User-Agent", "KubeDock-ITSM-Workflow/1.0")
	if headers, ok := params["headers"].(map[string]any); ok {
		for k, v := range headers {
			if strings.TrimSpace(k) != "" {
				req.Header.Set(k, fmt.Sprint(v))
			}
		}
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("请求 %s 失败: %w", notify.SanitizeWebhookURL(rawURL), err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return nil, "", fmt.Errorf("读取响应失败: %w", err)
	}

	expectedStatus := int(floatParam(params, "expected_status", 0))
	if expectedStatus > 0 {
		if resp.StatusCode != expectedStatus {
			return nil, "", fmt.Errorf("HTTP 状态码 %d 不等于期望值 %d", resp.StatusCode, expectedStatus)
		}
	} else if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("HTTP Webhook 返回非 2xx 状态码 %d", resp.StatusCode)
	}

	out := map[string]any{
		"status_code":   resp.StatusCode,
		"url_sanitized": notify.SanitizeWebhookURL(rawURL),
		"body":          string(respBody),
	}
	var parsedJSON any
	if len(bytes.TrimSpace(respBody)) > 0 && json.Unmarshal(respBody, &parsedJSON) == nil {
		out["json"] = parsedJSON
	}
	return out, fmt.Sprintf("http:%d:%s", resp.StatusCode, notify.SanitizeWebhookURL(rawURL)), nil
}

func (s *KubeDockService) execNotifyAction(row *db.WorkflowInstanceRow, params map[string]any, actor string) (map[string]any, string, error) {
	eventType := strings.TrimSpace(stringParam(params, "event_type"))
	if eventType == "" {
		eventType = notify.EventDeploySucceeded
	}
	title := strings.TrimSpace(stringParam(params, "title"))
	if title == "" {
		title = fmt.Sprintf("ITSM 工单通知：%s", row.Title)
	}
	summary := strings.TrimSpace(stringParam(params, "summary"))
	if summary == "" {
		summary = fmt.Sprintf("工单 %s (%s) 已流转完成，发起人：%s", row.TicketNo, row.DefinitionCode, row.Requester)
	}
	appCode := strings.TrimSpace(stringParam(params, "app_code"))
	env := strings.TrimSpace(stringParam(params, "environment"))
	if env == "" {
		env = row.Environment
	}
	msg := notify.Message{
		EventType:   eventType,
		Title:       title,
		AppCode:     appCode,
		Environment: env,
		Status:      "notified",
		Actor:       actor,
		Summary:     summary,
		Timestamp:   time.Now().UTC(),
	}
	s.dispatchNotificationsAsync(eventType, msg)

	s.mu.RLock()
	enabledChannels := 0
	for _, ch := range s.notifications {
		if ch.Enabled {
			enabledChannels++
		}
	}
	s.mu.RUnlock()

	out := map[string]any{
		"dispatched":       true,
		"event_type":       eventType,
		"title":            title,
		"summary":          summary,
		"enabled_channels": enabledChannels,
	}
	return out, fmt.Sprintf("notify:%s", row.TicketNo), nil
}

func (s *KubeDockService) execPluggableAction(
	ctx context.Context,
	row *db.WorkflowInstanceRow,
	nodeKey, action string,
	params, vars map[string]any,
	actor string,
) (map[string]any, string, error) {
	rt := s.getWorkflowRuntime()
	rt.mu.RLock()
	cb := rt.callbacks[action]
	rt.mu.RUnlock()

	if cb != nil {
		out, err := cb(ctx, WorkflowActionContext{
			InstanceID: row.ID,
			TicketNo:   row.TicketNo,
			NodeKey:    nodeKey,
			Action:     action,
			Actor:      actor,
			Requester:  row.Requester,
			Params:     params,
			Variables:  vars,
		})
		if err != nil {
			return nil, "", err
		}
		if out == nil {
			out = map[string]any{}
		}
		out["callback_mode"] = "live_hook"
		ref := stringParam(out, "external_ref")
		if ref == "" {
			ref = fmt.Sprintf("%s:%s", action, row.TicketNo)
		}
		return out, ref, nil
	}

	out := map[string]any{
		"callback_mode": "structured_dispatch",
		"action":        action,
		"status":        "dispatched",
		"ticket_no":     row.TicketNo,
		"instance_id":   row.ID,
		"params":        params,
	}
	return out, fmt.Sprintf("%s:%s", action, row.TicketNo), nil
}

func (s *KubeDockService) failInstanceAtNode(
	ctx context.Context,
	store db.WorkflowStore,
	row *db.WorkflowInstanceRow,
	node workflow.Node,
	vars map[string]any,
	reason string,
) error {
	fin := time.Now().UTC()
	_, _ = store.CreateNodeExecution(ctx, db.NodeExecutionRow{
		InstanceID:   row.ID,
		NodeKey:      node.Key,
		NodeType:     string(node.Type),
		NodeName:     node.Name,
		Status:       wfStatusFailed,
		ErrorMessage: reason,
		StartedAt:    fin,
		FinishedAt:   &fin,
	})
	row.Status = wfStatusFailed
	row.CurrentNodeKeysJSON = mustJSON([]string{node.Key})
	row.VariablesJSON = mustJSON(vars)
	row.ErrorMessage = reason
	updated, err := store.UpdateInstance(ctx, *row)
	if err != nil {
		return err
	}
	*row = updated
	_, _ = store.AppendActivity(ctx, db.WorkflowActivityRow{
		InstanceID: row.ID,
		NodeKey:    node.Key,
		Actor:      "system",
		Action:     "node_failed",
		Content:    reason,
	})
	return nil
}

// --- Interactive Workflow Instance Operations ---

// ApproveWorkflowInstance records an approval vote on the active approval node and advances
// the workflow when quorum (any / all) is satisfied.
func (s *KubeDockService) ApproveWorkflowInstance(ctx context.Context, id int64, actor, comment string) (*WorkflowInstanceDetail, error) {
	store, row, def, vars, execRow, node, err := s.loadActiveApproval(ctx, id)
	if err != nil {
		return nil, err
	}
	cfg := workflow.ApprovalConfig{Mode: "any"}
	if node.Approval != nil {
		cfg = *node.Approval
	}
	if cfg.Mode == "" {
		cfg.Mode = "any"
	}
	if cfg.ForbidSelfApprove && actor == row.Requester {
		return nil, fmt.Errorf("%w: 当前审批节点开启了防自审，申请人 %s 不能审批自己的工单", ErrWorkflowForbidden, actor)
	}

	var assignees []string
	var votes []WorkflowVote
	_ = json.Unmarshal(execRow.AssigneeListJSON, &assignees)
	_ = json.Unmarshal(execRow.VotesJSON, &votes)

	if !s.canActorApprove(actor, assignees) {
		return nil, fmt.Errorf("%w: 用户 %s 不在当前节点的候选审批人列表中", ErrWorkflowForbidden, actor)
	}
	for _, v := range votes {
		if v.Actor == actor {
			return nil, fmt.Errorf("%w: 您已对该节点提交过审批意见，请勿重复操作", ErrWorkflowConflict)
		}
	}

	now := time.Now().UTC()
	votes = append(votes, WorkflowVote{Actor: actor, Decision: "approve", Comment: strings.TrimSpace(comment), At: now})
	execRow.VotesJSON = mustJSON(votes)

	approvedSet := make(map[string]bool, len(votes))
	approvedBy := make([]string, 0, len(votes))
	for _, v := range votes {
		if v.Decision == "approve" {
			approvedSet[v.Actor] = true
			approvedBy = append(approvedBy, v.Actor)
		}
	}

	quorumMet := false
	if cfg.Mode == "all" {
		if len(assignees) == 0 {
			quorumMet = len(approvedBy) > 0
		} else {
			quorumMet = true
			for _, a := range assignees {
				if !approvedSet[a] {
					quorumMet = false
					break
				}
			}
		}
	} else {
		quorumMet = len(approvedBy) >= 1
	}

	_, _ = store.AppendActivity(ctx, db.WorkflowActivityRow{
		InstanceID: row.ID,
		NodeKey:    node.Key,
		Actor:      actor,
		Action:     "approved",
		Content:    strings.TrimSpace(comment),
		MetaJSON:   mustJSON(map[string]any{"mode": cfg.Mode, "quorum_met": quorumMet, "approved_by": approvedBy}),
	})
	s.auditWorkflow(actor, "itsm.instance.approve", fmt.Sprintf("itsm/instance/%s", row.TicketNo), "allowed", fmt.Sprintf("审批通过节点 %s (quorum_met=%v)", node.Key, quorumMet))

	if !quorumMet {
		if _, err := store.UpdateNodeExecution(ctx, execRow); err != nil {
			return nil, err
		}
		return s.GetWorkflowInstanceDetail(ctx, id)
	}

	execRow.Status = wfStatusSucceeded
	execRow.FinishedAt = &now
	outMap := map[string]any{
		"decision":    "approved",
		"approved_by": approvedBy,
		"votes":       votes,
	}
	execRow.OutputJSON = mustJSON(outMap)
	if _, err := store.UpdateNodeExecution(ctx, execRow); err != nil {
		return nil, err
	}

	stepsMap, _ := vars["steps"].(map[string]any)
	if stepsMap == nil {
		stepsMap = map[string]any{}
		vars["steps"] = stepsMap
	}
	stepsMap[node.Key] = outMap
	row.Status = wfStatusRunning
	row.VariablesJSON = mustJSON(vars)
	updated, err := store.UpdateInstance(ctx, row)
	if err != nil {
		return nil, err
	}
	row = updated

	nextKey := firstOutgoingTarget(def.Graph, node.Key)
	if err := s.advanceInstance(ctx, store, &row, &def, vars, nextKey, actor); err != nil {
		return nil, err
	}
	return s.GetWorkflowInstanceDetail(ctx, id)
}

// RejectWorkflowInstance rejects the active approval node and terminates the workflow as rejected.
func (s *KubeDockService) RejectWorkflowInstance(ctx context.Context, id int64, actor, comment string) (*WorkflowInstanceDetail, error) {
	store, row, _, vars, execRow, node, err := s.loadActiveApproval(ctx, id)
	if err != nil {
		return nil, err
	}
	var assignees []string
	var votes []WorkflowVote
	_ = json.Unmarshal(execRow.AssigneeListJSON, &assignees)
	_ = json.Unmarshal(execRow.VotesJSON, &votes)

	if !s.canActorApprove(actor, assignees) {
		return nil, fmt.Errorf("%w: 用户 %s 无权驳回当前审批节点", ErrWorkflowForbidden, actor)
	}

	now := time.Now().UTC()
	votes = append(votes, WorkflowVote{Actor: actor, Decision: "reject", Comment: strings.TrimSpace(comment), At: now})
	execRow.VotesJSON = mustJSON(votes)
	execRow.Status = wfStatusRejected
	execRow.ErrorMessage = strings.TrimSpace(comment)
	execRow.FinishedAt = &now
	outMap := map[string]any{
		"decision":    "rejected",
		"rejected_by": actor,
		"comment":     strings.TrimSpace(comment),
	}
	execRow.OutputJSON = mustJSON(outMap)
	if _, err := store.UpdateNodeExecution(ctx, execRow); err != nil {
		return nil, err
	}

	stepsMap, _ := vars["steps"].(map[string]any)
	if stepsMap == nil {
		stepsMap = map[string]any{}
		vars["steps"] = stepsMap
	}
	stepsMap[node.Key] = outMap

	row.Status = wfStatusRejected
	row.CurrentNodeKeysJSON = json.RawMessage(`[]`)
	row.VariablesJSON = mustJSON(vars)
	row.ErrorMessage = strings.TrimSpace(comment)
	row.FinishedAt = &now
	if _, err := store.UpdateInstance(ctx, row); err != nil {
		return nil, err
	}
	_, _ = store.AppendActivity(ctx, db.WorkflowActivityRow{
		InstanceID: row.ID,
		NodeKey:    node.Key,
		Actor:      actor,
		Action:     "rejected",
		Content:    strings.TrimSpace(comment),
	})
	s.auditWorkflow(actor, "itsm.instance.reject", fmt.Sprintf("itsm/instance/%s", row.TicketNo), "allowed", fmt.Sprintf("驳回节点 %s: %s", node.Key, comment))
	s.onWorkflowTerminated(ctx, row, vars, wfStatusRejected, actor, comment)
	return s.GetWorkflowInstanceDetail(ctx, id)
}

// TransferWorkflowInstance transfers an active approval task to another active user.
func (s *KubeDockService) TransferWorkflowInstance(ctx context.Context, id int64, actor, targetUser, comment string) (*WorkflowInstanceDetail, error) {
	targetUser = strings.TrimSpace(targetUser)
	if targetUser == "" {
		return nil, fmt.Errorf("%w: 转交目标用户不能为空", ErrWorkflowInvalid)
	}
	store, row, _, _, execRow, node, err := s.loadActiveApproval(ctx, id)
	if err != nil {
		return nil, err
	}
	var assignees []string
	_ = json.Unmarshal(execRow.AssigneeListJSON, &assignees)
	if !s.canActorApprove(actor, assignees) {
		return nil, fmt.Errorf("%w: 仅当前候选审批人或平台管理员可转交审批", ErrWorkflowForbidden)
	}
	s.mu.RLock()
	_, targetOK := s.activeMemberLocked(targetUser)
	s.mu.RUnlock()
	if !targetOK {
		return nil, fmt.Errorf("%w: 转交目标用户 %q 不存在或非在职状态", ErrWorkflowInvalid, targetUser)
	}
	if node.Approval != nil && node.Approval.ForbidSelfApprove && targetUser == row.Requester {
		return nil, fmt.Errorf("%w: 当前节点开启了防自审，不能转交给申请人 %s", ErrWorkflowForbidden, targetUser)
	}

	replaced := false
	nextAssignees := make([]string, 0, len(assignees)+1)
	for _, a := range assignees {
		if a == actor {
			replaced = true
			if !slices.Contains(nextAssignees, targetUser) {
				nextAssignees = append(nextAssignees, targetUser)
			}
			continue
		}
		if !slices.Contains(nextAssignees, a) {
			nextAssignees = append(nextAssignees, a)
		}
	}
	if !replaced && !slices.Contains(nextAssignees, targetUser) {
		nextAssignees = append(nextAssignees, targetUser)
	}
	execRow.AssigneeListJSON = mustJSON(nextAssignees)
	if _, err := store.UpdateNodeExecution(ctx, execRow); err != nil {
		return nil, err
	}
	_, _ = store.AppendActivity(ctx, db.WorkflowActivityRow{
		InstanceID: row.ID,
		NodeKey:    node.Key,
		Actor:      actor,
		Action:     "transferred",
		Content:    strings.TrimSpace(comment),
		MetaJSON:   mustJSON(map[string]any{"from": actor, "to": targetUser, "assignees": nextAssignees}),
	})
	s.auditWorkflow(actor, "itsm.instance.transfer", fmt.Sprintf("itsm/instance/%s", row.TicketNo), "allowed", fmt.Sprintf("将节点 %s 转交给 %s", node.Key, targetUser))
	return s.GetWorkflowInstanceDetail(ctx, id)
}

// CommentWorkflowInstance appends a discussion comment to the instance activity timeline.
func (s *KubeDockService) CommentWorkflowInstance(ctx context.Context, id int64, actor, content string) (*WorkflowInstanceDetail, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, fmt.Errorf("%w: 评论内容不能为空", ErrWorkflowInvalid)
	}
	store, err := s.workflowStore(ctx)
	if err != nil {
		return nil, err
	}
	row, found, err := store.GetInstance(ctx, id)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrWorkflowNotFound
	}
	nodeKey := ""
	var keys []string
	_ = json.Unmarshal(row.CurrentNodeKeysJSON, &keys)
	if len(keys) > 0 {
		nodeKey = keys[0]
	}
	if _, err := store.AppendActivity(ctx, db.WorkflowActivityRow{
		InstanceID: row.ID,
		NodeKey:    nodeKey,
		Actor:      actor,
		Action:     "comment",
		Content:    content,
	}); err != nil {
		return nil, err
	}
	s.auditWorkflow(actor, "itsm.instance.comment", fmt.Sprintf("itsm/instance/%s", row.TicketNo), "allowed", "发表工单评论")
	return s.GetWorkflowInstanceDetail(ctx, id)
}

// WithdrawWorkflowInstance lets the requester (or platform admin) withdraw an in-flight ticket.
func (s *KubeDockService) WithdrawWorkflowInstance(ctx context.Context, id int64, actor, reason string) (*WorkflowInstanceDetail, error) {
	store, err := s.workflowStore(ctx)
	if err != nil {
		return nil, err
	}
	row, found, err := store.GetInstance(ctx, id)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrWorkflowNotFound
	}
	if actor != row.Requester && !s.isPlatformAdmin(actor) {
		return nil, fmt.Errorf("%w: 仅申请人或平台管理员可撤回工单", ErrWorkflowForbidden)
	}
	switch row.Status {
	case wfStatusSucceeded, wfStatusRejected, wfStatusWithdrawn:
		return nil, fmt.Errorf("%w: 工单已处于终态 %s，无法撤回", ErrWorkflowConflict, row.Status)
	}

	now := time.Now().UTC()
	execs, _ := store.ListNodeExecutions(ctx, row.ID)
	for _, ex := range execs {
		if ex.Status == wfStatusWaitingApproval || ex.Status == wfStatusBlockedFreeze || ex.Status == wfStatusRunning {
			ex.Status = wfStatusWithdrawn
			ex.FinishedAt = &now
			_, _ = store.UpdateNodeExecution(ctx, ex)
		}
	}
	row.Status = wfStatusWithdrawn
	row.CurrentNodeKeysJSON = json.RawMessage(`[]`)
	row.ErrorMessage = strings.TrimSpace(reason)
	row.FinishedAt = &now
	if _, err := store.UpdateInstance(ctx, row); err != nil {
		return nil, err
	}
	_, _ = store.AppendActivity(ctx, db.WorkflowActivityRow{
		InstanceID: row.ID,
		Actor:      actor,
		Action:     "withdrawn",
		Content:    strings.TrimSpace(reason),
	})
	s.auditWorkflow(actor, "itsm.instance.withdraw", fmt.Sprintf("itsm/instance/%s", row.TicketNo), "allowed", fmt.Sprintf("撤回工单 %s", row.TicketNo))
	s.onWorkflowTerminated(ctx, row, decodeRawVars(row.VariablesJSON), wfStatusWithdrawn, actor, reason)
	return s.GetWorkflowInstanceDetail(ctx, id)
}

// ResumeWorkflowInstance re-checks a freeze_gate-blocked workflow and resumes execution once unfrozen.
func (s *KubeDockService) ResumeWorkflowInstance(ctx context.Context, id int64, actor, comment string) (*WorkflowInstanceDetail, error) {
	store, err := s.workflowStore(ctx)
	if err != nil {
		return nil, err
	}
	row, found, err := store.GetInstance(ctx, id)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrWorkflowNotFound
	}
	if row.Status != wfStatusBlockedFreeze {
		return nil, fmt.Errorf("%w: 当前工单状态为 %s，仅封网挂起 (blocked_by_freeze) 工单可恢复", ErrWorkflowConflict, row.Status)
	}
	if actor != row.Requester && !s.isPlatformAdmin(actor) && !s.hasWorkflowOperateRole(actor) {
		return nil, fmt.Errorf("%w: 无权恢复该工单", ErrWorkflowForbidden)
	}

	_, def := workflowInstanceFromRow(row)
	vars := decodeRawVars(row.VariablesJSON)
	var keys []string
	_ = json.Unmarshal(row.CurrentNodeKeysJSON, &keys)
	if len(keys) == 0 {
		return nil, fmt.Errorf("%w: 未找到挂起的封网门禁节点", ErrWorkflowConflict)
	}
	nodeKey := keys[0]
	node, ok := def.Graph.FindNode(nodeKey)
	if !ok {
		return nil, fmt.Errorf("%w: 节点 %q 不存在", ErrWorkflowInvalid, nodeKey)
	}

	cfg := workflow.FreezeGateConfig{EnvironmentExpr: "{{form.env}}", AllowEmergencyRollback: true}
	if node.FreezeGate != nil {
		cfg = *node.FreezeGate
	}
	targetEnv := strings.TrimSpace(workflow.RenderTemplate(cfg.EnvironmentExpr, vars))
	if targetEnv == "" {
		targetEnv = row.Environment
	}
	if targetEnv == "" {
		targetEnv = "prod"
	}
	isEmergency := isEmergencyRollbackVars(vars) && cfg.AllowEmergencyRollback
	freezeRes, err := s.CheckActiveFreeze(ctx, targetEnv, time.Now().UTC(), isEmergency)
	if err != nil {
		return nil, err
	}
	if freezeRes.Blocked {
		return nil, fmt.Errorf("%w: 封网仍处于生效期，无法恢复：%s", ErrWorkflowConflict, freezeRes.Reason)
	}

	// Mark blocked freeze_gate node execution as succeeded.
	now := time.Now().UTC()
	execs, _ := store.ListNodeExecutions(ctx, row.ID)
	for i := len(execs) - 1; i >= 0; i-- {
		if execs[i].NodeKey == nodeKey && execs[i].Status == wfStatusBlockedFreeze {
			execs[i].Status = wfStatusSucceeded
			execs[i].ErrorMessage = ""
			execs[i].OutputJSON = mustJSON(map[string]any{"blocked": false, "environment": freezeRes.Environment, "resumed_by": actor})
			execs[i].FinishedAt = &now
			_, _ = store.UpdateNodeExecution(ctx, execs[i])
			break
		}
	}

	stepsMap, _ := vars["steps"].(map[string]any)
	if stepsMap == nil {
		stepsMap = map[string]any{}
		vars["steps"] = stepsMap
	}
	stepsMap[nodeKey] = map[string]any{"blocked": false, "environment": freezeRes.Environment, "resumed_by": actor}

	row.Status = wfStatusRunning
	row.ErrorMessage = ""
	row.VariablesJSON = mustJSON(vars)
	updated, err := store.UpdateInstance(ctx, row)
	if err != nil {
		return nil, err
	}
	row = updated

	_, _ = store.AppendActivity(ctx, db.WorkflowActivityRow{
		InstanceID: row.ID,
		NodeKey:    nodeKey,
		Actor:      actor,
		Action:     "freeze_resumed",
		Content:    strings.TrimSpace(comment),
	})
	s.auditWorkflow(actor, "itsm.instance.resume", fmt.Sprintf("itsm/instance/%s", row.TicketNo), "allowed", fmt.Sprintf("解封恢复工单 %s", row.TicketNo))

	nextKey := firstOutgoingTarget(def.Graph, nodeKey)
	if err := s.advanceInstance(ctx, store, &row, &def, vars, nextKey, actor); err != nil {
		return nil, err
	}
	return s.GetWorkflowInstanceDetail(ctx, id)
}

// RetryWorkflowInstance retries a single failed script_task or service_task node and continues advancing.
func (s *KubeDockService) RetryWorkflowInstance(ctx context.Context, id int64, actor, comment string) (*WorkflowInstanceDetail, error) {
	store, err := s.workflowStore(ctx)
	if err != nil {
		return nil, err
	}
	row, found, err := store.GetInstance(ctx, id)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrWorkflowNotFound
	}
	if row.Status != wfStatusFailed {
		return nil, fmt.Errorf("%w: 当前工单状态为 %s，仅失败 (failed) 工单可重试", ErrWorkflowConflict, row.Status)
	}
	if actor != row.Requester && !s.isPlatformAdmin(actor) && !s.hasWorkflowOperateRole(actor) {
		return nil, fmt.Errorf("%w: 无权重试该工单", ErrWorkflowForbidden)
	}

	_, def := workflowInstanceFromRow(row)
	vars := decodeRawVars(row.VariablesJSON)
	var keys []string
	_ = json.Unmarshal(row.CurrentNodeKeysJSON, &keys)
	if len(keys) == 0 {
		return nil, fmt.Errorf("%w: 未找到可重试的失败节点", ErrWorkflowConflict)
	}
	failedNodeKey := keys[0]

	row.Status = wfStatusRunning
	row.ErrorMessage = ""
	updated, err := store.UpdateInstance(ctx, row)
	if err != nil {
		return nil, err
	}
	row = updated

	_, _ = store.AppendActivity(ctx, db.WorkflowActivityRow{
		InstanceID: row.ID,
		NodeKey:    failedNodeKey,
		Actor:      actor,
		Action:     "node_retried",
		Content:    strings.TrimSpace(comment),
	})
	s.auditWorkflow(actor, "itsm.instance.retry", fmt.Sprintf("itsm/instance/%s", row.TicketNo), "allowed", fmt.Sprintf("单节点重试 %s", failedNodeKey))

	if err := s.advanceInstance(ctx, store, &row, &def, vars, failedNodeKey, actor); err != nil {
		return nil, err
	}
	return s.GetWorkflowInstanceDetail(ctx, id)
}

// --- Internal Helpers ---

func (s *KubeDockService) loadActiveApproval(ctx context.Context, id int64) (
	db.WorkflowStore,
	db.WorkflowInstanceRow,
	WorkflowDefinition,
	map[string]any,
	db.NodeExecutionRow,
	workflow.Node,
	error,
) {
	store, err := s.workflowStore(ctx)
	if err != nil {
		return nil, db.WorkflowInstanceRow{}, WorkflowDefinition{}, nil, db.NodeExecutionRow{}, workflow.Node{}, err
	}
	row, found, err := store.GetInstance(ctx, id)
	if err != nil {
		return nil, db.WorkflowInstanceRow{}, WorkflowDefinition{}, nil, db.NodeExecutionRow{}, workflow.Node{}, err
	}
	if !found {
		return nil, db.WorkflowInstanceRow{}, WorkflowDefinition{}, nil, db.NodeExecutionRow{}, workflow.Node{}, ErrWorkflowNotFound
	}
	if row.Status != wfStatusWaitingApproval {
		return nil, db.WorkflowInstanceRow{}, WorkflowDefinition{}, nil, db.NodeExecutionRow{}, workflow.Node{}, fmt.Errorf("%w: 工单当前状态为 %s，不在审批中", ErrWorkflowConflict, row.Status)
	}
	_, def := workflowInstanceFromRow(row)
	vars := decodeRawVars(row.VariablesJSON)
	var keys []string
	_ = json.Unmarshal(row.CurrentNodeKeysJSON, &keys)
	if len(keys) == 0 {
		return nil, db.WorkflowInstanceRow{}, WorkflowDefinition{}, nil, db.NodeExecutionRow{}, workflow.Node{}, fmt.Errorf("%w: 未找到当前待审批节点", ErrWorkflowConflict)
	}
	nodeKey := keys[0]
	node, ok := def.Graph.FindNode(nodeKey)
	if !ok || node.Type != workflow.NodeApproval {
		return nil, db.WorkflowInstanceRow{}, WorkflowDefinition{}, nil, db.NodeExecutionRow{}, workflow.Node{}, fmt.Errorf("%w: 节点 %q 非审批节点", ErrWorkflowConflict, nodeKey)
	}
	execs, err := store.ListNodeExecutions(ctx, row.ID)
	if err != nil {
		return nil, db.WorkflowInstanceRow{}, WorkflowDefinition{}, nil, db.NodeExecutionRow{}, workflow.Node{}, err
	}
	for i := len(execs) - 1; i >= 0; i-- {
		if execs[i].NodeKey == nodeKey && execs[i].Status == wfStatusWaitingApproval {
			return store, row, def, vars, execs[i], node, nil
		}
	}
	return nil, db.WorkflowInstanceRow{}, WorkflowDefinition{}, nil, db.NodeExecutionRow{}, workflow.Node{}, fmt.Errorf("%w: 未找到进行中的审批执行记录", ErrWorkflowConflict)
}

func (s *KubeDockService) resolveApprovalCandidates(ctx context.Context, cfg workflow.ApprovalConfig, vars map[string]any, requester string) []string {
	seen := make(map[string]bool)
	out := make([]string, 0)
	add := func(username string) {
		u := strings.TrimSpace(username)
		if u == "" || seen[u] {
			return
		}
		if cfg.ForbidSelfApprove && u == requester {
			return
		}
		seen[u] = true
		out = append(out, u)
	}

	s.mu.RLock()
	// 1. Explicit approver usernames
	for _, u := range cfg.Approvers {
		if m, ok := s.activeMemberLocked(u); ok {
			add(m.Username)
		}
	}
	// 2. Role-based approvers
	for _, roleCode := range cfg.ApproverRoles {
		for _, m := range s.members {
			if (m.Status == "" || m.Status == "active") && string(m.Role) == roleCode {
				add(m.Username)
			}
		}
	}
	// 3. Approver sources (primary_owner, backup_owner, platform_admin, team_lead)
	var app *AppSummary
	if appCode, ok := workflow.LookupPath(vars, "form.app_code"); ok {
		app = s.apps[fmt.Sprint(appCode)]
	}
	for _, src := range cfg.ApproverSources {
		switch src {
		case "primary_owner":
			if app != nil {
				for _, m := range s.members {
					if (m.Status == "" || m.Status == "active") && (m.Username == app.PrimaryOwner || m.DisplayName == app.PrimaryOwner) {
						add(m.Username)
					}
				}
			}
		case "backup_owner":
			if app != nil && app.BackupOwner != "" {
				for _, m := range s.members {
					if (m.Status == "" || m.Status == "active") && (m.Username == app.BackupOwner || m.DisplayName == app.BackupOwner) {
						add(m.Username)
					}
				}
			}
		case "platform_admin":
			for _, m := range s.members {
				if (m.Status == "" || m.Status == "active") && m.Role == RolePlatformAdmin {
					add(m.Username)
				}
			}
		case "team_lead":
			for _, m := range s.members {
				if (m.Status == "" || m.Status == "active") && (m.Role == RoleAppOwner || m.Role == RolePlatformAdmin) {
					add(m.Username)
				}
			}
		}
	}
	s.mu.RUnlock()

	// 4. IAM groups (when PostgreSQL IAM store is attached)
	if len(cfg.ApproverGroups) > 0 {
		if iamSt, err := s.iamStore(ctx); err == nil {
			for _, grp := range cfg.ApproverGroups {
				rows, qErr := iamSt.IAMQueries().Query(ctx, `
SELECT u.username
FROM iam_group_members gm
JOIN iam_groups g ON g.id = gm.group_id
JOIN iam_users u ON u.id = gm.user_id
WHERE (g.code = $1 OR g.id::text = $1) AND u.status = 'active'
`, grp)
				if qErr == nil {
					for rows.Next() {
						var uname string
						if rows.Scan(&uname) == nil {
							add(uname)
						}
					}
					rows.Close()
				}
			}
		}
	}

	// Fallback to platform_admin if no candidate resolved (still honoring ForbidSelfApprove).
	if len(out) == 0 {
		s.mu.RLock()
		for _, m := range s.members {
			if (m.Status == "" || m.Status == "active") && m.Role == RolePlatformAdmin {
				add(m.Username)
			}
		}
		s.mu.RUnlock()
	}
	return out
}

func (s *KubeDockService) canActorApprove(actor string, assignees []string) bool {
	if slices.Contains(assignees, actor) {
		return true
	}
	return s.isPlatformAdmin(actor)
}

func (s *KubeDockService) isPlatformAdmin(actor string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m, ok := s.activeMemberLocked(actor)
	return ok && m.Role == RolePlatformAdmin
}

func (s *KubeDockService) hasWorkflowOperateRole(actor string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m, ok := s.activeMemberLocked(actor)
	return ok && (m.Role == RolePlatformAdmin || m.Role == RoleAppOwner)
}

func (s *KubeDockService) auditWorkflow(actor, action, resource, status, detail string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	name, role := s.resolveActorLocked(actor)
	s.recordAuditLocked(name, role, action, resource, status, detail)
	s.persistAsyncLocked()
}

func firstOutgoingTarget(g workflow.Graph, key string) string {
	outs := g.OutgoingEdges(key)
	if len(outs) == 0 {
		return ""
	}
	return outs[0].To
}

func decodeRawVars(raw json.RawMessage) map[string]any {
	vars := map[string]any{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &vars)
	}
	return vars
}

func isEmergencyRollbackVars(vars map[string]any) bool {
	if v, ok := workflow.LookupPath(vars, "form.emergency_rollback"); ok {
		if b, isBool := v.(bool); isBool && b {
			return true
		}
		if strings.EqualFold(fmt.Sprint(v), "true") {
			return true
		}
	}
	if v, ok := workflow.LookupPath(vars, "form.action"); ok {
		if strings.EqualFold(fmt.Sprint(v), "rollback") {
			return true
		}
	}
	return false
}

func stringParam(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func floatParam(m map[string]any, key string, fallback float64) float64 {
	if m == nil {
		return fallback
	}
	v, ok := m[key]
	if !ok || v == nil {
		return fallback
	}
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case json.Number:
		if f, err := x.Float64(); err == nil {
			return f
		}
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil {
			return f
		}
	}
	return fallback
}

func mustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return b
}

// --- Built-in Seeds (5 Standard Workflow Templates + 4 Trigger Bindings) ---

func builtinWorkflowDefinitions() []CreateWorkflowDefinitionRequest {
	return []CreateWorkflowDefinitionRequest{
		{
			Code:        "wf-prod-release",
			Name:        "标准生产发布流程",
			Category:    "release_approval",
			Description: "P0 核心服务走 Owner+SRE 会签，P1/P2 走或签，经封网门禁校验后自动回调发布并推送 IM 通知",
			RiskLevel:   "high",
			SLAMinutes:  720,
			FormSchema: []workflow.FormField{
				{Key: "app_code", Label: "目标应用", Type: "app_select", Required: true, Default: "order-api"},
				{Key: "env", Label: "目标环境", Type: "env_select", Required: true, Default: "prod"},
				{Key: "tier", Label: "服务等级", Type: "select", Required: true, Default: "P1", Options: []string{"P0", "P1", "P2"}},
				{Key: "image", Label: "发布镜像", Type: "text", Required: true, Default: "registry.local/order-api:v1.0.0"},
				{Key: "reason", Label: "变更说明", Type: "textarea", Required: false, Default: "常规版本迭代上线"},
			},
			Graph: workflow.Graph{
				Nodes: []workflow.Node{
					{Key: "start", Type: workflow.NodeStart, Name: "发起发布申请"},
					{Key: "gw_tier", Type: workflow.NodeGateway, Name: "按服务等级分流"},
					{Key: "approve_p0", Type: workflow.NodeApproval, Name: "P0 双重会签审批", Approval: &workflow.ApprovalConfig{
						Mode: "all", ApproverSources: []string{"primary_owner", "platform_admin"}, ForbidSelfApprove: true, TimeoutHours: 12, Notify: true,
					}},
					{Key: "approve_std", Type: workflow.NodeApproval, Name: "标准 Owner 或签审批", Approval: &workflow.ApprovalConfig{
						Mode: "any", ApproverSources: []string{"primary_owner", "backup_owner", "platform_admin"}, ForbidSelfApprove: true, TimeoutHours: 24, Notify: true,
					}},
					{Key: "freeze_check", Type: workflow.NodeFreezeGate, Name: "生产封网门禁校验", FreezeGate: &workflow.FreezeGateConfig{
						EnvironmentExpr: "{{form.env}}", AllowEmergencyRollback: true,
					}},
					{Key: "exec_release", Type: workflow.NodeServiceTask, Name: "触发应用发布回调", ServiceTask: &workflow.ServiceTaskConfig{
						Action: workflow.ActionAppRelease,
						Params: map[string]any{"app_code": "{{form.app_code}}", "env": "{{form.env}}", "image": "{{form.image}}"},
					}},
					{Key: "notify_done", Type: workflow.NodeServiceTask, Name: "推送上线结果通知", ServiceTask: &workflow.ServiceTaskConfig{
						Action: workflow.ActionNotify,
						Params: map[string]any{
							"event_type":  notify.EventDeploySucceeded,
							"app_code":    "{{form.app_code}}",
							"environment": "{{form.env}}",
							"title":       "生产发布审批流已完成：{{form.app_code}}",
							"summary":     "应用 {{form.app_code}} 镜像 {{form.image}} 已通过审批并触发发布",
						},
					}},
				},
				Edges: []workflow.Edge{
					{From: "start", To: "gw_tier"},
					{From: "gw_tier", To: "approve_p0", Label: "P0 核心服务", Condition: `form.tier == "P0"`, Priority: 1},
					{From: "gw_tier", To: "approve_std", Label: "P1/P2 默认分支", IsDefault: true},
					{From: "approve_p0", To: "freeze_check"},
					{From: "approve_std", To: "freeze_check"},
					{From: "freeze_check", To: "exec_release"},
					{From: "exec_release", To: "notify_done"},
				},
			},
		},
		{
			Code:        "wf-k8s-prod-change",
			Name:        "生产 K8s 高危运维流",
			Category:    "k8s_change",
			Description: "针对生产集群扩缩容、限时 Exec、配额/ConfigMap 修改等高危操作进行审批、封网校验与执行回调",
			RiskLevel:   "high",
			SLAMinutes:  360,
			FormSchema: []workflow.FormField{
				{Key: "env", Label: "环境", Type: "env_select", Required: true, Default: "prod"},
				{Key: "cluster_id", Label: "集群ID", Type: "cluster_select", Required: false, Default: "1"},
				{Key: "namespace", Label: "命名空间", Type: "text", Required: true, Default: "prod-trade"},
				{Key: "resource_name", Label: "目标工作负载", Type: "text", Required: true, Default: "order-api"},
				{Key: "change_kind", Label: "变更动作", Type: "select", Required: true, Default: "prod_scale", Options: []string{"prod_scale", "prod_exec", "prod_edit_compute", "prod_edit_env", "prod_configmap_write"}},
				{Key: "target_replicas", Label: "目标副本数(扩缩容)", Type: "number", Required: false},
				{Key: "container", Label: "容器名称(Exec/配额)", Type: "text", Required: false},
				{Key: "reason", Label: "操作原因", Type: "textarea", Required: true, Default: "业务高峰紧急扩容"},
			},
			Graph: workflow.Graph{
				Nodes: []workflow.Node{
					{Key: "start", Type: workflow.NodeStart, Name: "发起 K8s 变更"},
					{Key: "approve_sre", Type: workflow.NodeApproval, Name: "SRE/负责人审批", Approval: &workflow.ApprovalConfig{
						Mode: "any", ApproverRoles: []string{string(RolePlatformAdmin), string(RoleAppOwner)}, ForbidSelfApprove: true, TimeoutHours: 6, Notify: true,
					}},
					{Key: "freeze_check", Type: workflow.NodeFreezeGate, Name: "封网校验", FreezeGate: &workflow.FreezeGateConfig{
						EnvironmentExpr: "{{form.env}}", AllowEmergencyRollback: true,
					}},
					{Key: "exec_k8s", Type: workflow.NodeServiceTask, Name: "执行 K8s 变更回调", ServiceTask: &workflow.ServiceTaskConfig{
						Action: workflow.ActionK8sChange,
						Params: map[string]any{
							"cluster_id":      "{{form.cluster_id}}",
							"namespace":       "{{form.namespace}}",
							"resource_name":   "{{form.resource_name}}",
							"change_kind":     "{{form.change_kind}}",
							"target_replicas": "{{form.target_replicas}}",
							"container":       "{{form.container}}",
						},
					}},
					{Key: "notify_done", Type: workflow.NodeServiceTask, Name: "通知变更结果", ServiceTask: &workflow.ServiceTaskConfig{
						Action: workflow.ActionNotify,
						Params: map[string]any{
							"environment": "{{form.env}}",
							"title":       "生产 K8s 变更已完成：{{form.resource_name}}",
							"summary":     "动作 {{form.change_kind}} 已在 {{form.namespace}}/{{form.resource_name}} 完成",
						},
					}},
				},
				Edges: []workflow.Edge{
					{From: "start", To: "approve_sre"},
					{From: "approve_sre", To: "freeze_check"},
					{From: "freeze_check", To: "exec_k8s"},
					{From: "exec_k8s", To: "notify_done"},
				},
			},
		},
		{
			Code:        "wf-ops-script-auto",
			Name:        "自动化运维脚本流",
			Category:    "ops_script",
			Description: "非生产单审/生产双审 → 封网校验 → 无特权 K8s Job 沙箱执行预设运维脚本 → 推送执行报告",
			RiskLevel:   "high",
			SLAMinutes:  720,
			FormSchema: []workflow.FormField{
				{Key: "env", Label: "目标环境", Type: "select", Required: true, Default: "prod", Options: []string{"dev", "qa", "staging", "prod"}},
				{Key: "script_code", Label: "运维脚本", Type: "text", Required: true, Default: "check-pod-health"},
				{Key: "namespace", Label: "命名空间", Type: "text", Required: true, Default: "prod-trade"},
				{Key: "app_code", Label: "关联应用", Type: "app_select", Required: false, Default: "order-api"},
				{Key: "reason", Label: "执行原因", Type: "textarea", Required: false, Default: "例行巡检"},
			},
			Graph: workflow.Graph{
				Nodes: []workflow.Node{
					{Key: "start", Type: workflow.NodeStart, Name: "填写脚本参数"},
					{Key: "gw_env", Type: workflow.NodeGateway, Name: "按环境分流审批"},
					{Key: "approve_prod", Type: workflow.NodeApproval, Name: "生产双审", Approval: &workflow.ApprovalConfig{
						Mode: "all", ApproverRoles: []string{string(RolePlatformAdmin), string(RoleAppOwner)}, ForbidSelfApprove: true, TimeoutHours: 12,
					}},
					{Key: "approve_nonprod", Type: workflow.NodeApproval, Name: "非生产单审", Approval: &workflow.ApprovalConfig{
						Mode: "any", ApproverRoles: []string{string(RolePlatformAdmin), string(RoleAppOwner)}, ForbidSelfApprove: false, TimeoutHours: 24,
					}},
					{Key: "freeze_check", Type: workflow.NodeFreezeGate, Name: "封网窗口校验", FreezeGate: &workflow.FreezeGateConfig{
						EnvironmentExpr: "{{form.env}}", AllowEmergencyRollback: true,
					}},
					{Key: "run_script", Type: workflow.NodeScriptTask, Name: "沙箱执行运维脚本", ScriptTask: &workflow.ScriptTaskConfig{
						ScriptCode:    "{{form.script_code}}",
						FailurePolicy: workflow.FailurePolicyWaitRetry,
						Params: map[string]string{
							"env":       "{{form.env}}",
							"namespace": "{{form.namespace}}",
							"app_code":  "{{form.app_code}}",
						},
					}},
					{Key: "notify_done", Type: workflow.NodeServiceTask, Name: "推送脚本执行结果", ServiceTask: &workflow.ServiceTaskConfig{
						Action: workflow.ActionNotify,
						Params: map[string]any{
							"environment": "{{form.env}}",
							"title":       "自动化脚本执行完成：{{form.script_code}}",
							"summary":     "脚本 {{form.script_code}} 在 {{form.env}} 执行成功（exit={{steps.run_script.exit_code}}）",
						},
					}},
				},
				Edges: []workflow.Edge{
					{From: "start", To: "gw_env"},
					{From: "gw_env", To: "approve_prod", Label: "生产环境", Condition: `form.env == "prod"`, Priority: 1},
					{From: "gw_env", To: "approve_nonprod", Label: "非生产环境", IsDefault: true},
					{From: "approve_prod", To: "freeze_check"},
					{From: "approve_nonprod", To: "freeze_check"},
					{From: "freeze_check", To: "run_script"},
					{From: "run_script", To: "notify_done"},
				},
			},
		},
		{
			Code:        "wf-temp-access",
			Name:        "临时权限申请流",
			Category:    "iam_access",
			Description: "申请带 TTL 的临时角色权限，审批通过后自动调用 IAM 引擎签发限时绑定并发送通知",
			RiskLevel:   "high",
			SLAMinutes:  240,
			FormSchema: []workflow.FormField{
				{Key: "target_username", Label: "目标用户", Type: "text", Required: true},
				{Key: "role_id", Label: "申请角色", Type: "role_select", Required: true, Default: string(RoleAppOwner)},
				{Key: "scope_type", Label: "作用域类型", Type: "select", Required: true, Default: "project", Options: []string{"global", "project", "cluster", "namespace"}},
				{Key: "scope_ref", Label: "作用域标识", Type: "text", Required: false, Default: "trade-center"},
				{Key: "ttl_hours", Label: "有效时长(小时)", Type: "number", Required: true, Default: 4},
				{Key: "reason", Label: "申请理由", Type: "textarea", Required: true, Default: "线上故障应急排查"},
			},
			Graph: workflow.Graph{
				Nodes: []workflow.Node{
					{Key: "start", Type: workflow.NodeStart, Name: "提交临时权限申请"},
					{Key: "approve_iam", Type: workflow.NodeApproval, Name: "平台管理员审批", Approval: &workflow.ApprovalConfig{
						Mode: "any", ApproverRoles: []string{string(RolePlatformAdmin)}, ForbidSelfApprove: true, TimeoutHours: 4, Notify: true,
					}},
					{Key: "grant_iam", Type: workflow.NodeServiceTask, Name: "自动签发 IAM TTL 绑定", ServiceTask: &workflow.ServiceTaskConfig{
						Action: workflow.ActionIAMTempBinding,
						Params: map[string]any{
							"username":   "{{form.target_username}}",
							"role_id":    "{{form.role_id}}",
							"scope_type": "{{form.scope_type}}",
							"scope_ref":  "{{form.scope_ref}}",
							"ttl_hours":  "{{form.ttl_hours}}",
							"reason":     "{{form.reason}}",
						},
					}},
					{Key: "notify_done", Type: workflow.NodeServiceTask, Name: "通知授权生效", ServiceTask: &workflow.ServiceTaskConfig{
						Action: workflow.ActionNotify,
						Params: map[string]any{
							"title":   "临时权限已签发：{{form.target_username}}",
							"summary": "已为用户 {{form.target_username}} 签发 {{form.role_id}} 临时权限（到期：{{steps.grant_iam.expires_at}}）",
						},
					}},
				},
				Edges: []workflow.Edge{
					{From: "start", To: "approve_iam"},
					{From: "approve_iam", To: "grant_iam"},
					{From: "grant_iam", To: "notify_done"},
				},
			},
		},
		{
			Code:        "wf-general-ops",
			Name:        "通用运维服务请求",
			Category:    "general",
			Description: "通用运维工单模板：自定义表单提交 → 运维负责人审批 → 通知归档",
			RiskLevel:   "low",
			SLAMinutes:  1440,
			FormSchema: []workflow.FormField{
				{Key: "title", Label: "工单标题", Type: "text", Required: true},
				{Key: "env", Label: "关联环境", Type: "env_select", Required: false, Default: "dev"},
				{Key: "urgency", Label: "紧急程度", Type: "select", Required: true, Default: "normal", Options: []string{"low", "normal", "high", "critical"}},
				{Key: "description", Label: "需求详情", Type: "textarea", Required: true},
			},
			Graph: workflow.Graph{
				Nodes: []workflow.Node{
					{Key: "start", Type: workflow.NodeStart, Name: "提交运维请求"},
					{Key: "approve_ops", Type: workflow.NodeApproval, Name: "运维审批与确认", Approval: &workflow.ApprovalConfig{
						Mode: "any", ApproverRoles: []string{string(RolePlatformAdmin), string(RoleAppOwner)}, ForbidSelfApprove: false, TimeoutHours: 24,
					}},
					{Key: "notify_done", Type: workflow.NodeServiceTask, Name: "归档通知", ServiceTask: &workflow.ServiceTaskConfig{
						Action: workflow.ActionNotify,
						Params: map[string]any{
							"title":   "通用运维请求已办结：{{form.title}}",
							"summary": "{{form.description}}",
						},
					}},
				},
				Edges: []workflow.Edge{
					{From: "start", To: "approve_ops"},
					{From: "approve_ops", To: "notify_done"},
				},
			},
		},
	}
}

func builtinTriggerBindings() []SaveTriggerBindingRequest {
	return []SaveTriggerBindingRequest{
		{
			TriggerEvent:    "app_release",
			Name:            "生产应用发布自动触发标准发布流",
			Priority:        10,
			MatchConditions: map[string]any{"env": "prod"},
			DefinitionCode:  "wf-prod-release",
		},
		{
			TriggerEvent:    "k8s_prod_scale",
			Name:            "生产 K8s 扩缩容绑定高危运维流",
			Priority:        10,
			MatchConditions: map[string]any{},
			DefinitionCode:  "wf-k8s-prod-change",
		},
		{
			TriggerEvent:    "k8s_prod_exec",
			Name:            "生产 Pod Exec 绑定高危运维流",
			Priority:        10,
			MatchConditions: map[string]any{},
			DefinitionCode:  "wf-k8s-prod-change",
		},
		{
			TriggerEvent:    "iam_temp_access",
			Name:            "临时权限申请绑定 IAM TTL 流程",
			Priority:        10,
			MatchConditions: map[string]any{},
			DefinitionCode:  "wf-temp-access",
		},
	}
}
