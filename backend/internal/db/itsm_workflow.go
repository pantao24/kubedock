package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

var ErrWorkflowNotFound = errors.New("workflow resource not found")

// OpsScriptRow mirrors the ops_scripts relational table.
type OpsScriptRow struct {
	ID               int64           `json:"id"`
	Code             string          `json:"code"`
	Version          int             `json:"version"`
	Name             string          `json:"name"`
	Language         string          `json:"language"`
	Image            string          `json:"image"`
	Content          string          `json:"content"`
	ParamsSchemaJSON json.RawMessage `json:"params_schema_json"`
	TimeoutSec       int             `json:"timeout_sec"`
	Description      string          `json:"description"`
	CreatedBy        string          `json:"created_by"`
	CreatedAt        time.Time       `json:"created_at"`
}

// WorkflowDefinitionRow mirrors the wf_definitions relational table.
type WorkflowDefinitionRow struct {
	ID             int64           `json:"id"`
	Code           string          `json:"code"`
	Version        int             `json:"version"`
	Name           string          `json:"name"`
	Category       string          `json:"category"`
	Description    string          `json:"description"`
	RiskLevel      string          `json:"risk_level"`
	FormSchemaJSON json.RawMessage `json:"form_schema_json"`
	GraphJSON      json.RawMessage `json:"graph_json"`
	SLAMinutes     int             `json:"sla_minutes"`
	Enabled        bool            `json:"enabled"`
	BuiltIn        bool            `json:"built_in"`
	CreatedBy      string          `json:"created_by"`
	CreatedAt      time.Time       `json:"created_at"`
}

// TriggerBindingRow mirrors the wf_trigger_bindings relational table.
type TriggerBindingRow struct {
	ID                  int64           `json:"id"`
	TriggerEvent        string          `json:"trigger_event"`
	Name                string          `json:"name"`
	Priority            int             `json:"priority"`
	MatchConditionsJSON json.RawMessage `json:"match_conditions_json"`
	DefinitionCode      string          `json:"definition_code"`
	Enabled             bool            `json:"enabled"`
	CreatedBy           string          `json:"created_by"`
	UpdatedAt           time.Time       `json:"updated_at"`
}

// WorkflowInstanceRow mirrors the wf_instances relational table.
type WorkflowInstanceRow struct {
	ID                     int64           `json:"id"`
	TicketNo               string          `json:"ticket_no"`
	DefinitionCode         string          `json:"definition_code"`
	DefinitionVersion      int             `json:"definition_version"`
	DefinitionSnapshotJSON json.RawMessage `json:"definition_snapshot_json"`
	TriggerEvent           string          `json:"trigger_event"`
	Title                  string          `json:"title"`
	Category               string          `json:"category"`
	Priority               string          `json:"priority"`
	RiskLevel              string          `json:"risk_level"`
	Environment            string          `json:"environment"`
	Status                 string          `json:"status"`
	CurrentNodeKeysJSON    json.RawMessage `json:"current_node_keys_json"`
	VariablesJSON          json.RawMessage `json:"variables_json"`
	Requester              string          `json:"requester"`
	PlannedStartAt         *time.Time      `json:"planned_start_at,omitempty"`
	PlannedEndAt           *time.Time      `json:"planned_end_at,omitempty"`
	SLADueAt               *time.Time      `json:"sla_due_at,omitempty"`
	ErrorMessage           string          `json:"error_message"`
	CreatedAt              time.Time       `json:"created_at"`
	UpdatedAt              time.Time       `json:"updated_at"`
	FinishedAt             *time.Time      `json:"finished_at,omitempty"`
}

// WorkflowInstanceFilter filters workflow instances.
type WorkflowInstanceFilter struct {
	Status         string
	Category       string
	Requester      string
	DefinitionCode string
	Environment    string
	Query          string
	Limit          int
}

// NodeExecutionRow mirrors the wf_node_executions relational table.
type NodeExecutionRow struct {
	ID               int64           `json:"id"`
	InstanceID       int64           `json:"instance_id"`
	NodeKey          string          `json:"node_key"`
	NodeType         string          `json:"node_type"`
	NodeName         string          `json:"node_name"`
	Status           string          `json:"status"`
	AssigneeListJSON json.RawMessage `json:"assignee_list_json"`
	VotesJSON        json.RawMessage `json:"votes_json"`
	InputJSON        json.RawMessage `json:"input_json"`
	OutputJSON       json.RawMessage `json:"output_json"`
	LogsText         string          `json:"logs_text"`
	ExternalRef      string          `json:"external_ref"`
	ErrorMessage     string          `json:"error_message"`
	StartedAt        time.Time       `json:"started_at"`
	FinishedAt       *time.Time      `json:"finished_at,omitempty"`
}

// WorkflowActivityRow mirrors the wf_activities relational table.
type WorkflowActivityRow struct {
	ID         int64           `json:"id"`
	InstanceID int64           `json:"instance_id"`
	NodeKey    string          `json:"node_key"`
	Actor      string          `json:"actor"`
	Action     string          `json:"action"`
	Content    string          `json:"content"`
	MetaJSON   json.RawMessage `json:"meta_json"`
	CreatedAt  time.Time       `json:"created_at"`
}

// FreezeWindowRow mirrors the itsm_freeze_windows relational table.
type FreezeWindowRow struct {
	ID                     int64           `json:"id"`
	Name                   string          `json:"name"`
	Reason                 string          `json:"reason"`
	EnvironmentsJSON       json.RawMessage `json:"environments_json"`
	StartAt                time.Time       `json:"start_at"`
	EndAt                  time.Time       `json:"end_at"`
	Enabled                bool            `json:"enabled"`
	AllowEmergencyRollback bool            `json:"allow_emergency_rollback"`
	CreatedBy              string          `json:"created_by"`
	CreatedAt              time.Time       `json:"created_at"`
}

// WorkflowStore defines the relational persistence contract for the ITSM workflow engine.
// Both PostgresStore and MemoryWorkflowStore implement this interface.
type WorkflowStore interface {
	// Ops Scripts (versioned, immutable)
	CreateScriptVersion(ctx context.Context, row OpsScriptRow) (OpsScriptRow, error)
	ListLatestScripts(ctx context.Context) ([]OpsScriptRow, error)
	ListScriptVersions(ctx context.Context, code string) ([]OpsScriptRow, error)
	GetScriptVersion(ctx context.Context, code string, version int) (OpsScriptRow, bool, error)

	// Workflow Definitions (versioned, immutable)
	CreateDefinitionVersion(ctx context.Context, row WorkflowDefinitionRow) (WorkflowDefinitionRow, error)
	ListLatestDefinitions(ctx context.Context) ([]WorkflowDefinitionRow, error)
	ListDefinitionVersions(ctx context.Context, code string) ([]WorkflowDefinitionRow, error)
	GetDefinitionVersion(ctx context.Context, code string, version int) (WorkflowDefinitionRow, bool, error)

	// Trigger Bindings
	ListTriggerBindings(ctx context.Context, triggerEvent string) ([]TriggerBindingRow, error)
	GetTriggerBinding(ctx context.Context, id int64) (TriggerBindingRow, bool, error)
	CreateTriggerBinding(ctx context.Context, row TriggerBindingRow) (TriggerBindingRow, error)
	UpdateTriggerBinding(ctx context.Context, row TriggerBindingRow) (TriggerBindingRow, error)
	DeleteTriggerBinding(ctx context.Context, id int64) error

	// Workflow Instances
	CreateInstance(ctx context.Context, row WorkflowInstanceRow) (WorkflowInstanceRow, error)
	UpdateInstance(ctx context.Context, row WorkflowInstanceRow) (WorkflowInstanceRow, error)
	GetInstance(ctx context.Context, id int64) (WorkflowInstanceRow, bool, error)
	GetInstanceByTicketNo(ctx context.Context, ticketNo string) (WorkflowInstanceRow, bool, error)
	ListInstances(ctx context.Context, filter WorkflowInstanceFilter) ([]WorkflowInstanceRow, error)

	// Node Executions & Activities
	CreateNodeExecution(ctx context.Context, row NodeExecutionRow) (NodeExecutionRow, error)
	UpdateNodeExecution(ctx context.Context, row NodeExecutionRow) (NodeExecutionRow, error)
	ListNodeExecutions(ctx context.Context, instanceID int64) ([]NodeExecutionRow, error)
	AppendActivity(ctx context.Context, row WorkflowActivityRow) (WorkflowActivityRow, error)
	ListActivities(ctx context.Context, instanceID int64) ([]WorkflowActivityRow, error)

	// Timed Freeze Windows
	ListFreezeWindows(ctx context.Context) ([]FreezeWindowRow, error)
	GetFreezeWindow(ctx context.Context, id int64) (FreezeWindowRow, bool, error)
	CreateFreezeWindow(ctx context.Context, row FreezeWindowRow) (FreezeWindowRow, error)
	UpdateFreezeWindow(ctx context.Context, row FreezeWindowRow) (FreezeWindowRow, error)
	DeleteFreezeWindow(ctx context.Context, id int64) error
}

var (
	_ WorkflowStore = (*PostgresStore)(nil)
	_ WorkflowStore = (*MemoryWorkflowStore)(nil)
)

func jsonOrDefault(raw json.RawMessage, fallback string) []byte {
	if len(raw) == 0 {
		return []byte(fallback)
	}
	return raw
}

func cloneRaw(raw json.RawMessage) json.RawMessage {
	if raw == nil {
		return nil
	}
	return slices.Clone(raw)
}

func cloneTimePtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	cp := *t
	return &cp
}

// --- PostgreSQL Implementation ---

func (s *PostgresStore) CreateScriptVersion(ctx context.Context, row OpsScriptRow) (OpsScriptRow, error) {
	var out OpsScriptRow
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 901))", row.Code); err != nil {
			return err
		}
		var nextVer int
		if err := tx.QueryRow(ctx, "SELECT COALESCE(MAX(version), 0) + 1 FROM ops_scripts WHERE code = $1", row.Code).Scan(&nextVer); err != nil {
			return err
		}
		createdAt := row.CreatedAt
		if createdAt.IsZero() {
			createdAt = time.Now().UTC()
		}
		return tx.QueryRow(ctx, `
INSERT INTO ops_scripts (code, version, name, language, image, content, params_schema_json, timeout_sec, description, created_by, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING id, code, version, name, language, image, content, params_schema_json, timeout_sec, description, created_by, created_at
`, row.Code, nextVer, row.Name, row.Language, row.Image, row.Content,
			jsonOrDefault(row.ParamsSchemaJSON, "[]"), row.TimeoutSec, row.Description, row.CreatedBy, createdAt,
		).Scan(&out.ID, &out.Code, &out.Version, &out.Name, &out.Language, &out.Image, &out.Content,
			&out.ParamsSchemaJSON, &out.TimeoutSec, &out.Description, &out.CreatedBy, &out.CreatedAt)
	})
	return out, err
}

func (s *PostgresStore) ListLatestScripts(ctx context.Context) ([]OpsScriptRow, error) {
	rows, err := s.pool.Query(ctx, `
SELECT DISTINCT ON (code) id, code, version, name, language, image, content, params_schema_json, timeout_sec, description, created_by, created_at
FROM ops_scripts
ORDER BY code ASC, version DESC
`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]OpsScriptRow, 0)
	for rows.Next() {
		var r OpsScriptRow
		if err := rows.Scan(&r.ID, &r.Code, &r.Version, &r.Name, &r.Language, &r.Image, &r.Content,
			&r.ParamsSchemaJSON, &r.TimeoutSec, &r.Description, &r.CreatedBy, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *PostgresStore) ListScriptVersions(ctx context.Context, code string) ([]OpsScriptRow, error) {
	rows, err := s.pool.Query(ctx, `
SELECT id, code, version, name, language, image, content, params_schema_json, timeout_sec, description, created_by, created_at
FROM ops_scripts
WHERE code = $1
ORDER BY version DESC
`, code)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]OpsScriptRow, 0)
	for rows.Next() {
		var r OpsScriptRow
		if err := rows.Scan(&r.ID, &r.Code, &r.Version, &r.Name, &r.Language, &r.Image, &r.Content,
			&r.ParamsSchemaJSON, &r.TimeoutSec, &r.Description, &r.CreatedBy, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetScriptVersion(ctx context.Context, code string, version int) (OpsScriptRow, bool, error) {
	var r OpsScriptRow
	var err error
	if version <= 0 {
		err = s.pool.QueryRow(ctx, `
SELECT id, code, version, name, language, image, content, params_schema_json, timeout_sec, description, created_by, created_at
FROM ops_scripts WHERE code = $1 ORDER BY version DESC LIMIT 1
`, code).Scan(&r.ID, &r.Code, &r.Version, &r.Name, &r.Language, &r.Image, &r.Content,
			&r.ParamsSchemaJSON, &r.TimeoutSec, &r.Description, &r.CreatedBy, &r.CreatedAt)
	} else {
		err = s.pool.QueryRow(ctx, `
SELECT id, code, version, name, language, image, content, params_schema_json, timeout_sec, description, created_by, created_at
FROM ops_scripts WHERE code = $1 AND version = $2
`, code, version).Scan(&r.ID, &r.Code, &r.Version, &r.Name, &r.Language, &r.Image, &r.Content,
			&r.ParamsSchemaJSON, &r.TimeoutSec, &r.Description, &r.CreatedBy, &r.CreatedAt)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return OpsScriptRow{}, false, nil
	}
	return r, err == nil, err
}

func (s *PostgresStore) CreateDefinitionVersion(ctx context.Context, row WorkflowDefinitionRow) (WorkflowDefinitionRow, error) {
	var out WorkflowDefinitionRow
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 902))", row.Code); err != nil {
			return err
		}
		var nextVer int
		if err := tx.QueryRow(ctx, "SELECT COALESCE(MAX(version), 0) + 1 FROM wf_definitions WHERE code = $1", row.Code).Scan(&nextVer); err != nil {
			return err
		}
		createdAt := row.CreatedAt
		if createdAt.IsZero() {
			createdAt = time.Now().UTC()
		}
		return tx.QueryRow(ctx, `
INSERT INTO wf_definitions (code, version, name, category, description, risk_level, form_schema_json, graph_json, sla_minutes, enabled, built_in, created_by, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
RETURNING id, code, version, name, category, description, risk_level, form_schema_json, graph_json, sla_minutes, enabled, built_in, created_by, created_at
`, row.Code, nextVer, row.Name, row.Category, row.Description, row.RiskLevel,
			jsonOrDefault(row.FormSchemaJSON, "[]"), jsonOrDefault(row.GraphJSON, "{}"),
			row.SLAMinutes, row.Enabled, row.BuiltIn, row.CreatedBy, createdAt,
		).Scan(&out.ID, &out.Code, &out.Version, &out.Name, &out.Category, &out.Description, &out.RiskLevel,
			&out.FormSchemaJSON, &out.GraphJSON, &out.SLAMinutes, &out.Enabled, &out.BuiltIn, &out.CreatedBy, &out.CreatedAt)
	})
	return out, err
}

func (s *PostgresStore) ListLatestDefinitions(ctx context.Context) ([]WorkflowDefinitionRow, error) {
	rows, err := s.pool.Query(ctx, `
SELECT DISTINCT ON (code) id, code, version, name, category, description, risk_level, form_schema_json, graph_json, sla_minutes, enabled, built_in, created_by, created_at
FROM wf_definitions
ORDER BY code ASC, version DESC
`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]WorkflowDefinitionRow, 0)
	for rows.Next() {
		var r WorkflowDefinitionRow
		if err := rows.Scan(&r.ID, &r.Code, &r.Version, &r.Name, &r.Category, &r.Description, &r.RiskLevel,
			&r.FormSchemaJSON, &r.GraphJSON, &r.SLAMinutes, &r.Enabled, &r.BuiltIn, &r.CreatedBy, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *PostgresStore) ListDefinitionVersions(ctx context.Context, code string) ([]WorkflowDefinitionRow, error) {
	rows, err := s.pool.Query(ctx, `
SELECT id, code, version, name, category, description, risk_level, form_schema_json, graph_json, sla_minutes, enabled, built_in, created_by, created_at
FROM wf_definitions WHERE code = $1 ORDER BY version DESC
`, code)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]WorkflowDefinitionRow, 0)
	for rows.Next() {
		var r WorkflowDefinitionRow
		if err := rows.Scan(&r.ID, &r.Code, &r.Version, &r.Name, &r.Category, &r.Description, &r.RiskLevel,
			&r.FormSchemaJSON, &r.GraphJSON, &r.SLAMinutes, &r.Enabled, &r.BuiltIn, &r.CreatedBy, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetDefinitionVersion(ctx context.Context, code string, version int) (WorkflowDefinitionRow, bool, error) {
	var r WorkflowDefinitionRow
	var err error
	if version <= 0 {
		err = s.pool.QueryRow(ctx, `
SELECT id, code, version, name, category, description, risk_level, form_schema_json, graph_json, sla_minutes, enabled, built_in, created_by, created_at
FROM wf_definitions WHERE code = $1 ORDER BY version DESC LIMIT 1
`, code).Scan(&r.ID, &r.Code, &r.Version, &r.Name, &r.Category, &r.Description, &r.RiskLevel,
			&r.FormSchemaJSON, &r.GraphJSON, &r.SLAMinutes, &r.Enabled, &r.BuiltIn, &r.CreatedBy, &r.CreatedAt)
	} else {
		err = s.pool.QueryRow(ctx, `
SELECT id, code, version, name, category, description, risk_level, form_schema_json, graph_json, sla_minutes, enabled, built_in, created_by, created_at
FROM wf_definitions WHERE code = $1 AND version = $2
`, code, version).Scan(&r.ID, &r.Code, &r.Version, &r.Name, &r.Category, &r.Description, &r.RiskLevel,
			&r.FormSchemaJSON, &r.GraphJSON, &r.SLAMinutes, &r.Enabled, &r.BuiltIn, &r.CreatedBy, &r.CreatedAt)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return WorkflowDefinitionRow{}, false, nil
	}
	return r, err == nil, err
}

func (s *PostgresStore) ListTriggerBindings(ctx context.Context, triggerEvent string) ([]TriggerBindingRow, error) {
	rows, err := s.pool.Query(ctx, `
SELECT id, trigger_event, name, priority, match_conditions_json, definition_code, enabled, created_by, updated_at
FROM wf_trigger_bindings
WHERE ($1 = '' OR trigger_event = $1)
ORDER BY priority ASC, id ASC
`, triggerEvent)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]TriggerBindingRow, 0)
	for rows.Next() {
		var r TriggerBindingRow
		if err := rows.Scan(&r.ID, &r.TriggerEvent, &r.Name, &r.Priority, &r.MatchConditionsJSON, &r.DefinitionCode, &r.Enabled, &r.CreatedBy, &r.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetTriggerBinding(ctx context.Context, id int64) (TriggerBindingRow, bool, error) {
	var r TriggerBindingRow
	err := s.pool.QueryRow(ctx, `
SELECT id, trigger_event, name, priority, match_conditions_json, definition_code, enabled, created_by, updated_at
FROM wf_trigger_bindings WHERE id = $1
`, id).Scan(&r.ID, &r.TriggerEvent, &r.Name, &r.Priority, &r.MatchConditionsJSON, &r.DefinitionCode, &r.Enabled, &r.CreatedBy, &r.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return TriggerBindingRow{}, false, nil
	}
	return r, err == nil, err
}

func (s *PostgresStore) CreateTriggerBinding(ctx context.Context, row TriggerBindingRow) (TriggerBindingRow, error) {
	updatedAt := row.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	var out TriggerBindingRow
	err := s.pool.QueryRow(ctx, `
INSERT INTO wf_trigger_bindings (trigger_event, name, priority, match_conditions_json, definition_code, enabled, created_by, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id, trigger_event, name, priority, match_conditions_json, definition_code, enabled, created_by, updated_at
`, row.TriggerEvent, row.Name, row.Priority, jsonOrDefault(row.MatchConditionsJSON, "{}"), row.DefinitionCode, row.Enabled, row.CreatedBy, updatedAt,
	).Scan(&out.ID, &out.TriggerEvent, &out.Name, &out.Priority, &out.MatchConditionsJSON, &out.DefinitionCode, &out.Enabled, &out.CreatedBy, &out.UpdatedAt)
	return out, err
}

func (s *PostgresStore) UpdateTriggerBinding(ctx context.Context, row TriggerBindingRow) (TriggerBindingRow, error) {
	updatedAt := time.Now().UTC()
	var out TriggerBindingRow
	err := s.pool.QueryRow(ctx, `
UPDATE wf_trigger_bindings
SET trigger_event = $2, name = $3, priority = $4, match_conditions_json = $5, definition_code = $6, enabled = $7, updated_at = $8
WHERE id = $1
RETURNING id, trigger_event, name, priority, match_conditions_json, definition_code, enabled, created_by, updated_at
`, row.ID, row.TriggerEvent, row.Name, row.Priority, jsonOrDefault(row.MatchConditionsJSON, "{}"), row.DefinitionCode, row.Enabled, updatedAt,
	).Scan(&out.ID, &out.TriggerEvent, &out.Name, &out.Priority, &out.MatchConditionsJSON, &out.DefinitionCode, &out.Enabled, &out.CreatedBy, &out.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return TriggerBindingRow{}, ErrWorkflowNotFound
	}
	return out, err
}

func (s *PostgresStore) DeleteTriggerBinding(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, "DELETE FROM wf_trigger_bindings WHERE id = $1", id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrWorkflowNotFound
	}
	return nil
}

func (s *PostgresStore) CreateInstance(ctx context.Context, row WorkflowInstanceRow) (WorkflowInstanceRow, error) {
	var out WorkflowInstanceRow
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		now := row.CreatedAt
		if now.IsZero() {
			now = time.Now().UTC()
		}
		ticketNo := strings.TrimSpace(row.TicketNo)
		if ticketNo == "" {
			dayPrefix := fmt.Sprintf("CHG-%s-", now.UTC().Format("20060102"))
			if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 903))", dayPrefix); err != nil {
				return err
			}
			var seq int
			if err := tx.QueryRow(ctx, `
SELECT COALESCE(MAX(CAST(split_part(ticket_no, '-', 3) AS integer)), 0) + 1
FROM wf_instances
WHERE ticket_no LIKE $1
`, dayPrefix+"%").Scan(&seq); err != nil {
				return err
			}
			ticketNo = fmt.Sprintf("%s%04d", dayPrefix, seq)
		}
		updatedAt := row.UpdatedAt
		if updatedAt.IsZero() {
			updatedAt = now
		}
		return tx.QueryRow(ctx, `
INSERT INTO wf_instances (
    ticket_no, definition_code, definition_version, definition_snapshot_json, trigger_event,
    title, category, priority, risk_level, environment, status, current_node_keys_json,
    variables_json, requester, planned_start_at, planned_end_at, sla_due_at, error_message,
    created_at, updated_at, finished_at
) VALUES (
    $1, $2, $3, $4, $5,
    $6, $7, $8, $9, $10, $11, $12,
    $13, $14, $15, $16, $17, $18,
    $19, $20, $21
)
RETURNING id, ticket_no, definition_code, definition_version, definition_snapshot_json, trigger_event,
    title, category, priority, risk_level, environment, status, current_node_keys_json,
    variables_json, requester, planned_start_at, planned_end_at, sla_due_at, error_message,
    created_at, updated_at, finished_at
`, ticketNo, row.DefinitionCode, row.DefinitionVersion, jsonOrDefault(row.DefinitionSnapshotJSON, "{}"), row.TriggerEvent,
			row.Title, row.Category, row.Priority, row.RiskLevel, row.Environment, row.Status, jsonOrDefault(row.CurrentNodeKeysJSON, "[]"),
			jsonOrDefault(row.VariablesJSON, "{}"), row.Requester, row.PlannedStartAt, row.PlannedEndAt, row.SLADueAt, row.ErrorMessage,
			now, updatedAt, row.FinishedAt,
		).Scan(&out.ID, &out.TicketNo, &out.DefinitionCode, &out.DefinitionVersion, &out.DefinitionSnapshotJSON, &out.TriggerEvent,
			&out.Title, &out.Category, &out.Priority, &out.RiskLevel, &out.Environment, &out.Status, &out.CurrentNodeKeysJSON,
			&out.VariablesJSON, &out.Requester, &out.PlannedStartAt, &out.PlannedEndAt, &out.SLADueAt, &out.ErrorMessage,
			&out.CreatedAt, &out.UpdatedAt, &out.FinishedAt)
	})
	return out, err
}

func (s *PostgresStore) UpdateInstance(ctx context.Context, row WorkflowInstanceRow) (WorkflowInstanceRow, error) {
	updatedAt := time.Now().UTC()
	var out WorkflowInstanceRow
	err := s.pool.QueryRow(ctx, `
UPDATE wf_instances
SET title = $2, priority = $3, risk_level = $4, environment = $5, status = $6,
    current_node_keys_json = $7, variables_json = $8, planned_start_at = $9, planned_end_at = $10,
    sla_due_at = $11, error_message = $12, updated_at = $13, finished_at = $14
WHERE id = $1
RETURNING id, ticket_no, definition_code, definition_version, definition_snapshot_json, trigger_event,
    title, category, priority, risk_level, environment, status, current_node_keys_json,
    variables_json, requester, planned_start_at, planned_end_at, sla_due_at, error_message,
    created_at, updated_at, finished_at
`, row.ID, row.Title, row.Priority, row.RiskLevel, row.Environment, row.Status,
		jsonOrDefault(row.CurrentNodeKeysJSON, "[]"), jsonOrDefault(row.VariablesJSON, "{}"),
		row.PlannedStartAt, row.PlannedEndAt, row.SLADueAt, row.ErrorMessage, updatedAt, row.FinishedAt,
	).Scan(&out.ID, &out.TicketNo, &out.DefinitionCode, &out.DefinitionVersion, &out.DefinitionSnapshotJSON, &out.TriggerEvent,
		&out.Title, &out.Category, &out.Priority, &out.RiskLevel, &out.Environment, &out.Status, &out.CurrentNodeKeysJSON,
		&out.VariablesJSON, &out.Requester, &out.PlannedStartAt, &out.PlannedEndAt, &out.SLADueAt, &out.ErrorMessage,
		&out.CreatedAt, &out.UpdatedAt, &out.FinishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return WorkflowInstanceRow{}, ErrWorkflowNotFound
	}
	return out, err
}

func (s *PostgresStore) GetInstance(ctx context.Context, id int64) (WorkflowInstanceRow, bool, error) {
	var out WorkflowInstanceRow
	err := s.pool.QueryRow(ctx, `
SELECT id, ticket_no, definition_code, definition_version, definition_snapshot_json, trigger_event,
    title, category, priority, risk_level, environment, status, current_node_keys_json,
    variables_json, requester, planned_start_at, planned_end_at, sla_due_at, error_message,
    created_at, updated_at, finished_at
FROM wf_instances WHERE id = $1
`, id).Scan(&out.ID, &out.TicketNo, &out.DefinitionCode, &out.DefinitionVersion, &out.DefinitionSnapshotJSON, &out.TriggerEvent,
		&out.Title, &out.Category, &out.Priority, &out.RiskLevel, &out.Environment, &out.Status, &out.CurrentNodeKeysJSON,
		&out.VariablesJSON, &out.Requester, &out.PlannedStartAt, &out.PlannedEndAt, &out.SLADueAt, &out.ErrorMessage,
		&out.CreatedAt, &out.UpdatedAt, &out.FinishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return WorkflowInstanceRow{}, false, nil
	}
	return out, err == nil, err
}

func (s *PostgresStore) GetInstanceByTicketNo(ctx context.Context, ticketNo string) (WorkflowInstanceRow, bool, error) {
	var out WorkflowInstanceRow
	err := s.pool.QueryRow(ctx, `
SELECT id, ticket_no, definition_code, definition_version, definition_snapshot_json, trigger_event,
    title, category, priority, risk_level, environment, status, current_node_keys_json,
    variables_json, requester, planned_start_at, planned_end_at, sla_due_at, error_message,
    created_at, updated_at, finished_at
FROM wf_instances WHERE ticket_no = $1
`, ticketNo).Scan(&out.ID, &out.TicketNo, &out.DefinitionCode, &out.DefinitionVersion, &out.DefinitionSnapshotJSON, &out.TriggerEvent,
		&out.Title, &out.Category, &out.Priority, &out.RiskLevel, &out.Environment, &out.Status, &out.CurrentNodeKeysJSON,
		&out.VariablesJSON, &out.Requester, &out.PlannedStartAt, &out.PlannedEndAt, &out.SLADueAt, &out.ErrorMessage,
		&out.CreatedAt, &out.UpdatedAt, &out.FinishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return WorkflowInstanceRow{}, false, nil
	}
	return out, err == nil, err
}

func (s *PostgresStore) ListInstances(ctx context.Context, f WorkflowInstanceFilter) ([]WorkflowInstanceRow, error) {
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	q := strings.ToLower(strings.TrimSpace(f.Query))
	rows, err := s.pool.Query(ctx, `
SELECT id, ticket_no, definition_code, definition_version, definition_snapshot_json, trigger_event,
    title, category, priority, risk_level, environment, status, current_node_keys_json,
    variables_json, requester, planned_start_at, planned_end_at, sla_due_at, error_message,
    created_at, updated_at, finished_at
FROM wf_instances
WHERE ($1 = '' OR status = $1)
  AND ($2 = '' OR category = $2)
  AND ($3 = '' OR requester = $3)
  AND ($4 = '' OR definition_code = $4)
  AND ($5 = '' OR environment = $5)
  AND ($6 = '' OR lower(ticket_no || ' ' || title || ' ' || definition_code || ' ' || requester || ' ' || environment) LIKE '%' || $6 || '%')
ORDER BY created_at DESC, id DESC
LIMIT $7
`, f.Status, f.Category, f.Requester, f.DefinitionCode, f.Environment, q, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]WorkflowInstanceRow, 0)
	for rows.Next() {
		var r WorkflowInstanceRow
		if err := rows.Scan(&r.ID, &r.TicketNo, &r.DefinitionCode, &r.DefinitionVersion, &r.DefinitionSnapshotJSON, &r.TriggerEvent,
			&r.Title, &r.Category, &r.Priority, &r.RiskLevel, &r.Environment, &r.Status, &r.CurrentNodeKeysJSON,
			&r.VariablesJSON, &r.Requester, &r.PlannedStartAt, &r.PlannedEndAt, &r.SLADueAt, &r.ErrorMessage,
			&r.CreatedAt, &r.UpdatedAt, &r.FinishedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *PostgresStore) CreateNodeExecution(ctx context.Context, row NodeExecutionRow) (NodeExecutionRow, error) {
	startedAt := row.StartedAt
	if startedAt.IsZero() {
		startedAt = time.Now().UTC()
	}
	var out NodeExecutionRow
	err := s.pool.QueryRow(ctx, `
INSERT INTO wf_node_executions (
    instance_id, node_key, node_type, node_name, status, assignee_list_json, votes_json,
    input_json, output_json, logs_text, external_ref, error_message, started_at, finished_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
RETURNING id, instance_id, node_key, node_type, node_name, status, assignee_list_json, votes_json,
    input_json, output_json, logs_text, external_ref, error_message, started_at, finished_at
`, row.InstanceID, row.NodeKey, row.NodeType, row.NodeName, row.Status,
		jsonOrDefault(row.AssigneeListJSON, "[]"), jsonOrDefault(row.VotesJSON, "[]"),
		jsonOrDefault(row.InputJSON, "{}"), jsonOrDefault(row.OutputJSON, "{}"),
		row.LogsText, row.ExternalRef, row.ErrorMessage, startedAt, row.FinishedAt,
	).Scan(&out.ID, &out.InstanceID, &out.NodeKey, &out.NodeType, &out.NodeName, &out.Status,
		&out.AssigneeListJSON, &out.VotesJSON, &out.InputJSON, &out.OutputJSON,
		&out.LogsText, &out.ExternalRef, &out.ErrorMessage, &out.StartedAt, &out.FinishedAt)
	return out, err
}

func (s *PostgresStore) UpdateNodeExecution(ctx context.Context, row NodeExecutionRow) (NodeExecutionRow, error) {
	var out NodeExecutionRow
	err := s.pool.QueryRow(ctx, `
UPDATE wf_node_executions
SET status = $2, assignee_list_json = $3, votes_json = $4, input_json = $5, output_json = $6,
    logs_text = $7, external_ref = $8, error_message = $9, finished_at = $10
WHERE id = $1
RETURNING id, instance_id, node_key, node_type, node_name, status, assignee_list_json, votes_json,
    input_json, output_json, logs_text, external_ref, error_message, started_at, finished_at
`, row.ID, row.Status, jsonOrDefault(row.AssigneeListJSON, "[]"), jsonOrDefault(row.VotesJSON, "[]"),
		jsonOrDefault(row.InputJSON, "{}"), jsonOrDefault(row.OutputJSON, "{}"),
		row.LogsText, row.ExternalRef, row.ErrorMessage, row.FinishedAt,
	).Scan(&out.ID, &out.InstanceID, &out.NodeKey, &out.NodeType, &out.NodeName, &out.Status,
		&out.AssigneeListJSON, &out.VotesJSON, &out.InputJSON, &out.OutputJSON,
		&out.LogsText, &out.ExternalRef, &out.ErrorMessage, &out.StartedAt, &out.FinishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return NodeExecutionRow{}, ErrWorkflowNotFound
	}
	return out, err
}

func (s *PostgresStore) ListNodeExecutions(ctx context.Context, instanceID int64) ([]NodeExecutionRow, error) {
	rows, err := s.pool.Query(ctx, `
SELECT id, instance_id, node_key, node_type, node_name, status, assignee_list_json, votes_json,
    input_json, output_json, logs_text, external_ref, error_message, started_at, finished_at
FROM wf_node_executions
WHERE instance_id = $1
ORDER BY id ASC
`, instanceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]NodeExecutionRow, 0)
	for rows.Next() {
		var r NodeExecutionRow
		if err := rows.Scan(&r.ID, &r.InstanceID, &r.NodeKey, &r.NodeType, &r.NodeName, &r.Status,
			&r.AssigneeListJSON, &r.VotesJSON, &r.InputJSON, &r.OutputJSON,
			&r.LogsText, &r.ExternalRef, &r.ErrorMessage, &r.StartedAt, &r.FinishedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *PostgresStore) AppendActivity(ctx context.Context, row WorkflowActivityRow) (WorkflowActivityRow, error) {
	createdAt := row.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	var out WorkflowActivityRow
	err := s.pool.QueryRow(ctx, `
INSERT INTO wf_activities (instance_id, node_key, actor, action, content, meta_json, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id, instance_id, node_key, actor, action, content, meta_json, created_at
`, row.InstanceID, row.NodeKey, row.Actor, row.Action, row.Content, jsonOrDefault(row.MetaJSON, "{}"), createdAt,
	).Scan(&out.ID, &out.InstanceID, &out.NodeKey, &out.Actor, &out.Action, &out.Content, &out.MetaJSON, &out.CreatedAt)
	return out, err
}

func (s *PostgresStore) ListActivities(ctx context.Context, instanceID int64) ([]WorkflowActivityRow, error) {
	rows, err := s.pool.Query(ctx, `
SELECT id, instance_id, node_key, actor, action, content, meta_json, created_at
FROM wf_activities
WHERE instance_id = $1
ORDER BY id ASC
`, instanceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]WorkflowActivityRow, 0)
	for rows.Next() {
		var r WorkflowActivityRow
		if err := rows.Scan(&r.ID, &r.InstanceID, &r.NodeKey, &r.Actor, &r.Action, &r.Content, &r.MetaJSON, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *PostgresStore) ListFreezeWindows(ctx context.Context) ([]FreezeWindowRow, error) {
	rows, err := s.pool.Query(ctx, `
SELECT id, name, reason, environments_json, start_at, end_at, enabled, allow_emergency_rollback, created_by, created_at
FROM itsm_freeze_windows
ORDER BY start_at ASC, id ASC
`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]FreezeWindowRow, 0)
	for rows.Next() {
		var r FreezeWindowRow
		if err := rows.Scan(&r.ID, &r.Name, &r.Reason, &r.EnvironmentsJSON, &r.StartAt, &r.EndAt,
			&r.Enabled, &r.AllowEmergencyRollback, &r.CreatedBy, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetFreezeWindow(ctx context.Context, id int64) (FreezeWindowRow, bool, error) {
	var r FreezeWindowRow
	err := s.pool.QueryRow(ctx, `
SELECT id, name, reason, environments_json, start_at, end_at, enabled, allow_emergency_rollback, created_by, created_at
FROM itsm_freeze_windows WHERE id = $1
`, id).Scan(&r.ID, &r.Name, &r.Reason, &r.EnvironmentsJSON, &r.StartAt, &r.EndAt,
		&r.Enabled, &r.AllowEmergencyRollback, &r.CreatedBy, &r.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return FreezeWindowRow{}, false, nil
	}
	return r, err == nil, err
}

func (s *PostgresStore) CreateFreezeWindow(ctx context.Context, row FreezeWindowRow) (FreezeWindowRow, error) {
	createdAt := row.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	var out FreezeWindowRow
	err := s.pool.QueryRow(ctx, `
INSERT INTO itsm_freeze_windows (name, reason, environments_json, start_at, end_at, enabled, allow_emergency_rollback, created_by, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING id, name, reason, environments_json, start_at, end_at, enabled, allow_emergency_rollback, created_by, created_at
`, row.Name, row.Reason, jsonOrDefault(row.EnvironmentsJSON, `["prod"]`), row.StartAt, row.EndAt,
		row.Enabled, row.AllowEmergencyRollback, row.CreatedBy, createdAt,
	).Scan(&out.ID, &out.Name, &out.Reason, &out.EnvironmentsJSON, &out.StartAt, &out.EndAt,
		&out.Enabled, &out.AllowEmergencyRollback, &out.CreatedBy, &out.CreatedAt)
	return out, err
}

func (s *PostgresStore) UpdateFreezeWindow(ctx context.Context, row FreezeWindowRow) (FreezeWindowRow, error) {
	var out FreezeWindowRow
	err := s.pool.QueryRow(ctx, `
UPDATE itsm_freeze_windows
SET name = $2, reason = $3, environments_json = $4, start_at = $5, end_at = $6, enabled = $7, allow_emergency_rollback = $8
WHERE id = $1
RETURNING id, name, reason, environments_json, start_at, end_at, enabled, allow_emergency_rollback, created_by, created_at
`, row.ID, row.Name, row.Reason, jsonOrDefault(row.EnvironmentsJSON, `["prod"]`), row.StartAt, row.EndAt,
		row.Enabled, row.AllowEmergencyRollback,
	).Scan(&out.ID, &out.Name, &out.Reason, &out.EnvironmentsJSON, &out.StartAt, &out.EndAt,
		&out.Enabled, &out.AllowEmergencyRollback, &out.CreatedBy, &out.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return FreezeWindowRow{}, ErrWorkflowNotFound
	}
	return out, err
}

func (s *PostgresStore) DeleteFreezeWindow(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, "DELETE FROM itsm_freeze_windows WHERE id = $1", id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrWorkflowNotFound
	}
	return nil
}

// --- In-Memory Fallback Implementation (Zero-PG dev/test compatibility) ---

type MemoryWorkflowStore struct {
	mu           sync.RWMutex
	nextID       int64
	ticketSeqs   map[string]int
	scripts      []OpsScriptRow
	definitions  []WorkflowDefinitionRow
	bindings     []TriggerBindingRow
	instances    []WorkflowInstanceRow
	nodeExecs    []NodeExecutionRow
	activities   []WorkflowActivityRow
	freezeWindow []FreezeWindowRow
}

func NewMemoryWorkflowStore() *MemoryWorkflowStore {
	return &MemoryWorkflowStore{
		nextID:     1,
		ticketSeqs: make(map[string]int),
	}
}

func (m *MemoryWorkflowStore) allocIDLocked() int64 {
	id := m.nextID
	m.nextID++
	return id
}

func cloneScript(r OpsScriptRow) OpsScriptRow {
	r.ParamsSchemaJSON = cloneRaw(r.ParamsSchemaJSON)
	return r
}

func cloneDef(r WorkflowDefinitionRow) WorkflowDefinitionRow {
	r.FormSchemaJSON = cloneRaw(r.FormSchemaJSON)
	r.GraphJSON = cloneRaw(r.GraphJSON)
	return r
}

func cloneBinding(r TriggerBindingRow) TriggerBindingRow {
	r.MatchConditionsJSON = cloneRaw(r.MatchConditionsJSON)
	return r
}

func cloneInstance(r WorkflowInstanceRow) WorkflowInstanceRow {
	r.DefinitionSnapshotJSON = cloneRaw(r.DefinitionSnapshotJSON)
	r.CurrentNodeKeysJSON = cloneRaw(r.CurrentNodeKeysJSON)
	r.VariablesJSON = cloneRaw(r.VariablesJSON)
	r.PlannedStartAt = cloneTimePtr(r.PlannedStartAt)
	r.PlannedEndAt = cloneTimePtr(r.PlannedEndAt)
	r.SLADueAt = cloneTimePtr(r.SLADueAt)
	r.FinishedAt = cloneTimePtr(r.FinishedAt)
	return r
}

func cloneNodeExec(r NodeExecutionRow) NodeExecutionRow {
	r.AssigneeListJSON = cloneRaw(r.AssigneeListJSON)
	r.VotesJSON = cloneRaw(r.VotesJSON)
	r.InputJSON = cloneRaw(r.InputJSON)
	r.OutputJSON = cloneRaw(r.OutputJSON)
	r.FinishedAt = cloneTimePtr(r.FinishedAt)
	return r
}

func cloneActivity(r WorkflowActivityRow) WorkflowActivityRow {
	r.MetaJSON = cloneRaw(r.MetaJSON)
	return r
}

func cloneFreeze(r FreezeWindowRow) FreezeWindowRow {
	r.EnvironmentsJSON = cloneRaw(r.EnvironmentsJSON)
	return r
}

func (m *MemoryWorkflowStore) CreateScriptVersion(_ context.Context, row OpsScriptRow) (OpsScriptRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	maxVer := 0
	for _, s := range m.scripts {
		if s.Code == row.Code && s.Version > maxVer {
			maxVer = s.Version
		}
	}
	row.ID = m.allocIDLocked()
	row.Version = maxVer + 1
	row.ParamsSchemaJSON = jsonOrDefault(row.ParamsSchemaJSON, "[]")
	if row.CreatedAt.IsZero() {
		row.CreatedAt = time.Now().UTC()
	}
	cp := cloneScript(row)
	m.scripts = append(m.scripts, cp)
	return cloneScript(cp), nil
}

func (m *MemoryWorkflowStore) ListLatestScripts(_ context.Context) ([]OpsScriptRow, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	latest := make(map[string]OpsScriptRow)
	for _, s := range m.scripts {
		if cur, ok := latest[s.Code]; !ok || s.Version > cur.Version {
			latest[s.Code] = s
		}
	}
	out := make([]OpsScriptRow, 0, len(latest))
	for _, s := range latest {
		out = append(out, cloneScript(s))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out, nil
}

func (m *MemoryWorkflowStore) ListScriptVersions(_ context.Context, code string) ([]OpsScriptRow, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]OpsScriptRow, 0)
	for _, s := range m.scripts {
		if s.Code == code {
			out = append(out, cloneScript(s))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version > out[j].Version })
	return out, nil
}

func (m *MemoryWorkflowStore) GetScriptVersion(_ context.Context, code string, version int) (OpsScriptRow, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var best OpsScriptRow
	found := false
	for _, s := range m.scripts {
		if s.Code != code {
			continue
		}
		if version > 0 {
			if s.Version == version {
				return cloneScript(s), true, nil
			}
			continue
		}
		if !found || s.Version > best.Version {
			best = s
			found = true
		}
	}
	if !found {
		return OpsScriptRow{}, false, nil
	}
	return cloneScript(best), true, nil
}

func (m *MemoryWorkflowStore) CreateDefinitionVersion(_ context.Context, row WorkflowDefinitionRow) (WorkflowDefinitionRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	maxVer := 0
	for _, d := range m.definitions {
		if d.Code == row.Code && d.Version > maxVer {
			maxVer = d.Version
		}
	}
	row.ID = m.allocIDLocked()
	row.Version = maxVer + 1
	row.FormSchemaJSON = jsonOrDefault(row.FormSchemaJSON, "[]")
	row.GraphJSON = jsonOrDefault(row.GraphJSON, "{}")
	if row.CreatedAt.IsZero() {
		row.CreatedAt = time.Now().UTC()
	}
	cp := cloneDef(row)
	m.definitions = append(m.definitions, cp)
	return cloneDef(cp), nil
}

func (m *MemoryWorkflowStore) ListLatestDefinitions(_ context.Context) ([]WorkflowDefinitionRow, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	latest := make(map[string]WorkflowDefinitionRow)
	for _, d := range m.definitions {
		if cur, ok := latest[d.Code]; !ok || d.Version > cur.Version {
			latest[d.Code] = d
		}
	}
	out := make([]WorkflowDefinitionRow, 0, len(latest))
	for _, d := range latest {
		out = append(out, cloneDef(d))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out, nil
}

func (m *MemoryWorkflowStore) ListDefinitionVersions(_ context.Context, code string) ([]WorkflowDefinitionRow, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]WorkflowDefinitionRow, 0)
	for _, d := range m.definitions {
		if d.Code == code {
			out = append(out, cloneDef(d))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version > out[j].Version })
	return out, nil
}

func (m *MemoryWorkflowStore) GetDefinitionVersion(_ context.Context, code string, version int) (WorkflowDefinitionRow, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var best WorkflowDefinitionRow
	found := false
	for _, d := range m.definitions {
		if d.Code != code {
			continue
		}
		if version > 0 {
			if d.Version == version {
				return cloneDef(d), true, nil
			}
			continue
		}
		if !found || d.Version > best.Version {
			best = d
			found = true
		}
	}
	if !found {
		return WorkflowDefinitionRow{}, false, nil
	}
	return cloneDef(best), true, nil
}

func (m *MemoryWorkflowStore) ListTriggerBindings(_ context.Context, triggerEvent string) ([]TriggerBindingRow, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]TriggerBindingRow, 0)
	for _, b := range m.bindings {
		if triggerEvent == "" || b.TriggerEvent == triggerEvent {
			out = append(out, cloneBinding(b))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Priority != out[j].Priority {
			return out[i].Priority < out[j].Priority
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (m *MemoryWorkflowStore) GetTriggerBinding(_ context.Context, id int64) (TriggerBindingRow, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, b := range m.bindings {
		if b.ID == id {
			return cloneBinding(b), true, nil
		}
	}
	return TriggerBindingRow{}, false, nil
}

func (m *MemoryWorkflowStore) CreateTriggerBinding(_ context.Context, row TriggerBindingRow) (TriggerBindingRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	row.ID = m.allocIDLocked()
	row.MatchConditionsJSON = jsonOrDefault(row.MatchConditionsJSON, "{}")
	if row.UpdatedAt.IsZero() {
		row.UpdatedAt = time.Now().UTC()
	}
	cp := cloneBinding(row)
	m.bindings = append(m.bindings, cp)
	return cloneBinding(cp), nil
}

func (m *MemoryWorkflowStore) UpdateTriggerBinding(_ context.Context, row TriggerBindingRow) (TriggerBindingRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.bindings {
		if m.bindings[i].ID == row.ID {
			row.MatchConditionsJSON = jsonOrDefault(row.MatchConditionsJSON, "{}")
			row.CreatedBy = m.bindings[i].CreatedBy
			row.UpdatedAt = time.Now().UTC()
			m.bindings[i] = cloneBinding(row)
			return cloneBinding(m.bindings[i]), nil
		}
	}
	return TriggerBindingRow{}, ErrWorkflowNotFound
}

func (m *MemoryWorkflowStore) DeleteTriggerBinding(_ context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.bindings {
		if m.bindings[i].ID == id {
			m.bindings = slices.Delete(m.bindings, i, i+1)
			return nil
		}
	}
	return ErrWorkflowNotFound
}

func (m *MemoryWorkflowStore) CreateInstance(_ context.Context, row WorkflowInstanceRow) (WorkflowInstanceRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := row.CreatedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if strings.TrimSpace(row.TicketNo) == "" {
		dayKey := now.UTC().Format("20060102")
		m.ticketSeqs[dayKey]++
		row.TicketNo = fmt.Sprintf("CHG-%s-%04d", dayKey, m.ticketSeqs[dayKey])
	}
	row.ID = m.allocIDLocked()
	row.CreatedAt = now
	if row.UpdatedAt.IsZero() {
		row.UpdatedAt = now
	}
	row.DefinitionSnapshotJSON = jsonOrDefault(row.DefinitionSnapshotJSON, "{}")
	row.CurrentNodeKeysJSON = jsonOrDefault(row.CurrentNodeKeysJSON, "[]")
	row.VariablesJSON = jsonOrDefault(row.VariablesJSON, "{}")
	cp := cloneInstance(row)
	m.instances = append(m.instances, cp)
	return cloneInstance(cp), nil
}

func (m *MemoryWorkflowStore) UpdateInstance(_ context.Context, row WorkflowInstanceRow) (WorkflowInstanceRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.instances {
		if m.instances[i].ID == row.ID {
			cur := m.instances[i]
			row.TicketNo = cur.TicketNo
			row.DefinitionCode = cur.DefinitionCode
			row.DefinitionVersion = cur.DefinitionVersion
			row.DefinitionSnapshotJSON = cur.DefinitionSnapshotJSON
			row.TriggerEvent = cur.TriggerEvent
			row.Category = cur.Category
			row.Requester = cur.Requester
			row.CreatedAt = cur.CreatedAt
			row.UpdatedAt = time.Now().UTC()
			row.CurrentNodeKeysJSON = jsonOrDefault(row.CurrentNodeKeysJSON, "[]")
			row.VariablesJSON = jsonOrDefault(row.VariablesJSON, "{}")
			m.instances[i] = cloneInstance(row)
			return cloneInstance(m.instances[i]), nil
		}
	}
	return WorkflowInstanceRow{}, ErrWorkflowNotFound
}

func (m *MemoryWorkflowStore) GetInstance(_ context.Context, id int64) (WorkflowInstanceRow, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, inst := range m.instances {
		if inst.ID == id {
			return cloneInstance(inst), true, nil
		}
	}
	return WorkflowInstanceRow{}, false, nil
}

func (m *MemoryWorkflowStore) GetInstanceByTicketNo(_ context.Context, ticketNo string) (WorkflowInstanceRow, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, inst := range m.instances {
		if inst.TicketNo == ticketNo {
			return cloneInstance(inst), true, nil
		}
	}
	return WorkflowInstanceRow{}, false, nil
}

func (m *MemoryWorkflowStore) ListInstances(_ context.Context, f WorkflowInstanceFilter) ([]WorkflowInstanceRow, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	q := strings.ToLower(strings.TrimSpace(f.Query))
	out := make([]WorkflowInstanceRow, 0)
	for _, inst := range m.instances {
		if f.Status != "" && inst.Status != f.Status {
			continue
		}
		if f.Category != "" && inst.Category != f.Category {
			continue
		}
		if f.Requester != "" && inst.Requester != f.Requester {
			continue
		}
		if f.DefinitionCode != "" && inst.DefinitionCode != f.DefinitionCode {
			continue
		}
		if f.Environment != "" && inst.Environment != f.Environment {
			continue
		}
		if q != "" {
			hay := strings.ToLower(strings.Join([]string{inst.TicketNo, inst.Title, inst.DefinitionCode, inst.Requester, inst.Environment}, " "))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, cloneInstance(inst))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID > out[j].ID
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *MemoryWorkflowStore) CreateNodeExecution(_ context.Context, row NodeExecutionRow) (NodeExecutionRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	row.ID = m.allocIDLocked()
	if row.StartedAt.IsZero() {
		row.StartedAt = time.Now().UTC()
	}
	row.AssigneeListJSON = jsonOrDefault(row.AssigneeListJSON, "[]")
	row.VotesJSON = jsonOrDefault(row.VotesJSON, "[]")
	row.InputJSON = jsonOrDefault(row.InputJSON, "{}")
	row.OutputJSON = jsonOrDefault(row.OutputJSON, "{}")
	cp := cloneNodeExec(row)
	m.nodeExecs = append(m.nodeExecs, cp)
	return cloneNodeExec(cp), nil
}

func (m *MemoryWorkflowStore) UpdateNodeExecution(_ context.Context, row NodeExecutionRow) (NodeExecutionRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.nodeExecs {
		if m.nodeExecs[i].ID == row.ID {
			cur := m.nodeExecs[i]
			row.InstanceID = cur.InstanceID
			row.NodeKey = cur.NodeKey
			row.NodeType = cur.NodeType
			row.NodeName = cur.NodeName
			row.StartedAt = cur.StartedAt
			row.AssigneeListJSON = jsonOrDefault(row.AssigneeListJSON, "[]")
			row.VotesJSON = jsonOrDefault(row.VotesJSON, "[]")
			row.InputJSON = jsonOrDefault(row.InputJSON, "{}")
			row.OutputJSON = jsonOrDefault(row.OutputJSON, "{}")
			m.nodeExecs[i] = cloneNodeExec(row)
			return cloneNodeExec(m.nodeExecs[i]), nil
		}
	}
	return NodeExecutionRow{}, ErrWorkflowNotFound
}

func (m *MemoryWorkflowStore) ListNodeExecutions(_ context.Context, instanceID int64) ([]NodeExecutionRow, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]NodeExecutionRow, 0)
	for _, e := range m.nodeExecs {
		if e.InstanceID == instanceID {
			out = append(out, cloneNodeExec(e))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *MemoryWorkflowStore) AppendActivity(_ context.Context, row WorkflowActivityRow) (WorkflowActivityRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	row.ID = m.allocIDLocked()
	if row.CreatedAt.IsZero() {
		row.CreatedAt = time.Now().UTC()
	}
	row.MetaJSON = jsonOrDefault(row.MetaJSON, "{}")
	cp := cloneActivity(row)
	m.activities = append(m.activities, cp)
	return cloneActivity(cp), nil
}

func (m *MemoryWorkflowStore) ListActivities(_ context.Context, instanceID int64) ([]WorkflowActivityRow, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]WorkflowActivityRow, 0)
	for _, a := range m.activities {
		if a.InstanceID == instanceID {
			out = append(out, cloneActivity(a))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *MemoryWorkflowStore) ListFreezeWindows(_ context.Context) ([]FreezeWindowRow, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]FreezeWindowRow, 0, len(m.freezeWindow))
	for _, w := range m.freezeWindow {
		out = append(out, cloneFreeze(w))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].StartAt.Equal(out[j].StartAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].StartAt.Before(out[j].StartAt)
	})
	return out, nil
}

func (m *MemoryWorkflowStore) GetFreezeWindow(_ context.Context, id int64) (FreezeWindowRow, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, w := range m.freezeWindow {
		if w.ID == id {
			return cloneFreeze(w), true, nil
		}
	}
	return FreezeWindowRow{}, false, nil
}

func (m *MemoryWorkflowStore) CreateFreezeWindow(_ context.Context, row FreezeWindowRow) (FreezeWindowRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	row.ID = m.allocIDLocked()
	row.EnvironmentsJSON = jsonOrDefault(row.EnvironmentsJSON, `["prod"]`)
	if row.CreatedAt.IsZero() {
		row.CreatedAt = time.Now().UTC()
	}
	cp := cloneFreeze(row)
	m.freezeWindow = append(m.freezeWindow, cp)
	return cloneFreeze(cp), nil
}

func (m *MemoryWorkflowStore) UpdateFreezeWindow(_ context.Context, row FreezeWindowRow) (FreezeWindowRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.freezeWindow {
		if m.freezeWindow[i].ID == row.ID {
			row.EnvironmentsJSON = jsonOrDefault(row.EnvironmentsJSON, `["prod"]`)
			row.CreatedBy = m.freezeWindow[i].CreatedBy
			row.CreatedAt = m.freezeWindow[i].CreatedAt
			m.freezeWindow[i] = cloneFreeze(row)
			return cloneFreeze(m.freezeWindow[i]), nil
		}
	}
	return FreezeWindowRow{}, ErrWorkflowNotFound
}

func (m *MemoryWorkflowStore) DeleteFreezeWindow(_ context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.freezeWindow {
		if m.freezeWindow[i].ID == id {
			m.freezeWindow = slices.Delete(m.freezeWindow, i, i+1)
			return nil
		}
	}
	return ErrWorkflowNotFound
}
