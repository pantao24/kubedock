package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/kubedock/kubedock/internal/db"
	"github.com/kubedock/kubedock/internal/service"
	"github.com/kubedock/kubedock/internal/workflow"
)

func (s *Server) registerWorkflowRoutes(mux *http.ServeMux) {
	const root = "/api/v1/itsm"

	handle := func(pattern string, perm string, next func(http.ResponseWriter, *http.Request, service.TeamMember)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			actor, ok := s.requestPrincipal(w, r)
			if !ok {
				return
			}
			if perm != "" && actor.Role != service.RolePlatformAdmin && !s.svc.HasPermission(actor.Username, perm) {
				s.svc.AuditRouteAccess(actor, pattern, false)
				writeError(w, http.StatusForbidden, "权限不足，无法访问此资源")
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			next(w, r, actor)
		})
	}

	// 1. Ops Script Library (versioned)
	handle("GET "+root+"/scripts", "", s.handleListOpsScripts)
	handle("POST "+root+"/scripts", "approval_policy:manage", s.handleCreateOpsScript)
	handle("GET "+root+"/scripts/{code}/versions", "", s.handleListOpsScriptVersions)
	handle("POST "+root+"/scripts/{code}/dry-run", "", s.handleDryRunOpsScript)

	// 2. Workflow Definitions (versioned, immutable)
	handle("GET "+root+"/workflows", "", s.handleListWorkflowDefs)
	handle("POST "+root+"/workflows", "approval_policy:manage", s.handleCreateWorkflowDef)
	handle("GET "+root+"/workflows/{code}/versions", "", s.handleListWorkflowDefVersions)
	handle("POST "+root+"/workflows/validate", "", s.handleValidateWorkflowGraph)

	// 3. Trigger Bindings
	handle("GET "+root+"/trigger-bindings", "", s.handleListTriggerBindings)
	handle("POST "+root+"/trigger-bindings", "approval_policy:manage", s.handleCreateTriggerBinding)
	handle("PUT "+root+"/trigger-bindings/{id}", "approval_policy:manage", s.handleUpdateTriggerBinding)
	handle("DELETE "+root+"/trigger-bindings/{id}", "approval_policy:manage", s.handleDeleteTriggerBinding)
	handle("POST "+root+"/trigger-bindings/resolve", "", s.handleResolveTriggerBinding)

	// 4. Workflow Instances & Interactive Operations
	handle("GET "+root+"/instances", "", s.handleListWorkflowInstances)
	handle("POST "+root+"/instances", "", s.handleStartWorkflowInstance)
	handle("GET "+root+"/instances/{id}", "", s.handleGetWorkflowInstance)
	handle("POST "+root+"/instances/{id}/approve", "", s.handleApproveWorkflowInstance)
	handle("POST "+root+"/instances/{id}/reject", "", s.handleRejectWorkflowInstance)
	handle("POST "+root+"/instances/{id}/transfer", "", s.handleTransferWorkflowInstance)
	handle("POST "+root+"/instances/{id}/comment", "", s.handleCommentWorkflowInstance)
	handle("POST "+root+"/instances/{id}/withdraw", "", s.handleWithdrawWorkflowInstance)
	handle("POST "+root+"/instances/{id}/retry", "", s.handleRetryWorkflowInstance)
	handle("POST "+root+"/instances/{id}/resume", "", s.handleResumeWorkflowInstance)

	// 5. Timed Freeze Windows & Change Calendar
	handle("GET "+root+"/freeze-windows", "", s.handleListFreezeWindows)
	handle("POST "+root+"/freeze-windows", "freeze:manage", s.handleCreateFreezeWindow)
	handle("PUT "+root+"/freeze-windows/{id}", "freeze:manage", s.handleUpdateFreezeWindow)
	handle("DELETE "+root+"/freeze-windows/{id}", "freeze:manage", s.handleDeleteFreezeWindow)
	handle("GET "+root+"/calendar", "", s.handleGetChangeCalendar)
}

func writeWorkflowResp(w http.ResponseWriter, status int, data any, err error) {
	if err == nil {
		if status == http.StatusNoContent {
			w.WriteHeader(status)
			return
		}
		writeJSON(w, status, data)
		return
	}
	switch {
	case errors.Is(err, service.ErrWorkflowNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, service.ErrWorkflowForbidden):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, service.ErrWorkflowConflict):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, service.ErrWorkflowInvalid):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

func decodeWorkflowBody(w http.ResponseWriter, r *http.Request, dst any, optional bool) bool {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "请求体无效或过大")
		return false
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		if optional {
			return true
		}
		writeError(w, http.StatusBadRequest, "请求体不能为空")
		return false
	}
	if err := json.Unmarshal(body, dst); err != nil {
		writeError(w, http.StatusBadRequest, "JSON 请求体格式错误")
		return false
	}
	return true
}

func parsePathInt64(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	raw := strings.TrimSpace(r.PathValue(name))
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "无效的资源 ID")
		return 0, false
	}
	return id, true
}

// --- 1. Ops Scripts ---

func (s *Server) handleListOpsScripts(w http.ResponseWriter, r *http.Request, _ service.TeamMember) {
	items, err := s.svc.ListOpsScripts(r.Context())
	writeWorkflowResp(w, http.StatusOK, map[string]any{"scripts": items}, err)
}

func (s *Server) handleCreateOpsScript(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
	var req service.CreateOpsScriptRequest
	if !decodeWorkflowBody(w, r, &req, false) {
		return
	}
	item, err := s.svc.CreateOpsScript(r.Context(), req, actor.Username)
	writeWorkflowResp(w, http.StatusCreated, item, err)
}

func (s *Server) handleListOpsScriptVersions(w http.ResponseWriter, r *http.Request, _ service.TeamMember) {
	items, err := s.svc.ListOpsScriptVersions(r.Context(), r.PathValue("code"))
	writeWorkflowResp(w, http.StatusOK, map[string]any{"versions": items}, err)
}

func (s *Server) handleDryRunOpsScript(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
	var req service.DryRunOpsScriptRequest
	if !decodeWorkflowBody(w, r, &req, true) {
		return
	}
	res, err := s.svc.DryRunOpsScript(r.Context(), r.PathValue("code"), req, actor.Username)
	writeWorkflowResp(w, http.StatusOK, res, err)
}

// --- 2. Workflow Definitions ---

func (s *Server) handleListWorkflowDefs(w http.ResponseWriter, r *http.Request, _ service.TeamMember) {
	items, err := s.svc.ListWorkflowDefinitions(r.Context())
	writeWorkflowResp(w, http.StatusOK, map[string]any{"workflows": items}, err)
}

func (s *Server) handleCreateWorkflowDef(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
	var req service.CreateWorkflowDefinitionRequest
	if !decodeWorkflowBody(w, r, &req, false) {
		return
	}
	item, err := s.svc.CreateWorkflowDefinition(r.Context(), req, actor.Username)
	writeWorkflowResp(w, http.StatusCreated, item, err)
}

func (s *Server) handleListWorkflowDefVersions(w http.ResponseWriter, r *http.Request, _ service.TeamMember) {
	items, err := s.svc.ListWorkflowDefinitionVersions(r.Context(), r.PathValue("code"))
	writeWorkflowResp(w, http.StatusOK, map[string]any{"versions": items}, err)
}

func (s *Server) handleValidateWorkflowGraph(w http.ResponseWriter, r *http.Request, _ service.TeamMember) {
	var payload struct {
		Graph *workflow.Graph `json:"graph"`
		Nodes []workflow.Node `json:"nodes"`
		Edges []workflow.Edge `json:"edges"`
	}
	if !decodeWorkflowBody(w, r, &payload, false) {
		return
	}
	g := workflow.Graph{Nodes: payload.Nodes, Edges: payload.Edges}
	if payload.Graph != nil {
		g = *payload.Graph
	}
	writeJSON(w, http.StatusOK, s.svc.ValidateWorkflowGraph(g))
}

// --- 3. Trigger Bindings ---

func (s *Server) handleListTriggerBindings(w http.ResponseWriter, r *http.Request, _ service.TeamMember) {
	items, err := s.svc.ListTriggerBindings(r.Context(), r.URL.Query().Get("trigger_event"))
	writeWorkflowResp(w, http.StatusOK, map[string]any{"bindings": items}, err)
}

func (s *Server) handleCreateTriggerBinding(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
	var req service.SaveTriggerBindingRequest
	if !decodeWorkflowBody(w, r, &req, false) {
		return
	}
	item, err := s.svc.CreateTriggerBinding(r.Context(), req, actor.Username)
	writeWorkflowResp(w, http.StatusCreated, item, err)
}

func (s *Server) handleUpdateTriggerBinding(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
	id, ok := parsePathInt64(w, r, "id")
	if !ok {
		return
	}
	var req service.SaveTriggerBindingRequest
	if !decodeWorkflowBody(w, r, &req, false) {
		return
	}
	item, err := s.svc.UpdateTriggerBinding(r.Context(), id, req, actor.Username)
	writeWorkflowResp(w, http.StatusOK, item, err)
}

func (s *Server) handleDeleteTriggerBinding(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
	id, ok := parsePathInt64(w, r, "id")
	if !ok {
		return
	}
	writeWorkflowResp(w, http.StatusNoContent, nil, s.svc.DeleteTriggerBinding(r.Context(), id, actor.Username))
}

func (s *Server) handleResolveTriggerBinding(w http.ResponseWriter, r *http.Request, _ service.TeamMember) {
	var req struct {
		TriggerEvent string         `json:"trigger_event"`
		Context      map[string]any `json:"context"`
	}
	if !decodeWorkflowBody(w, r, &req, false) {
		return
	}
	res, err := s.svc.ResolveTriggerBinding(r.Context(), req.TriggerEvent, req.Context)
	writeWorkflowResp(w, http.StatusOK, res, err)
}

// --- 4. Workflow Instances ---

func (s *Server) handleListWorkflowInstances(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
	q := r.URL.Query()
	limit := 0
	if raw := q.Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	requester := q.Get("requester")
	if q.Get("scope") == "created_by_me" {
		requester = actor.Username
	}
	items, err := s.svc.ListWorkflowInstances(r.Context(), db.WorkflowInstanceFilter{
		Status:         q.Get("status"),
		Category:       q.Get("category"),
		Requester:      requester,
		DefinitionCode: q.Get("definition_code"),
		Environment:    q.Get("environment"),
		Query:          q.Get("q"),
		Limit:          limit,
	})
	writeWorkflowResp(w, http.StatusOK, map[string]any{"instances": items}, err)
}

func (s *Server) handleStartWorkflowInstance(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
	var req service.StartWorkflowInstanceRequest
	if !decodeWorkflowBody(w, r, &req, false) {
		return
	}
	detail, err := s.svc.StartWorkflowInstance(r.Context(), req, actor.Username)
	writeWorkflowResp(w, http.StatusCreated, detail, err)
}

func (s *Server) handleGetWorkflowInstance(w http.ResponseWriter, r *http.Request, _ service.TeamMember) {
	id, ok := parsePathInt64(w, r, "id")
	if !ok {
		return
	}
	detail, err := s.svc.GetWorkflowInstanceDetail(r.Context(), id)
	writeWorkflowResp(w, http.StatusOK, detail, err)
}

func (s *Server) handleApproveWorkflowInstance(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
	id, ok := parsePathInt64(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		Comment string `json:"comment"`
	}
	if !decodeWorkflowBody(w, r, &req, true) {
		return
	}
	detail, err := s.svc.ApproveWorkflowInstance(r.Context(), id, actor.Username, req.Comment)
	writeWorkflowResp(w, http.StatusOK, detail, err)
}

func (s *Server) handleRejectWorkflowInstance(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
	id, ok := parsePathInt64(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		Comment string `json:"comment"`
	}
	if !decodeWorkflowBody(w, r, &req, true) {
		return
	}
	detail, err := s.svc.RejectWorkflowInstance(r.Context(), id, actor.Username, req.Comment)
	writeWorkflowResp(w, http.StatusOK, detail, err)
}

func (s *Server) handleTransferWorkflowInstance(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
	id, ok := parsePathInt64(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		TargetUser string `json:"target_user"`
		To         string `json:"to"`
		Comment    string `json:"comment"`
	}
	if !decodeWorkflowBody(w, r, &req, false) {
		return
	}
	target := strings.TrimSpace(req.TargetUser)
	if target == "" {
		target = strings.TrimSpace(req.To)
	}
	detail, err := s.svc.TransferWorkflowInstance(r.Context(), id, actor.Username, target, req.Comment)
	writeWorkflowResp(w, http.StatusOK, detail, err)
}

func (s *Server) handleCommentWorkflowInstance(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
	id, ok := parsePathInt64(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		Content string `json:"content"`
		Comment string `json:"comment"`
	}
	if !decodeWorkflowBody(w, r, &req, false) {
		return
	}
	content := strings.TrimSpace(req.Content)
	if content == "" {
		content = strings.TrimSpace(req.Comment)
	}
	detail, err := s.svc.CommentWorkflowInstance(r.Context(), id, actor.Username, content)
	writeWorkflowResp(w, http.StatusOK, detail, err)
}

func (s *Server) handleWithdrawWorkflowInstance(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
	id, ok := parsePathInt64(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		Reason  string `json:"reason"`
		Comment string `json:"comment"`
	}
	if !decodeWorkflowBody(w, r, &req, true) {
		return
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		reason = strings.TrimSpace(req.Comment)
	}
	detail, err := s.svc.WithdrawWorkflowInstance(r.Context(), id, actor.Username, reason)
	writeWorkflowResp(w, http.StatusOK, detail, err)
}

func (s *Server) handleRetryWorkflowInstance(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
	id, ok := parsePathInt64(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		Comment string `json:"comment"`
	}
	if !decodeWorkflowBody(w, r, &req, true) {
		return
	}
	detail, err := s.svc.RetryWorkflowInstance(r.Context(), id, actor.Username, req.Comment)
	writeWorkflowResp(w, http.StatusOK, detail, err)
}

func (s *Server) handleResumeWorkflowInstance(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
	id, ok := parsePathInt64(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		Comment string `json:"comment"`
	}
	if !decodeWorkflowBody(w, r, &req, true) {
		return
	}
	detail, err := s.svc.ResumeWorkflowInstance(r.Context(), id, actor.Username, req.Comment)
	writeWorkflowResp(w, http.StatusOK, detail, err)
}

// --- 5. Timed Freeze Windows & Change Calendar ---

func (s *Server) handleListFreezeWindows(w http.ResponseWriter, r *http.Request, _ service.TeamMember) {
	items, err := s.svc.ListFreezeWindows(r.Context())
	writeWorkflowResp(w, http.StatusOK, map[string]any{"freeze_windows": items}, err)
}

func (s *Server) handleCreateFreezeWindow(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
	var req service.SaveFreezeWindowRequest
	if !decodeWorkflowBody(w, r, &req, false) {
		return
	}
	item, err := s.svc.CreateFreezeWindow(r.Context(), req, actor.Username)
	writeWorkflowResp(w, http.StatusCreated, item, err)
}

func (s *Server) handleUpdateFreezeWindow(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
	id, ok := parsePathInt64(w, r, "id")
	if !ok {
		return
	}
	var req service.SaveFreezeWindowRequest
	if !decodeWorkflowBody(w, r, &req, false) {
		return
	}
	item, err := s.svc.UpdateFreezeWindow(r.Context(), id, req, actor.Username)
	writeWorkflowResp(w, http.StatusOK, item, err)
}

func (s *Server) handleDeleteFreezeWindow(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
	id, ok := parsePathInt64(w, r, "id")
	if !ok {
		return
	}
	writeWorkflowResp(w, http.StatusNoContent, nil, s.svc.DeleteFreezeWindow(r.Context(), id, actor.Username))
}

func (s *Server) handleGetChangeCalendar(w http.ResponseWriter, r *http.Request, _ service.TeamMember) {
	q := r.URL.Query()
	start, err := parseCalendarTime(q.Get("start"), false)
	if err != nil {
		writeError(w, http.StatusBadRequest, "start 时间格式无效，请使用 RFC3339 或 YYYY-MM-DD")
		return
	}
	end, err := parseCalendarTime(q.Get("end"), true)
	if err != nil {
		writeError(w, http.StatusBadRequest, "end 时间格式无效，请使用 RFC3339 或 YYYY-MM-DD")
		return
	}
	cal, err := s.svc.GetChangeCalendar(r.Context(), start, end)
	writeWorkflowResp(w, http.StatusOK, cal, err)
}

func parseCalendarTime(raw string, endOfDay bool) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.UTC(), nil
	}
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		if endOfDay {
			return t.UTC().Add(24*time.Hour - time.Second), nil
		}
		return t.UTC(), nil
	}
	return time.Time{}, errors.New("invalid time format")
}
