package service

import (
	"context"
	"slices"
	"sync"
	"time"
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
	result.PendingTickets = tickets.Tickets[:min(6, len(tickets.Tickets))]
	result.PendingTicketCount = tickets.PendingMineCount
	result.GovernanceAlerts.Freeze = s.GetFreezeWindow()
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
	// Give actionable canaries priority within the five available cards.
	slices.SortStableFunc(releases, func(a, b ReleaseRecord) int {
		if a.Status == "waiting_promote" && b.Status != "waiting_promote" {
			return -1
		}
		if b.Status == "waiting_promote" && a.Status != "waiting_promote" {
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
