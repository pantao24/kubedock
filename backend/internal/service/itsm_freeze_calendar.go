package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/kubedock/kubedock/internal/db"
)

// TimedFreezeWindow represents a scheduled change-freeze window persisted in itsm_freeze_windows.
type TimedFreezeWindow struct {
	ID                     int64     `json:"id"`
	Name                   string    `json:"name"`
	Reason                 string    `json:"reason"`
	Environments           []string  `json:"environments"`
	StartAt                time.Time `json:"start_at"`
	EndAt                  time.Time `json:"end_at"`
	Enabled                bool      `json:"enabled"`
	AllowEmergencyRollback bool      `json:"allow_emergency_rollback"`
	ActiveNow              bool      `json:"active_now"`
	CreatedBy              string    `json:"created_by"`
	CreatedAt              time.Time `json:"created_at"`
}

// SaveFreezeWindowRequest creates or updates a scheduled freeze window.
type SaveFreezeWindowRequest struct {
	Name                   string    `json:"name"`
	Reason                 string    `json:"reason"`
	Environments           []string  `json:"environments"`
	StartAt                time.Time `json:"start_at"`
	EndAt                  time.Time `json:"end_at"`
	Enabled                *bool     `json:"enabled,omitempty"`
	AllowEmergencyRollback *bool     `json:"allow_emergency_rollback,omitempty"`
}

// FreezeCheckResult reports whether an environment is currently frozen.
type FreezeCheckResult struct {
	Blocked                bool    `json:"blocked"`
	Environment            string  `json:"environment"`
	Reason                 string  `json:"reason,omitempty"`
	GlobalFreezeActive     bool    `json:"global_freeze_active"`
	ActiveWindowIDs        []int64 `json:"active_window_ids,omitempty"`
	AllowEmergencyRollback bool    `json:"allow_emergency_rollback"`
}

// CalendarEvent represents a unified change-calendar entry across freeze windows,
// planned workflow tickets, and production releases.
type CalendarEvent struct {
	ID          string         `json:"id"`
	Type        string         `json:"type"` // freeze_window | planned_workflow | prod_release
	Title       string         `json:"title"`
	Description string         `json:"description,omitempty"`
	Environment string         `json:"environment,omitempty"`
	Status      string         `json:"status"`
	RiskLevel   string         `json:"risk_level,omitempty"`
	Actor       string         `json:"actor,omitempty"`
	StartAt     time.Time      `json:"start_at"`
	EndAt       time.Time      `json:"end_at"`
	RefID       string         `json:"ref_id,omitempty"`
	Meta        map[string]any `json:"meta,omitempty"`
}

// CalendarSummary counts events per category in the requested window.
type CalendarSummary struct {
	Total                int `json:"total"`
	FreezeWindowCount    int `json:"freeze_window_count"`
	PlannedWorkflowCount int `json:"planned_workflow_count"`
	ProdReleaseCount     int `json:"prod_release_count"`
}

// ChangeCalendarResponse aggregates change-governance visibility over a time range.
type ChangeCalendarResponse struct {
	Start        time.Time         `json:"start"`
	End          time.Time         `json:"end"`
	GlobalFreeze FreezeWindowState `json:"global_freeze"`
	Events       []CalendarEvent   `json:"events"`
	Summary      CalendarSummary   `json:"summary"`
}

func freezeWindowFromRow(r db.FreezeWindowRow, now time.Time) TimedFreezeWindow {
	var envs []string
	if len(r.EnvironmentsJSON) > 0 {
		_ = json.Unmarshal(r.EnvironmentsJSON, &envs)
	}
	if len(envs) == 0 {
		envs = []string{"prod"}
	}
	active := r.Enabled && !now.Before(r.StartAt) && !now.After(r.EndAt)
	return TimedFreezeWindow{
		ID:                     r.ID,
		Name:                   r.Name,
		Reason:                 r.Reason,
		Environments:           envs,
		StartAt:                r.StartAt,
		EndAt:                  r.EndAt,
		Enabled:                r.Enabled,
		AllowEmergencyRollback: r.AllowEmergencyRollback,
		ActiveNow:              active,
		CreatedBy:              r.CreatedBy,
		CreatedAt:              r.CreatedAt,
	}
}

func normalizeFreezeRequest(req SaveFreezeWindowRequest) (db.FreezeWindowRow, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return db.FreezeWindowRow{}, fmt.Errorf("%w: 封网窗口名称不能为空", ErrWorkflowInvalid)
	}
	if req.StartAt.IsZero() || req.EndAt.IsZero() || !req.EndAt.After(req.StartAt) {
		return db.FreezeWindowRow{}, fmt.Errorf("%w: 封网结束时间必须晚于开始时间", ErrWorkflowInvalid)
	}
	envs := make([]string, 0, len(req.Environments))
	for _, e := range req.Environments {
		clean := strings.ToLower(strings.TrimSpace(e))
		if clean != "" && !slices.Contains(envs, clean) {
			envs = append(envs, clean)
		}
	}
	if len(envs) == 0 {
		envs = []string{"prod"}
	}
	envBytes, err := json.Marshal(envs)
	if err != nil {
		return db.FreezeWindowRow{}, err
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	allowRollback := true
	if req.AllowEmergencyRollback != nil {
		allowRollback = *req.AllowEmergencyRollback
	}
	return db.FreezeWindowRow{
		Name:                   name,
		Reason:                 strings.TrimSpace(req.Reason),
		EnvironmentsJSON:       envBytes,
		StartAt:                req.StartAt.UTC(),
		EndAt:                  req.EndAt.UTC(),
		Enabled:                enabled,
		AllowEmergencyRollback: allowRollback,
	}, nil
}

// ListFreezeWindows returns all scheduled freeze windows.
func (s *KubeDockService) ListFreezeWindows(ctx context.Context) ([]TimedFreezeWindow, error) {
	store, err := s.workflowStore(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := store.ListFreezeWindows(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	out := make([]TimedFreezeWindow, 0, len(rows))
	for _, r := range rows {
		out = append(out, freezeWindowFromRow(r, now))
	}
	return out, nil
}

// CreateFreezeWindow creates a new scheduled freeze window.
func (s *KubeDockService) CreateFreezeWindow(ctx context.Context, req SaveFreezeWindowRequest, actor string) (TimedFreezeWindow, error) {
	row, err := normalizeFreezeRequest(req)
	if err != nil {
		return TimedFreezeWindow{}, err
	}
	row.CreatedBy = actor
	row.CreatedAt = time.Now().UTC()
	store, err := s.workflowStore(ctx)
	if err != nil {
		return TimedFreezeWindow{}, err
	}
	saved, err := store.CreateFreezeWindow(ctx, row)
	if err != nil {
		return TimedFreezeWindow{}, err
	}
	out := freezeWindowFromRow(saved, time.Now().UTC())
	s.auditWorkflow(actor, "itsm.freeze_window.create", fmt.Sprintf("itsm/freeze-window/%d", out.ID), "allowed", fmt.Sprintf("创建定时封网窗口 %s (%s ~ %s)", out.Name, out.StartAt.Format(time.RFC3339), out.EndAt.Format(time.RFC3339)))
	return out, nil
}

// UpdateFreezeWindow modifies an existing scheduled freeze window.
func (s *KubeDockService) UpdateFreezeWindow(ctx context.Context, id int64, req SaveFreezeWindowRequest, actor string) (TimedFreezeWindow, error) {
	if id <= 0 {
		return TimedFreezeWindow{}, fmt.Errorf("%w: 无效的封网窗口 ID", ErrWorkflowInvalid)
	}
	row, err := normalizeFreezeRequest(req)
	if err != nil {
		return TimedFreezeWindow{}, err
	}
	row.ID = id
	store, err := s.workflowStore(ctx)
	if err != nil {
		return TimedFreezeWindow{}, err
	}
	saved, err := store.UpdateFreezeWindow(ctx, row)
	if err != nil {
		if errors.Is(err, db.ErrWorkflowNotFound) {
			return TimedFreezeWindow{}, ErrWorkflowNotFound
		}
		return TimedFreezeWindow{}, err
	}
	out := freezeWindowFromRow(saved, time.Now().UTC())
	s.auditWorkflow(actor, "itsm.freeze_window.update", fmt.Sprintf("itsm/freeze-window/%d", out.ID), "allowed", fmt.Sprintf("更新定时封网窗口 %s (enabled=%v)", out.Name, out.Enabled))
	return out, nil
}

// DeleteFreezeWindow deletes a scheduled freeze window.
func (s *KubeDockService) DeleteFreezeWindow(ctx context.Context, id int64, actor string) error {
	if id <= 0 {
		return fmt.Errorf("%w: 无效的封网窗口 ID", ErrWorkflowInvalid)
	}
	store, err := s.workflowStore(ctx)
	if err != nil {
		return err
	}
	if err := store.DeleteFreezeWindow(ctx, id); err != nil {
		if errors.Is(err, db.ErrWorkflowNotFound) {
			return ErrWorkflowNotFound
		}
		return err
	}
	s.auditWorkflow(actor, "itsm.freeze_window.delete", fmt.Sprintf("itsm/freeze-window/%d", id), "allowed", fmt.Sprintf("删除定时封网窗口 #%d", id))
	return nil
}

// CheckActiveFreeze checks both global manual freeze state and active scheduled freeze windows.
func (s *KubeDockService) CheckActiveFreeze(ctx context.Context, env string, now time.Time, isEmergencyRollback bool) (FreezeCheckResult, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	targetEnv := strings.ToLower(strings.TrimSpace(env))
	if targetEnv == "" {
		targetEnv = "prod"
	}
	res := FreezeCheckResult{
		Environment:            targetEnv,
		AllowEmergencyRollback: true,
	}

	var reasons []string

	// 1. Check global manual production freeze state.
	s.mu.RLock()
	globalFreeze := s.freeze
	s.mu.RUnlock()
	if globalFreeze.Enabled && (targetEnv == "prod" || targetEnv == "production" || targetEnv == "*") {
		res.GlobalFreezeActive = true
		if !isEmergencyRollback {
			res.Blocked = true
			r := globalFreeze.Reason
			if r == "" {
				r = "全局手动生产封网生效中"
			}
			reasons = append(reasons, "全局封网: "+r)
		}
	}

	// 2. Check timed freeze windows.
	windows, err := s.ListFreezeWindows(ctx)
	if err != nil {
		return res, err
	}
	for _, w := range windows {
		if !w.Enabled || now.Before(w.StartAt) || now.After(w.EndAt) {
			continue
		}
		if !freezeEnvMatches(w.Environments, targetEnv) {
			continue
		}
		if !w.AllowEmergencyRollback {
			res.AllowEmergencyRollback = false
		}
		if isEmergencyRollback && w.AllowEmergencyRollback {
			continue
		}
		res.Blocked = true
		res.ActiveWindowIDs = append(res.ActiveWindowIDs, w.ID)
		desc := w.Name
		if w.Reason != "" {
			desc += "（" + w.Reason + "）"
		}
		reasons = append(reasons, fmt.Sprintf("定时封网[%s %s~%s]", desc, w.StartAt.Format("01-02 15:04"), w.EndAt.Format("01-02 15:04")))
	}

	if len(reasons) > 0 {
		res.Reason = strings.Join(reasons, "；")
	}
	return res, nil
}

func freezeEnvMatches(envs []string, target string) bool {
	for _, e := range envs {
		norm := strings.ToLower(strings.TrimSpace(e))
		if norm == "*" || norm == "all" || norm == target {
			return true
		}
	}
	return false
}

// GetChangeCalendar aggregates timed freeze windows, global freeze, planned workflow tickets,
// and production releases within [start, end].
func (s *KubeDockService) GetChangeCalendar(ctx context.Context, start, end time.Time) (ChangeCalendarResponse, error) {
	now := time.Now().UTC()
	if start.IsZero() {
		start = now.Add(-7 * 24 * time.Hour)
	}
	if end.IsZero() {
		end = now.Add(30 * 24 * time.Hour)
	}
	if !end.After(start) {
		return ChangeCalendarResponse{}, fmt.Errorf("%w: 日历结束时间必须晚于开始时间", ErrWorkflowInvalid)
	}

	s.mu.RLock()
	globalFreeze := s.freeze
	releasesCopy := make([]ReleaseRecord, len(s.releases))
	copy(releasesCopy, s.releases)
	s.mu.RUnlock()

	events := make([]CalendarEvent, 0)
	summary := CalendarSummary{}

	// 1. Timed freeze windows overlapping [start, end]
	windows, err := s.ListFreezeWindows(ctx)
	if err != nil {
		return ChangeCalendarResponse{}, err
	}
	for _, w := range windows {
		if w.EndAt.Before(start) || w.StartAt.After(end) {
			continue
		}
		status := "scheduled"
		if !w.Enabled {
			status = "disabled"
		} else if w.ActiveNow {
			status = "active"
		} else if now.After(w.EndAt) {
			status = "ended"
		}
		events = append(events, CalendarEvent{
			ID:          fmt.Sprintf("freeze:%d", w.ID),
			Type:        "freeze_window",
			Title:       w.Name,
			Description: w.Reason,
			Environment: strings.Join(w.Environments, ","),
			Status:      status,
			RiskLevel:   "high",
			Actor:       w.CreatedBy,
			StartAt:     w.StartAt,
			EndAt:       w.EndAt,
			RefID:       fmt.Sprintf("%d", w.ID),
			Meta: map[string]any{
				"environments":             w.Environments,
				"allow_emergency_rollback": w.AllowEmergencyRollback,
				"enabled":                  w.Enabled,
			},
		})
		summary.FreezeWindowCount++
	}
	if globalFreeze.Enabled {
		gfStart := globalFreeze.UpdatedAt
		if gfStart.IsZero() {
			gfStart = now
		}
		events = append(events, CalendarEvent{
			ID:          "freeze:global",
			Type:        "freeze_window",
			Title:       "全局生产手动封网",
			Description: globalFreeze.Reason,
			Environment: "prod",
			Status:      "active",
			RiskLevel:   "critical",
			Actor:       globalFreeze.UpdatedBy,
			StartAt:     gfStart,
			EndAt:       end,
			RefID:       "global",
			Meta: map[string]any{
				"global": true,
			},
		})
		summary.FreezeWindowCount++
	}

	// 2. Planned / active workflow ticket instances overlapping [start, end]
	store, err := s.workflowStore(ctx)
	if err != nil {
		return ChangeCalendarResponse{}, err
	}
	instances, err := store.ListInstances(ctx, db.WorkflowInstanceFilter{Limit: 500})
	if err != nil {
		return ChangeCalendarResponse{}, err
	}
	for _, inst := range instances {
		evStart := inst.CreatedAt
		evEnd := inst.CreatedAt.Add(time.Hour)
		if inst.PlannedStartAt != nil {
			evStart = *inst.PlannedStartAt
			if inst.PlannedEndAt != nil && inst.PlannedEndAt.After(evStart) {
				evEnd = *inst.PlannedEndAt
			} else {
				evEnd = evStart.Add(time.Hour)
			}
		} else if inst.FinishedAt != nil && inst.FinishedAt.After(evStart) {
			evEnd = *inst.FinishedAt
		}
		if evEnd.Before(start) || evStart.After(end) {
			continue
		}
		events = append(events, CalendarEvent{
			ID:          fmt.Sprintf("wf:%d", inst.ID),
			Type:        "planned_workflow",
			Title:       fmt.Sprintf("[%s] %s", inst.TicketNo, inst.Title),
			Description: fmt.Sprintf("流程 %s@v%d", inst.DefinitionCode, inst.DefinitionVersion),
			Environment: inst.Environment,
			Status:      inst.Status,
			RiskLevel:   inst.RiskLevel,
			Actor:       inst.Requester,
			StartAt:     evStart,
			EndAt:       evEnd,
			RefID:       inst.TicketNo,
			Meta: map[string]any{
				"instance_id":     inst.ID,
				"ticket_no":       inst.TicketNo,
				"category":        inst.Category,
				"priority":        inst.Priority,
				"definition_code": inst.DefinitionCode,
			},
		})
		summary.PlannedWorkflowCount++
	}

	// 3. Historical production releases within [start, end]
	for _, rel := range releasesCopy {
		if strings.ToLower(rel.Environment) != "prod" {
			continue
		}
		if rel.CreatedAt.Before(start) || rel.CreatedAt.After(end) {
			continue
		}
		events = append(events, CalendarEvent{
			ID:          fmt.Sprintf("rel:%d", rel.ID),
			Type:        "prod_release",
			Title:       fmt.Sprintf("%s 生产%s (%s)", rel.AppCode, rel.Action, rel.Strategy),
			Description: fmt.Sprintf("镜像 %s", rel.Image),
			Environment: rel.Environment,
			Status:      rel.Status,
			RiskLevel:   "high",
			Actor:       rel.CanaryActor,
			StartAt:     rel.CreatedAt,
			EndAt:       rel.CreatedAt.Add(15 * time.Minute),
			RefID:       fmt.Sprintf("%d", rel.ID),
			Meta: map[string]any{
				"release_id": rel.ID,
				"app_code":   rel.AppCode,
				"image":      rel.Image,
				"strategy":   rel.Strategy,
				"action":     rel.Action,
			},
		})
		summary.ProdReleaseCount++
	}

	sort.Slice(events, func(i, j int) bool {
		if events[i].StartAt.Equal(events[j].StartAt) {
			return events[i].ID < events[j].ID
		}
		return events[i].StartAt.Before(events[j].StartAt)
	})
	summary.Total = len(events)

	return ChangeCalendarResponse{
		Start:        start.UTC(),
		End:          end.UTC(),
		GlobalFreeze: globalFreeze,
		Events:       events,
		Summary:      summary,
	}, nil
}
