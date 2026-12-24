package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kubedock/kubedock/internal/db"
	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/ci"
	"github.com/kubedock/kubedock/internal/engine/dag"
	"github.com/kubedock/kubedock/internal/provider/notify"
	"github.com/kubedock/kubedock/internal/provider/registry"
	"github.com/kubedock/kubedock/internal/realtime"
	"github.com/kubedock/kubedock/internal/template"
)

var validAppCodeRe = regexp.MustCompile(`^[a-z][a-z0-9-]{1,40}$`)

type AppSummary struct {
	BuildClusterID  int64                     `json:"build_cluster_id,omitempty"`
	ID              int64                     `json:"id"`
	Code            string                    `json:"code"`
	Name            string                    `json:"name"`
	ProjectCode     string                    `json:"project_code"`
	ProjectName     string                    `json:"project_name"`
	PrimaryTeamID   string                    `json:"primary_team_id"`
	PrimaryTeamName string                    `json:"primary_team_name"`
	Department      string                    `json:"department"`
	CollabTeamIDs   []string                  `json:"collab_team_ids"`
	CollabTeamNames []string                  `json:"collab_team_names"`
	PrimaryOwner    string                    `json:"primary_owner"`
	BackupOwner     string                    `json:"backup_owner"`
	OrphanWarning   string                    `json:"orphan_warning,omitempty"`
	Tier            string                    `json:"tier"` // P0 / P1 / P2
	Owners          []string                  `json:"owners"`
	ApprovalPolicy  ApprovalPolicy            `json:"approval_policy"`
	RegistryID      int64                     `json:"registry_id,omitempty"`
	KanikoCache     bool                      `json:"kaniko_cache,omitempty"`
	GitCredentialID int64                     `json:"git_credential_id,omitempty"`
	RepoURL         string                    `json:"repo_url"`
	DefaultBranch   string                    `json:"default_branch"`
	ImageRepository string                    `json:"image_repository"`
	RegistryType    string                    `json:"registry_type"`
	Dockerfile      template.DockerfileConfig `json:"dockerfile"`
	Environments    []EnvState                `json:"environments"`
	PipelineSteps   []dag.StepDef             `json:"pipeline_steps"`
	PipelineYAML    string                    `json:"pipeline_yaml"`
}

type EnvState struct {
	CurrentReleaseID int64             `json:"current_release_id,omitempty"`
	AutoRollback     *bool             `json:"auto_rollback,omitempty"`
	DeployTimeoutSec int               `json:"deploy_timeout_sec,omitempty"`
	Code             string            `json:"code"`
	Name             string            `json:"name"`
	Cluster          string            `json:"cluster"`
	Namespace        string            `json:"namespace"`
	Strategy         cd.Strategy       `json:"strategy"`
	ActiveColor      string            `json:"active_color"`
	CurrentImage     string            `json:"current_image"`
	Replicas         int32             `json:"replicas"`
	RequireApprove   bool              `json:"require_approve"`
	Manifest         cd.ManifestConfig `json:"manifest"`
	LiveYAML         string            `json:"live_yaml"`
}

type EnvResourceSpec struct {
	Replicas      int32       `json:"replicas"`
	Strategy      cd.Strategy `json:"strategy"`
	CPURequest    string      `json:"cpu_request"`
	CPULimit      string      `json:"cpu_limit"`
	MemoryRequest string      `json:"memory_request"`
	MemoryLimit   string      `json:"memory_limit"`
	EnableIngress bool        `json:"enable_ingress"`
	IngressHost   string      `json:"ingress_host"`
	IngressTLS    bool        `json:"ingress_tls"`
}

type CreateAppRequest struct {
	BuildClusterID  int64                      `json:"build_cluster_id,omitempty"`
	Code            string                     `json:"code"`
	Name            string                     `json:"name"`
	ProjectCode     string                     `json:"project_code"`
	PrimaryTeamID   string                     `json:"primary_team_id"`
	CollabTeamIDs   []string                   `json:"collab_team_ids"`
	PrimaryOwner    string                     `json:"primary_owner"`
	BackupOwner     string                     `json:"backup_owner"`
	Tier            string                     `json:"tier"`
	Owners          []string                   `json:"owners"`
	RegistryID      int64                      `json:"registry_id,omitempty"`
	KanikoCache     bool                       `json:"kaniko_cache,omitempty"`
	GitCredentialID int64                      `json:"git_credential_id,omitempty"`
	RepoURL         string                     `json:"repo_url"`
	DefaultBranch   string                     `json:"default_branch"`
	ImageRepository string                     `json:"image_repository"`
	RegistryType    string                     `json:"registry_type"`
	Dockerfile      template.DockerfileConfig  `json:"dockerfile"`
	PipelinePreset  string                     `json:"pipeline_preset"` // "standard" or "fast"
	PipelineSteps   []dag.StepDef              `json:"pipeline_steps"`
	EnabledEnvs     []string                   `json:"enabled_envs"` // SRE standard env codes e.g. ["dev","qa","prod"]
	EnvConfigs      map[string]EnvResourceSpec `json:"env_configs,omitempty"`
	DevStrategy     cd.Strategy                `json:"dev_strategy"`
	ProdStrategy    cd.Strategy                `json:"prod_strategy"`
	DevReplicas     int32                      `json:"dev_replicas"`
	ProdReplicas    int32                      `json:"prod_replicas"`
	ContainerPort   int32                      `json:"container_port"`
	HealthPath      string                     `json:"health_path"`
	CPURequest      string                     `json:"cpu_request"`
	CPULimit        string                     `json:"cpu_limit"`
	MemoryRequest   string                     `json:"memory_request"`
	MemoryLimit     string                     `json:"memory_limit"`
	EnableIngress   bool                       `json:"enable_ingress"`
	IngressHost     string                     `json:"ingress_host"`
	IngressTLS      bool                       `json:"ingress_tls"`
}

type UpdateEnvConfigRequest struct {
	AutoRollback     *bool             `json:"auto_rollback,omitempty"`
	DeployTimeoutSec int               `json:"deploy_timeout_sec,omitempty"`
	Image            string            `json:"image,omitempty"`
	Cluster          string            `json:"cluster"`
	Namespace        string            `json:"namespace"`
	Strategy         cd.Strategy       `json:"strategy"`
	Replicas         int32             `json:"replicas"`
	RequireApprove   bool              `json:"require_approve"`
	Manifest         cd.ManifestConfig `json:"manifest"`
}

type CreateEnvRequest struct {
	Code           string            `json:"code"`
	Name           string            `json:"name"`
	Cluster        string            `json:"cluster"`
	Namespace      string            `json:"namespace"`
	Strategy       cd.Strategy       `json:"strategy"`
	Replicas       int32             `json:"replicas"`
	RequireApprove bool              `json:"require_approve"`
	Manifest       cd.ManifestConfig `json:"manifest"`
}

type YAMLPreviewResponse struct {
	RenderedYAML    string              `json:"rendered_yaml"`
	LiveYAML        string              `json:"live_yaml"`
	Diff            cd.YAMLDiffSummary  `json:"diff"`
	SemanticChanges []cd.SemanticChange `json:"semantic_changes"`
}

type ValidatedStep struct {
	Commands  []string          `json:"commands,omitempty"`
	Key       string            `json:"key"`
	Name      string            `json:"name"`
	Type      dag.StepType      `json:"type"`
	DependsOn []string          `json:"depends_on"`
	Config    map[string]string `json:"config,omitempty"`
	Layer     int               `json:"layer"`
}

type PipelineValidationResult struct {
	Valid        bool            `json:"valid"`
	Error        string          `json:"error,omitempty"`
	Steps        []ValidatedStep `json:"steps,omitempty"`
	PipelineYAML string          `json:"pipeline_yaml"`
}

type LogRecord struct {
	Seq       int       `json:"seq"`
	Level     string    `json:"level"`
	Message   string    `json:"message"`
	Timestamp time.Time `json:"timestamp"`
}

type Artifact struct {
	ExecutionMode string `json:"execution_mode,omitempty"`
	BuildContext  string `json:"build_context,omitempty"`

	ID        int64     `json:"id"`
	AppCode   string    `json:"app_code"`
	RunID     int64     `json:"run_id"`
	Tag       string    `json:"tag"`
	FullImage string    `json:"full_image"`
	Digest    string    `json:"digest"`
	Branch    string    `json:"branch"`
	Commit    string    `json:"commit"`
	CreatedAt time.Time `json:"created_at"`
}

type ReleaseRecord struct {
	CanaryPreviewService string    `json:"canary_preview_service,omitempty"`
	CanaryChangedAt      time.Time `json:"canary_changed_at,omitempty"`
	CanaryState          string    `json:"canary_state,omitempty"`
	CanaryWeight         int       `json:"canary_weight"`
	CanarySteps          []int     `json:"canary_steps,omitempty"`
	CanaryMode           string    `json:"canary_mode,omitempty"`
	CanaryImage          string    `json:"canary_image,omitempty"`
	StableImage          string    `json:"stable_image,omitempty"`
	AutoRollback         *bool     `json:"auto_rollback,omitempty"`
	DiagnosticSummary    string    `json:"diagnostic_summary,omitempty"`
	CanaryLogs           string    `json:"canary_logs,omitempty"`
	CanaryTarget         int       `json:"canary_target_weight,omitempty"`
	CanaryActor          string    `json:"canary_actor,omitempty"`
	BlueGreenState       string    `json:"bluegreen_state,omitempty"`
	PreviewColor         string    `json:"preview_color,omitempty"`
	PreviewService       string    `json:"preview_service,omitempty"`
	PreviewImage         string    `json:"preview_image,omitempty"`
	PreviousColor        string    `json:"previous_color,omitempty"`
	BlueGreenActor       string    `json:"bluegreen_actor,omitempty"`
	BlueGreenChangedAt   time.Time `json:"bluegreen_changed_at,omitempty"`
	ArtifactID           int64     `json:"artifact_id,omitempty"`
	ImageDigest          string    `json:"image_digest,omitempty"`
	Cluster              string    `json:"cluster,omitempty"`
	Namespace            string    `json:"namespace,omitempty"`

	ExecutionMode string      `json:"execution_mode,omitempty"`
	ID            int64       `json:"id"`
	AppCode       string      `json:"app_code"`
	Environment   string      `json:"environment"`
	Strategy      cd.Strategy `json:"strategy"`
	Action        string      `json:"action"` // deploy / rollback
	Image         string      `json:"image"`
	PreviousImage string      `json:"previous_image"`
	ActiveColor   string      `json:"active_color"`
	Status        string      `json:"status"`
	RenderedYAML  string      `json:"rendered_yaml"`
	CreatedAt     time.Time   `json:"created_at"`
}

type PipelineRun struct {
	Error            string `json:"error,omitempty"`
	plan             []dag.StepDef
	image            string
	bindings         map[string][32]byte
	signers          map[string][]int64
	workflowApproved map[string]int64
	ID               int64           `json:"id"`
	RunNumber     int             `json:"run_number"`
	AppCode       string          `json:"app_code"`
	Branch        string          `json:"branch"`
	Commit        string          `json:"commit"`
	Initiator     string          `json:"initiator"`
	ExecutionMode string          `json:"execution_mode"` // "mock" or "k8s_live"
	Strategy      cd.Strategy     `json:"strategy"`
	Status        string          `json:"status"` // running / waiting_approval / succeeded / failed / canceled / rejected
	Steps         []dag.StepState `json:"steps"`
	Artifact      *Artifact       `json:"artifact,omitempty"`
	RenderedYAML  string          `json:"rendered_yaml,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
	FinishedAt    *time.Time      `json:"finished_at,omitempty"`
	stepLogs      map[string][]LogRecord
	engine        *dag.Engine
}

type KubeDockService struct {
	canaryStarts map[int64]canaryStart
	policies     []ApprovalPolicyRule
	lastPolicyID int64
	changes      db.ChangeStore

	auth              authState
	secretKey         [32]byte
	deliveryKeys      []deliveryKey
	nextDeliveryID    int64
	mu                sync.RWMutex
	ciRunner          ci.StepRunner
	k8sCIRunner       ci.StepRunner
	cdDeployer        cd.Deployer
	k8sDeployer       *cd.K8sDeployer
	k8sVersion        string
	k8sNodeCount      int
	regProvider       registry.Provider
	registrySecrets   map[int64]string
	notifier          notify.Notifier
	notifySecrets     map[int64]string
	store             db.Store
	pendingSnapshot   []byte
	snapshotWriter    sync.Mutex
	savingSnapshot    bool
	activeLanes       map[string]bool
	postgresDSNMasked string
	hub               *realtime.Hub
	apps              map[string]*AppSummary
	runs              map[int64]*PipelineRun
	artifacts         []Artifact
	releases          []ReleaseRecord
	clusters          []ClusterConfig
	clusterSecrets    map[int64]string
	clusterDeployers  map[int64]*cd.K8sDeployer
	clusterMetrics    map[int64][]ClusterMetricPoint
	execTickets       map[string]ClusterExecTicket
	registries        []RegistryConfig
	gitCreds          []GitCredential
	gitSecrets        map[int64]gitSecret
	notifications     []NotificationChannel
	projects          []Project
	teams             []Team
	members           []TeamMember
	roles             []RoleDefinition
	clusterGrants     []ClusterNamespaceGrant
	lastGrantID       int64
	envCatalog        []EnvironmentTemplate
	swimlanes         []Swimlane
	freeze            FreezeWindowState
	demoApprovals     []ApprovalItem
	runApprovals      map[string][]string // "run:<id>:<stepKey>" -> approvedBy names
	auditLogs         []AuditLog
	webhookSecrets    map[string]string
	webhookDeliveries []WebhookDelivery
	activeEnv         map[string]bool // app:env lock
	nextAppID         int64
	nextRunID         int64
	nextArtID         int64
	nextRelID         int64
	nextClusterID     int64
	nextRegistryID    int64
	nextGitID         int64
	nextNotifyID      int64
	nextProjectID     int64
	nextMemberID      int64
	nextAuditID       int64
	nextLaneID        int64
}

func NewKubeDockService(ciRunner ci.StepRunner, cdDeployer cd.Deployer, hub *realtime.Hub) *KubeDockService {
	svc := &KubeDockService{
		auth:           newAuthState(),
		clusterSecrets: make(map[int64]string), clusterDeployers: make(map[int64]*cd.K8sDeployer), clusterMetrics: make(map[int64][]ClusterMetricPoint), execTickets: make(map[string]ClusterExecTicket),
		nextDeliveryID:  1,
		ciRunner:        ciRunner,
		cdDeployer:      cdDeployer,
		regProvider:     registry.NewOCIProvider(),
		registrySecrets: make(map[int64]string),
		notifier:        notify.NewWebhookNotifier(nil),
		notifySecrets:   make(map[int64]string),
		hub:             hub,
		apps:            make(map[string]*AppSummary),
		webhookSecrets:  make(map[string]string),
		runs:            make(map[int64]*PipelineRun),
		runApprovals:    make(map[string][]string),
		activeEnv:       make(map[string]bool),
		activeLanes:     make(map[string]bool),
		nextAppID:       1,
		nextRunID:       1,
		nextArtID:       1,
		nextRelID:       1,
	}
	svc.secretKey = encryptionKey(svc.auth.demo)
	svc.seedTeamsData()
	svc.seedGovernanceData()
	svc.roles = builtinRoles()
	svc.policies = defaultPolicies()
	svc.lastPolicyID = 4
	svc.changes = db.NewMemoryChangeStore()
	svc.seedEnvCatalogAndSwimlanes()
	svc.seedDemoData()
	svc.seedPlatformResources()
	svc.registerBuiltinWorkflowCallbacks()
	return svc
}

func defaultPipelineSteps(preset string) []dag.StepDef {
	if preset == "fast" {
		return []dag.StepDef{
			{Key: "clone", Name: "拉取代码 (Git Clone)", Type: dag.StepTypeContainer},
			{Key: "kaniko-build", Name: "构建推送镜像 (Kaniko)", Type: dag.StepTypeKanikoBuild, DependsOn: []string{"clone"}},
			{Key: "deploy-dev", Name: "发布开发环境 (Dev)", Type: dag.StepTypeK8sDeploy, DependsOn: []string{"kaniko-build"}, Config: map[string]string{"env": "dev"}},
		}
	}
	return []dag.StepDef{
		{Key: "clone", Name: "拉取代码 (Git Clone)", Type: dag.StepTypeContainer},
		{Key: "unit-test", Name: "单元测试 (Unit Test)", Type: dag.StepTypeContainer, DependsOn: []string{"clone"}},
		{Key: "lint", Name: "代码检查 (Lint)", Type: dag.StepTypeContainer, DependsOn: []string{"clone"}},
		{Key: "kaniko-build", Name: "构建推送镜像 (Kaniko)", Type: dag.StepTypeKanikoBuild, DependsOn: []string{"unit-test", "lint"}},
		{Key: "deploy-dev", Name: "发布开发环境 (Dev)", Type: dag.StepTypeK8sDeploy, DependsOn: []string{"kaniko-build"}, Config: map[string]string{"env": "dev"}},
		{Key: "approve-prod", Name: "生产环境审批", Type: dag.StepTypeApproval, DependsOn: []string{"deploy-dev"}},
		{Key: "deploy-prod", Name: "发布生产环境 (Prod)", Type: dag.StepTypeK8sDeploy, DependsOn: []string{"approve-prod"}, Config: map[string]string{"env": "prod"}},
	}
}

func (s *KubeDockService) seedDemoData() {
	steps := defaultPipelineSteps("standard")
	steps[1].Name = "单元测试 (Go Test)"

	devManifest := cd.ManifestConfig{
		Port:          8080,
		CPURequest:    "250m",
		CPULimit:      "500m",
		MemoryRequest: "256Mi",
		MemoryLimit:   "512Mi",
		HealthPath:    "/healthz",
		EnvVars: []cd.EnvVarSpec{
			{Key: "APP_ENV", Value: "dev", IsSecret: false},
			{Key: "LOG_LEVEL", Value: "debug", IsSecret: false},
		},
		EnableIngress: true,
		IngressHost:   "order-api.dev.local",
		IngressTLS:    false,
		CanaryWeight:  10,
	}
	prodManifest := cd.ManifestConfig{
		Port:          8080,
		CPURequest:    "500m",
		CPULimit:      "1000m",
		MemoryRequest: "512Mi",
		MemoryLimit:   "1Gi",
		HealthPath:    "/healthz",
		EnvVars: []cd.EnvVarSpec{
			{Key: "APP_ENV", Value: "production", IsSecret: false},
			{Key: "LOG_LEVEL", Value: "info", IsSecret: false},
			{Key: "DB_DSN", Value: "", IsSecret: true},
		},
		EnableIngress: true,
		IngressHost:   "order-api.acme.dev",
		IngressTLS:    true,
		CanaryWeight:  10,
	}

	devLiveYAML := cd.RenderDeploymentYAML(cd.DeploySpec{
		ReleaseID:    0,
		AppCode:      "order-api",
		Namespace:    "dev-trade",
		WorkloadName: "order-api",
		Image:        "ghcr.io/acme/order-api:v1.4.0",
		Strategy:     cd.StrategyRolling,
		Replicas:     2,
		Manifest:     devManifest,
	}, "blue")

	prodLiveYAML := cd.RenderDeploymentYAML(cd.DeploySpec{
		ReleaseID:    s.nextRelID,
		AppCode:      "order-api",
		Namespace:    "prod-trade",
		WorkloadName: "order-api",
		Image:        "ghcr.io/acme/order-api:v1.4.0",
		Strategy:     cd.StrategyBlueGreen,
		Replicas:     4,
		Manifest:     prodManifest,
	}, "blue")

	appID := s.nextAppID
	s.nextAppID++
	s.apps["order-api"] = &AppSummary{
		ID:            appID,
		Code:          "order-api",
		Name:          "订单核心服务",
		ProjectCode:   "trade-center",
		ProjectName:   "交易中心",
		PrimaryTeamID: "team-trade",
		CollabTeamIDs: []string{"team-pay"},
		PrimaryOwner:  "李敏",
		BackupOwner:   "张伟",
		Tier:          "P0",
		Owners:        []string{"李敏", "张伟"},
		ApprovalPolicy: ApprovalPolicy{
			Mode:              "any",
			ForbidSelfApprove: true,
			Approvers:         []string{"张伟", "李敏"},
			TimeoutHours:      24,
		},
		RepoURL:         "https://github.com/acme/order-api.git",
		DefaultBranch:   "main",
		ImageRepository: "ghcr.io/acme/order-api",
		RegistryType:    "ghcr (OCI V2)",
		Dockerfile: template.DockerfileConfig{
			Mode:           "template",
			DockerfilePath: "./Dockerfile",
			Stack:          template.StackGo,
			RuntimeVersion: "1.24",
			Port:           8080,
			BuildCommand:   "CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags=\"-s -w\" -o /out/server ./cmd/server",
			StartCommand:   "/app/server",
			WorkDir:        "/src",
		},
		PipelineSteps: steps,
		PipelineYAML:  template.RenderPipelineYAML("order-api", steps),
		Environments: []EnvState{
			{
				Code:           "dev",
				Name:           "开发环境",
				Cluster:        "k8s-dev-cluster",
				Namespace:      "dev-trade",
				Strategy:       cd.StrategyRolling,
				ActiveColor:    "blue",
				CurrentImage:   "ghcr.io/acme/order-api:v1.4.0",
				Replicas:       2,
				RequireApprove: false,
				Manifest:       devManifest,
				LiveYAML:       devLiveYAML,
			},
			{
				Code:           "prod",
				Name:           "生产环境",
				Cluster:        "k8s-prod-cluster",
				Namespace:      "prod-trade",
				Strategy:       cd.StrategyBlueGreen,
				ActiveColor:    "blue",
				CurrentImage:   "ghcr.io/acme/order-api:v1.4.0",
				Replicas:       4,
				RequireApprove: true,
				Manifest:       prodManifest,
				LiveYAML:       prodLiveYAML,
			},
		},
	}

	baseArt := Artifact{ExecutionMode: "mock", BuildContext: "mock",
		ID:        s.nextArtID,
		AppCode:   "order-api",
		RunID:     0,
		Tag:       "v1.4.0",
		FullImage: "ghcr.io/acme/order-api:v1.4.0",
		Digest:    "sha256:4a1f9c88e0b27c61e5a1d9b34410f3c2",
		Branch:    "main",
		Commit:    "8c1a3f2",
		CreatedAt: time.Now().Add(-2 * time.Hour),
	}
	s.nextArtID++
	s.artifacts = append(s.artifacts, baseArt)

	s.releases = append(s.releases, ReleaseRecord{ExecutionMode: "mock",
		ID:            s.nextRelID,
		AppCode:       "order-api",
		Environment:   "prod",
		Strategy:      cd.StrategyBlueGreen,
		Action:        "deploy",
		Image:         baseArt.FullImage,
		PreviousImage: "ghcr.io/acme/order-api:v1.3.9",
		ActiveColor:   "blue",
		Status:        "succeeded",
		RenderedYAML:  prodLiveYAML,
		CreatedAt:     time.Now().Add(-2 * time.Hour),
	})
	s.nextRelID++

	// Seed a second realistic frontend app so the /apps overview grid immediately shines
	portalSteps := defaultPipelineSteps("standard")
	portalSteps[1].Name = "前端单测 (Vitest)"
	portalDevManifest := cd.ManifestConfig{
		Port:          3000,
		CPURequest:    "250m",
		CPULimit:      "500m",
		MemoryRequest: "256Mi",
		MemoryLimit:   "512Mi",
		HealthPath:    "/api/health",
		EnvVars:       []cd.EnvVarSpec{{Key: "NODE_ENV", Value: "development"}},
		EnableIngress: true,
		IngressHost:   "portal.dev.local",
		CanaryWeight:  10,
	}
	portalProdManifest := cd.ManifestConfig{
		Port:          3000,
		CPURequest:    "500m",
		CPULimit:      "1000m",
		MemoryRequest: "512Mi",
		MemoryLimit:   "1Gi",
		HealthPath:    "/api/health",
		EnvVars:       []cd.EnvVarSpec{{Key: "NODE_ENV", Value: "production"}},
		EnableIngress: true,
		IngressHost:   "portal.acme.dev",
		IngressTLS:    true,
		CanaryWeight:  15,
	}
	portalDevYAML := cd.RenderDeploymentYAML(cd.DeploySpec{
		AppCode:      "web-portal",
		Namespace:    "dev-web",
		WorkloadName: "web-portal",
		Image:        "harbor.internal/apps/web-portal:v2.1.0",
		Strategy:     cd.StrategyRolling,
		Replicas:     2,
		Manifest:     portalDevManifest,
	}, "blue")
	portalProdYAML := cd.RenderDeploymentYAML(cd.DeploySpec{
		ReleaseID:    s.nextRelID,
		AppCode:      "web-portal",
		Namespace:    "prod-web",
		WorkloadName: "web-portal",
		Image:        "harbor.internal/apps/web-portal:v2.1.0",
		Strategy:     cd.StrategyCanary,
		Replicas:     3,
		Manifest:     portalProdManifest,
	}, "blue")

	portalID := s.nextAppID
	s.nextAppID++
	s.apps["web-portal"] = &AppSummary{
		ID:            portalID,
		Code:          "web-portal",
		Name:          "商城前端门户",
		ProjectCode:   "growth-web",
		ProjectName:   "用户与增长",
		PrimaryTeamID: "team-growth",
		CollabTeamIDs: []string{"team-trade"},
		PrimaryOwner:  "王芳",
		BackupOwner:   "张伟",
		Tier:          "P1",
		Owners:        []string{"王芳", "张伟"},
		ApprovalPolicy: ApprovalPolicy{
			Mode:              "any",
			ForbidSelfApprove: false,
			Approvers:         []string{"王芳", "张伟"},
			TimeoutHours:      24,
		},
		RepoURL:         "https://github.com/acme/web-portal.git",
		DefaultBranch:   "main",
		ImageRepository: "harbor.internal/apps/web-portal",
		RegistryType:    "harbor (OCI V2)",
		Dockerfile: template.DockerfileConfig{
			Mode:           "template",
			DockerfilePath: "./Dockerfile",
			Stack:          template.StackNextJS,
			RuntimeVersion: "22",
			Port:           3000,
			BuildCommand:   "pnpm build",
			StartCommand:   "node server.js",
			WorkDir:        "/app",
		},
		PipelineSteps: portalSteps,
		PipelineYAML:  template.RenderPipelineYAML("web-portal", portalSteps),
		Environments: []EnvState{
			{
				Code:           "dev",
				Name:           "开发环境",
				Cluster:        "k8s-dev-cluster",
				Namespace:      "dev-web",
				Strategy:       cd.StrategyRolling,
				ActiveColor:    "blue",
				CurrentImage:   "harbor.internal/apps/web-portal:v2.1.0",
				Replicas:       2,
				RequireApprove: false,
				Manifest:       portalDevManifest,
				LiveYAML:       portalDevYAML,
			},
			{
				Code:           "prod",
				Name:           "生产环境",
				Cluster:        "k8s-prod-cluster",
				Namespace:      "prod-web",
				Strategy:       cd.StrategyCanary,
				ActiveColor:    "blue",
				CurrentImage:   "harbor.internal/apps/web-portal:v2.1.0",
				Replicas:       3,
				RequireApprove: true,
				Manifest:       portalProdManifest,
				LiveYAML:       portalProdYAML,
			},
		},
	}

	portalArt := Artifact{ExecutionMode: "mock", BuildContext: "mock",
		ID:        s.nextArtID,
		AppCode:   "web-portal",
		RunID:     0,
		Tag:       "v2.1.0",
		FullImage: "harbor.internal/apps/web-portal:v2.1.0",
		Digest:    "sha256:7d3b91f2e0c451aa80c3921bb470d1e9",
		Branch:    "main",
		Commit:    "3f9e2b1",
		CreatedAt: time.Now().Add(-4 * time.Hour),
	}
	s.nextArtID++
	s.artifacts = append(s.artifacts, portalArt)

	s.releases = append(s.releases, ReleaseRecord{ExecutionMode: "mock",
		ID:            s.nextRelID,
		AppCode:       "web-portal",
		Environment:   "prod",
		Strategy:      cd.StrategyCanary,
		Action:        "deploy",
		Image:         portalArt.FullImage,
		PreviousImage: "harbor.internal/apps/web-portal:v2.0.8",
		ActiveColor:   "blue",
		Status:        "succeeded",
		RenderedYAML:  portalProdYAML,
		CreatedAt:     time.Now().Add(-4 * time.Hour),
	})
	s.nextRelID++

	// Seed a 3rd P0 Java service in payment-core project
	paySteps := defaultPipelineSteps("standard")
	paySteps[1].Name = "单元测试 (Maven Test)"
	payProdManifest := cd.ManifestConfig{
		Port:          8080,
		CPURequest:    "1000m",
		CPULimit:      "2000m",
		MemoryRequest: "1Gi",
		MemoryLimit:   "2Gi",
		HealthPath:    "/actuator/health",
		EnvVars: []cd.EnvVarSpec{
			{Key: "SPRING_PROFILES_ACTIVE", Value: "prod"},
			{Key: "PAY_SIGN_KEY", Value: "", IsSecret: true},
		},
		EnableIngress: true,
		IngressHost:   "pay.acme.dev",
		IngressTLS:    true,
		CanaryWeight:  10,
	}
	payDevManifest := cd.DefaultManifestConfig()
	payDevManifest.HealthPath = "/actuator/health"
	payDevYAML := cd.RenderDeploymentYAML(cd.DeploySpec{
		AppCode:      "pay-gateway",
		Namespace:    "dev-pay",
		WorkloadName: "pay-gateway",
		Image:        "ghcr.io/acme/pay-gateway:v3.1.9",
		Strategy:     cd.StrategyRolling,
		Replicas:     2,
		Manifest:     payDevManifest,
	}, "blue")
	payProdYAML := cd.RenderDeploymentYAML(cd.DeploySpec{
		AppCode:      "pay-gateway",
		Namespace:    "prod-pay",
		WorkloadName: "pay-gateway",
		Image:        "ghcr.io/acme/pay-gateway:v3.1.9",
		Strategy:     cd.StrategyBlueGreen,
		Replicas:     6,
		Manifest:     payProdManifest,
	}, "blue")
	payID := s.nextAppID
	s.nextAppID++
	s.apps["pay-gateway"] = &AppSummary{
		ID:            payID,
		Code:          "pay-gateway",
		Name:          "支付网关服务",
		ProjectCode:   "payment-core",
		ProjectName:   "支付清算",
		PrimaryTeamID: "team-pay",
		CollabTeamIDs: []string{"team-trade"},
		PrimaryOwner:  "陈浩",
		BackupOwner:   "张伟",
		Tier:          "P0",
		Owners:        []string{"陈浩", "张伟"},
		ApprovalPolicy: ApprovalPolicy{
			Mode:              "all",
			ForbidSelfApprove: true,
			Approvers:         []string{"张伟", "陈浩"},
			TimeoutHours:      24,
		},
		RepoURL:         "https://github.com/acme/pay-gateway.git",
		DefaultBranch:   "main",
		ImageRepository: "ghcr.io/acme/pay-gateway",
		RegistryType:    "ghcr (OCI V2)",
		Dockerfile: template.DockerfileConfig{
			Mode:           "template",
			DockerfilePath: "./Dockerfile",
			Stack:          template.StackJava,
			RuntimeVersion: "21",
			Port:           8080,
			BuildCommand:   "mvn -B -DskipTests package",
			StartCommand:   "java -XX:+UseContainerSupport -XX:MaxRAMPercentage=75.0 -jar /app/app.jar",
			WorkDir:        "/workspace",
		},
		PipelineSteps: paySteps,
		PipelineYAML:  template.RenderPipelineYAML("pay-gateway", paySteps),
		Environments: []EnvState{
			{
				Code:           "dev",
				Name:           "开发环境",
				Cluster:        "k8s-dev-cluster",
				Namespace:      "dev-pay",
				Strategy:       cd.StrategyRolling,
				ActiveColor:    "blue",
				CurrentImage:   "ghcr.io/acme/pay-gateway:v3.2.0-rc1",
				Replicas:       2,
				RequireApprove: false,
				Manifest:       payDevManifest,
				LiveYAML:       payDevYAML,
			},
			{
				Code:           "prod",
				Name:           "生产环境",
				Cluster:        "k8s-prod-cluster",
				Namespace:      "prod-pay",
				Strategy:       cd.StrategyBlueGreen,
				ActiveColor:    "blue",
				CurrentImage:   "ghcr.io/acme/pay-gateway:v3.1.9",
				Replicas:       6,
				RequireApprove: true,
				Manifest:       payProdManifest,
				LiveYAML:       payProdYAML,
			},
		},
	}
}

func (s *KubeDockService) ListApps() []AppSummary {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]AppSummary, 0, len(s.apps))
	for _, a := range s.apps {
		cp := cloneApp(a)
		s.hydrateAppOwnershipLocked(&cp)
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *KubeDockService) CreateApp(req CreateAppRequest, actor string) (*AppSummary, error) {
	code := strings.ToLower(strings.TrimSpace(req.Code))
	if !validAppCodeRe.MatchString(code) {
		return nil, errors.New("应用英文标识必须以小写字母开头，仅含小写字母、数字和中划线（长度 2-41）")
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, errors.New("应用名称不能为空")
	}

	repoURL := ci.SanitizeRepository(req.RepoURL)
	if strings.TrimSpace(req.RepoURL) != "" && repoIdentity(repoURL) == "" {
		return nil, errors.New("无效的 Git 仓库地址")
	}
	if repoURL == "" {
		repoURL = fmt.Sprintf("https://github.com/acme/%s.git", code)
	}
	branch := strings.TrimSpace(req.DefaultBranch)
	if branch == "" {
		branch = "main"
	}
	registryType := strings.TrimSpace(req.RegistryType)
	if registryType == "" {
		registryType = "ghcr (OCI V2)"
	}
	imageRepo := strings.TrimSpace(req.ImageRepository)
	if imageRepo == "" {
		imageRepo = fmt.Sprintf("ghcr.io/acme/%s", code)
	}

	dfCfg := req.Dockerfile
	if dfCfg.Mode == "" {
		dfCfg.Mode = "template"
	}
	if dfCfg.DockerfilePath == "" {
		dfCfg.DockerfilePath = "./Dockerfile"
	}
	if dfCfg.Mode == "template" {
		if dfCfg.Stack == "" {
			dfCfg.Stack = template.StackGo
		}
		if _, err := template.RenderDockerfile(dfCfg); err != nil {
			return nil, err
		}
	}

	steps := req.PipelineSteps
	if len(steps) == 0 {
		steps = defaultPipelineSteps(req.PipelinePreset)
	}
	if err := validateStepTypes(steps); err != nil {
		return nil, err
	}
	if err := dag.Validate(steps); err != nil {
		return nil, fmt.Errorf("流水线 DAG 校验失败: %w", err)
	}

	devStrategy := req.DevStrategy
	if devStrategy == "" {
		devStrategy = cd.StrategyRolling
	}
	if !isValidStrategy(devStrategy) {
		return nil, fmt.Errorf("不支持的开发环境发布策略: %s", devStrategy)
	}
	prodStrategy := req.ProdStrategy
	if prodStrategy == "" {
		prodStrategy = cd.StrategyBlueGreen
	}
	if !isValidStrategy(prodStrategy) {
		return nil, fmt.Errorf("不支持的生产环境发布策略: %s", prodStrategy)
	}

	devReplicas := req.DevReplicas
	if devReplicas <= 0 {
		devReplicas = 1
	}
	if devReplicas > 50 {
		return nil, errors.New("开发环境副本数不能超过 50")
	}
	prodReplicas := req.ProdReplicas
	if prodReplicas <= 0 {
		prodReplicas = 2
	}
	if prodReplicas > 50 {
		return nil, errors.New("生产环境副本数不能超过 50")
	}

	port := req.ContainerPort
	if port <= 0 {
		if dfCfg.Port > 0 {
			port = int32(dfCfg.Port)
		} else {
			port = 8080
		}
	}
	if port > 65535 {
		return nil, errors.New("容器端口必须在 1 ~ 65535 之间")
	}
	healthPath := strings.TrimSpace(req.HealthPath)
	if healthPath == "" {
		healthPath = "/healthz"
	}

	cpuReq := strings.TrimSpace(req.CPURequest)
	if cpuReq == "" {
		cpuReq = "500m"
	}
	cpuLim := strings.TrimSpace(req.CPULimit)
	if cpuLim == "" {
		cpuLim = "1000m"
	}
	memReq := strings.TrimSpace(req.MemoryRequest)
	if memReq == "" {
		memReq = "512Mi"
	}
	memLim := strings.TrimSpace(req.MemoryLimit)
	if memLim == "" {
		memLim = "1Gi"
	}

	devManifest := cd.DefaultManifestConfig()
	devManifest.Port = port
	devManifest.HealthPath = healthPath
	devManifest.CPURequest = cpuReq
	devManifest.CPULimit = cpuLim
	devManifest.MemoryRequest = memReq
	devManifest.MemoryLimit = memLim
	devManifest.EnvVars = []cd.EnvVarSpec{{Key: "APP_ENV", Value: "dev"}}
	if req.EnableIngress && strings.TrimSpace(req.IngressHost) != "" {
		devManifest.EnableIngress = true
		devManifest.IngressHost = "dev-" + strings.TrimSpace(req.IngressHost)
	}

	prodManifest := cd.DefaultManifestConfig()
	prodManifest.Port = port
	prodManifest.HealthPath = healthPath
	prodManifest.CPURequest = cpuReq
	prodManifest.CPULimit = cpuLim
	prodManifest.MemoryRequest = memReq
	prodManifest.MemoryLimit = memLim
	prodManifest.EnableIngress = req.EnableIngress
	prodManifest.IngressHost = strings.TrimSpace(req.IngressHost)
	prodManifest.IngressTLS = req.IngressTLS
	prodManifest.EnvVars = []cd.EnvVarSpec{{Key: "APP_ENV", Value: "production"}}

	initImage := fmt.Sprintf("%s:v0.1.0", imageRepo)
	devYAML := cd.RenderDeploymentYAML(cd.DeploySpec{
		AppCode:      code,
		Namespace:    "dev-default",
		WorkloadName: code,
		Image:        initImage,
		Strategy:     devStrategy,
		Replicas:     devReplicas,
		Manifest:     devManifest,
	}, "blue")
	prodYAML := cd.RenderDeploymentYAML(cd.DeploySpec{
		AppCode:      code,
		Namespace:    "prod-default",
		WorkloadName: code,
		Image:        initImage,
		Strategy:     prodStrategy,
		Replicas:     prodReplicas,
		Manifest:     prodManifest,
	}, "blue")

	s.mu.Lock()
	defer s.mu.Unlock()
	if req.BuildClusterID != 0 {
		if err := s.validateBuildClusterLocked(req.BuildClusterID, actor); err != nil {
			return nil, err
		}
	}

	if _, exists := s.apps[code]; exists {
		return nil, fmt.Errorf("应用标识 %q 已存在", code)
	}

	projectCode := strings.TrimSpace(req.ProjectCode)
	if projectCode == "" {
		projectCode = "trade-center"
	}
	member, ok := s.activeMemberLocked(actor)
	canCreate := s.hasPermissionLocked(actor, PermAppCreate) && inProject(member, projectCode)
	if !ok || !canCreate {
		return nil, errors.New("权限不足，不能在该项目创建应用")
	}
	if req.RegistryID != 0 && !s.hasPermissionLocked(actor, "registry:manage") {
		return nil, errors.New("权限不足，不能绑定镜像仓库")
	}
	if err := s.validateRegistryBindingLocked(req.RegistryID, imageRepo); err != nil {
		return nil, err
	}

	projectName := projectCode
	for _, p := range s.projects {
		if p.Code == projectCode {
			projectName = p.Name
			break
		}
	}
	tier := strings.ToUpper(strings.TrimSpace(req.Tier))
	if tier != "P0" && tier != "P1" && tier != "P2" {
		tier = "P1"
	}
	primaryTeamID := strings.TrimSpace(req.PrimaryTeamID)
	if primaryTeamID == "" {
		primaryTeamID = "team-trade"
	}
	collabTeamIDs := make([]string, 0, len(req.CollabTeamIDs))
	seenCollab := map[string]bool{primaryTeamID: true}
	for _, cid := range req.CollabTeamIDs {
		cid = strings.TrimSpace(cid)
		if cid != "" && !seenCollab[cid] {
			seenCollab[cid] = true
			collabTeamIDs = append(collabTeamIDs, cid)
		}
	}
	primaryOwner := strings.TrimSpace(req.PrimaryOwner)
	backupOwner := strings.TrimSpace(req.BackupOwner)
	owners := req.Owners
	if primaryOwner == "" && len(owners) > 0 {
		primaryOwner = owners[0]
		if len(owners) > 1 && backupOwner == "" {
			backupOwner = owners[1]
		}
	}
	if primaryOwner == "" {
		primaryOwner = "张伟"
	}
	owners = buildOwnersSlice(primaryOwner, backupOwner)
	policyMode := "any"
	forbidSelf := false
	if tier == "P0" {
		policyMode = "all"
		forbidSelf = true
	}

	// Build app environments from SRE global catalog according to developer's checked EnabledEnvs
	selectedCodes := req.EnabledEnvs
	if len(selectedCodes) == 0 {
		selectedCodes = []string{"dev", "prod"}
	}
	envStates := make([]EnvState, 0, len(selectedCodes))
	seenEnv := make(map[string]bool)
	for _, envCode := range selectedCodes {
		if seenEnv[envCode] {
			continue
		}
		seenEnv[envCode] = true
		var tpl *EnvironmentTemplate
		for i := range s.envCatalog {
			if s.envCatalog[i].Code == envCode {
				tpl = &s.envCatalog[i]
				break
			}
		}
		if tpl == nil {
			continue
		}
		ns := resolveNamespaceFromPattern(tpl.NamespacePattern, projectCode, tpl.Code)
		st := tpl.DefaultStrategy
		reps := devReplicas
		m := devManifest
		if tpl.Code == "prod" {
			st = prodStrategy
			reps = prodReplicas
			m = prodManifest
		} else if tpl.Code == "dev" {
			st = devStrategy
		} else {
			m = devManifest
			m.EnvVars = []cd.EnvVarSpec{{Key: "APP_ENV", Value: tpl.Code}}
			if tpl.Code == "staging" {
				reps = prodReplicas
			}
		}

		// Apply explicit per-environment overrides when provided by the wizard/API
		if cfg, hasCfg := req.EnvConfigs[tpl.Code]; hasCfg {
			if cfg.Strategy != "" {
				if !isValidStrategy(cfg.Strategy) {
					return nil, fmt.Errorf("环境 %s 不支持的发布策略: %s", tpl.Code, cfg.Strategy)
				}
				st = cfg.Strategy
			}
			if cfg.Replicas > 0 {
				reps = cfg.Replicas
			}
			if tpl.MaxReplicas > 0 && reps > tpl.MaxReplicas {
				return nil, fmt.Errorf("环境「%s (%s)」副本数 %d 超过运维上限 %d", tpl.Name, tpl.Code, reps, tpl.MaxReplicas)
			}
			if strings.TrimSpace(cfg.CPURequest) != "" {
				m.CPURequest = strings.TrimSpace(cfg.CPURequest)
			}
			if strings.TrimSpace(cfg.CPULimit) != "" {
				m.CPULimit = strings.TrimSpace(cfg.CPULimit)
			}
			if strings.TrimSpace(cfg.MemoryRequest) != "" {
				m.MemoryRequest = strings.TrimSpace(cfg.MemoryRequest)
			}
			if strings.TrimSpace(cfg.MemoryLimit) != "" {
				m.MemoryLimit = strings.TrimSpace(cfg.MemoryLimit)
			}
			m.EnableIngress = cfg.EnableIngress
			m.IngressHost = strings.TrimSpace(cfg.IngressHost)
			m.IngressTLS = cfg.IngressTLS
			if tpl.Code == "prod" {
				m.EnvVars = []cd.EnvVarSpec{{Key: "APP_ENV", Value: "production"}}
			} else {
				m.EnvVars = []cd.EnvVarSpec{{Key: "APP_ENV", Value: tpl.Code}}
			}
		}

		rendered := cd.RenderDeploymentYAML(cd.DeploySpec{
			AppCode:      code,
			Environment:  tpl.Code,
			Namespace:    ns,
			WorkloadName: code,
			Image:        initImage,
			Strategy:     st,
			ActiveColor:  "blue",
			Replicas:     reps,
			Manifest:     m,
		}, "blue")
		envStates = append(envStates, EnvState{
			Code:           tpl.Code,
			Name:           tpl.Name,
			Cluster:        tpl.Cluster,
			Namespace:      ns,
			Strategy:       st,
			ActiveColor:    "blue",
			CurrentImage:   initImage,
			Replicas:       reps,
			RequireApprove: tpl.RequireApprove,
			Manifest:       m,
			LiveYAML:       rendered,
		})
	}
	if len(envStates) == 0 {
		envStates = []EnvState{
			{
				Code:           "dev",
				Name:           "开发环境",
				Cluster:        "k8s-dev-cluster",
				Namespace:      resolveNamespaceFromPattern("dev-{project}", projectCode, "dev"),
				Strategy:       devStrategy,
				ActiveColor:    "blue",
				CurrentImage:   initImage,
				Replicas:       devReplicas,
				RequireApprove: false,
				Manifest:       devManifest,
				LiveYAML:       devYAML,
			},
			{
				Code:           "prod",
				Name:           "生产环境",
				Cluster:        "k8s-prod-cluster",
				Namespace:      resolveNamespaceFromPattern("prod-{project}", projectCode, "prod"),
				Strategy:       prodStrategy,
				ActiveColor:    "blue",
				CurrentImage:   initImage,
				Replicas:       prodReplicas,
				RequireApprove: true,
				Manifest:       prodManifest,
				LiveYAML:       prodYAML,
			},
		}
	}

	for i := range envStates {
		envStates[i].Manifest.EnvVars = sanitizeEnvVars(envStates[i].Manifest.EnvVars)
	}
	appID := s.nextAppID
	s.nextAppID++
	app := &AppSummary{
		ID:            appID,
		Code:          code,
		Name:          name,
		ProjectCode:   projectCode,
		ProjectName:   projectName,
		PrimaryTeamID: primaryTeamID,
		CollabTeamIDs: collabTeamIDs,
		PrimaryOwner:  primaryOwner,
		BackupOwner:   backupOwner,
		Tier:          tier,
		Owners:        append([]string(nil), owners...),
		ApprovalPolicy: ApprovalPolicy{
			Mode:              policyMode,
			ForbidSelfApprove: forbidSelf,
			Approvers:         append([]string(nil), owners...),
			TimeoutHours:      24,
		},
		RepoURL:         repoURL,
		GitCredentialID: req.GitCredentialID,
		RegistryID:      req.RegistryID,
		KanikoCache:     req.KanikoCache,
		DefaultBranch:   branch,
		ImageRepository: imageRepo,
		RegistryType:    registryType,
		Dockerfile:      dfCfg,
		BuildClusterID:  req.BuildClusterID,
		PipelineSteps:   cloneSteps(steps),
		PipelineYAML:    renderBuildPipeline(code, steps, req.BuildClusterID),
		Environments:    envStates,
	}
	s.apps[code] = app
	s.recordAuditLocked(member.DisplayName, member.Role, "create_app", "app/"+code, "allowed", fmt.Sprintf("在「%s」(%s) 下创建 %s 应用「%s」（主负责人：%s）", s.teamNameLocked(primaryTeamID), projectName, tier, name, primaryOwner))
	s.persistAsyncLocked()
	cp := cloneApp(app)
	s.hydrateAppOwnershipLocked(&cp)
	return &cp, nil
}

func (s *KubeDockService) UpdateAppDockerfile(appCode string, cfg template.DockerfileConfig) (*AppSummary, error) {
	if cfg.Mode != "repo" && cfg.Mode != "template" {
		return nil, fmt.Errorf("invalid dockerfile mode %q", cfg.Mode)
	}
	if cfg.Mode == "template" {
		if _, err := template.RenderDockerfile(cfg); err != nil {
			return nil, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	app, ok := s.apps[appCode]
	if !ok {
		return nil, fmt.Errorf("app %q not found", appCode)
	}
	app.Dockerfile = cfg
	s.persistAsyncLocked()
	cp := cloneApp(app)
	s.hydrateAppOwnershipLocked(&cp)
	return &cp, nil
}

func (s *KubeDockService) PreviewEnvironmentYAML(appCode, envCode string, req UpdateEnvConfigRequest) (*YAMLPreviewResponse, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	app, ok := s.apps[appCode]
	if !ok {
		return nil, fmt.Errorf("app %q not found", appCode)
	}
	env := findEnv(app, envCode)
	if env == nil {
		return nil, fmt.Errorf("environment %q not found", envCode)
	}

	strategy := req.Strategy
	if strategy == "" {
		strategy = env.Strategy
	}
	if !isValidStrategy(strategy) {
		return nil, fmt.Errorf("unsupported strategy: %s", strategy)
	}
	ns := strings.TrimSpace(req.Namespace)
	if ns == "" {
		ns = env.Namespace
	}
	replicas := req.Replicas
	if replicas <= 0 {
		replicas = env.Replicas
	}
	targetImage := strings.TrimSpace(req.Image)
	if targetImage == "" {
		targetImage = env.CurrentImage
	}
	manifest := req.Manifest
	if reflect.DeepEqual(manifest, cd.ManifestConfig{}) {
		manifest = env.Manifest
	}

	rendered := cd.RenderDeploymentYAML(cd.DeploySpec{
		ReleaseID:    0,
		AppCode:      app.Code,
		Environment:  env.Code,
		Namespace:    ns,
		WorkloadName: app.Code,
		Image:        targetImage,
		Strategy:     strategy,
		ActiveColor:  env.ActiveColor,
		Replicas:     replicas,
		Manifest:     manifest,
	}, env.ActiveColor)

	return &YAMLPreviewResponse{
		RenderedYAML:    rendered,
		LiveYAML:        env.LiveYAML,
		Diff:            cd.ComputeYAMLDiff(env.LiveYAML, rendered),
		SemanticChanges: cd.ComputeSemanticDiff(env.LiveYAML, rendered),
	}, nil
}

func (s *KubeDockService) UpdateEnvironmentConfig(appCode, envCode string, req UpdateEnvConfigRequest, actor string) (*EnvState, error) {
	if req.Strategy != "" && !isValidStrategy(req.Strategy) {
		return nil, fmt.Errorf("unsupported strategy: %s", req.Strategy)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	app, ok := s.apps[appCode]
	if !ok {
		return nil, fmt.Errorf("app %q not found", appCode)
	}
	env := findEnv(app, envCode)
	if env == nil {
		return nil, fmt.Errorf("environment %q not found", envCode)
	}

	if req.DeployTimeoutSec < 0 || req.DeployTimeoutSec > 86400 {
		return nil, errors.New("deploy_timeout_sec 必须在 1 到 86400 秒之间")
	}
	namespace, cluster := strings.TrimSpace(req.Namespace), strings.TrimSpace(req.Cluster)
	changesScope := (namespace != "" && namespace != env.Namespace) || (cluster != "" && cluster != env.Cluster)
	if changesScope && !s.hasPermissionLocked(actor, "cluster:namespace_create") || req.RequireApprove != env.RequireApprove && !s.hasPermissionLocked(actor, "approval_policy:manage") {
		return nil, errors.New("权限不足：不能调整环境绑定或审批要求")
	}
	if reflect.DeepEqual(req.Manifest, cd.ManifestConfig{}) {
		req.Manifest = env.Manifest
	}
	old, next := env.Manifest, req.Manifest
	changes := map[string]bool{
		"resource:scale":              req.Replicas > 0 && req.Replicas != env.Replicas,
		"resource:edit_compute":       old.CPURequest != next.CPURequest || old.CPULimit != next.CPULimit || old.MemoryRequest != next.MemoryRequest || old.MemoryLimit != next.MemoryLimit,
		"resource:edit_env":           !slices.Equal(old.EnvVars, next.EnvVars),
		"resource:ingress_write":      old.EnableIngress != next.EnableIngress || old.IngressHost != next.IngressHost || old.IngressTLS != next.IngressTLS,
		"resource:edit_workload_spec": req.AutoRollback != nil || req.DeployTimeoutSec != 0 || old.Port != next.Port || old.HealthPath != next.HealthPath || old.CanaryWeight != next.CanaryWeight || req.Strategy != "" && req.Strategy != env.Strategy,
	}
	authorized := false
	for code, changed := range changes {
		decision := s.appDecisionLocked(actor, appCode, envCode, code)
		allowed := decision.Decision == Allow
		if changed && !allowed {
			if decision.Decision == Approve {
				switch code {
				case "resource:edit_compute":
					return nil, &ApprovalRequiredError{Kind: "prod_edit_compute", Policy: decision}
				case "resource:edit_env":
					return nil, &ApprovalRequiredError{Kind: "prod_edit_env", Policy: decision}
				}
			}
			return nil, fmt.Errorf("权限不足：无法修改 %s", code)
		}
		authorized = authorized || allowed
	}
	if !authorized {
		return nil, errors.New("权限不足：不能修改该应用环境")
	}
	if s.busyLocked(s.envKeysLocked(appCode + ":" + envCode)) {
		return nil, errors.New("环境正在操作，暂时不能修改配置")
	}
	if cluster != "" {
		env.Cluster = cluster
	}
	if namespace != "" {
		env.Namespace = namespace
	}
	if req.Strategy != "" {
		env.Strategy = req.Strategy
	}
	if req.Replicas > 0 {
		env.Replicas = req.Replicas
	}
	env.RequireApprove = req.RequireApprove
	if req.AutoRollback != nil {
		env.AutoRollback = req.AutoRollback
	}
	if req.DeployTimeoutSec != 0 {
		env.DeployTimeoutSec = req.DeployTimeoutSec
	}
	req.Manifest.EnvVars = sanitizeEnvVars(req.Manifest.EnvVars)
	env.Manifest = req.Manifest
	s.persistAsyncLocked()

	cp := *env
	cp.Manifest.EnvVars = append([]cd.EnvVarSpec(nil), env.Manifest.EnvVars...)
	return &cp, nil
}

func sanitizeEnvVars(vars []cd.EnvVarSpec) []cd.EnvVarSpec {
	clean := make([]cd.EnvVarSpec, 0, len(vars))
	for _, v := range vars {
		v.Key = strings.TrimSpace(v.Key)
		if v.Key == "" {
			continue
		}
		if v.IsSecret {
			v.Value = ""
		}
		clean = append(clean, v)
	}
	return clean
}

func (s *KubeDockService) CreateEnvironment(appCode string, req CreateEnvRequest, actor string) (*EnvState, error) {
	envCode := strings.ToLower(strings.TrimSpace(req.Code))
	if !validAppCodeRe.MatchString(envCode) {
		return nil, errors.New("环境标识须以小写字母开头，仅含小写字母、数字和中划线（长度 2-41）")
	}
	envName := strings.TrimSpace(req.Name)
	if envName == "" {
		return nil, errors.New("环境名称不能为空")
	}
	strategy := req.Strategy
	if strategy == "" {
		strategy = cd.StrategyRolling
	}
	if !isValidStrategy(strategy) {
		return nil, fmt.Errorf("不支持的发布策略: %s", strategy)
	}
	replicas := req.Replicas
	if replicas <= 0 {
		replicas = 1
	}
	if replicas > 50 {
		return nil, errors.New("副本数不能超过 50")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	actorName, actorRole := s.resolveActorLocked(actor)
	if !s.canWriteAppLocked(actor, appCode) || (actorRole != RolePlatformAdmin && (envCode == "prod" || strings.TrimSpace(req.Namespace) != "" || strings.TrimSpace(req.Cluster) != "")) {
		return nil, errors.New("权限不足，自定义集群、命名空间或生产环境需要平台管理员")
	}
	app, ok := s.apps[appCode]
	if !ok {
		return nil, fmt.Errorf("app %q not found", appCode)
	}
	if findEnv(app, envCode) != nil {
		return nil, fmt.Errorf("环境标识 %q 已存在", envCode)
	}

	cluster := strings.TrimSpace(req.Cluster)
	if cluster == "" {
		cluster = "k8s-dev-cluster"
	}
	ns := strings.TrimSpace(req.Namespace)
	if ns == "" {
		ns = fmt.Sprintf("%s-%s", envCode, app.ProjectCode)
	}

	manifest := req.Manifest
	manifest.EnvVars = sanitizeEnvVars(manifest.EnvVars)
	def := cd.DefaultManifestConfig()
	if manifest.Port <= 0 {
		if len(app.Environments) > 0 && app.Environments[0].Manifest.Port > 0 {
			manifest.Port = app.Environments[0].Manifest.Port
		} else {
			manifest.Port = def.Port
		}
	}
	if strings.TrimSpace(manifest.CPURequest) == "" {
		manifest.CPURequest = def.CPURequest
	}
	if strings.TrimSpace(manifest.CPULimit) == "" {
		manifest.CPULimit = def.CPULimit
	}
	if strings.TrimSpace(manifest.MemoryRequest) == "" {
		manifest.MemoryRequest = def.MemoryRequest
	}
	if strings.TrimSpace(manifest.MemoryLimit) == "" {
		manifest.MemoryLimit = def.MemoryLimit
	}
	if strings.TrimSpace(manifest.HealthPath) == "" {
		if len(app.Environments) > 0 && app.Environments[0].Manifest.HealthPath != "" {
			manifest.HealthPath = app.Environments[0].Manifest.HealthPath
		} else {
			manifest.HealthPath = def.HealthPath
		}
	}
	if len(manifest.EnvVars) == 0 {
		manifest.EnvVars = []cd.EnvVarSpec{{Key: "APP_ENV", Value: envCode}}
	}

	initImage := fmt.Sprintf("%s:v0.1.0", app.ImageRepository)
	if len(app.Environments) > 0 && app.Environments[0].CurrentImage != "" {
		initImage = app.Environments[0].CurrentImage
	}

	liveYAML := cd.RenderDeploymentYAML(cd.DeploySpec{
		AppCode:      app.Code,
		Environment:  envCode,
		Namespace:    ns,
		WorkloadName: app.Code,
		Image:        initImage,
		Strategy:     strategy,
		ActiveColor:  "blue",
		Replicas:     replicas,
		Manifest:     manifest,
	}, "blue")

	newEnv := EnvState{
		Code:           envCode,
		Name:           envName,
		Cluster:        cluster,
		Namespace:      ns,
		Strategy:       strategy,
		ActiveColor:    "blue",
		CurrentImage:   initImage,
		Replicas:       replicas,
		RequireApprove: req.RequireApprove,
		Manifest:       manifest,
		LiveYAML:       liveYAML,
	}
	app.Environments = append(app.Environments, newEnv)
	s.recordAuditLocked(actorName, actorRole, "create_env", fmt.Sprintf("app/%s/%s", app.Code, envCode), "allowed", fmt.Sprintf("新建环境「%s (%s)」（ns=%s，策略=%s，副本=%d）", envName, envCode, ns, strategy, replicas))
	s.persistAsyncLocked()

	cp := newEnv
	cp.Manifest.EnvVars = append([]cd.EnvVarSpec(nil), newEnv.Manifest.EnvVars...)
	return &cp, nil
}

func (s *KubeDockService) DeleteEnvironment(appCode, envCode, actor string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	actorName, actorRole := s.resolveActorLocked(actor)
	if !s.canWriteAppLocked(actor, appCode) || actorRole == RoleDeveloper {
		s.recordAuditLocked(actorName, actorRole, "delete_env", fmt.Sprintf("app/%s/%s", appCode, envCode), "blocked", "越权拦截：仅应用负责人或平台管理员可删除环境")
		return errors.New("权限不足：仅应用负责人或平台管理员可删除环境")
	}
	app, ok := s.apps[appCode]
	if !ok {
		return fmt.Errorf("app %q not found", appCode)
	}
	if s.busyLocked(s.envKeysLocked(appCode + ":" + envCode)) {
		return fmt.Errorf("环境 %s 正在执行发布或同步，不能删除", envCode)
	}
	if envCode == "prod" {
		return errors.New("受保护环境：不能直接删除生产环境 (prod)")
	}
	if len(app.Environments) <= 1 {
		return errors.New("应用至少需要保留 1 个环境")
	}
	for i, e := range app.Environments {
		if e.Code == envCode {
			app.Environments = append(app.Environments[:i], app.Environments[i+1:]...)
			s.recordAuditLocked(actorName, actorRole, "delete_env", fmt.Sprintf("app/%s/%s", app.Code, envCode), "allowed", fmt.Sprintf("移除自定义环境「%s (%s)」", e.Name, envCode))
			s.persistAsyncLocked()
			return nil
		}
	}
	return fmt.Errorf("environment %q not found", envCode)
}

func validateStepTypes(steps []dag.StepDef) error {
	for _, step := range steps {
		switch step.Type {
		case dag.StepTypeContainer, dag.StepTypeTest, dag.StepTypeLint, dag.StepTypeScript, dag.StepTypeKanikoBuild, dag.StepTypeApproval, dag.StepTypeK8sDeploy:
		default:
			return fmt.Errorf("step %q: unsupported step type %q", step.Key, step.Type)
		}
	}
	return nil
}

func (s *KubeDockService) ValidatePipeline(appCode string, steps []dag.StepDef) *PipelineValidationResult {
	yamlStr := template.RenderPipelineYAML(appCode, steps)
	layers, err := dag.ComputeLayers(steps)
	if err == nil {
		err = validateStepTypes(steps)
	}
	if err != nil {
		return &PipelineValidationResult{
			Valid:        false,
			Error:        err.Error(),
			PipelineYAML: yamlStr,
		}
	}
	validated := make([]ValidatedStep, 0, len(steps))
	for _, st := range steps {
		validated = append(validated, ValidatedStep{
			Key:       st.Key,
			Name:      st.Name,
			Type:      st.Type,
			DependsOn: append([]string(nil), st.DependsOn...),
			Config:    cloneMap(st.Config),
			Commands:  append([]string(nil), st.Commands...),
			Layer:     layers[st.Key],
		})
	}
	return &PipelineValidationResult{
		Valid:        true,
		Steps:        validated,
		PipelineYAML: yamlStr,
	}
}

func (s *KubeDockService) UpdateAppPipeline(appCode string, steps []dag.StepDef) (*AppSummary, error) {
	return s.UpdateAppPipelineConfig(appCode, steps, nil, "")
}

func (s *KubeDockService) UpdateAppPipelineConfig(appCode string, steps []dag.StepDef, buildClusterID *int64, actor string) (*AppSummary, error) {
	if err := validateStepTypes(steps); err != nil {
		return nil, err
	}
	if err := dag.Validate(steps); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	app, ok := s.apps[appCode]
	if !ok {
		return nil, fmt.Errorf("app %q not found", appCode)
	}
	if buildClusterID != nil && *buildClusterID != app.BuildClusterID {
		if err := s.validateBuildClusterLocked(*buildClusterID, actor); err != nil {
			return nil, err
		}
		app.BuildClusterID = *buildClusterID
	}
	app.PipelineSteps = cloneSteps(steps)
	app.PipelineYAML = renderBuildPipeline(app.Code, steps, app.BuildClusterID)
	s.persistAsyncLocked()
	cp := cloneApp(app)
	s.hydrateAppOwnershipLocked(&cp)
	return &cp, nil
}

func (s *KubeDockService) ListRuns(appCode string) []*PipelineRun {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*PipelineRun, 0, len(s.runs))
	for _, r := range s.runs {
		if appCode == "" || r.AppCode == appCode {
			out = append(out, s.cloneRunLocked(r))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out
}

func (s *KubeDockService) GetRun(id int64) (*PipelineRun, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.runs[id]
	if !ok {
		return nil, fmt.Errorf("run %d not found", id)
	}
	return s.cloneRunLocked(r), nil
}

func (s *KubeDockService) GetStepLogs(runID int64, stepKey string) ([]LogRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.runs[runID]
	if !ok {
		return nil, fmt.Errorf("run %d not found", runID)
	}
	logs := r.stepLogs[stepKey]
	out := make([]LogRecord, len(logs))
	copy(out, logs)
	return out, nil
}

func (s *KubeDockService) ListArtifacts(appCode string) []Artifact {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Artifact, 0, len(s.artifacts))
	for i := len(s.artifacts) - 1; i >= 0; i-- {
		if appCode == "" || s.artifacts[i].AppCode == appCode {
			out = append(out, s.artifacts[i])
		}
	}
	return out
}

func (s *KubeDockService) ListReleases(appCode string) []ReleaseRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]ReleaseRecord, 0, len(s.releases))
	for i := len(s.releases) - 1; i >= 0; i-- {
		if appCode == "" || s.releases[i].AppCode == appCode {
			out = append(out, s.releases[i])
		}
	}
	return out
}

func (s *KubeDockService) UpdateProdStrategy(appCode string, strategy cd.Strategy) error {
	if !isValidStrategy(strategy) {
		return fmt.Errorf("unsupported strategy: %s", strategy)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	app, ok := s.apps[appCode]
	if !ok {
		return fmt.Errorf("app %q not found", appCode)
	}
	for i := range app.Environments {
		if app.Environments[i].Code == "prod" {
			app.Environments[i].Strategy = strategy
			return nil
		}
	}
	return errors.New("prod environment not found")
}

func (s *KubeDockService) TriggerRun(appCode, branch string, prodStrategy cd.Strategy, actor ...string) (*PipelineRun, error) {
	actorRaw := ""
	if len(actor) > 0 {
		actorRaw = actor[0]
	}
	return s.TriggerRunWithOptions(appCode, branch, prodStrategy, "mock", "", actorRaw)
}

func (s *KubeDockService) TriggerRunWithOptions(appCode, branch string, prodStrategy cd.Strategy, executionMode, targetImage, actorRaw string, commit ...string) (*PipelineRun, error) {
	sha := ""
	if len(commit) > 0 {
		sha = commit[0]
	}
	return s.triggerRun(appCode, branch, prodStrategy, executionMode, targetImage, actorRaw, false, sha)
}

func (s *KubeDockService) triggerRun(appCode, branch string, prodStrategy cd.Strategy, executionMode, targetImage, actorRaw string, verifiedWebhook bool, pushedCommit string) (*PipelineRun, error) {
	s.mu.Lock()
	initiator, actorRole := s.resolveActorLocked(actorRaw)
	if verifiedWebhook {
		initiator, actorRole = "webhook", RoleDeveloper
	} else if !s.hasAppPermissionForActorLocked(actorRaw, appCode, PermPipelineRun) {
		s.recordAuditLocked(initiator, actorRole, "trigger_run", "app/"+appCode, "blocked", "无权触发此应用的流水线")
		s.mu.Unlock()
		return nil, errors.New("权限不足，无法触发该应用的流水线")
	}
	app, ok := s.apps[appCode]
	if !ok {
		s.mu.Unlock()
		return nil, fmt.Errorf("app %q not found", appCode)
	}
	if branch == "" {
		branch = app.DefaultBranch
	}
	if prodStrategy == "" {
		prodStrategy = cd.StrategyBlueGreen
		if prod := findEnv(app, "prod"); prod != nil {
			prodStrategy = prod.Strategy
		}
	}
	if !isValidStrategy(prodStrategy) {
		s.mu.Unlock()
		return nil, fmt.Errorf("unsupported strategy: %s", prodStrategy)
	}
	port := int32(80)
	if len(app.Environments) > 0 && app.Environments[0].Manifest.Port > 0 {
		port = app.Environments[0].Manifest.Port
	}

	mode := executionMode
	if mode == "" {
		mode = "mock"
	}
	if !validBranch(branch) {
		s.mu.Unlock()
		return nil, errors.New("无效的 Git 分支")
	}
	activeCIRunner := s.ciRunner
	repository := app.RepoURL
	var gitAuth ci.GitAuth
	buildContext := "mock"
	var localHost, pushHost, generated string
	var registryConfig registry.Config
	var dockerConfig []byte
	var plainHTTP, skipTLS bool
	kanikoCache := app.KanikoCache
	if mode != "mock" {
		if mode != "k8s_live" && mode != "k8s_kaniko" {
			s.mu.Unlock()
			return nil, errors.New("不支持的执行模式")
		}
		var runnerErr error
		activeCIRunner, runnerErr = s.buildRunnerLocked(app.BuildClusterID)
		if runnerErr != nil {
			s.mu.Unlock()
			return nil, runnerErr
		}
		hasBuild := false
		for _, step := range app.PipelineSteps {
			if step.Type == dag.StepTypeKanikoBuild {
				hasBuild = true
			}
			if step.Type != dag.StepTypeK8sDeploy && step.Type != dag.StepTypeApproval &&
				(step.Type != dag.StepTypeKanikoBuild || mode == "k8s_kaniko") && activeCIRunner == nil {
				s.mu.Unlock()
				return nil, errors.New("未连接真实 K8s CI 执行器")
			}
			if step.Type == dag.StepTypeK8sDeploy {
				code := step.Config["env"]
				if code == "" {
					code = "dev"
				}
				env := findEnv(app, code)
				if env == nil {
					s.mu.Unlock()
					return nil, fmt.Errorf("环境 %s 不存在", code)
				}
				if _, err := s.clusterLocked(env.Cluster, true); err != nil {
					s.mu.Unlock()
					return nil, err
				}
			}
		}
		if app.GitCredentialID != 0 {
			var err error
			gitAuth, err = s.gitAuthLocked(app.GitCredentialID, repository)
			if err != nil {
				s.mu.Unlock()
				return nil, err
			}
		}
		buildContext = "existing-image"
		if mode == "k8s_kaniko" {
			if !hasBuild {
				s.mu.Unlock()
				return nil, errors.New("流水线缺少 Kaniko 构建步骤")
			}
			var err error
			if app.RegistryID == 0 {
				localHost, pushHost, err = registryHosts()
				registryConfig = registry.Config{Endpoint: localHost, Insecure: true}
				plainHTTP = true
			} else {
				registryConfig, _, err = s.buildRegistryProviderConfigLocked(app.RegistryID)
				if err == nil {
					var matches bool
					plainHTTP, skipTLS, matches, err = registry.ImageTransport(registryConfig, app.ImageRepository)
					if err == nil && !matches {
						err = errors.New("应用镜像与绑定仓库地址不匹配")
					}
				}
				if err == nil && (registryConfig.Username != "" || registryConfig.Password != "") {
					dockerConfig, err = s.regProvider.DockerConfigJSON(registryConfig)
				}
			}
			if err != nil {
				s.mu.Unlock()
				return nil, err
			}
			buildContext = "git"

			if gitAuth.Empty() && ci.IsDemoRepository(repository) {
				buildContext = "demo-context"
			} else if app.Dockerfile.Mode == "template" {
				rendered, err := template.RenderDockerfile(app.Dockerfile)
				if err != nil {
					s.mu.Unlock()
					return nil, err
				}
				generated = rendered.Content
			}
		}
		for _, step := range app.PipelineSteps {
			needsCheckout := step.Type != dag.StepTypeApproval && step.Type != dag.StepTypeK8sDeploy &&
				(step.Type != dag.StepTypeKanikoBuild || (mode == "k8s_kaniko" && buildContext != "demo-context"))
			if needsCheckout && !ci.ValidCommitSHA(pushedCommit) {
				s.mu.Unlock()
				return nil, errors.New("真实 Git 检出需要完整的 git_commit SHA")
			}
			if needsCheckout && step.Type != dag.StepTypeKanikoBuild && step.Key != "clone" && strings.TrimSpace(strings.Join(step.Commands, "")) == "" {
				s.mu.Unlock()
				return nil, fmt.Errorf("步骤 %q 需要配置 commands", step.Key)
			}
		}
	}

	dockerfileDesc := app.Dockerfile.DockerfilePath
	if app.Dockerfile.Mode == "template" {
		dockerfileDesc = fmt.Sprintf(".generated.Dockerfile (KubeDock %s template)", app.Dockerfile.Stack)
	}
	stepsSnapshot := cloneSteps(app.PipelineSteps)

	runID := s.nextRunID
	s.nextRunID++
	runNum := int(runID)
	tag := fmt.Sprintf("v1.4.%d", runNum)
	commit := pushedCommit
	if commit == "" && mode == "mock" {
		commit = fmt.Sprintf("%07x", time.Now().UnixNano()&0xfffffff)
	}
	fullImage := fmt.Sprintf("%s:%s", app.ImageRepository, tag)
	if mode == "k8s_live" {
		if strings.TrimSpace(targetImage) != "" {
			fullImage = strings.TrimSpace(targetImage)
		} else {
			fullImage = "nginx:1.27-alpine"
		}
		if idx := strings.LastIndex(fullImage, ":"); idx > 0 {
			tag = fullImage[idx+1:]
		}
	} else if mode == "k8s_kaniko" && localHost != "" {
		fullImage = fmt.Sprintf("%s/%s:%s", localHost, app.Code, tag)
	}

	if mode != "mock" && s.mockImageLocked(appCode, fullImage) {
		s.mu.Unlock()
		return nil, errors.New("不能发布 Mock 演练镜像")
	}
	run := &PipelineRun{plan: stepsSnapshot, image: fullImage, bindings: map[string][32]byte{}, signers: map[string][]int64{},
		ID:            runID,
		RunNumber:     runNum,
		AppCode:       app.Code,
		Branch:        branch,
		Commit:        commit,
		Initiator:     initiator,
		ExecutionMode: mode,
		Strategy:      prodStrategy,
		Status:        "running",
		CreatedAt:     time.Now(),
		stepLogs:      make(map[string][]LogRecord),
	}
	s.recordAuditLocked(initiator, actorRole, "trigger_run", fmt.Sprintf("app/%s#run-%d", app.Code, runNum), "allowed", fmt.Sprintf("触发流水线 Run #%d（模式=%s，分支=%s，策略=%s）", runNum, mode, branch, prodStrategy))

	appendLog := func(stepKey, level, msg string) {
		s.mu.Lock()
		seq := len(run.stepLogs[stepKey]) + 1
		rec := LogRecord{
			Seq:       seq,
			Level:     level,
			Message:   registry.RedactCredentials(gitAuth.Redact(msg), registryConfig),
			Timestamp: time.Now(),
		}
		if store := runtimeStore(s.store); store != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			err := store.AppendStepLog(ctx, db.RuntimeLog{RunID: runID, StepKey: stepKey, Seq: seq, Level: level, Message: rec.Message, CreatedAt: rec.Timestamp})
			cancel()
			if err != nil {
				s.mu.Unlock()
				log.Printf("[postgres] persist log for run %d: %v", runID, err)
				return
			}
		}
		run.stepLogs[stepKey] = append(run.stepLogs[stepKey], rec)
		s.mu.Unlock()

		s.hub.Publish(fmt.Sprintf("run:%d:step:%s", runID, stepKey), realtime.Event{
			Type: "log",
			Data: rec,
		})
	}

	eng, err := dag.NewEngine(stepsSnapshot, 4, func(ctx context.Context, step dag.StepDef) error {
		switch step.Type {
		case dag.StepTypeContainer, dag.StepTypeTest, dag.StepTypeLint, dag.StepTypeScript, dag.StepTypeKanikoBuild:
			if mode == "k8s_live" && step.Type == dag.StepTypeKanikoBuild {
				appendLog(step.Key, "info", "[kaniko] 当前运行部署已有镜像，跳过镜像构建")
				return nil
			}
			stepImage := step.Config["image"]
			if mode == "k8s_kaniko" && step.Type == dag.StepTypeKanikoBuild {
				stepImage = "gcr.io/kaniko-project/executor:v1.23.2"
			}
			err := activeCIRunner.RunStep(ctx, ci.StepSpec{
				RunID:                 runID,
				StepKey:               step.Key,
				StepName:              step.Name,
				StepType:              string(step.Type),
				Commands:              step.Commands,
				KanikoCache:           kanikoCache || step.Config["cache"] == "true",
				RegistryPlainHTTP:     plainHTTP,
				RegistrySkipTLSVerify: skipTLS,
				RegistryDockerConfig:  dockerConfig,
				RegistryRedactions:    registry.CredentialRedactions(registryConfig),
				Image:                 stepImage,
				Branch:                branch,
				Commit:                commit,
				Repository:            repository,
				GitAuth:               gitAuth,
				Dockerfile:            dockerfileDesc,
				TargetTag:             fullImage,
				UseRealKaniko:         mode == "k8s_kaniko" && step.Type == dag.StepTypeKanikoBuild,
				DockerfileContent: func() string {
					if mode != "k8s_kaniko" || step.Type != dag.StepTypeKanikoBuild {
						return ""
					}
					if buildContext == "git" {
						return generated
					}
					return fmt.Sprintf(
						"FROM nginx:1.27-alpine\nCOPY index.html /usr/share/nginx/html/index.html\nCOPY default.conf /etc/nginx/conf.d/default.conf\nEXPOSE %d\n",
						port,
					)
				}(),
				ContextFiles: func() map[string]string {
					if buildContext != "demo-context" || step.Type != dag.StepTypeKanikoBuild {
						return nil
					}
					listenLines := fmt.Sprintf("    listen %d;\n", port)
					if port != 80 {
						listenLines += "    listen 80;\n"
					}
					nginxConf := fmt.Sprintf("server {\n%s    location = /healthz { return 200 'ok'; add_header Content-Type text/plain; }\n    location = /api/health { return 200 'ok'; add_header Content-Type text/plain; }\n    location = /actuator/health { return 200 '{\"status\":\"UP\"}'; add_header Content-Type application/json; }\n    location / { root /usr/share/nginx/html; index index.html; }\n}\n", listenLines)
					return map[string]string{
						"index.html":   fmt.Sprintf("<html><body><h1>%s</h1><p>branch=%s commit=%s run=%d (built by Kaniko)</p></body></html>\n", app.Code, branch, commit, runID),
						"default.conf": nginxConf,
					}
				}(),
				RegistryPushTarget: func() string {
					if mode != "k8s_kaniko" || step.Type != dag.StepTypeKanikoBuild {
						return ""
					}
					if pushHost == "" {
						return fullImage
					}
					return pushHost + strings.TrimPrefix(fullImage, localHost)
				}(),
			}, func(entry ci.LogEntry) {
				appendLog(step.Key, entry.Level, entry.Message)
			})
			if err != nil {
				if !gitAuth.Empty() && !errors.Is(err, context.Canceled) {
					return errors.New(gitAuth.Redact(err.Error()))
				}
				return err
			}
			if step.Type == dag.StepTypeKanikoBuild {
				digest := ""
				if mode == "mock" {
					digest = fmt.Sprintf("sha256:9f84c2a7e1d0b4431a8f0c7d9e3b2f%02d", runNum)
				}
				if mode == "k8s_kaniko" {
					info, e := s.regProvider.InspectImage(ctx, registryConfig, fullImage)
					if e != nil {
						return fmt.Errorf("inspect pushed image: %w", e)
					}
					if info == nil || !strings.HasPrefix(info.Digest, "sha256:") || len(info.Digest) != 71 {
						return errors.New("inspect pushed image returned no digest")
					}
					digest = info.Digest
					appendLog(step.Key, "info", fmt.Sprintf("[oci-v2] Verified pushed image in registry: %s (%s)", fullImage, digest))
				}
				s.mu.Lock()
				art := Artifact{ExecutionMode: mode, BuildContext: buildContext,
					ID:        s.nextArtID,
					AppCode:   app.Code,
					RunID:     runID,
					Tag:       tag,
					FullImage: fullImage,
					Digest:    digest,
					Branch:    branch,
					Commit:    commit,
					CreatedAt: time.Now(),
				}
				s.nextArtID++
				s.artifacts = append(s.artifacts, art)
				run.Artifact = &art
				s.persistAsyncLocked()
				s.mu.Unlock()
			}
			return nil

		case dag.StepTypeK8sDeploy:
			envCode := step.Config["env"]
			if envCode == "" {
				envCode = "dev"
			}
			lockKey := fmt.Sprintf("%s:%s", app.Code, envCode)
			s.mu.Lock()
			if !verifiedWebhook && !s.hasAppPermissionForActorLocked(actorRaw, appCode, PermPipelineRun) {
				s.mu.Unlock()
				return errors.New("发起人已失去应用发布权限")
			}
			if s.busyLocked(s.envKeysLocked(lockKey)) {
				s.mu.Unlock()
				return fmt.Errorf("environment %s already has an active deployment", envCode)
			}
			env := findEnv(app, envCode)
			if env == nil {
				s.mu.Unlock()
				return fmt.Errorf("environment %q not found", envCode)
			}
			strategy := env.Strategy
			if envCode == "prod" {
				strategy = prodStrategy
				require := env.RequireApprove
				if !verifiedWebhook {
					member, _ := s.activeMemberLocked(actorRaw)
					role := s.roleLocked(string(member.Role))
					if role == nil || role.ProdRules["release:deploy"] == Deny {
						s.mu.Unlock()
						return errors.New("权限不足：角色禁止生产发布")
					}
					require = require || role.ProdRules["release:deploy"] != Allow
				}
				if err := s.checkProductionStepLocked(app, run, step, require); err != nil {
					s.recordAuditLocked(initiator, actorRole, "deploy_prod", "app/"+appCode+"/prod", "blocked", err.Error())
					s.mu.Unlock()
					return err
				}
			}
			activeDeployer := s.cdDeployer
			if mode != "mock" {
				d, err := s.clusterLocked(env.Cluster, true)
				if err != nil {
					s.mu.Unlock()
					return err
				}
				activeDeployer = d
				if mode == "k8s_kaniko" && run.Artifact == nil {
					s.mu.Unlock()
					return errors.New("Kaniko 制品尚未验证，不能部署")
				}
			}
			image := fullImage
			if mode == "k8s_kaniko" {
				image = strings.TrimSuffix(fullImage, ":"+tag) + "@" + run.Artifact.Digest
			}
			pullSecret, err := s.registryPullSecretLocked(s.apps[appCode], image, mode)
			if err != nil {
				s.mu.Unlock()
				return err
			}
			unlockWrite := s.claimLocked(s.envKeysLocked(lockKey))
			if unlockWrite == nil {
				s.mu.Unlock()
				return fmt.Errorf("目标正在变更或无法取得写锁")
			}
			relID := s.nextRelID
			s.nextRelID++
			spec := cd.DeploySpec{
				ReleaseID:          relID,
				AppCode:            app.Code,
				Environment:        envCode,
				ClusterName:        env.Cluster,
				Namespace:          env.Namespace,
				WorkloadName:       app.Code,
				Image:              image,
				RegistryPullSecret: pullSecret,
				PreviousImage:      env.CurrentImage,
				Strategy:           strategy,
				ActiveColor:        env.ActiveColor,
				Replicas:           env.Replicas,
				Manifest:           env.Manifest,
			}
			if strategy == cd.StrategyCanary {
				s.mu.Unlock()
				return s.startCanary(ctx, activeDeployer, spec, mode, run, unlockWrite, func(entry cd.LogEntry) {
					appendLog(step.Key, entry.Level, entry.Message)
				})
			}
			if strategy == cd.StrategyBlueGreen {
				var artID int64
				var artDigest string
				if run != nil && run.Artifact != nil {
					artID = run.Artifact.ID
					artDigest = run.Artifact.Digest
				}
				s.mu.Unlock()
				return s.startBlueGreen(ctx, activeDeployer, spec, mode, run, artID, artDigest, "deploy", unlockWrite, func(entry cd.LogEntry) {
					appendLog(step.Key, entry.Level, entry.Message)
				})
			}
			s.mu.Unlock()
			defer func() {
				s.mu.Lock()
				unlockWrite()
				s.mu.Unlock()
			}()

			res, err := activeDeployer.Deploy(ctx, spec, func(entry cd.LogEntry) {
				appendLog(step.Key, entry.Level, entry.Message)
			})
			if err != nil {
				if !gitAuth.Empty() && !errors.Is(err, context.Canceled) {
					return errors.New(gitAuth.Redact(err.Error()))
				}
				return err
			}

			s.mu.Lock()
			env = findEnv(s.apps[appCode], envCode)
			if env == nil {
				s.mu.Unlock()
				return fmt.Errorf("environment %q no longer exists", envCode)
			}
			if mode != "mock" {
				env.Strategy = spec.Strategy
				env.CurrentImage = spec.Image
				env.CurrentReleaseID = relID
				env.ActiveColor = res.NewActiveColor
				env.LiveYAML = res.RenderedYAML
			}
			run.RenderedYAML = res.RenderedYAML
			relRec := ReleaseRecord{
				ExecutionMode: mode, Cluster: spec.ClusterName, Namespace: spec.Namespace,
				ID:            relID,
				AppCode:       app.Code,
				Environment:   envCode,
				Strategy:      spec.Strategy,
				Action:        "deploy",
				Image:         spec.Image,
				PreviousImage: spec.PreviousImage,
				ActiveColor:   res.NewActiveColor,
				Status:        "succeeded",
				RenderedYAML:  res.RenderedYAML,
				CreatedAt:     time.Now(),
			}
			s.releases = append(s.releases, relRec)
			s.persistReleaseAsyncLocked(relRec)
			s.persistAsyncLocked()
			s.mu.Unlock()
			return nil
		default:
			return fmt.Errorf("unsupported step type %q", step.Type)
		}
	}, func(st dag.StepState) {
		s.mu.Lock()
		run.Steps = run.engine.Snapshot()
		triggerNotifyApproval := false
		if st.Status == dag.StatusWaitingApproval {
			run.Status = "waiting_approval"
			triggerNotifyApproval = true
		} else if run.Status == "waiting_approval" && st.Status == dag.StatusSucceeded {
			run.Status = "running"
		}
		s.recordRunLocked(run)
		snap := s.cloneRunLocked(run)
		s.mu.Unlock()

		s.hub.Publish(fmt.Sprintf("run:%d", runID), realtime.Event{
			Type: "run_update",
			Data: snap,
		})
		if triggerNotifyApproval {
			s.mu.RLock()
			curApp := s.apps[app.Code]
			appTier := "P1"
			if curApp != nil && curApp.Tier != "" {
				appTier = curApp.Tier
			}
			targetEnv := "prod"
			for _, candidate := range stepsSnapshot {
				if candidate.Type == dag.StepTypeK8sDeploy && slices.Contains(candidate.DependsOn, st.Key) {
					if e := strings.TrimSpace(candidate.Config["env"]); e != "" {
						targetEnv = e
						break
					}
				}
			}
			var artID int64
			if run.Artifact != nil {
				artID = run.Artifact.ID
			}
			reqUsername := s.resolveUsernameLocked(actorRaw)
			if reqUsername == "" {
				reqUsername = s.resolveUsernameLocked(initiator)
			}
			s.mu.RUnlock()

			wfTriggerCtx := map[string]any{
				"app_code":    app.Code,
				"env":         targetEnv,
				"tier":        appTier,
				"image":       fullImage,
				"artifact_id": artID,
				"run_id":      runID,
				"step_key":    st.Key,
				"requester":   reqUsername,
				"reason":      fmt.Sprintf("流水线 Run #%d 到达审批节点 %s", runNum, st.Name),
				"title":       fmt.Sprintf("服务发布审批 · %s (%s) Run #%d", app.Name, targetEnv, runNum),
			}
			if _, wfErr := s.maybeStartAppReleaseWorkflow(context.Background(), wfTriggerCtx, reqUsername); wfErr != nil {
				log.Printf("[itsm-workflow] auto-trigger app_release failed for run %d/%s: %v", runID, st.Key, wfErr)
			}

			s.dispatchNotificationsAsync(notify.EventApprovalRequired, notify.Message{
				EventType:   notify.EventApprovalRequired,
				Title:       fmt.Sprintf("【待审批】%s 生产发布等待放行", app.Name),
				AppCode:     app.Code,
				Environment: "prod",
				Status:      "waiting_approval",
				Actor:       initiator,
				Summary:     fmt.Sprintf("Run #%d（分支 %s，镜像 %s）已到达审批节点，请前往审批中心或运行页处理。", runNum, branch, fullImage),
				DetailURL:   publicURL(fmt.Sprintf("/runs/%d", runID)),
				Timestamp:   time.Now(),
			})
		}
	})
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}

	run.engine = eng
	run.Steps = eng.Snapshot()
	if err := s.saveRunLocked(run); err != nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("persist new pipeline run: %w", err)
	}
	s.runs[runID] = run
	initialSnap := s.cloneRunLocked(run)
	s.mu.Unlock()

	go func() {
		err := eng.Run(context.Background())
		s.mu.Lock()
		now := time.Now()
		run.FinishedAt = &now
		run.Steps = eng.Snapshot()
		switch {
		case err == nil:
			run.Status = "succeeded"
		case hasRejected(run.Steps):
			run.Status = "rejected"
		case errors.Is(err, context.Canceled):
			run.Status = "canceled"
		default:
			run.Status = "failed"
		}
		s.recordRunLocked(run)
		finalSnap := s.cloneRunLocked(run)
		s.mu.Unlock()

		s.hub.Publish(fmt.Sprintf("run:%d", runID), realtime.Event{
			Type: "run_update",
			Data: finalSnap,
		})
		s.notifyRunEnd(finalSnap, stepsSnapshot, fullImage)
	}()

	return initialSnap, nil
}

func (s *KubeDockService) ApproveStep(runID int64, stepKey string, approved bool, comment string, actor ...string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	run, ok := s.runs[runID]
	if !ok {
		return fmt.Errorf("run %d not found", runID)
	}
	actorRaw := ""
	if len(actor) > 0 {
		actorRaw = actor[0]
	}
	name, role := s.resolveActorLocked(actorRaw)
	policy := s.releasePolicyLocked(s.apps[run.AppCode], run.Initiator)
	if err := s.validateApprovalGuardrailsLocked(name, role, run.AppCode, run.Initiator, policy, approved); err != nil {
		return err
	}
	if run.engine == nil || !slices.ContainsFunc(run.engine.Snapshot(), func(st dag.StepState) bool {
		return st.Key == stepKey && st.Type == dag.StepTypeApproval && st.Status == dag.StatusWaitingApproval
	}) {
		return fmt.Errorf("step %q is not waiting for approval", stepKey)
	}
	key := fmt.Sprintf("run:%d:%s", runID, stepKey)
	resource := fmt.Sprintf("app/%s#run-%d/%s", run.AppCode, run.RunNumber, stepKey)
	votes := s.runApprovals[key]
	if approved {
		if slices.Contains(votes, name) {
			return nil
		}
		binding := s.releaseBindingLocked(run, stepKey)
		if v, exists := run.bindings[stepKey]; exists && v != binding {
			return errors.New("审批目标或制品发生变化，请重新运行")
		}
		run.bindings[stepKey] = binding
		signer, _ := s.activeMemberLocked(actorRaw)
		run.signers[stepKey] = append(run.signers[stepKey], signer.ID)
		votes = append(votes, name)
		if policy.Mode == "all" && len(policy.Approvers) > 1 {
			count := 0
			for _, required := range policy.Approvers {
				if slices.Contains(votes, required) {
					count++
				}
			}
			if count < len(policy.Approvers) {
				s.runApprovals[key] = votes
				s.recordAuditLocked(name, role, "approve_step", resource, "pending", fmt.Sprintf("会签进度 %d/%d（%s）", count, len(policy.Approvers), comment))
				s.persistAsyncLocked()
				return nil
			}
		}
	}
	// Approve only queues a decision. Engine callbacks run outside its mutex.
	if err := run.engine.Approve(stepKey, approved, comment); err != nil {
		return err
	}
	if approved {
		s.runApprovals[key] = votes
		s.recordAuditLocked(name, role, "approve_step", resource, "allowed", fmt.Sprintf("审批通过生产发布（%s）", comment))
	} else {
		s.recordAuditLocked(name, role, "reject_step", resource, "allowed", fmt.Sprintf("拒绝生产发布（%s）", comment))
	}
	s.persistAsyncLocked()
	return nil
}

func (s *KubeDockService) CancelRun(runID int64) error {
	s.mu.RLock()
	run, ok := s.runs[runID]
	s.mu.RUnlock()
	if !ok {
		return fmt.Errorf("run %d not found", runID)
	}
	if run.engine == nil {
		return fmt.Errorf("run %d is no longer active", runID)
	}
	run.engine.Cancel()
	return nil
}

// RollbackRelease performs an instant rollback to a historical release record.
func (s *KubeDockService) RollbackRelease(releaseID int64, actor string) (*ReleaseRecord, error) {
	s.mu.Lock()
	var target *ReleaseRecord
	for i := range s.releases {
		if s.releases[i].ID == releaseID {
			cp := s.releases[i]
			target = &cp
			break
		}
	}
	if target == nil ||
		(target.CanaryState != "" && target.CanaryState != "succeeded") ||
		(target.BlueGreenState != "" && target.BlueGreenState != BlueGreenCutoverDone && target.BlueGreenState != BlueGreenCleanedUp) {
		s.mu.Unlock()
		return nil, fmt.Errorf("release %d not found", releaseID)
	}
	app, ok := s.apps[target.AppCode]
	if !ok {
		s.mu.Unlock()
		return nil, fmt.Errorf("app %q not found", target.AppCode)
	}
	env := findEnv(app, target.Environment)
	if env == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("environment %q not found", target.Environment)
	}

	actorName, actorRole := s.resolveActorLocked(actor)
	resource := fmt.Sprintf("app/%s/%s", app.Code, env.Code)
	if s.appDecisionLocked(actor, app.Code, env.Code, "release:rollback").Decision != Allow {
		s.recordAuditLocked(actorName, actorRole, "rollback_release", resource, "blocked", "权限不足，无法回滚")
		s.mu.Unlock()
		return nil, errors.New("权限不足，无法回滚该环境")
	}
	lockKey := app.Code + ":" + env.Code
	if s.busyLocked(s.envKeysLocked(lockKey)) {
		s.mu.Unlock()
		return nil, fmt.Errorf("环境 %s 正在发布，无法回滚", target.Environment)
	}
	mode := target.ExecutionMode
	deployer := s.cdDeployer
	if mode != "mock" {
		if (target.Cluster != "" && target.Cluster != env.Cluster) || (target.Namespace != "" && target.Namespace != env.Namespace) {
			s.mu.Unlock()
			return nil, errors.New("环境部署目标已变更，无法跨目标回滚")
		}
		d, err := s.clusterLocked(env.Cluster, mode != "")
		if err != nil {
			s.mu.Unlock()
			return nil, err
		}
		if d != nil {
			deployer = d
			mode = "k8s_live"
		} else {
			mode = "mock"
		}
	}
	pullSecret, err := s.registryPullSecretLocked(app, target.Image, mode)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	unlockWrite := s.claimLocked(s.envKeysLocked(lockKey))
	if unlockWrite == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("目标正在变更或无法取得写锁")
	}
	defer func() { s.mu.Lock(); unlockWrite(); s.mu.Unlock() }()
	newRelID := s.nextRelID
	s.nextRelID++
	prevImage := env.CurrentImage
	spec := cd.DeploySpec{
		ReleaseID:          newRelID,
		AppCode:            app.Code,
		Environment:        env.Code,
		ClusterName:        env.Cluster,
		Namespace:          env.Namespace,
		WorkloadName:       app.Code,
		Image:              target.Image,
		RegistryPullSecret: pullSecret,
		PreviousImage:      prevImage,
		Strategy:           env.Strategy,
		ActiveColor:        env.ActiveColor,
		Replicas:           env.Replicas,
		Manifest:           env.Manifest,
		IsRollback:         true,
	}
	s.mu.Unlock()

	res, err := deployer.Deploy(context.Background(), spec, func(cd.LogEntry) {})
	s.mu.Lock()
	if err != nil {
		s.recordAuditLocked(actorName, actorRole, "rollback_release", resource, "failed", fmt.Sprintf("回滚失败：%v", err))
		s.mu.Unlock()
		return nil, err
	}
	env = findEnv(s.apps[target.AppCode], target.Environment)
	if env == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("environment %q no longer exists", target.Environment)
	}
	if mode != "mock" {
		env.CurrentImage = target.Image
		env.CurrentReleaseID = newRelID
		env.ActiveColor = res.NewActiveColor
		env.LiveYAML = res.RenderedYAML
	}
	rec := ReleaseRecord{Cluster: spec.ClusterName, Namespace: spec.Namespace,
		ExecutionMode: mode,
		ID:            newRelID,
		AppCode:       app.Code,
		Environment:   env.Code,
		Strategy:      spec.Strategy,
		Action:        "rollback",
		Image:         target.Image,
		PreviousImage: prevImage,
		ActiveColor:   res.NewActiveColor,
		Status:        "succeeded",
		RenderedYAML:  res.RenderedYAML,
		CreatedAt:     time.Now(),
	}
	s.releases = append(s.releases, rec)
	s.recordAuditLocked(actorName, actorRole, "rollback_release", resource, "allowed", fmt.Sprintf("执行一键回滚：%s -> %s（封网期间紧急回滚保持放行）", prevImage, target.Image))
	s.persistReleaseAsyncLocked(rec)
	s.persistAsyncLocked()
	s.mu.Unlock()

	return &rec, nil
}

func (s *KubeDockService) cloneRunLocked(r *PipelineRun) *PipelineRun {
	cp := *r
	cp.Steps = append([]dag.StepState(nil), r.Steps...)
	cp.stepLogs = nil
	cp.engine = nil
	return &cp
}

func cloneApp(a *AppSummary) AppSummary {
	cp := *a
	cp.Owners = append([]string(nil), a.Owners...)
	cp.CollabTeamIDs = append([]string(nil), a.CollabTeamIDs...)
	cp.CollabTeamNames = append([]string(nil), a.CollabTeamNames...)
	cp.ApprovalPolicy.Approvers = append([]string(nil), a.ApprovalPolicy.Approvers...)
	cp.Environments = make([]EnvState, len(a.Environments))
	for i, e := range a.Environments {
		e.Manifest.EnvVars = append([]cd.EnvVarSpec(nil), e.Manifest.EnvVars...)
		cp.Environments[i] = e
	}
	cp.PipelineSteps = cloneSteps(a.PipelineSteps)
	return cp
}

func cloneSteps(steps []dag.StepDef) []dag.StepDef {
	out := make([]dag.StepDef, len(steps))
	for i, st := range steps {
		out[i] = dag.StepDef{
			Key:       st.Key,
			Name:      st.Name,
			Type:      st.Type,
			DependsOn: append([]string(nil), st.DependsOn...),
			Config:    cloneMap(st.Config),
			Commands:  append([]string(nil), st.Commands...),
		}
	}
	return out
}

func cloneMap(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func findEnv(app *AppSummary, envCode string) *EnvState {
	if app == nil {
		return nil
	}
	for i := range app.Environments {
		if app.Environments[i].Code == envCode {
			return &app.Environments[i]
		}
	}
	return nil
}

func isValidStrategy(st cd.Strategy) bool {
	return st == cd.StrategyRolling || st == cd.StrategyBlueGreen || st == cd.StrategyCanary
}

func hasRejected(steps []dag.StepState) bool {
	for _, st := range steps {
		if st.Status == dag.StatusRejected {
			return true
		}
	}
	return false
}
