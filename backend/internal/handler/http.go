package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/dag"
	"github.com/kubedock/kubedock/internal/realtime"
	"github.com/kubedock/kubedock/internal/service"
	"github.com/kubedock/kubedock/internal/template"
)

type Server struct {
	svc *service.KubeDockService
	hub *realtime.Hub
	mux *http.ServeMux
}

func NewServer(svc *service.KubeDockService, hub *realtime.Hub) *Server {
	s := &Server{svc: svc, hub: hub, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, Last-Event-ID, X-KubeDock-User")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		st := s.svc.RuntimeStatus()
		writeJSON(w, http.StatusOK, map[string]any{
			"status":             "ok",
			"service":            "kubedock",
			"mode":               st.Mode,
			"postgres_connected": st.PostgresConnected,
			"k8s_connected":      st.K8sConnected,
			"k8s_version":        st.K8sVersion,
			"k8s_node_count":     st.K8sNodeCount,
			"oci_registry_ready": st.OCIRegistryReady,
		})
	})
	s.mux.HandleFunc("GET /api/v1/system/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.svc.RuntimeStatus())
	})

	// Templates & Validation
	s.mux.HandleFunc("GET /api/v1/templates/dockerfile", s.handleListDockerfileTemplates)
	s.mux.HandleFunc("POST /api/v1/templates/dockerfile/render", s.handleRenderDockerfile)
	s.mux.HandleFunc("POST /api/v1/pipelines/validate", s.handleValidatePipeline)

	// Apps & Configuration
	s.mux.HandleFunc("POST /api/v1/webhooks/{provider}/{appCode}", s.handleGitWebhook)
	s.mux.HandleFunc("GET /api/v1/apps/{code}/webhooks", s.handleAppWebhookInfo)
	s.mux.HandleFunc("POST /api/v1/apps/{code}/webhooks/rotate-secret", s.handleRotateWebhookSecret)
	s.mux.HandleFunc("POST /api/v1/apps/{code}/webhooks/simulate", s.handleSimulateWebhook)
	s.mux.HandleFunc("GET /api/v1/apps", s.handleListApps)
	s.mux.HandleFunc("POST /api/v1/apps", s.handleCreateApp)
	s.mux.HandleFunc("GET /api/v1/apps/{code}", s.handleGetApp)
	s.mux.HandleFunc("PUT /api/v1/apps/{code}/strategy", s.handleUpdateStrategy)
	s.mux.HandleFunc("PUT /api/v1/apps/{code}/dockerfile", s.handleUpdateAppDockerfile)
	s.mux.HandleFunc("PUT /api/v1/apps/{code}/pipeline", s.handleUpdateAppPipeline)
	s.mux.HandleFunc("PUT /api/v1/apps/{code}/ownership", s.handleUpdateAppOwnership)
	s.mux.HandleFunc("POST /api/v1/apps/{code}/environments", s.handleCreateEnv)
	s.mux.HandleFunc("POST /api/v1/apps/{code}/environments/enable", s.handleEnableAppEnv)
	s.mux.HandleFunc("DELETE /api/v1/apps/{code}/environments/{envCode}", s.handleDeleteEnv)

	// SRE Global Environment Catalog & Feature Swimlanes
	s.mux.HandleFunc("GET /api/v1/environments/catalog", s.handleListEnvCatalog)
	s.mux.HandleFunc("POST /api/v1/environments/catalog", s.handleAddEnvCatalog)
	s.mux.HandleFunc("DELETE /api/v1/environments/catalog/{code}", s.handleDeleteEnvCatalog)
	s.mux.HandleFunc("GET /api/v1/swimlanes", s.handleListSwimlanes)
	s.mux.HandleFunc("POST /api/v1/swimlanes", s.handleCreateSwimlane)
	s.mux.HandleFunc("POST /api/v1/swimlanes/{code}/deploy", s.handleDeploySwimlane)
	s.mux.HandleFunc("DELETE /api/v1/swimlanes/{code}", s.handleDeleteSwimlane)
	s.mux.HandleFunc("PUT /api/v1/apps/{code}/environments/{envCode}/config", s.handleUpdateEnvConfig)
	s.mux.HandleFunc("POST /api/v1/apps/{code}/environments/{envCode}/preview-yaml", s.handlePreviewEnvYAML)
	s.mux.HandleFunc("POST /api/v1/apps/{code}/environments/{envCode}/deploy-live", s.handleDeployLive)
	s.mux.HandleFunc("GET /api/v1/apps/{code}/environments/{envCode}/status", s.handleEnvWorkloadStatus)
	s.mux.HandleFunc("GET /api/v1/apps/{code}/environments/{envCode}/drift", s.handleEnvDrift)
	s.mux.HandleFunc("POST /api/v1/apps/{code}/environments/{envCode}/sync", s.handleEnvSync)
	s.mux.HandleFunc("POST /api/v1/apps/{code}/environments/{envCode}/adopt", s.handleEnvAdopt)
	s.mux.HandleFunc("GET /api/v1/apps/{code}/environments/{envCode}/pods/{podName}/logs", s.handleEnvPodLogs)
	s.mux.HandleFunc("GET /api/v1/apps/{code}/artifacts", s.handleListArtifacts)
	s.mux.HandleFunc("GET /api/v1/apps/{code}/releases", s.handleListReleases)

	// Global Releases & Detail
	s.mux.HandleFunc("GET /api/v1/releases", s.handleListAllReleases)
	s.mux.HandleFunc("GET /api/v1/releases/{id}", s.handleGetRelease)

	// Platform Settings Resources (Clusters, Registries, Git, Notifications)
	s.mux.HandleFunc("GET /api/v1/clusters", s.handleListClusters)
	s.mux.HandleFunc("POST /api/v1/clusters", s.handleAddCluster)
	s.mux.HandleFunc("DELETE /api/v1/clusters/{id}", s.handleDeleteCluster)
	s.mux.HandleFunc("POST /api/v1/clusters/{id}/test", s.handleTestCluster)

	s.mux.HandleFunc("GET /api/v1/registries", s.handleListRegistries)
	s.mux.HandleFunc("POST /api/v1/registries", s.handleAddRegistry)
	s.mux.HandleFunc("DELETE /api/v1/registries/{id}", s.handleDeleteRegistry)
	s.mux.HandleFunc("POST /api/v1/registries/{id}/test", s.handleTestRegistry)
	s.mux.HandleFunc("GET /api/v1/registries/{id}/repositories", s.handleBrowseRegistryRepos)
	s.mux.HandleFunc("GET /api/v1/registries/{id}/tags", s.handleBrowseRegistryTags)

	s.mux.HandleFunc("GET /api/v1/git-credentials", s.handleListGitCreds)
	s.mux.HandleFunc("POST /api/v1/git-credentials", s.handleAddGitCred)
	s.mux.HandleFunc("DELETE /api/v1/git-credentials/{id}", s.handleDeleteGitCred)

	s.mux.HandleFunc("GET /api/v1/notifications", s.handleListNotifications)
	s.mux.HandleFunc("POST /api/v1/notifications", s.handleAddNotification)
	s.mux.HandleFunc("DELETE /api/v1/notifications/{id}", s.handleDeleteNotification)
	s.mux.HandleFunc("POST /api/v1/notifications/{id}/test", s.handleTestNotification)

	// Governance: Projects, Teams, RBAC Members, Orphan Radar, Approval Center, Global Freeze & Audit Logs
	s.mux.HandleFunc("GET /api/v1/projects", s.handleListProjects)
	s.mux.HandleFunc("POST /api/v1/projects", s.handleCreateProject)
	s.mux.HandleFunc("GET /api/v1/teams", s.handleListTeams)
	s.mux.HandleFunc("POST /api/v1/teams", s.handleCreateTeam)
	s.mux.HandleFunc("PUT /api/v1/teams/{id}", s.handleUpdateTeam)
	s.mux.HandleFunc("POST /api/v1/teams/merge", s.handleMergeTeams)
	s.mux.HandleFunc("POST /api/v1/teams/split", s.handleSplitTeam)
	s.mux.HandleFunc("GET /api/v1/members", s.handleListMembers)
	s.mux.HandleFunc("POST /api/v1/members", s.handleAddMember)
	s.mux.HandleFunc("PUT /api/v1/members/{id}/status", s.handleSetMemberStatus)
	s.mux.HandleFunc("POST /api/v1/members/handover", s.handleHandoverMemberApps)
	s.mux.HandleFunc("DELETE /api/v1/members/{id}", s.handleDeleteMember)
	s.mux.HandleFunc("GET /api/v1/governance/orphans", s.handleListOrphanServices)
	s.mux.HandleFunc("GET /api/v1/governance/freeze", s.handleGetFreeze)
	s.mux.HandleFunc("PUT /api/v1/governance/freeze", s.handleSetFreeze)
	s.mux.HandleFunc("GET /api/v1/approvals", s.handleListApprovals)
	s.mux.HandleFunc("POST /api/v1/approvals/demo/{id}/decide", s.handleDecideDemoApproval)
	s.mux.HandleFunc("GET /api/v1/audit-logs", s.handleListAuditLogs)

	// Pipeline Runs, SSE & Rollback
	s.mux.HandleFunc("GET /api/v1/runs", s.handleListRuns)
	s.mux.HandleFunc("POST /api/v1/apps/{code}/runs", s.handleTriggerRun)
	s.mux.HandleFunc("GET /api/v1/runs/{id}", s.handleGetRun)
	s.mux.HandleFunc("GET /api/v1/runs/{id}/events/stream", s.handleRunEventsSSE)
	s.mux.HandleFunc("GET /api/v1/runs/{id}/steps/{stepKey}/logs", s.handleGetStepLogs)
	s.mux.HandleFunc("GET /api/v1/runs/{id}/steps/{stepKey}/logs/stream", s.handleStepLogsSSE)
	s.mux.HandleFunc("POST /api/v1/runs/{id}/steps/{stepKey}/approve", s.handleApproveStep)
	s.mux.HandleFunc("POST /api/v1/runs/{id}/cancel", s.handleCancelRun)
	s.mux.HandleFunc("POST /api/v1/releases/{id}/rollback", s.handleRollbackRelease)
}

func (s *Server) handleListDockerfileTemplates(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"stacks": template.ListStacks()})
}

func (s *Server) handleAppWebhookInfo(w http.ResponseWriter, r *http.Request) {
	v, e := s.svc.GetAppWebhookInfo(r.PathValue("code"))
	if e != nil {
		writeError(w, 404, e.Error())
		return
	}
	writeJSON(w, 200, v)
}
func (s *Server) handleRotateWebhookSecret(w http.ResponseWriter, r *http.Request) {
	v, e := s.svc.RotateAppWebhookSecret(r.PathValue("code"), r.Header.Get("X-KubeDock-User"))
	if e != nil {
		writeError(w, 400, e.Error())
		return
	}
	writeJSON(w, 200, map[string]string{"secret": v})
}
func (s *Server) handleGitWebhook(w http.ResponseWriter, r *http.Request) {
	body, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
	if e != nil {
		writeError(w, 400, "invalid body")
		return
	}
	d, run, e := s.svc.HandleGitWebhook(r.PathValue("provider"), r.PathValue("appCode"), r.Header, body, r.URL.Query().Get("mode"))
	if e != nil && d.Status != "rejected" {
		writeError(w, 400, e.Error())
		return
	}
	status := http.StatusAccepted
	if d.Status == "rejected" {
		status = http.StatusUnauthorized
	}
	writeJSON(w, status, map[string]any{"delivery": d, "run": run})
}
func (s *Server) handleSimulateWebhook(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Provider      string `json:"provider"`
		Branch        string `json:"branch"`
		CommitMessage string `json:"commit_message"`
		Mode          string `json:"mode"`
	}
	if json.NewDecoder(r.Body).Decode(&q) != nil {
		writeError(w, 400, "invalid json body")
		return
	}
	d, run, e := s.svc.SimulateAppWebhook(r.PathValue("code"), q.Provider, q.Branch, q.CommitMessage, q.Mode)
	if e != nil {
		writeError(w, 400, e.Error())
		return
	}
	writeJSON(w, 202, map[string]any{"delivery": d, "run": run})
}

func (s *Server) handleRenderDockerfile(w http.ResponseWriter, r *http.Request) {
	var cfg template.DockerfileConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	res, err := template.RenderDockerfile(cfg)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleValidatePipeline(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AppCode string        `json:"app_code"`
		Steps   []dag.StepDef `json:"steps"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	res := s.svc.ValidatePipeline(req.AppCode, req.Steps)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleListApps(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"apps": s.svc.ListApps()})
}

func (s *Server) handleGetApp(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	app, err := s.svc.GetApp(code)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, app)
}

func (s *Server) handleListAllReleases(w http.ResponseWriter, r *http.Request) {
	appCode := r.URL.Query().Get("app")
	writeJSON(w, http.StatusOK, map[string]any{"releases": s.svc.ListReleases(appCode)})
}

func (s *Server) handleGetRelease(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid release id")
		return
	}
	rel, err := s.svc.GetRelease(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rel)
}

func (s *Server) handleListClusters(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"clusters": s.svc.ListClusters()})
}

func (s *Server) handleAddCluster(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string `json:"name"`
		Environment string `json:"environment"`
		APIServer   string `json:"api_server"`
		Kubeconfig  string `json:"kubeconfig"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	item, err := s.svc.AddCluster(req.Name, req.Environment, req.APIServer, req.Kubeconfig)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) handleDeleteCluster(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid cluster id")
		return
	}
	if err := s.svc.DeleteCluster(id); err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleTestCluster(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid cluster id")
		return
	}
	res, err := s.svc.TestClusterLive(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleListRegistries(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"registries": s.svc.ListRegistries()})
}

func (s *Server) handleAddRegistry(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name      string `json:"name"`
		Vendor    string `json:"vendor"`
		Endpoint  string `json:"endpoint"`
		Namespace string `json:"namespace"`
		Username  string `json:"username"`
		Password  string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	item, err := s.svc.AddRegistry(req.Name, req.Vendor, req.Endpoint, req.Namespace, req.Username, req.Password)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) handleDeleteRegistry(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid registry id")
		return
	}
	if err := s.svc.DeleteRegistry(id); err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleTestRegistry(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid registry id")
		return
	}
	res, err := s.svc.TestRegistryLive(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleBrowseRegistryRepos(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid registry id")
		return
	}
	repos, err := s.svc.BrowseRegistryRepositories(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"repositories": repos})
}

func (s *Server) handleBrowseRegistryTags(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid registry id")
		return
	}
	repo := r.URL.Query().Get("repo")
	if repo == "" {
		writeError(w, http.StatusBadRequest, "repo query param is required")
		return
	}
	limit := 15
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	tags, err := s.svc.BrowseRegistryTags(r.Context(), id, repo, limit)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tags": tags})
}

func (s *Server) handleDeployLive(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	envCode := r.PathValue("envCode")
	var req struct {
		Image    string      `json:"image"`
		Strategy cd.Strategy `json:"strategy"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	res, err := s.svc.DeployLiveToK8s(r.Context(), code, envCode, req.Image, r.Header.Get("X-KubeDock-User"), req.Strategy)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (s *Server) handleEnvWorkloadStatus(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	envCode := r.PathValue("envCode")
	st, err := s.svc.GetEnvWorkloadStatus(r.Context(), code, envCode)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleEnvDrift(w http.ResponseWriter, r *http.Request) {
	v, e := s.svc.GetEnvDriftReport(r.Context(), r.PathValue("code"), r.PathValue("envCode"))
	if e != nil {
		writeError(w, http.StatusNotFound, e.Error())
		return
	}
	writeJSON(w, http.StatusOK, v)
}
func (s *Server) handleEnvSync(w http.ResponseWriter, r *http.Request) {
	v, e := s.svc.SyncEnvToDesired(r.Context(), r.PathValue("code"), r.PathValue("envCode"), r.Header.Get("X-KubeDock-User"))
	if e != nil {
		writeError(w, http.StatusForbidden, e.Error())
		return
	}
	writeJSON(w, http.StatusOK, v)
}
func (s *Server) handleEnvAdopt(w http.ResponseWriter, r *http.Request) {
	v, e := s.svc.AdoptLiveToEnv(r.Context(), r.PathValue("code"), r.PathValue("envCode"), r.Header.Get("X-KubeDock-User"))
	if e != nil {
		writeError(w, http.StatusForbidden, e.Error())
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) handleEnvPodLogs(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	envCode := r.PathValue("envCode")
	podName := r.PathValue("podName")
	var tail int64 = 100
	if v := r.URL.Query().Get("tail"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			tail = n
		}
	}
	logs, err := s.svc.GetEnvPodLogs(r.Context(), code, envCode, podName, tail)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pod": podName, "logs": logs})
}

func (s *Server) handleListGitCreds(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"credentials": s.svc.ListGitCredentials()})
}

func (s *Server) handleAddGitCred(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name     string `json:"name"`
		Provider string `json:"provider"`
		BaseURL  string `json:"base_url"`
		Username string `json:"username"`
		Token    string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	item, err := s.svc.AddGitCredential(req.Name, req.Provider, req.BaseURL, req.Username, req.Token)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) handleDeleteGitCred(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid credential id")
		return
	}
	if err := s.svc.DeleteGitCredential(id); err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleListNotifications(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"channels": s.svc.ListNotifications()})
}

func (s *Server) handleAddNotification(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name       string   `json:"name"`
		Channel    string   `json:"channel"`
		WebhookURL string   `json:"webhook_url"`
		Events     []string `json:"events"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	item, err := s.svc.AddNotification(req.Name, req.Channel, req.WebhookURL, req.Events)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) handleDeleteNotification(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid notification id")
		return
	}
	if err := s.svc.DeleteNotification(id); err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleTestNotification(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid notification id")
		return
	}
	res, err := s.svc.TestNotificationLive(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCreateApp(w http.ResponseWriter, r *http.Request) {
	var req service.CreateAppRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	app, err := s.svc.CreateApp(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, app)
}

func (s *Server) handleUpdateStrategy(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	var req struct {
		Strategy cd.Strategy `json:"strategy"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if err := s.svc.UpdateProdStrategy(code, req.Strategy); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

func (s *Server) handleUpdateAppDockerfile(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	var cfg template.DockerfileConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	app, err := s.svc.UpdateAppDockerfile(code, cfg)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, app)
}

func (s *Server) handleUpdateAppPipeline(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	var req struct {
		Steps []dag.StepDef `json:"steps"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	app, err := s.svc.UpdateAppPipeline(code, req.Steps)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, app)
}

func (s *Server) handleCreateEnv(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	var req service.CreateEnvRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	env, err := s.svc.CreateEnvironment(code, req, r.Header.Get("X-KubeDock-User"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, env)
}

func (s *Server) handleEnableAppEnv(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	var req struct {
		EnvCode string `json:"env_code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	env, err := s.svc.EnableAppEnvironment(code, req.EnvCode, r.Header.Get("X-KubeDock-User"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, env)
}

func (s *Server) handleListEnvCatalog(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"environments": s.svc.ListEnvironmentCatalog()})
}

func (s *Server) handleAddEnvCatalog(w http.ResponseWriter, r *http.Request) {
	var tpl service.EnvironmentTemplate
	if err := json.NewDecoder(r.Body).Decode(&tpl); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	item, err := s.svc.AddEnvironmentTemplate(r.Header.Get("X-KubeDock-User"), tpl)
	if err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) handleDeleteEnvCatalog(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	if err := s.svc.DeleteEnvironmentTemplate(r.Header.Get("X-KubeDock-User"), code); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleListSwimlanes(w http.ResponseWriter, r *http.Request) {
	appCode := r.URL.Query().Get("app")
	baseEnv := r.URL.Query().Get("env")
	writeJSON(w, http.StatusOK, map[string]any{"swimlanes": s.svc.ListSwimlanes(appCode, baseEnv)})
}

func (s *Server) handleCreateSwimlane(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code        string `json:"code"`
		Name        string `json:"name"`
		Description string `json:"description"`
		BaseEnv     string `json:"base_env"`
		TTLDays     int    `json:"ttl_days"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	lane, err := s.svc.CreateSwimlane(r.Header.Get("X-KubeDock-User"), req.Code, req.Name, req.Description, req.BaseEnv, req.TTLDays)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, lane)
}

func (s *Server) handleDeploySwimlane(w http.ResponseWriter, r *http.Request) {
	laneCode := r.PathValue("code")
	var req struct {
		AppCode string `json:"app_code"`
		Branch  string `json:"branch"`
		Image   string `json:"image"`
		LiveK8s bool   `json:"live_k8s"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	lane, err := s.svc.DeployToSwimlane(r.Context(), laneCode, req.AppCode, req.Branch, req.Image, r.Header.Get("X-KubeDock-User"), req.LiveK8s)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, lane)
}

func (s *Server) handleDeleteSwimlane(w http.ResponseWriter, r *http.Request) {
	laneCode := r.PathValue("code")
	if err := s.svc.DeleteSwimlane(r.Header.Get("X-KubeDock-User"), laneCode); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleDeleteEnv(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	envCode := r.PathValue("envCode")
	if err := s.svc.DeleteEnvironment(code, envCode, r.Header.Get("X-KubeDock-User")); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleUpdateEnvConfig(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	envCode := r.PathValue("envCode")
	var req service.UpdateEnvConfigRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	env, err := s.svc.UpdateEnvironmentConfig(code, envCode, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, env)
}

func (s *Server) handlePreviewEnvYAML(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	envCode := r.PathValue("envCode")
	var req service.UpdateEnvConfigRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	preview, err := s.svc.PreviewEnvironmentYAML(code, envCode, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (s *Server) handleListArtifacts(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	writeJSON(w, http.StatusOK, map[string]any{"artifacts": s.svc.ListArtifacts(code)})
}

func (s *Server) handleListReleases(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	writeJSON(w, http.StatusOK, map[string]any{"releases": s.svc.ListReleases(code)})
}

func (s *Server) handleListRuns(w http.ResponseWriter, r *http.Request) {
	appCode := r.URL.Query().Get("app")
	writeJSON(w, http.StatusOK, map[string]any{"runs": s.svc.ListRuns(appCode)})
}

func (s *Server) handleTriggerRun(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	var req struct {
		Branch      string      `json:"branch"`
		Strategy    cd.Strategy `json:"strategy"`
		Mode        string      `json:"mode"`         // "mock" or "k8s_live"
		TargetImage string      `json:"target_image"` // optional runnable image for k8s_live
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	actor := r.Header.Get("X-KubeDock-User")
	run, err := s.svc.TriggerRunWithOptions(code, req.Branch, req.Strategy, req.Mode, req.TargetImage, actor)
	if err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, run)
}

func (s *Server) handleGetRun(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid run id")
		return
	}
	run, err := s.svc.GetRun(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (s *Server) handleGetStepLogs(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid run id")
		return
	}
	stepKey := r.PathValue("stepKey")
	logs, err := s.svc.GetStepLogs(id, stepKey)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"logs": logs})
}

func (s *Server) handleApproveStep(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid run id")
		return
	}
	stepKey := r.PathValue("stepKey")
	var req struct {
		Approved bool   `json:"approved"`
		Comment  string `json:"comment"`
		Actor    string `json:"actor"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	actor := req.Actor
	if actor == "" {
		actor = r.Header.Get("X-KubeDock-User")
	}
	if err := s.svc.ApproveStep(id, stepKey, req.Approved, req.Comment, actor); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "recorded"})
}

func (s *Server) handleListProjects(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"projects": s.svc.ListProjects()})
}

func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code        string   `json:"code"`
		Name        string   `json:"name"`
		Description string   `json:"description"`
		Lead        string   `json:"lead"`
		Namespaces  []string `json:"namespaces"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	item, err := s.svc.CreateProject(r.Header.Get("X-KubeDock-User"), req.Code, req.Name, req.Description, req.Lead, req.Namespaces)
	if err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) handleListMembers(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"members": s.svc.ListMembers()})
}

func (s *Server) handleAddMember(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username     string       `json:"username"`
		DisplayName  string       `json:"display_name"`
		Email        string       `json:"email"`
		TeamID       string       `json:"team_id"`
		Department   string       `json:"department"`
		Role         service.Role `json:"role"`
		ProjectScope string       `json:"project_scope"`
		OwnedApps    []string     `json:"owned_apps"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	item, err := s.svc.AddMember(r.Header.Get("X-KubeDock-User"), req.Username, req.DisplayName, req.Email, req.Role, req.ProjectScope, req.OwnedApps, req.TeamID, req.Department)
	if err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) handleListTeams(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"teams": s.svc.ListTeams()})
}

func (s *Server) handleCreateTeam(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID          string `json:"id"`
		Department  string `json:"department"`
		Name        string `json:"name"`
		Lead        string `json:"lead"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	item, err := s.svc.CreateTeam(r.Header.Get("X-KubeDock-User"), req.ID, req.Department, req.Name, req.Lead, req.Description)
	if err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) handleUpdateTeam(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Department  string `json:"department"`
		Name        string `json:"name"`
		Lead        string `json:"lead"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	item, err := s.svc.UpdateTeam(r.Header.Get("X-KubeDock-User"), id, req.Department, req.Name, req.Lead, req.Description)
	if err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleMergeTeams(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SourceTeamID string `json:"source_team_id"`
		TargetTeamID string `json:"target_team_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	apps, members, err := s.svc.MergeTeams(r.Header.Get("X-KubeDock-User"), req.SourceTeamID, req.TargetTeamID)
	if err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":           "merged",
		"migrated_apps":    apps,
		"migrated_members": members,
	})
}

func (s *Server) handleSplitTeam(w http.ResponseWriter, r *http.Request) {
	var req service.SplitTeamRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	res, err := s.svc.SplitTeam(r.Header.Get("X-KubeDock-User"), req)
	if err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (s *Server) handleSetMemberStatus(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid member id")
		return
	}
	var req struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	item, err := s.svc.SetMemberStatus(r.Header.Get("X-KubeDock-User"), id, req.Status)
	if err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleHandoverMemberApps(w http.ResponseWriter, r *http.Request) {
	var req struct {
		FromMember string `json:"from_member"`
		ToMember   string `json:"to_member"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	count, err := s.svc.HandoverMemberApps(r.Header.Get("X-KubeDock-User"), req.FromMember, req.ToMember)
	if err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":           "handed_over",
		"transferred_apps": count,
	})
}

func (s *Server) handleUpdateAppOwnership(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	var req struct {
		PrimaryTeamID string   `json:"primary_team_id"`
		CollabTeamIDs []string `json:"collab_team_ids"`
		PrimaryOwner  string   `json:"primary_owner"`
		BackupOwner   string   `json:"backup_owner"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	app, err := s.svc.UpdateAppOwnership(r.Header.Get("X-KubeDock-User"), code, req.PrimaryTeamID, req.CollabTeamIDs, req.PrimaryOwner, req.BackupOwner)
	if err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, app)
}

func (s *Server) handleListOrphanServices(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"orphans": s.svc.ListOrphanServices()})
}

func (s *Server) handleDeleteMember(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid member id")
		return
	}
	if err := s.svc.DeleteMember(r.Header.Get("X-KubeDock-User"), id); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleGetFreeze(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.svc.GetFreezeWindow())
}

func (s *Server) handleSetFreeze(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled bool   `json:"enabled"`
		Reason  string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	state, err := s.svc.SetFreezeWindow(r.Header.Get("X-KubeDock-User"), req.Enabled, req.Reason)
	if err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (s *Server) handleListApprovals(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"approvals": s.svc.ListApprovals()})
}

func (s *Server) handleDecideDemoApproval(w http.ResponseWriter, r *http.Request) {
	id := "demo:" + r.PathValue("id")
	var req struct {
		Approved bool   `json:"approved"`
		Comment  string `json:"comment"`
		Actor    string `json:"actor"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	actor := req.Actor
	if actor == "" {
		actor = r.Header.Get("X-KubeDock-User")
	}
	item, err := s.svc.DecideDemoApproval(id, actor, req.Approved, req.Comment)
	if err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleListAuditLogs(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"logs": s.svc.ListAuditLogs()})
}

func (s *Server) handleCancelRun(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid run id")
		return
	}
	if err := s.svc.CancelRun(id); err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "canceling"})
}

func (s *Server) handleRollbackRelease(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid release id")
		return
	}
	rec, err := s.svc.RollbackRelease(id, r.Header.Get("X-KubeDock-User"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (s *Server) handleRunEventsSSE(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid run id")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch, unsub := s.hub.Subscribe(fmt.Sprintf("run:%d", id))
	defer unsub()
	// Subscribe first so a terminal event cannot fall into a snapshot/subscription gap.
	if run, err := s.svc.GetRun(id); err == nil {
		if b, err := json.Marshal(realtime.Event{Type: "run_update", Data: run}); err == nil {
			fmt.Fprintf(w, "data: %s\n\n", b)
			flusher.Flush()
		}
	}

	for {
		select {
		case <-r.Context().Done():
			return
		case msg, ok := <-ch:
			if !ok {
				return
			}
			fmt.Fprintf(w, "data: %s\n\n", msg)
			flusher.Flush()
		}
	}
}

func (s *Server) handleStepLogsSSE(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid run id")
		return
	}
	stepKey := r.PathValue("stepKey")
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch, unsub := s.hub.Subscribe(fmt.Sprintf("run:%d:step:%s", id, stepKey))
	defer unsub()

	lastSeq := 0
	if existing, err := s.svc.GetStepLogs(id, stepKey); err == nil {
		for _, rec := range existing {
			if b, err := json.Marshal(realtime.Event{Type: "log", Data: rec}); err == nil {
				fmt.Fprintf(w, "id: %d\ndata: %s\n\n", rec.Seq, b)
				lastSeq = rec.Seq
			}
		}
		flusher.Flush()
	}

	for {
		select {
		case <-r.Context().Done():
			return
		case msg, ok := <-ch:
			if !ok {
				return
			}
			var evt struct {
				Data service.LogRecord `json:"data"`
			}
			if json.Unmarshal(msg, &evt) == nil && evt.Data.Seq <= lastSeq {
				continue
			}
			lastSeq = evt.Data.Seq
			fmt.Fprintf(w, "id: %d\ndata: %s\n\n", lastSeq, msg)
			flusher.Flush()
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
