package service

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kubedock/kubedock/internal/db"
	"github.com/kubedock/kubedock/internal/workflow"
)

type DashboardApp struct {
	Code            string `json:"code"`
	Name            string `json:"name"`
	Tier            string `json:"tier"`
	ProdImage       string `json:"prod_image"`
	DriftStatus     string `json:"drift_status"`
	LatestRunStatus string `json:"latest_run_status"`
}

type DashboardRun struct {
	ID        int64     `json:"id"`
	RunNumber int       `json:"run_number"`
	AppCode   string    `json:"app_code"`
	Status    string    `json:"status"`
	Branch    string    `json:"branch"`
	CreatedAt time.Time `json:"created_at"`
}

type DashboardCluster struct {
	ID               int64    `json:"id"`
	Name             string   `json:"name"`
	Status           string   `json:"status"`
	NodeCount        int      `json:"node_count"`
	PodReadyRatio    *float64 `json:"pod_ready_ratio"`
	MetricsAvailable bool     `json:"metrics_available"`
	CPURequestPct    *float64 `json:"cpu_request_pct"`
	MemoryRequestPct *float64 `json:"memory_request_pct"`
}

type DashboardGovernance struct {
	Freeze              FreezeWindowState `json:"freeze"`
	OrphanCount         int               `json:"orphan_count"`
	ActiveSwimlaneCount int               `json:"active_swimlane_count"`
}

type DashboardSummary struct {
	MyApps             []DashboardApp      `json:"my_apps"`
	ActiveRuns         []DashboardRun      `json:"active_runs"`
	PendingTickets     []ITSMTicket        `json:"pending_tickets"`
	PendingTicketCount int                 `json:"pending_ticket_count"`
	ClustersHealth     []DashboardCluster  `json:"clusters_health"`
	GovernanceAlerts   DashboardGovernance `json:"governance_alerts"`
	RecentReleases     []ReleaseRecord     `json:"recent_releases"`
}

func (s *KubeDockService) Dashboard(ctx context.Context, m TeamMember) (DashboardSummary, error) {
	result := DashboardSummary{MyApps: []DashboardApp{}, ActiveRuns: []DashboardRun{}, ClustersHealth: []DashboardCluster{}, RecentReleases: []ReleaseRecord{}}
	tickets, err := s.ListITSMTickets(ctx, m, "pending_mine", "", "", "")
	if err != nil {
		return result, err
	}
	wfPending, linkedRunSteps, err := s.pendingWorkflowTicketsForDashboard(ctx, m)
	if err != nil {
		return result, err
	}
	mergedPending := make([]ITSMTicket, 0, len(wfPending)+len(tickets.Tickets))
	mergedPending = append(mergedPending, wfPending...)
	for _, t := range tickets.Tickets {
		if strings.HasPrefix(t.TicketID, "rel:") {
			if _, superseded := linkedRunSteps[strings.TrimPrefix(t.TicketID, "rel:")]; superseded {
				continue
			}
		}
		mergedPending = append(mergedPending, t)
	}
	sort.SliceStable(mergedPending, func(i, j int) bool {
		a, b := mergedPending[i], mergedPending[j]
		if a.CanApprove != b.CanApprove {
			return a.CanApprove
		}
		if a.CreatedAt.Equal(b.CreatedAt) {
			return a.TicketID < b.TicketID
		}
		return a.CreatedAt.After(b.CreatedAt)
	})
	result.PendingTickets = mergedPending[:min(6, len(mergedPending))]
	result.PendingTicketCount = len(mergedPending)

	freezeState := s.GetFreezeWindow()
	if freezeCheck, fErr := s.CheckActiveFreeze(ctx, "prod", time.Now().UTC(), false); fErr == nil && freezeCheck.Blocked {
		freezeState.Enabled = true
		if freezeCheck.Reason != "" {
			freezeState.Reason = freezeCheck.Reason
		}
		if !freezeCheck.GlobalFreezeActive && len(freezeCheck.ActiveWindowIDs) > 0 {
			if windows, wErr := s.ListFreezeWindows(ctx); wErr == nil {
				for _, w := range windows {
					if w.ID == freezeCheck.ActiveWindowIDs[0] {
						freezeState.UpdatedBy = w.CreatedBy
						freezeState.UpdatedAt = w.StartAt
						break
					}
				}
			}
		}
	}
	result.GovernanceAlerts.Freeze = freezeState
	apps := map[string]AppSummary{}
	appOrder := []string{}
	for _, a := range s.ListApps() {
		if !s.CanAccessApp(m, a.Code, false) {
			continue
		}
		apps[a.Code] = a
		if a.OrphanWarning != "" {
			result.GovernanceAlerts.OrphanCount++
		}
		if a.PrimaryOwner == m.Username || a.BackupOwner == m.Username || m.DisplayName != "" && (a.PrimaryOwner == m.DisplayName || a.BackupOwner == m.DisplayName) || slices.Contains(a.Owners, m.Username) || m.DisplayName != "" && slices.Contains(a.Owners, m.DisplayName) {
			appOrder = append(appOrder, a.Code)
		}
	}
	latest := map[string]string{}
	recent := 0
	for _, r := range s.ListRuns("") {
		if _, ok := apps[r.AppCode]; !ok {
			continue
		}
		if _, ok := latest[r.AppCode]; !ok {
			latest[r.AppCode] = r.Status
			if !slices.Contains(appOrder, r.AppCode) {
				appOrder = append(appOrder, r.AppCode)
			}
		}
		if recent < 5 || r.Status == "waiting_approval" || r.Status == "running" {
			result.ActiveRuns = append(result.ActiveRuns, DashboardRun{ID: r.ID, RunNumber: r.RunNumber, AppCode: r.AppCode, Status: r.Status, Branch: r.Branch, CreatedAt: r.CreatedAt})
		}
		recent++
	}
	for _, code := range appOrder[:min(8, len(appOrder))] {
		a := apps[code]
		item := DashboardApp{Code: code, Name: a.Name, Tier: a.Tier, DriftStatus: "unknown", LatestRunStatus: latest[code]}
		if env := findEnv(&a, "prod"); env != nil {
			item.ProdImage = env.CurrentImage
		}
		result.MyApps = append(result.MyApps, item)
	}
	for _, lane := range s.ListSwimlanes("", "") {
		if lane.Status == "active" && time.Now().Before(lane.ExpiresAt) {
			result.GovernanceAlerts.ActiveSwimlaneCount++
		}
	}
	releases := s.ListReleases("")
	releases = slices.DeleteFunc(releases, func(r ReleaseRecord) bool { _, ok := apps[r.AppCode]; return !ok })
	// Give actionable canaries & blue-green waiting cutovers priority within the five available cards.
	isActionableRelease := func(r ReleaseRecord) bool {
		return r.Status == "waiting_promote" || r.Status == BlueGreenWaitingCutover || r.BlueGreenState == BlueGreenWaitingCutover
	}
	slices.SortStableFunc(releases, func(a, b ReleaseRecord) int {
		aAct, bAct := isActionableRelease(a), isActionableRelease(b)
		if aAct && !bAct {
			return -1
		}
		if bAct && !aAct {
			return 1
		}
		return b.CreatedAt.Compare(a.CreatedAt)
	})
	for _, r := range releases[:min(5, len(releases))] {
		r.RenderedYAML = ""
		result.RecentReleases = append(result.RecentReleases, r)
	}
	s.dashboardLive(ctx, m, &result)
	return result, nil
}

func (s *KubeDockService) dashboardLive(ctx context.Context, m TeamMember, result *DashboardSummary) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	clusters := s.ListClusters()
	health := make([]*DashboardCluster, len(clusters))
	var wg sync.WaitGroup
	for i, cluster := range clusters {
		wg.Add(1)
		go func() {
			defer wg.Done()
			detail, err := s.GetClusterOverview(ctx, cluster.ID, m.Username)
			if err != nil {
				return
			}
			item := DashboardCluster{ID: cluster.ID, Name: cluster.Name, Status: cluster.Status, NodeCount: cluster.NodeCount}
			if ov := detail.Overview; ov != nil {
				item.NodeCount = ov.NodeCount
				if _, pods, err := s.ListClusterWorkloads(ctx, cluster.ID, "", m.Username); err == nil && len(pods) > 0 {
					ready := 0
					for _, pod := range pods {
						if pod.Ready {
							ready++
						}
					}
					ratio := float64(ready) / float64(len(pods))
					item.PodReadyRatio = &ratio
				}
				item.Status = "connected"
				if ov.ReadyNodeCount < ov.NodeCount {
					item.Status = "warning"
				}
				if ov.CPUAllocatableMillis > 0 {
					pct := roundPct(ov.CPURequestedMillis, ov.CPUAllocatableMillis)
					item.CPURequestPct = &pct
				}
				if ov.MemoryAllocatableBytes > 0 {
					pct := roundPct(ov.MemoryRequestedBytes, ov.MemoryAllocatableBytes)
					item.MemoryRequestPct = &pct
				}
			} else {
				item.Status = "unavailable"
			}
			health[i] = &item
		}()
	}
	for i := range result.MyApps {
		wg.Add(1)
		go func() {
			defer wg.Done()
			app := &result.MyApps[i]
			if report, err := s.GetEnvDriftReport(ctx, app.Code, "prod"); err == nil && report != nil {
				app.DriftStatus = report.SyncStatus
			}
		}()
	}
	wg.Wait()
	for _, cluster := range health {
		if cluster != nil {
			result.ClustersHealth = append(result.ClustersHealth, *cluster)
		}
	}
}

func (s *KubeDockService) pendingWorkflowTicketsForDashboard(ctx context.Context, m TeamMember) ([]ITSMTicket, map[string]struct{}, error) {
	store, err := s.workflowStore(ctx)
	if err != nil {
		return nil, nil, err
	}
	rows, err := store.ListInstances(ctx, db.WorkflowInstanceFilter{Limit: 100})
	if err != nil {
		return nil, nil, err
	}
	pending := make([]ITSMTicket, 0)
	linkedRunSteps := make(map[string]struct{})
	for _, r := range rows {
		if r.Status != wfStatusWaitingApproval && r.Status != wfStatusBlockedFreeze && r.Status != wfStatusFailed {
			continue
		}
		inst, snap := workflowInstanceFromRow(r)
		vars := decodeRawVars(r.VariablesJSON)
		if trig, ok := vars["trigger"].(map[string]any); ok {
			runID := int64Value(trig["run_id"])
			stepKey := strings.TrimSpace(stringParam(trig, "step_key"))
			if runID > 0 && stepKey != "" {
				linkedRunSteps[fmt.Sprintf("%d:%s", runID, stepKey)] = struct{}{}
			}
		}

		canApprove := false
		canRetry := false
		approvers := []string{}
		votes := []ChangeVote{}
		approvalMode := "any"
		requiredApprovals := 1

		switch r.Status {
		case wfStatusWaitingApproval:
			execs, exErr := store.ListNodeExecutions(ctx, r.ID)
			if exErr != nil {
				continue
			}
			var activeExec *db.NodeExecutionRow
			activeKey := ""
			if len(inst.CurrentNodeKeys) > 0 {
				activeKey = inst.CurrentNodeKeys[0]
			}
			for i := len(execs) - 1; i >= 0; i-- {
				if execs[i].Status == wfStatusWaitingApproval && (activeKey == "" || execs[i].NodeKey == activeKey) {
					cp := execs[i]
					activeExec = &cp
					break
				}
			}
			if activeExec == nil {
				continue
			}
			_ = json.Unmarshal(activeExec.AssigneeListJSON, &approvers)
			var wfVotes []WorkflowVote
			_ = json.Unmarshal(activeExec.VotesJSON, &wfVotes)
			alreadyVoted := false
			for _, v := range wfVotes {
				if v.Actor == m.Username {
					alreadyVoted = true
				}
				votes = append(votes, ChangeVote{
					Username:  v.Actor,
					Decision:  v.Decision,
					Comment:   v.Comment,
					CreatedAt: v.At,
				})
			}
			forbidSelf := false
			if node, found := snap.Graph.FindNode(activeExec.NodeKey); found && node.Approval != nil {
				forbidSelf = node.Approval.ForbidSelfApprove
				if node.Approval.Mode != "" {
					approvalMode = node.Approval.Mode
				}
			}
			if approvalMode == "all" && len(approvers) > 0 {
				requiredApprovals = len(approvers)
			}
			if !alreadyVoted && !(forbidSelf && m.Username == inst.Requester) && s.canActorApprove(m.Username, approvers) {
				canApprove = true
			}

		case wfStatusBlockedFreeze, wfStatusFailed:
			if m.Username == inst.Requester || s.isPlatformAdmin(m.Username) || s.hasWorkflowOperateRole(m.Username) {
				canRetry = true
			}
		}

		if !canApprove && !canRetry {
			continue
		}

		targetRef := ITSMTarget{}
		if appCode, ok := workflow.LookupPath(vars, "form.app_code"); ok {
			targetRef.AppCode = fmt.Sprint(appCode)
		}
		if ns, ok := workflow.LookupPath(vars, "form.namespace"); ok {
			targetRef.Namespace = fmt.Sprint(ns)
		}
		if resName, ok := workflow.LookupPath(vars, "form.resource_name"); ok {
			targetRef.ResourceName = fmt.Sprint(resName)
		}
		pending = append(pending, ITSMTicket{
			TicketID:           inst.TicketNo,
			WorkflowInstanceID: inst.ID,
			Category:           inst.Category,
			Kind:               inst.DefinitionCode,
			Title:              inst.Title,
			Summary:            fmt.Sprintf("流程 %s@v%d · 申请人 %s", inst.DefinitionCode, inst.DefinitionVersion, inst.Requester),
			Status:             inst.Status,
			RiskLevel:          inst.RiskLevel,
			Environment:        inst.Environment,
			IsProd:             strings.EqualFold(inst.Environment, "prod"),
			TargetRef:          targetRef,
			Requester:          inst.Requester,
			Approvers:          approvers,
			Votes:              votes,
			RequiredApprovals:  requiredApprovals,
			ApprovalMode:       approvalMode,
			ExpiresAt:          inst.SLADueAt,
			CreatedAt:          inst.CreatedAt,
			ErrorMessage:       inst.ErrorMessage,
			CanApprove:         canApprove,
			CanRetry:           canRetry,
		})
	}
	return pending, linkedRunSteps, nil
}
