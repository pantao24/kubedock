package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/kubedock/kubedock/internal/engine/cd"
)

// EnvironmentTemplate is centrally managed by SRE / Platform Admin.
// Developers never hand-wire K8s clusters or namespaces; they simply opt-in apps to standard environments.
type EnvironmentTemplate struct {
	Code             string      `json:"code"`
	Name             string      `json:"name"`
	Description      string      `json:"description"`
	Cluster          string      `json:"cluster"`
	NamespacePattern string      `json:"namespace_pattern"` // e.g. "dev" / "prod" (optional {project} placeholder)
	DefaultStrategy  cd.Strategy `json:"default_strategy"`
	RequireApprove   bool        `json:"require_approve"`
	AllowSwimlane    bool        `json:"allow_swimlane"`
	MaxReplicas      int32       `json:"max_replicas"`
	MaxCPULimit      string      `json:"max_cpu_limit"`
	MaxMemoryLimit   string      `json:"max_memory_limit"`
	IsProtected      bool        `json:"is_protected"`
	Order            int         `json:"order"`
}

// LaneService represents a single microservice deployed incrementally into a feature swimlane.
type LaneService struct {
	RoutingMode  string    `json:"routing_mode,omitempty"`
	IngressName  string    `json:"ingress_name,omitempty"`
	RoutingNote  string    `json:"routing_note,omitempty"`
	Cluster      string    `json:"cluster,omitempty"`
	AppCode      string    `json:"app_code"`
	AppName      string    `json:"app_name"`
	Branch       string    `json:"branch"`
	Image        string    `json:"image"`
	Namespace    string    `json:"namespace"`
	WorkloadName string    `json:"workload_name"`
	Replicas     int32     `json:"replicas"`
	LiveK8s      bool      `json:"live_k8s"`
	DeployedBy   string    `json:"deployed_by"`
	DeployedAt   time.Time `json:"deployed_at"`
}

// Swimlane represents an isolated parallel development/testing lane sharing the base environment.
type Swimlane struct {
	ID          int64         `json:"id"`
	Code        string        `json:"code"` // e.g. "lane-coupon"
	Name        string        `json:"name"` // e.g. "双11优惠券满减"
	Description string        `json:"description"`
	BaseEnv     string        `json:"base_env"`     // must be an env with AllowSwimlane=true (e.g. "dev" or "qa")
	HeaderKey   string        `json:"header_key"`   // e.g. "X-KubeDock-Lane"
	HeaderValue string        `json:"header_value"` // e.g. "lane-coupon"
	PreviewHost string        `json:"preview_host"` // e.g. "lane-coupon.dev.local"
	Owner       string        `json:"owner"`
	TTLDays     int           `json:"ttl_days"`
	ExpiresAt   time.Time     `json:"expires_at"`
	Status      string        `json:"status"` // active
	Services    []LaneService `json:"services"`
	CreatedAt   time.Time     `json:"created_at"`
}

func (s *KubeDockService) seedEnvCatalogAndSwimlanes() {
	now := time.Now()
	s.envCatalog = []EnvironmentTemplate{
		{
			Code:             "dev",
			Name:             "开发环境",
			Description:      "日常联调与快速迭代环境，默认免审批并支持开启特性泳道并行开发",
			Cluster:          "k8s-dev-cluster",
			NamespacePattern: "dev",
			DefaultStrategy:  cd.StrategyRolling,
			RequireApprove:   false,
			AllowSwimlane:    true,
			MaxReplicas:      4,
			MaxCPULimit:      "1000m",
			MaxMemoryLimit:   "2Gi",
			IsProtected:      true,
			Order:            1,
		},
		{
			Code:             "qa",
			Name:             "测试环境",
			Description:      "QA 提测与集成回归环境，支持多需求并行特性泳道隔离测试",
			Cluster:          "k8s-dev-cluster",
			NamespacePattern: "qa",
			DefaultStrategy:  cd.StrategyRolling,
			RequireApprove:   false,
			AllowSwimlane:    true,
			MaxReplicas:      4,
			MaxCPULimit:      "1000m",
			MaxMemoryLimit:   "2Gi",
			IsProtected:      false,
			Order:            2,
		},
		{
			Code:             "staging",
			Name:             "预发环境",
			Description:      "与生产 1:1 仿真配置，上线前最终验收，强制蓝绿与负责人审批",
			Cluster:          "k8s-prod-cluster",
			NamespacePattern: "staging",
			DefaultStrategy:  cd.StrategyBlueGreen,
			RequireApprove:   true,
			AllowSwimlane:    false,
			MaxReplicas:      10,
			MaxCPULimit:      "2000m",
			MaxMemoryLimit:   "4Gi",
			IsProtected:      false,
			Order:            3,
		},
		{
			Code:             "prod",
			Name:             "生产环境",
			Description:      "线上核心生产环境，强管控审批红线、受大促封网保护，支持蓝绿/金丝雀秒级回滚",
			Cluster:          "k8s-prod-cluster",
			NamespacePattern: "prod",
			DefaultStrategy:  cd.StrategyBlueGreen,
			RequireApprove:   true,
			AllowSwimlane:    false,
			MaxReplicas:      50,
			MaxCPULimit:      "4000m",
			MaxMemoryLimit:   "8Gi",
			IsProtected:      true,
			Order:            4,
		},
	}

	s.swimlanes = []Swimlane{
		{
			ID:          1,
			Code:        "lane-coupon",
			Name:        "优惠券叠加满减需求",
			Description: "只修改订单服务与商城前端；支付网关等未改服务自动复用 dev 基线",
			BaseEnv:     "dev",
			HeaderKey:   "X-KubeDock-Lane",
			HeaderValue: "lane-coupon",
			PreviewHost: "lane-coupon.dev.local",
			Owner:       "李敏",
			TTLDays:     7,
			ExpiresAt:   now.Add(6 * 24 * time.Hour),
			Status:      "active",
			CreatedAt:   now.Add(-20 * time.Hour),
			Services: []LaneService{
				{
					AppCode:      "order-api",
					AppName:      "订单核心服务",
					Branch:       "feat/coupon-stack",
					Image:        "ghcr.io/acme/order-api:feat-coupon-12",
					Namespace:    "dev-trade",
					WorkloadName: "order-api-lane-coupon",
					Replicas:     1,
					DeployedBy:   "小明",
					DeployedAt:   now.Add(-2 * time.Hour),
				},
				{
					AppCode:      "web-portal",
					AppName:      "商城前端门户",
					Branch:       "feat/coupon-ui",
					Image:        "harbor.internal/apps/web-portal:feat-coupon-05",
					Namespace:    "dev-web",
					WorkloadName: "web-portal-lane-coupon",
					Replicas:     1,
					DeployedBy:   "王芳",
					DeployedAt:   now.Add(-90 * time.Minute),
				},
			},
		},
		{
			ID:          2,
			Code:        "lane-vip",
			Name:        "黑卡会员专享价需求",
			Description: "与优惠券需求同时修改 order-api，通过独立泳道完全隔离互不覆盖",
			BaseEnv:     "dev",
			HeaderKey:   "X-KubeDock-Lane",
			HeaderValue: "lane-vip",
			PreviewHost: "lane-vip.dev.local",
			Owner:       "陈浩",
			TTLDays:     7,
			ExpiresAt:   now.Add(5 * 24 * time.Hour),
			Status:      "active",
			CreatedAt:   now.Add(-36 * time.Hour),
			Services: []LaneService{
				{
					AppCode:      "order-api",
					AppName:      "订单核心服务",
					Branch:       "feat/vip-pricing",
					Image:        "ghcr.io/acme/order-api:feat-vip-08",
					Namespace:    "dev-trade",
					WorkloadName: "order-api-lane-vip",
					Replicas:     1,
					DeployedBy:   "陈浩",
					DeployedAt:   now.Add(-3 * time.Hour),
				},
				{
					AppCode:      "pay-gateway",
					AppName:      "支付网关服务",
					Branch:       "feat/vip-discount",
					Image:        "ghcr.io/acme/pay-gateway:feat-vip-03",
					Namespace:    "dev-pay",
					WorkloadName: "pay-gateway-lane-vip",
					Replicas:     1,
					DeployedBy:   "陈浩",
					DeployedAt:   now.Add(-2 * time.Hour),
				},
			},
		},
	}
	s.nextLaneID = 3
}

// --- Global SRE Environment Catalog ---

func (s *KubeDockService) ListEnvironmentCatalog() []EnvironmentTemplate {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.envCatalog) == 0 {
		return nil
	}
	return append([]EnvironmentTemplate(nil), s.envCatalog...)
}

func (s *KubeDockService) AddEnvironmentTemplate(actor string, tpl EnvironmentTemplate) (*EnvironmentTemplate, error) {
	code := strings.ToLower(strings.TrimSpace(tpl.Code))
	if !validAppCodeRe.MatchString(code) {
		return nil, errors.New("环境英文标识须以小写字母开头，仅含小写字母、数字和中划线")
	}
	if strings.TrimSpace(tpl.Name) == "" {
		return nil, errors.New("环境名称不能为空")
	}
	if tpl.DefaultStrategy == "" {
		tpl.DefaultStrategy = cd.StrategyRolling
	}
	if !isValidStrategy(tpl.DefaultStrategy) {
		return nil, fmt.Errorf("不支持的默认发布策略: %s", tpl.DefaultStrategy)
	}
	if strings.TrimSpace(tpl.Cluster) == "" {
		tpl.Cluster = "k8s-dev-cluster"
	}
	if strings.TrimSpace(tpl.NamespacePattern) == "" {
		tpl.NamespacePattern = code
	}
	if tpl.MaxReplicas <= 0 {
		tpl.MaxReplicas = 10
	}
	if strings.TrimSpace(tpl.MaxCPULimit) == "" {
		tpl.MaxCPULimit = "2000m"
	}
	if strings.TrimSpace(tpl.MaxMemoryLimit) == "" {
		tpl.MaxMemoryLimit = "4Gi"
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	actorName, actorRole := s.resolveActorLocked(actor)
	if !s.hasPermissionLocked(actor, "env_catalog:manage") {
		s.recordAuditLocked(actorName, actorRole, "add_env_catalog", "env-catalog/"+code, "blocked", "越权拦截：仅运维/平台管理员可维护全局标准环境目录")
		return nil, errors.New("权限不足：仅平台管理员（SRE / Platform Admin）可新增全局标准环境")
	}
	for _, existing := range s.envCatalog {
		if existing.Code == code {
			return nil, fmt.Errorf("全局环境标识 %q 已存在", code)
		}
	}
	tpl.Code = code
	tpl.Name = strings.TrimSpace(tpl.Name)
	tpl.Order = len(s.envCatalog) + 1
	s.envCatalog = append(s.envCatalog, tpl)
	s.recordAuditLocked(actorName, actorRole, "add_env_catalog", "env-catalog/"+code, "allowed", fmt.Sprintf("运维新增全局标准环境「%s (%s)」（集群 %s，规则 %s，泳道=%v）", tpl.Name, code, tpl.Cluster, tpl.NamespacePattern, tpl.AllowSwimlane))
	s.persistAsyncLocked()
	cp := tpl
	return &cp, nil
}

func (s *KubeDockService) DeleteEnvironmentTemplate(actor, code string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	actorName, actorRole := s.resolveActorLocked(actor)
	if !s.hasPermissionLocked(actor, "env_catalog:manage") {
		s.recordAuditLocked(actorName, actorRole, "delete_env_catalog", "env-catalog/"+code, "blocked", "越权拦截：仅平台管理员可移除全局环境")
		return errors.New("权限不足：仅平台管理员可删除全局标准环境")
	}
	for i, e := range s.envCatalog {
		if e.Code == code {
			if e.IsProtected {
				return fmt.Errorf("环境 %q 为受保护基础环境，不可删除", code)
			}
			s.envCatalog = append(s.envCatalog[:i], s.envCatalog[i+1:]...)
			s.recordAuditLocked(actorName, actorRole, "delete_env_catalog", "env-catalog/"+code, "allowed", fmt.Sprintf("移除全局标准环境「%s (%s)」", e.Name, code))
			s.persistAsyncLocked()
			return nil
		}
	}
	return fmt.Errorf("environment template %q not found", code)
}

func resolveNamespaceFromPattern(pattern, projectCode, envCode string) string {
	proj := strings.TrimSpace(projectCode)
	if proj == "" {
		proj = "default"
	}
	// Keep short clean suffix when optional {project} placeholder is used
	shortProj := proj
	if idx := strings.Index(proj, "-"); idx > 0 {
		shortProj = proj[:idx]
	}
	if strings.TrimSpace(pattern) == "" {
		return envCode
	}
	return strings.ReplaceAll(pattern, "{project}", shortProj)
}

// EnableAppEnvironment lets a developer opt-in an app to an SRE-defined global standard environment.
// Cluster, Namespace, Approval Policy, and Strategy defaults are automatically inherited from SRE catalog!
func (s *KubeDockService) EnableAppEnvironment(appCode, envCode, actor string) (*EnvState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	actorName, actorRole := s.resolveActorLocked(actor)
	if !s.canWriteAppLocked(actor, appCode) || (envCode == "prod" && actorRole == RoleDeveloper) {
		s.recordAuditLocked(actorName, actorRole, "enable_env", fmt.Sprintf("app/%s/%s", appCode, envCode), "blocked", "只读观察者无权启用环境")
		return nil, errors.New("权限不足：无法启用此部署环境")
	}
	app, ok := s.apps[appCode]
	if !ok {
		return nil, fmt.Errorf("app %q not found", appCode)
	}
	if findEnv(app, envCode) != nil {
		return nil, fmt.Errorf("应用已启用环境 %q", envCode)
	}
	var tpl *EnvironmentTemplate
	for i := range s.envCatalog {
		if s.envCatalog[i].Code == envCode {
			tpl = &s.envCatalog[i]
			break
		}
	}
	if tpl == nil {
		return nil, fmt.Errorf("全局环境目录中不存在 %q，请联系运维先在基础设施中配置", envCode)
	}

	ns := resolveNamespaceFromPattern(tpl.NamespacePattern, app.ProjectCode, tpl.Code)
	var baseManifest cd.ManifestConfig
	if len(app.Environments) > 0 {
		baseManifest = app.Environments[0].Manifest
		baseManifest.EnvVars = []cd.EnvVarSpec{{Key: "APP_ENV", Value: tpl.Code}}
	} else {
		baseManifest = cd.DefaultManifestConfig()
		baseManifest.EnvVars = []cd.EnvVarSpec{{Key: "APP_ENV", Value: tpl.Code}}
	}
	replicas := int32(1)
	if tpl.Code == "staging" || tpl.Code == "prod" {
		replicas = 2
	}
	initImage := fmt.Sprintf("%s:v0.1.0", app.ImageRepository)
	if len(app.Environments) > 0 && app.Environments[0].CurrentImage != "" {
		initImage = app.Environments[0].CurrentImage
	}
	liveYAML := cd.RenderDeploymentYAML(cd.DeploySpec{
		AppCode:      app.Code,
		Environment:  tpl.Code,
		Namespace:    ns,
		WorkloadName: app.Code,
		Image:        initImage,
		Strategy:     tpl.DefaultStrategy,
		ActiveColor:  "blue",
		Replicas:     replicas,
		Manifest:     baseManifest,
	}, "blue")

	newEnv := EnvState{
		Code:           tpl.Code,
		Name:           tpl.Name,
		Cluster:        tpl.Cluster,
		Namespace:      ns,
		Strategy:       tpl.DefaultStrategy,
		ActiveColor:    "blue",
		CurrentImage:   initImage,
		Replicas:       replicas,
		RequireApprove: tpl.RequireApprove,
		Manifest:       baseManifest,
		LiveYAML:       liveYAML,
	}
	app.Environments = append(app.Environments, newEnv)
	s.recordAuditLocked(actorName, actorRole, "enable_env", fmt.Sprintf("app/%s/%s", app.Code, tpl.Code), "allowed", fmt.Sprintf("为应用启用标准环境「%s (%s)」（自动继承集群 %s / ns=%s）", tpl.Name, tpl.Code, tpl.Cluster, ns))
	s.persistAsyncLocked()

	cp := newEnv
	cp.Manifest.EnvVars = append([]cd.EnvVarSpec(nil), newEnv.Manifest.EnvVars...)
	return &cp, nil
}

// --- Feature Swimlanes (Parallel Dev/QA Environments) ---

func (s *KubeDockService) ListSwimlanes(appCode, baseEnv string) []Swimlane {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Swimlane, 0, len(s.swimlanes))
	for _, lane := range s.swimlanes {
		if baseEnv != "" && lane.BaseEnv != baseEnv {
			continue
		}
		if appCode != "" {
			matched := false
			for _, svc := range lane.Services {
				if svc.AppCode == appCode {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		cp := lane
		cp.Services = append([]LaneService(nil), lane.Services...)
		out = append(out, cp)
	}
	return out
}

func (s *KubeDockService) CreateSwimlane(actor, code, name, desc, baseEnv string, ttlDays int) (*Swimlane, error) {
	code = strings.ToLower(strings.TrimSpace(code))
	if !strings.HasPrefix(code, "lane-") {
		code = "lane-" + code
	}
	if !validAppCodeRe.MatchString(code) {
		return nil, errors.New("泳道标识仅支持小写字母、数字和中划线")
	}
	if strings.TrimSpace(name) == "" {
		return nil, errors.New("泳道需求名称不能为空")
	}
	if baseEnv == "" {
		baseEnv = "dev"
	}
	if ttlDays <= 0 || ttlDays > 30 {
		ttlDays = 7
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	actorName, actorRole := s.resolveActorLocked(actor)
	if actorRole == RoleViewer {
		s.recordAuditLocked(actorName, actorRole, "create_swimlane", "swimlane/"+code, "blocked", "只读观察者无权新建泳道")
		return nil, errors.New("权限不足：只读观察者（Viewer）不能创建特性泳道")
	}
	// Verify SRE allows swimlanes on this baseEnv
	envAllowed := false
	for _, tpl := range s.envCatalog {
		if tpl.Code == baseEnv {
			envAllowed = tpl.AllowSwimlane
			break
		}
	}
	if !envAllowed {
		s.recordAuditLocked(actorName, actorRole, "create_swimlane", "swimlane/"+code, "blocked", fmt.Sprintf("运维安全策略拦截：环境 %s 未开放特性泳道", baseEnv))
		return nil, fmt.Errorf("运维环境规范拦截：环境 %q 未开启「允许特性泳道」，仅可在 dev / qa 等研发测试环境创建泳道", baseEnv)
	}
	for _, existing := range s.swimlanes {
		if existing.Code == code {
			return nil, fmt.Errorf("泳道标识 %q 已存在", code)
		}
	}

	now := time.Now()
	lane := Swimlane{
		ID:          s.nextLaneID,
		Code:        code,
		Name:        strings.TrimSpace(name),
		Description: strings.TrimSpace(desc),
		BaseEnv:     baseEnv,
		HeaderKey:   "X-KubeDock-Lane",
		HeaderValue: code,
		PreviewHost: fmt.Sprintf("%s.%s.local", code, baseEnv),
		Owner:       actorName,
		TTLDays:     ttlDays,
		ExpiresAt:   now.Add(time.Duration(ttlDays) * 24 * time.Hour),
		Status:      "active",
		Services:    []LaneService{},
		CreatedAt:   now,
	}
	s.nextLaneID++
	s.swimlanes = append([]Swimlane{lane}, s.swimlanes...)
	s.recordAuditLocked(actorName, actorRole, "create_swimlane", "swimlane/"+code, "allowed", fmt.Sprintf("基于 %s 环境新建特性泳道「%s (%s)」，TTL=%d天", baseEnv, lane.Name, code, ttlDays))
	s.persistAsyncLocked()
	cp := lane
	return &cp, nil
}

// beginLaneOperationLocked serializes live changes without holding s.mu during I/O.
func (s *KubeDockService) beginLaneOperationLocked(code string) (Swimlane, error) {
	if s.activeLanes[code] {
		return Swimlane{}, fmt.Errorf("泳道 %q 正在部署或销毁，请稍后重试", code)
	}
	for _, lane := range s.swimlanes {
		if lane.Code == code {
			s.activeLanes[code] = true
			lane.Services = append([]LaneService(nil), lane.Services...)
			return lane, nil
		}
	}
	return Swimlane{}, fmt.Errorf("泳道 %q 不存在", code)
}

func (s *KubeDockService) endLaneOperation(code string) {
	s.mu.Lock()
	delete(s.activeLanes, code)
	s.mu.Unlock()
}

// DeployToSwimlane deploys an incremental service instance (<app>-<lane>) into a swimlane.
func (s *KubeDockService) DeployToSwimlane(ctx context.Context, laneCode, appCode, branch, image, actor string, liveK8s bool) (*Swimlane, error) {
	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	if !s.canWriteAppLocked(actor, appCode) {
		s.mu.Unlock()
		return nil, errors.New("权限不足：无法部署该应用到泳道")
	}
	app, ok := s.apps[appCode]
	if !ok {
		s.mu.Unlock()
		return nil, fmt.Errorf("应用 %q 不存在", appCode)
	}
	lane, err := s.beginLaneOperationLocked(laneCode)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	defer s.endLaneOperation(laneCode)
	if lane.Status != "active" || !lane.ExpiresAt.After(time.Now()) {
		s.mu.Unlock()
		return nil, errors.New("泳道已到期，无法部署")
	}
	if actorRole != RolePlatformAdmin && lane.Owner != actorName {
		s.mu.Unlock()
		return nil, errors.New("权限不足，仅泳道负责人或管理员可以部署")
	}
	for _, entry := range lane.Services {
		if entry.AppCode == appCode && entry.LiveK8s && !liveK8s {
			s.mu.Unlock()
			return nil, errors.New("不能用模拟部署覆盖真实泳道实例")
		}
	}
	baseEnv := findEnv(app, lane.BaseEnv)
	ns := fmt.Sprintf("%s-%s", lane.BaseEnv, app.ProjectCode)
	manifest := cd.DefaultManifestConfig()
	if baseEnv != nil {
		ns = baseEnv.Namespace
		manifest = baseEnv.Manifest
	}
	if strings.TrimSpace(branch) == "" {
		branch = "feat/" + strings.TrimPrefix(laneCode, "lane-")
	}
	if strings.TrimSpace(image) == "" {
		if liveK8s {
			image = "nginx:1.27-alpine"
		} else {
			image = fmt.Sprintf("%s:%s", app.ImageRepository, laneCode)
		}
	}
	workloadName := fmt.Sprintf("%s-%s", app.Code, laneCode)
	cluster := ""
	var k8s *cd.K8sDeployer
	if liveK8s {
		if baseEnv == nil {
			s.mu.Unlock()
			return nil, errors.New("泳道基准环境不存在")
		}
		cluster = baseEnv.Cluster
		for _, prev := range lane.Services {
			if prev.AppCode == appCode && prev.LiveK8s && (laneCluster(prev) != cluster || prev.Namespace != ns) {
				s.mu.Unlock()
				return nil, errors.New("泳道实例的部署目标已变更，请先清理原实例")
			}
		}
		client, err := s.clusterLocked(cluster, true)
		if err != nil {
			s.mu.Unlock()
			return nil, err
		}
		k8s = client
	}
	var pullSecret *cd.RegistryPullSecret
	if k8s != nil {
		var err error
		pullSecret, err = s.registryPullSecretLocked(s.apps[appCode], image, "k8s_live")
		if err != nil {
			s.mu.Unlock()
			return nil, err
		}
	}

	s.mu.Unlock()

	routing := cd.SwimlaneRouting{Mode: "service_only", Note: "模拟部署"}
	var deployErr error
	if liveK8s && k8s != nil {
		spec := cd.DeploySpec{
			AppCode:            workloadName,
			RegistryPullSecret: pullSecret,
			Environment:        lane.BaseEnv,
			Namespace:          ns,
			WorkloadName:       workloadName,
			Image:              image,
			Strategy:           cd.StrategyRolling,
			Replicas:           1,
			Manifest:           manifest,
		}
		routing, deployErr = k8s.DeploySwimlane(ctx, spec, lane.Code, lane.HeaderKey)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	var current *Swimlane
	for i := range s.swimlanes {
		if s.swimlanes[i].Code == laneCode && s.swimlanes[i].ID == lane.ID {
			current = &s.swimlanes[i]
			break
		}
	}
	if current == nil {
		return nil, fmt.Errorf("泳道 %q 已变更", laneCode)
	}
	entry := LaneService{Cluster: cluster,
		AppCode:      app.Code,
		AppName:      app.Name,
		Branch:       branch,
		Image:        image,
		Namespace:    ns,
		WorkloadName: workloadName,
		Replicas:     1,
		LiveK8s:      liveK8s,
		RoutingMode:  routing.Mode,
		IngressName:  routing.IngressName,
		RoutingNote:  routing.Note,
		DeployedBy:   actorName,
		DeployedAt:   time.Now(),
	}
	replaced := false
	for i := range current.Services {
		if current.Services[i].AppCode == app.Code {
			current.Services[i] = entry
			replaced = true
			break
		}
	}
	if !replaced {
		current.Services = append(current.Services, entry)
	}
	// Keep the workload target so cleanup can retry after a partial deployment.
	if deployErr != nil {
		s.recordAuditLocked(actorName, actorRole, "deploy_swimlane", "swimlane/"+laneCode+"/"+appCode, "failed", routing.Note)
		s.persistAsyncLocked()
		return nil, fmt.Errorf("真实 K8s 泳道部署失败: %w", deployErr)
	}
	s.recordAuditLocked(actorName, actorRole, "deploy_swimlane", fmt.Sprintf("swimlane/%s/%s", laneCode, app.Code), "allowed", fmt.Sprintf("向泳道「%s」部署增量实例 %s（镜像 %s，realK8s=%v）", lane.Name, workloadName, image, liveK8s))
	s.persistAsyncLocked()

	cp := *current
	cp.Services = append([]LaneService(nil), current.Services...)
	return &cp, nil
}

func (s *KubeDockService) DeleteSwimlane(actor, laneCode string) error {
	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	if actorRole == RoleViewer {
		s.mu.Unlock()
		return errors.New("权限不足：只读观察者不能销毁泳道")
	}
	snapshot, err := s.beginLaneOperationLocked(laneCode)
	if err == nil && actorRole != RolePlatformAdmin && snapshot.Owner != actorName {
		delete(s.activeLanes, laneCode)
		s.mu.Unlock()
		return errors.New("权限不足，仅泳道负责人或管理员可以删除")
	}

	s.mu.Unlock()
	if err != nil {
		return err
	}
	defer s.endLaneOperation(laneCode)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return s.cleanSwimlane(ctx, snapshot, actorName, actorRole, "delete_swimlane")
}

func (s *KubeDockService) cleanSwimlane(ctx context.Context, snapshot Swimlane, actorName string, actorRole Role, action string) error {
	laneCode := snapshot.Code
	for _, svc := range snapshot.Services {
		if !svc.LiveK8s {
			continue
		}
		s.mu.RLock()
		k8s, err := s.clusterLocked(laneCluster(svc), true)
		s.mu.RUnlock()
		if err != nil {
			return err
		}
		if err := k8s.DeleteSwimlaneWorkload(ctx, svc.Namespace, svc.WorkloadName); err != nil {
			return fmt.Errorf("清理泳道实例 %s 失败: %w", svc.WorkloadName, err)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, lane := range s.swimlanes {
		if lane.Code == laneCode && lane.ID == snapshot.ID {
			s.swimlanes = append(s.swimlanes[:i], s.swimlanes[i+1:]...)
			s.recordAuditLocked(actorName, actorRole, action, "swimlane/"+laneCode, "allowed", fmt.Sprintf("清理特性泳道「%s (%s)」，回收 %d 个增量服务实例", lane.Name, laneCode, len(lane.Services)))
			s.persistAsyncLocked()
			return nil
		}
	}
	return fmt.Errorf("泳道 %q 已变更", laneCode)
}

func laneCluster(s LaneService) string {
	if s.Cluster == "" {
		return localCluster
	}
	return s.Cluster
}
