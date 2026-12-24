package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/kubedock/kubedock/internal/db"
	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/ci"
	"github.com/kubedock/kubedock/internal/provider/notify"
	"github.com/kubedock/kubedock/internal/provider/registry"
)

const controlPlaneStateKey = "control-plane-v1"

// RuntimeStatus reports which real infrastructure engines are connected on the backend.
type RuntimeStatus struct {
	LocalRegistryHost string `json:"local_registry_host,omitempty"`

	Mode              string `json:"mode"` // "live" or "local-mock"
	PostgresConnected bool   `json:"postgres_connected"`
	PostgresDSNMasked string `json:"postgres_dsn_masked,omitempty"`
	K8sConnected      bool   `json:"k8s_connected"`
	K8sCIReady        bool   `json:"k8s_ci_ready"`
	K8sVersion        string `json:"k8s_version,omitempty"`
	K8sNodeCount      int    `json:"k8s_node_count"`
	OCIRegistryReady  bool   `json:"oci_registry_ready"`
}

// LiveDeployResult captures the outcome and streaming logs of a live K8s deployment.
type LiveDeployResult struct {
	Release  ReleaseRecord `json:"release"`
	Logs     []cd.LogEntry `json:"logs"`
	LiveMode bool          `json:"live_mode"`
}

type persistedSnapshot struct {
	RBACVersion      int                     `json:"rbac_version"`
	Policies         []ApprovalPolicyRule    `json:"approval_policies"`
	LastPolicyID     int64                   `json:"last_policy_id"`
	Roles            []RoleDefinition        `json:"roles"`
	ClusterGrants    []ClusterNamespaceGrant `json:"cluster_grants"`
	LastGrantID      int64                   `json:"last_grant_id"`
	Apps             map[string]*AppSummary  `json:"apps"`
	Artifacts        []Artifact              `json:"artifacts"`
	Releases         []ReleaseRecord         `json:"releases"`
	Clusters         []ClusterConfig         `json:"clusters"`
	Registries       []RegistryConfig        `json:"registries"`
	GitCreds         []GitCredential         `json:"git_creds"`
	Notifications    []NotificationChannel   `json:"notifications"`
	Projects         []Project               `json:"projects"`
	Teams            []Team                  `json:"teams"`
	Members          []TeamMember            `json:"members"`
	EnvCatalog       []EnvironmentTemplate   `json:"env_catalog"`
	Swimlanes        []Swimlane              `json:"swimlanes"`
	Freeze           FreezeWindowState       `json:"freeze"`
	DemoApprovals    []ApprovalItem          `json:"demo_approvals"`
	AuditLogs        []AuditLog              `json:"audit_logs"`
	EncryptedSecrets string                  `json:"encrypted_secrets,omitempty"`
	NextDeliveryID   int64                   `json:"next_delivery_id"`
	DeliveryKeys     []deliveryKey           `json:"delivery_keys,omitempty"`
	// Legacy input only. Never populated when encoding state.
	WebhookSecrets    map[string]string `json:"webhook_secrets,omitempty"`
	WebhookDeliveries []WebhookDelivery `json:"webhook_deliveries,omitempty"`
	NextAppID         int64             `json:"next_app_id"`
	NextRunID         int64             `json:"next_run_id"`
	NextArtID         int64             `json:"next_art_id"`
	NextRelID         int64             `json:"next_rel_id"`
	NextClusterID     int64             `json:"next_cluster_id"`
	NextRegistryID    int64             `json:"next_registry_id"`
	NextGitID         int64             `json:"next_git_id"`
	NextNotifyID      int64             `json:"next_notify_id"`
	NextProjectID     int64             `json:"next_project_id"`
	NextMemberID      int64             `json:"next_member_id"`
	NextAuditID       int64             `json:"next_audit_id"`
	NextLaneID        int64             `json:"next_lane_id"`
}

// AttachStore connects a real PostgreSQL store, runs migrations, and loads existing state (or persists initial seed).
func (s *KubeDockService) AttachStore(ctx context.Context, store db.Store, maskedDSN string) error {
	if store == nil {
		return nil
	}
	if err := store.Migrate(ctx); err != nil {
		return err
	}

	raw, found, err := store.LoadState(ctx, controlPlaneStateKey)
	if err != nil {
		return err
	}
	if found {
		var snap persistedSnapshot
		if err := json.Unmarshal(raw, &snap); err != nil {
			return fmt.Errorf("decode control plane snapshot: %w", err)
		}
		if snap.Apps == nil {
			return errors.New("invalid control plane snapshot: missing apps")
		}
		secrets := snapshotSecrets{Webhooks: map[string]string{}, Registries: map[int64]string{}, Notifications: map[int64]string{}}
		migrate := len(snap.WebhookSecrets) > 0
		if !s.auth.demo && len(snap.DemoApprovals) > 0 {
			snap.DemoApprovals = nil
			migrate = true
		}
		if snap.RBACVersion > 2 {
			return errors.New("不支持更高版本的授权快照")
		}
		if snap.RBACVersion < 2 {
			if len(snap.Roles) == 0 {
				snap.Roles = builtinRoles()
			} else {
				migrateRoles(snap.Roles)
			}
			snap.RBACVersion = 2
			snap.Policies = defaultPolicies()
			snap.LastPolicyID = 4
			migrate = true
		}
		if snap.EncryptedSecrets != "" {
			secrets, err = s.openSecrets(snap.EncryptedSecrets)
			if err != nil {
				return err
			}
		} else if snap.WebhookSecrets != nil {
			secrets.Webhooks = snap.WebhookSecrets
		}
		if secrets.Clusters == nil {
			secrets.Clusters = make(map[int64]string)
		}
		deployers := make(map[int64]*cd.K8sDeployer)
		for i := range snap.Clusters {
			c := &snap.Clusters[i]
			c.Status, c.K8sVersion, c.NodeCount, c.LastCheckedAt = "unverified", "", 0, time.Time{}
			if raw := secrets.Clusters[c.ID]; raw != "" {
				d, server, err := cd.NewUploadedCluster(raw)
				if err != nil || server != c.APIServer {
					return fmt.Errorf("无法恢复集群 %q 的 kubeconfig", c.Name)
				}
				deployers[c.ID] = d
			} else if c.ID != 1 {
				c.AuthMasked = "未配置"
			}
		}
		for code, app := range snap.Apps {
			if app == nil {
				return fmt.Errorf("invalid control plane snapshot: missing app %q", code)
			}
			clean := ci.SanitizeRepository(app.RepoURL)
			if clean != app.RepoURL {
				app.RepoURL = clean
				migrate = true
			}
			for i := range app.Environments {
				env := &app.Environments[i]
				for _, v := range env.Manifest.EnvVars {
					if v.IsSecret && v.Value != "" {
						migrate = true
					}
				}
				env.Manifest.EnvVars = sanitizeEnvVars(env.Manifest.EnvVars)
			}
		}
		for i := range snap.Notifications {
			ch := &snap.Notifications[i]
			if ch.WebhookURL != "" && !notify.IsPlaceholderWebhook(ch.WebhookURL) {
				secrets.Notifications[ch.ID] = ch.WebhookURL
				ch.WebhookURL = maskSecret(ch.WebhookURL)
				migrate = true
			}
		}
		if migrate {
			snap.WebhookSecrets = nil
			snap.EncryptedSecrets, err = s.sealSecrets(secrets)
			if err != nil {
				return err
			}
			raw, err = json.Marshal(snap)
			if err != nil {
				return err
			}
			if err = store.SaveState(ctx, controlPlaneStateKey, raw); err != nil {
				return fmt.Errorf("migrate snapshot: %w", err)
			}
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.apps = snap.Apps
		s.gitSecrets = secrets.Git
		s.webhookSecrets, s.registrySecrets, s.notifySecrets = secrets.Webhooks, secrets.Registries, secrets.Notifications
		s.nextDeliveryID = max(1, snap.NextDeliveryID)
		for _, d := range snap.WebhookDeliveries {
			s.nextDeliveryID = max(s.nextDeliveryID, d.ID+1)
		}
		s.deliveryKeys = snap.DeliveryKeys
		s.webhookDeliveries = snap.WebhookDeliveries
		s.artifacts = snap.Artifacts
		s.releases = snap.Releases
		s.clusters = snap.Clusters
		s.clusterSecrets, s.clusterDeployers = secrets.Clusters, deployers
		s.registries = snap.Registries
		s.gitCreds = snap.GitCreds
		s.notifications = snap.Notifications
		s.projects = snap.Projects
		if snap.Teams != nil {
			s.teams = snap.Teams
		}
		s.members = snap.Members
		s.roles = snap.Roles
		for i := range s.roles {
			s.roles[i].project()
		}
		if snap.Policies != nil {
			s.policies = snap.Policies
			s.lastPolicyID = snap.LastPolicyID
			for _, p := range s.policies {
				s.lastPolicyID = max(s.lastPolicyID, p.ID)
			}
		}
		if len(s.roles) == 0 {
			s.roles = builtinRoles()
		}
		s.clusterGrants = snap.ClusterGrants
		s.lastGrantID = snap.LastGrantID
		for _, g := range s.clusterGrants {
			s.lastGrantID = max(g.ID, s.lastGrantID)
		}
		if len(snap.EnvCatalog) > 0 {
			s.envCatalog = snap.EnvCatalog
		}
		// Backfill upgrades for older persisted snapshots seamlessly
		for i := range s.envCatalog {
			if strings.HasSuffix(s.envCatalog[i].NamespacePattern, "-{project}") {
				s.envCatalog[i].NamespacePattern = s.envCatalog[i].Code
			}
		}
		hasWangfang := false
		for i := range s.members {
			if s.members[i].Status == "" && snap.Teams == nil {
				s.members[i].Status = "active"
			}
			if s.members[i].Username == "wangfang" {
				hasWangfang = true
			}
			if s.members[i].TeamID == "" {
				switch s.members[i].Username {
				case "zhangwei", "auditor":
					s.members[i].TeamID = "team-sre"
				case "chenhao":
					s.members[i].TeamID = "team-pay"
				case "wangfang":
					s.members[i].TeamID = "team-growth"
				default:
					s.members[i].TeamID = "team-trade"
				}
			}
			if s.members[i].Department == "" {
				s.members[i].Department = s.teamDeptLocked(s.members[i].TeamID)
			}
		}
		if !hasWangfang && snap.Teams == nil {
			if snap.NextMemberID > s.nextMemberID {
				s.nextMemberID = snap.NextMemberID
			}
			s.members = append(s.members, TeamMember{
				ID:           s.nextMemberID,
				Username:     "wangfang",
				DisplayName:  "王芳",
				Email:        "wangfang@acme.dev",
				TeamID:       "team-growth",
				Department:   "电商研发部",
				Status:       "active",
				Role:         RoleAppOwner,
				ProjectScope: "growth-web",
				OwnedApps:    []string{"web-portal"},
				CreatedAt:    time.Now(),
			})
			s.nextMemberID++
		}
		for _, a := range s.apps {
			if a.PrimaryTeamID == "" {
				switch a.ProjectCode {
				case "payment-core":
					a.PrimaryTeamID = "team-pay"
					a.CollabTeamIDs = []string{"team-trade"}
				case "growth-web":
					a.PrimaryTeamID = "team-growth"
					a.CollabTeamIDs = []string{"team-trade"}
				default:
					a.PrimaryTeamID = "team-trade"
					a.CollabTeamIDs = []string{"team-pay"}
				}
			}
			if a.PrimaryOwner == "" {
				if len(a.Owners) > 0 {
					a.PrimaryOwner = a.Owners[0]
					if len(a.Owners) > 1 {
						a.BackupOwner = a.Owners[1]
					}
				} else {
					a.PrimaryOwner = "张伟"
				}
			}
		}
		if snap.Swimlanes != nil {
			s.swimlanes = snap.Swimlanes
		}
		s.freeze = snap.Freeze
		if s.auth.demo {
			s.demoApprovals = snap.DemoApprovals
		}
		s.auditLogs = snap.AuditLogs
		// Older snapshots prepended audits. Keep chronological order internally for cheap appends.
		slices.SortStableFunc(s.auditLogs, func(a, b AuditLog) int { return a.CreatedAt.Compare(b.CreatedAt) })
		if snap.NextLaneID > 0 {
			s.nextLaneID = snap.NextLaneID
		}
		if snap.NextAppID > 0 {
			s.nextAppID = snap.NextAppID
		}
		if snap.NextRunID > 0 {
			s.nextRunID = snap.NextRunID
		}
		if snap.NextArtID > 0 {
			s.nextArtID = snap.NextArtID
		}
		if snap.NextRelID > 0 {
			s.nextRelID = snap.NextRelID
		}
		if snap.NextClusterID > 0 {
			s.nextClusterID = snap.NextClusterID
		}
		if snap.NextRegistryID > 0 {
			s.nextRegistryID = snap.NextRegistryID
		}
		if snap.NextGitID > 0 {
			s.nextGitID = snap.NextGitID
		}
		if snap.NextNotifyID > 0 {
			s.nextNotifyID = snap.NextNotifyID
		}
		if snap.NextProjectID > 0 {
			s.nextProjectID = snap.NextProjectID
		}
		if snap.NextMemberID > s.nextMemberID {
			s.nextMemberID = snap.NextMemberID
		}
		if snap.NextAuditID > 0 {
			s.nextAuditID = snap.NextAuditID
		}
		if err := s.restoreRuntimeLocked(ctx, runtimeStore(store)); err != nil {
			return err
		}
		s.store = store
		s.changes = store
		s.postgresDSNMasked = maskedDSN
		return nil
	}
	// AttachStore runs at startup, before serving requests.
	s.mu.Lock()
	data, err := s.marshalStateLocked()
	releasesCopy := append([]ReleaseRecord(nil), s.releases...)
	auditsCopy := append([]AuditLog(nil), s.auditLogs...)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	if err := store.SaveState(ctx, controlPlaneStateKey, data); err != nil {
		return err
	}
	s.mu.Lock()
	s.store = store
	s.changes = store
	s.postgresDSNMasked = maskedDSN
	s.mu.Unlock()
	for _, rel := range releasesCopy {
		_ = store.UpsertReleaseSnapshot(ctx, toReleaseRow(rel))
	}
	for i := len(auditsCopy) - 1; i >= 0; i-- {
		_ = store.AppendAuditLog(ctx, toAuditRow(auditsCopy[i]))
	}
	return nil
}

// AttachK8sDeployer wires a real Kubernetes client-go deployer into the service.
func (s *KubeDockService) AttachK8sDeployer(deployer *cd.K8sDeployer, version string, nodeCount int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.k8sDeployer = deployer
	s.k8sVersion = version
	s.k8sNodeCount = nodeCount
	for i := range s.clusters {
		if s.clusters[i].ID == 1 && s.clusters[i].Name == localCluster && deployer != nil {
			s.clusters[i].K8sVersion = version
			s.clusters[i].NodeCount = nodeCount
			s.clusters[i].Status = "connected"
			s.clusters[i].LastCheckedAt = time.Now()
		}
	}
}

// AttachK8sCIRunner wires a real Kubernetes Job CI StepRunner into the service.
func (s *KubeDockService) AttachK8sCIRunner(runner ci.StepRunner) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.k8sCIRunner = runner
}

func (s *KubeDockService) RuntimeStatus() RuntimeStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()
	pgOK := s.store != nil
	k8sOK := s.k8sDeployer != nil || len(s.clusterDeployers) > 0
	mode := "local-mock"
	if pgOK || k8sOK {
		mode = "live"
	}
	return RuntimeStatus{LocalRegistryHost: setting("KUBEDOCK_LOCAL_REGISTRY_HOST", "localhost:5001"),
		Mode:              mode,
		PostgresConnected: pgOK,
		PostgresDSNMasked: s.postgresDSNMasked,
		K8sConnected:      k8sOK,
		K8sCIReady:        s.k8sCIRunner != nil,
		K8sVersion:        s.k8sVersion,
		K8sNodeCount:      s.k8sNodeCount,
		OCIRegistryReady:  s.regProvider != nil,
	}
}

func (s *KubeDockService) marshalStateLocked() ([]byte, error) {
	encoded, err := s.sealSecrets(snapshotSecrets{Webhooks: s.webhookSecrets, Registries: s.registrySecrets, Notifications: s.notifySecrets, Clusters: s.clusterSecrets, Git: s.gitSecrets})
	if err != nil {
		return nil, err
	}
	snap := persistedSnapshot{
		Roles: s.roles, RBACVersion: 2, Policies: s.policies, LastPolicyID: s.lastPolicyID,
		ClusterGrants:     s.clusterGrants,
		LastGrantID:       s.lastGrantID,
		Apps:              s.apps,
		Artifacts:         s.artifacts,
		Releases:          s.releases,
		Clusters:          s.clusters,
		Registries:        s.registries,
		GitCreds:          s.gitCreds,
		Notifications:     s.notifications,
		Projects:          s.projects,
		Teams:             s.teams,
		Members:           s.members,
		EnvCatalog:        s.envCatalog,
		Swimlanes:         s.swimlanes,
		Freeze:            s.freeze,
		DemoApprovals:     s.demoApprovals,
		AuditLogs:         s.auditLogs,
		EncryptedSecrets:  encoded,
		NextDeliveryID:    s.nextDeliveryID,
		DeliveryKeys:      s.deliveryKeys,
		WebhookDeliveries: s.webhookDeliveries,
		NextAppID:         s.nextAppID,
		NextRunID:         s.nextRunID,
		NextArtID:         s.nextArtID,
		NextRelID:         s.nextRelID,
		NextClusterID:     s.nextClusterID,
		NextRegistryID:    s.nextRegistryID,
		NextGitID:         s.nextGitID,
		NextNotifyID:      s.nextNotifyID,
		NextProjectID:     s.nextProjectID,
		NextMemberID:      s.nextMemberID,
		NextAuditID:       s.nextAuditID,
		NextLaneID:        s.nextLaneID,
	}
	return json.Marshal(snap)
}

func (s *KubeDockService) persistAsyncLocked() {
	if s.store == nil {
		return
	}
	data, err := s.marshalStateLocked()
	if err != nil {
		log.Printf("[postgres] encode state warning: %v", err)
		return
	}
	// All producers hold s.mu. Keep only the latest complete snapshot while
	// the previous one is in flight, with at most one writer per service.
	s.pendingSnapshot = data
	if !s.savingSnapshot {
		s.savingSnapshot = true
		go s.saveSnapshots(s.store)
	}
}

func (s *KubeDockService) saveSnapshots(store db.Store) {
	for {
		s.mu.Lock()
		data := s.pendingSnapshot
		if data == nil {
			s.savingSnapshot = false
			s.mu.Unlock()
			return
		}
		s.pendingSnapshot = nil
		s.snapshotWriter.Lock()
		s.mu.Unlock()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := saveSnapshot(ctx, store, data)
		s.snapshotWriter.Unlock()
		cancel()
		if err != nil {
			log.Printf("[postgres] save state warning: %v", err)
		}
	}
}

func (s *KubeDockService) persistAuditAsyncLocked(rec AuditLog) {
	if s.store == nil {
		return
	}
	store := s.store
	row := toAuditRow(rec)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := store.AppendAuditLog(ctx, row); err != nil {
			log.Printf("[postgres] append audit warning: %v", err)
		}
	}()
}

func (s *KubeDockService) persistReleaseAsyncLocked(rec ReleaseRecord) {
	if s.store == nil {
		return
	}
	store := s.store
	row := toReleaseRow(rec)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := store.UpsertReleaseSnapshot(ctx, row); err != nil {
			log.Printf("[postgres] upsert release warning: %v", err)
		}
	}()
}

func toAuditRow(a AuditLog) db.AuditLogRow {
	return db.AuditLogRow{
		ID:        a.ID,
		Actor:     a.Actor,
		Role:      string(a.Role),
		Action:    a.Action,
		Resource:  a.Resource,
		Status:    a.Status,
		Detail:    a.Detail,
		CreatedAt: a.CreatedAt,
	}
}

func toReleaseRow(r ReleaseRecord) db.ReleaseSnapshotRow {
	return db.ReleaseSnapshotRow{
		ID:            r.ID,
		AppCode:       r.AppCode,
		Environment:   r.Environment,
		Strategy:      string(r.Strategy),
		Action:        r.Action,
		Image:         r.Image,
		PreviousImage: r.PreviousImage,
		ActiveColor:   r.ActiveColor,
		Status:        r.Status,
		RenderedYAML:  r.RenderedYAML,
		CreatedAt:     r.CreatedAt,
	}
}

// --- Real OCI V2 Registry Operations ---

func (s *KubeDockService) buildRegistryProviderConfigLocked(id int64) (registry.Config, *RegistryConfig, error) {
	for i := range s.registries {
		if s.registries[i].ID == id {
			r := s.registries[i]
			pw := s.registrySecrets[id]

			return registry.Config{
				Vendor:    r.Vendor,
				Insecure:  r.Insecure,
				Endpoint:  r.Endpoint,
				Namespace: r.Namespace,
				Username:  r.Username,
				Password:  pw,
			}, &r, nil
		}
	}
	return registry.Config{}, nil, fmt.Errorf("registry %d not found", id)
}

func (s *KubeDockService) TestRegistryLive(ctx context.Context, id int64) (*TestResult, error) {
	s.mu.RLock()
	cfg, r, err := s.buildRegistryProviderConfigLocked(id)
	provider := s.regProvider
	s.mu.RUnlock()
	if err != nil {
		return nil, err
	}
	if provider == nil {
		return s.TestRegistry(id)
	}

	res, err := provider.TestConnection(ctx, cfg)
	if err != nil {
		return &TestResult{
			OK:        false,
			LatencyMS: 0,
			Message:   fmt.Sprintf("连接镜像仓库 %s 失败：%v", r.Name, err),
			Details: []string{
				fmt.Sprintf("Endpoint: %s (vendor=%s)", cfg.Endpoint, cfg.Vendor),
				"提示：请确认仓库地址可达、端口已启动，或检查认证凭据。",
			},
			CheckedAt: time.Now(),
		}, nil
	}
	return &TestResult{
		OK:        res.OK,
		LatencyMS: int(res.LatencyMS),
		Message:   fmt.Sprintf("真实 OCI V2 连通成功：%s (%s)", r.Name, res.APIVersion),
		Details:   res.Details,
		CheckedAt: time.Now(),
	}, nil
}

func (s *KubeDockService) BrowseRegistryRepositories(ctx context.Context, id int64) ([]registry.RepoItem, error) {
	s.mu.RLock()
	cfg, _, err := s.buildRegistryProviderConfigLocked(id)
	provider := s.regProvider
	s.mu.RUnlock()
	if err != nil {
		return nil, err
	}
	if provider == nil {
		return nil, errors.New("registry provider not initialized")
	}
	return provider.ListRepositories(ctx, cfg, cfg.Namespace)
}

func (s *KubeDockService) BrowseRegistryTags(ctx context.Context, id int64, repo string, limit int) ([]registry.TagInfo, error) {
	s.mu.RLock()
	cfg, _, err := s.buildRegistryProviderConfigLocked(id)
	provider := s.regProvider
	s.mu.RUnlock()
	if err != nil {
		return nil, err
	}
	if provider == nil {
		return nil, errors.New("registry provider not initialized")
	}
	return provider.ListTags(ctx, cfg, repo, limit)
}

// --- Real Kubernetes client-go Operations ---

// DeployLiveToK8s executes a direct deployment (or artifact promotion) to an app environment,
// using real client-go K8sDeployer when connected to a real Kubernetes cluster.
func (s *KubeDockService) DeployLiveToK8s(ctx context.Context, appCode, envCode, image, actor string, strategyOverride cd.Strategy) (*LiveDeployResult, error) {
	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	if s.appDecisionLocked(actor, appCode, envCode, "release:deploy").Decision != Allow {
		s.recordAuditLocked(actorName, actorRole, "deploy_live", fmt.Sprintf("app/%s/%s", appCode, envCode), "blocked", "无权执行该应用发布")
		s.mu.Unlock()
		return nil, errors.New("权限不足：不能执行该应用的环境发布")
	}
	if envCode == "prod" {
		if actorRole == RoleDeveloper {
			s.recordAuditLocked(actorName, actorRole, "deploy_live", fmt.Sprintf("app/%s/prod", appCode), "blocked", "普通研发无权直接发布生产环境")
			s.mu.Unlock()
			return nil, errors.New("权限不足：普通研发（Developer）不能直接发布生产环境，请走审批流程")
		}
		if s.freeze.Enabled {
			s.recordAuditLocked(actorName, actorRole, "deploy_live", fmt.Sprintf("app/%s/prod", appCode), "blocked", "全局生产封网拦截常规生产发布")
			reason := s.freeze.Reason
			s.mu.Unlock()
			return nil, fmt.Errorf("全局生产封网生效中（%s）：禁止常规生产发布", reason)
		}
		if app := s.apps[appCode]; app != nil {
			if orphanMsg := s.computeOrphanWarningLocked(app); orphanMsg != "" {
				s.recordAuditLocked(actorName, actorRole, "deploy_live", fmt.Sprintf("app/%s/prod", appCode), "blocked", "孤儿服务拦截："+orphanMsg)
				s.mu.Unlock()
				return nil, fmt.Errorf("孤儿服务拦截：%s。请先认领新负责人后再发布生产（紧急回滚不受影响）", orphanMsg)
			}
		}
	}

	app, ok := s.apps[appCode]
	if !ok {
		s.mu.Unlock()
		return nil, fmt.Errorf("app %q not found", appCode)
	}
	env := findEnv(app, envCode)
	if env == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("environment %q not found", envCode)
	}
	lockKey := fmt.Sprintf("%s:%s", app.Code, env.Code)
	if s.busyLocked(s.envKeysLocked(lockKey)) {
		s.mu.Unlock()
		return nil, fmt.Errorf("环境 %s 当前已有进行中的发布任务，请稍候", envCode)
	}
	deployer, err := s.clusterLocked(env.Cluster, true)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	unlockWrite := s.claimLocked(s.envKeysLocked(lockKey))
	if unlockWrite == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("目标正在变更或无法取得写锁")
	}

	targetImage := strings.TrimSpace(image)
	if targetImage == "" {
		targetImage = env.CurrentImage
	}
	if s.mockImageLocked(appCode, targetImage) {
		unlockWrite()
		s.mu.Unlock()
		return nil, errors.New("不能发布 Mock 演练镜像")
	}
	pullSecret, err := s.registryPullSecretLocked(app, targetImage, "k8s_live")
	if err != nil {
		unlockWrite()
		s.mu.Unlock()
		return nil, err
	}

	strat := strategyOverride
	if strat == "" {
		strat = env.Strategy
	}
	if !isValidStrategy(strat) {
		unlockWrite()
		s.mu.Unlock()
		return nil, fmt.Errorf("不支持的发布策略: %s", strat)
	}

	relID := s.nextRelID
	s.nextRelID++
	spec := cd.DeploySpec{
		ReleaseID:          relID,
		AppCode:            app.Code,
		Environment:        env.Code,
		ClusterName:        env.Cluster,
		Namespace:          env.Namespace,
		WorkloadName:       app.Code,
		Image:              targetImage,
		RegistryPullSecret: pullSecret,
		PreviousImage:      env.CurrentImage,
		Strategy:           strat,
		ActiveColor:        env.ActiveColor,
		Replicas:           env.Replicas,
		Manifest:           env.Manifest,
	}
	s.mu.Unlock()

	var logs []cd.LogEntry
	if strat == cd.StrategyCanary {
		err := s.startCanary(ctx, deployer, spec, "k8s_live", nil, unlockWrite, func(entry cd.LogEntry) { logs = append(logs, entry) })
		if err != nil {
			return nil, err
		}
		detail, err := s.GetRelease(relID)
		if err != nil {
			return nil, err
		}
		return &LiveDeployResult{Release: detail.ReleaseRecord, Logs: logs, LiveMode: true}, nil
	}
	if strat == cd.StrategyBlueGreen {
		err := s.startBlueGreen(ctx, deployer, spec, "k8s_live", nil, 0, "", "deploy", unlockWrite, func(entry cd.LogEntry) { logs = append(logs, entry) })
		if err != nil {
			return nil, err
		}
		detail, err := s.GetRelease(relID)
		if err != nil {
			return nil, err
		}
		return &LiveDeployResult{Release: detail.ReleaseRecord, Logs: logs, LiveMode: true}, nil
	}

	defer func() {
		s.mu.Lock()
		unlockWrite()
		s.mu.Unlock()
	}()

	res, err := deployer.Deploy(ctx, spec, func(entry cd.LogEntry) {
		logs = append(logs, entry)
	})
	if err != nil {
		s.mu.Lock()
		s.recordAuditLocked(actorName, actorRole, "deploy_live", fmt.Sprintf("app/%s/%s", appCode, envCode), "blocked", fmt.Sprintf("K8s 发布失败：%v", err))
		s.mu.Unlock()
		return nil, err
	}

	s.mu.Lock()
	env = findEnv(s.apps[appCode], envCode)
	if env == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("environment %q no longer exists", envCode)
	}
	env.Strategy = strat
	env.CurrentImage = targetImage
	env.CurrentReleaseID = relID
	env.ActiveColor = res.NewActiveColor
	env.LiveYAML = res.RenderedYAML
	rec := ReleaseRecord{
		ExecutionMode: "k8s_live", Cluster: spec.ClusterName, Namespace: spec.Namespace,
		ID:            relID,
		AppCode:       app.Code,
		Environment:   env.Code,
		Strategy:      strat,
		Action:        "deploy",
		Image:         targetImage,
		PreviousImage: spec.PreviousImage,
		ActiveColor:   res.NewActiveColor,
		Status:        "succeeded",
		RenderedYAML:  res.RenderedYAML,
		CreatedAt:     time.Now(),
	}
	s.releases = append(s.releases, rec)
	modeLabel := "真实 K8s client-go"
	s.recordAuditLocked(actorName, actorRole, "deploy_live", fmt.Sprintf("app/%s/%s", app.Code, env.Code), "allowed", fmt.Sprintf("[%s] 发布镜像 %s（策略 %s）成功", modeLabel, targetImage, strat))
	s.persistReleaseAsyncLocked(rec)
	s.persistAsyncLocked()
	s.mu.Unlock()

	return &LiveDeployResult{
		Release:  rec,
		Logs:     logs,
		LiveMode: true,
	}, nil
}

// GetEnvWorkloadStatus queries real Kubernetes Pods and Deployments for an app environment.
func (s *KubeDockService) GetEnvWorkloadStatus(ctx context.Context, appCode, envCode string) (*cd.WorkloadStatus, error) {
	s.mu.RLock()
	app, ok := s.apps[appCode]
	if !ok {
		s.mu.RUnlock()
		return nil, fmt.Errorf("app %q not found", appCode)
	}
	env := findEnv(app, envCode)
	if env == nil {
		s.mu.RUnlock()
		return nil, fmt.Errorf("environment %q not found", envCode)
	}
	ns := env.Namespace
	replicas := env.Replicas
	img := env.CurrentImage
	color := env.ActiveColor
	k8s, err := s.clusterLocked(env.Cluster, false)
	s.mu.RUnlock()
	if err != nil {
		return nil, err
	}

	if k8s != nil {
		return k8s.GetWorkloadStatus(ctx, ns, appCode)
	}

	// Graceful fallback when running without K8s
	return &cd.WorkloadStatus{
		Namespace:         ns,
		WorkloadName:      appCode,
		DesiredReplicas:   replicas,
		ReadyReplicas:     replicas,
		AvailableReplicas: replicas,
		CurrentImage:      img,
		ActiveColor:       color,
		Healthy:           true,
		Summary:           "本地模拟状态（未连接真实 K8s 集群）",
		Pods:              []cd.PodSummary{},
	}, nil
}

// GetEnvPodLogs fetches live container logs from a real K8s Pod.
func (s *KubeDockService) GetEnvPodLogs(ctx context.Context, appCode, envCode, podName string, tailLines int64) (string, error) {
	s.mu.RLock()
	app, ok := s.apps[appCode]
	if !ok {
		s.mu.RUnlock()
		return "", fmt.Errorf("app %q not found", appCode)
	}
	env := findEnv(app, envCode)
	if env == nil {
		s.mu.RUnlock()
		return "", fmt.Errorf("environment %q not found", envCode)
	}
	ns := env.Namespace
	k8s, err := s.clusterLocked(env.Cluster, true)
	s.mu.RUnlock()
	if err != nil {
		return "", err
	}
	return k8s.GetPodLogs(ctx, ns, appCode, podName, tailLines)
}

// --- Real Webhook Notifications ---

func (s *KubeDockService) TestNotificationLive(ctx context.Context, id int64) (*TestResult, error) {
	s.mu.RLock()
	var target *NotificationChannel
	for i := range s.notifications {
		if s.notifications[i].ID == id {
			cp := s.notifications[i]
			target = &cp
			break
		}
	}
	rawURL := s.notifySecrets[id]
	notifier := s.notifier
	s.mu.RUnlock()
	if target == nil {
		return nil, fmt.Errorf("notification %d not found", id)
	}
	if rawURL == "" {
		rawURL = target.WebhookURL
	}
	if notify.IsPlaceholderWebhook(rawURL) || notifier == nil {
		return s.TestNotification(id)
	}

	start := time.Now()
	err := notifier.Send(ctx, notify.Target{
		Name:       target.Name,
		Channel:    target.Channel,
		WebhookURL: rawURL,
	}, notify.Message{
		EventType: notify.EventTest,
		Title:     "KubeDock 通知渠道连通性测试",
		AppCode:   "kubedock-platform",
		Status:    "ok",
		Actor:     "system",
		Summary:   fmt.Sprintf("渠道「%s」(%s) 真实 Webhook HTTP 推送成功！", target.Name, target.Channel),
		DetailURL: publicURL("/settings/notifications"),
		Timestamp: time.Now(),
	})
	latency := int(time.Since(start).Milliseconds())
	if err != nil {
		return &TestResult{
			OK:        false,
			LatencyMS: latency,
			Message:   fmt.Sprintf("真实 Webhook 推送失败：%v", err),
			Details: []string{
				fmt.Sprintf("渠道类型：%s", target.Channel),
				fmt.Sprintf("脱敏地址：%s", notify.SanitizeWebhookURL(rawURL)),
			},
			CheckedAt: time.Now(),
		}, nil
	}
	return &TestResult{
		OK:        true,
		LatencyMS: latency,
		Message:   fmt.Sprintf("真实 Webhook 推送成功：「%s」(%s)", target.Name, target.Channel),
		Details: []string{
			fmt.Sprintf("渠道类型：%s", target.Channel),
			fmt.Sprintf("脱敏地址：%s", notify.SanitizeWebhookURL(rawURL)),
			"已通过真实 HTTP POST 送达目标群机器人 ✓",
		},
		CheckedAt: time.Now(),
	}, nil
}

func (s *KubeDockService) dispatchNotificationsAsync(eventType string, msg notify.Message) {
	s.mu.RLock()
	notifier := s.notifier
	if notifier == nil {
		s.mu.RUnlock()
		return
	}
	var targets []notify.Target
	for _, ch := range s.notifications {
		if !ch.Enabled {
			continue
		}
		matched := false
		for _, ev := range ch.Events {
			if ev == eventType {
				matched = true
				break
			}
		}
		if !matched && strings.HasPrefix(eventType, "approval_") {
			matched = slices.Contains(ch.Events, notify.EventApprovalRequired)
		}
		if !matched {
			continue
		}
		rawURL := s.notifySecrets[ch.ID]
		if rawURL == "" || notify.IsPlaceholderWebhook(rawURL) {
			continue
		}
		targets = append(targets, notify.Target{
			Name:       ch.Name,
			Channel:    ch.Channel,
			WebhookURL: rawURL,
		})
	}
	s.mu.RUnlock()

	for _, t := range targets {
		target := t
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := notifier.Send(ctx, target, msg); err != nil {
				log.Printf("[notify] send to %s failed: %v", target.Name, err)
			}
		}()
	}
}

// Snapshot retries retain the original expected version. A conflict requires
// reloading application state because a complete stale snapshot cannot be merged safely.
func saveSnapshot(ctx context.Context, store db.Store, data []byte) error {
	for attempt := 0; ; attempt++ {
		err := store.SaveState(ctx, controlPlaneStateKey, data)
		if err == nil || attempt == 2 || errors.Is(err, db.ErrStateConflict) || ctx.Err() != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 50 * time.Millisecond):
		}
	}
}
