package service

import (
	"context"
	"fmt"
	"time"

	"github.com/kubedock/kubedock/internal/engine/cd"
)

type SyncDriftResult struct {
	Report   *cd.DriftReport `json:"report"`
	Logs     []cd.LogEntry   `json:"logs"`
	LiveMode bool            `json:"live_mode"`
	SyncedAt time.Time       `json:"synced_at"`
}

func (s *KubeDockService) driftSpec(appCode, envCode string) (cd.DeploySpec, *cd.K8sDeployer, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	a := s.apps[appCode]
	if a == nil {
		return cd.DeploySpec{}, nil, fmt.Errorf("app %q not found", appCode)
	}
	e := findEnv(a, envCode)
	if e == nil {
		return cd.DeploySpec{}, nil, fmt.Errorf("environment %q not found", envCode)
	}
	spec := cd.DeploySpec{AppCode: a.Code, Environment: e.Code, Namespace: e.Namespace, WorkloadName: a.Code, Image: e.CurrentImage, Strategy: e.Strategy, ActiveColor: e.ActiveColor, Replicas: e.Replicas, Manifest: e.Manifest}
	d, err := s.clusterLocked(e.Cluster, false)
	return spec, d, err
}

func (s *KubeDockService) GetEnvDriftReport(ctx context.Context, appCode, envCode string) (*cd.DriftReport, error) {
	spec, d, e := s.driftSpec(appCode, envCode)
	if e != nil {
		return nil, e
	}
	if d != nil {
		return d.InspectDriftAndTree(ctx, spec)
	}
	r := &cd.DriftReport{SyncStatus: "Synced", LiveK8s: false, Namespace: spec.Namespace, WorkloadName: spec.WorkloadName, CheckedAt: time.Now(), Summary: "模拟模式：平台配置与期望状态一致", Drifts: []cd.DriftItem{}, Resources: []cd.ResourceNode{}}
	parent := ""
	if spec.Manifest.EnableIngress {
		parent = "ingress/" + spec.WorkloadName
		r.Resources = append(r.Resources, cd.ResourceNode{ID: parent, Kind: "Ingress", Name: spec.WorkloadName, Namespace: spec.Namespace, Status: "Healthy", Detail: spec.Manifest.IngressHost})
	}
	sid := "service/" + spec.WorkloadName
	r.Resources = append(r.Resources, cd.ResourceNode{ID: sid, Kind: "Service", Name: spec.WorkloadName, Namespace: spec.Namespace, Status: "Healthy", Detail: fmt.Sprintf(":%d", spec.Manifest.Port), ParentID: parent})
	did := "deployment/" + spec.WorkloadName
	r.Resources = append(r.Resources, cd.ResourceNode{ID: did, Kind: "Deployment", Name: spec.WorkloadName, Namespace: spec.Namespace, Status: "Synced", Detail: fmt.Sprintf("%d/%d Ready", spec.Replicas, spec.Replicas), ParentID: sid})
	for i := int32(0); i < spec.Replicas; i++ {
		id := fmt.Sprintf("pod/%s-%d", spec.WorkloadName, i)
		r.Resources = append(r.Resources, cd.ResourceNode{ID: id, Kind: "Pod", Name: fmt.Sprintf("%s-%d", spec.WorkloadName, i), Namespace: spec.Namespace, Status: "Healthy", Detail: "Running · mock node · 0 restarts", ParentID: did})
	}
	return r, nil
}

func (s *KubeDockService) SyncEnvToDesired(ctx context.Context, appCode, envCode, actor string) (*SyncDriftResult, error) {
	s.mu.Lock()
	name, role := s.resolveActorLocked(actor)
	app := s.apps[appCode]
	if app == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("app %q not found", appCode)
	}
	env := findEnv(app, envCode)
	if env == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("environment %q not found", envCode)
	}
	blocked := s.driftGuardLocked(app, envCode, actor, "cluster:drift_sync")
	if blocked != "" {
		s.recordAuditLocked(name, role, "sync_drift", fmt.Sprintf("app/%s/%s", appCode, envCode), "blocked", blocked)
		s.mu.Unlock()
		return nil, fmt.Errorf("%s", blocked)
	}
	key := appCode + ":" + envCode
	if s.busyLocked(s.envKeysLocked(key)) {
		s.mu.Unlock()
		return nil, fmt.Errorf("environment %s already has an active operation", envCode)
	}
	d, err := s.clusterLocked(env.Cluster, false)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	if d != nil && s.mockImageLocked(appCode, env.CurrentImage) {
		s.mu.Unlock()
		return nil, fmt.Errorf("禁止将 Mock 演练镜像同步到真实集群")
	}
	var pullSecret *cd.RegistryPullSecret
	if d != nil {
		pullSecret, err = s.registryPullSecretLocked(app, env.CurrentImage, "k8s_live")
		if err != nil {
			s.mu.Unlock()
			return nil, err
		}
	}

	unlockWrite := s.claimLocked(s.envKeysLocked(key))
	if unlockWrite == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("目标正在变更或无法取得写锁")
	}
	spec := cd.DeploySpec{RegistryPullSecret: pullSecret, AppCode: app.Code, Environment: env.Code, Namespace: env.Namespace, WorkloadName: app.Code, Image: env.CurrentImage, PreviousImage: env.CurrentImage, Strategy: env.Strategy, ActiveColor: env.ActiveColor, Replicas: env.Replicas, Manifest: env.Manifest}
	deployer := s.cdDeployer
	live := d != nil
	if live {
		deployer = d
	}
	s.mu.Unlock()
	defer func() { s.mu.Lock(); unlockWrite(); s.mu.Unlock() }()
	if spec.Strategy == cd.StrategyBlueGreen && spec.ActiveColor != "" {
		if spec.ActiveColor == "green" {
			spec.ActiveColor = "blue"
		} else {
			spec.ActiveColor = "green"
		}
	}
	if spec.Strategy == cd.StrategyCanary {
		spec.Strategy = cd.StrategyRolling
	}
	logs := []cd.LogEntry{}
	res, err := deployer.Deploy(ctx, spec, func(l cd.LogEntry) { logs = append(logs, l) })
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	if current := findEnv(s.apps[appCode], envCode); live && current != nil {
		current.LiveYAML = res.RenderedYAML
	}
	s.recordAuditLocked(name, role, "sync_drift", fmt.Sprintf("app/%s/%s", appCode, envCode), "allowed", "按平台期望配置执行一键同步纠偏")
	s.persistAsyncLocked()
	s.mu.Unlock()
	report, err := s.GetEnvDriftReport(ctx, appCode, envCode)
	if err != nil {
		return nil, err
	}
	return &SyncDriftResult{Report: report, Logs: logs, LiveMode: live, SyncedAt: time.Now()}, nil
}

func (s *KubeDockService) AdoptLiveToEnv(ctx context.Context, appCode, envCode, actor string) (*SyncDriftResult, error) {
	s.mu.Lock()
	name, role := s.resolveActorLocked(actor)
	app := s.apps[appCode]
	if app == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("app %q not found", appCode)
	}
	env := findEnv(app, envCode)
	if env == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("environment %q not found", envCode)
	}
	if reason := s.driftGuardLocked(app, envCode, actor, "cluster:drift_adopt"); reason != "" {
		s.recordAuditLocked(name, role, "adopt_live_drift", fmt.Sprintf("app/%s/%s", appCode, envCode), "blocked", reason)
		s.mu.Unlock()
		return nil, fmt.Errorf("%s", reason)
	}
	key := appCode + ":" + envCode
	if s.busyLocked(s.envKeysLocked(key)) {
		s.mu.Unlock()
		return nil, fmt.Errorf("environment %s already has an active operation", envCode)
	}
	d, err := s.clusterLocked(env.Cluster, false)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	unlockWrite := s.claimLocked(s.envKeysLocked(key))
	if unlockWrite == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("目标正在变更或无法取得写锁")
	}
	spec := cd.DeploySpec{AppCode: app.Code, Environment: env.Code, Namespace: env.Namespace, WorkloadName: app.Code, Image: env.CurrentImage, Strategy: env.Strategy, ActiveColor: env.ActiveColor, Replicas: env.Replicas, Manifest: env.Manifest}

	if d == nil {
		s.recordAuditLocked(name, role, "adopt_live_drift", fmt.Sprintf("app/%s/%s", appCode, envCode), "allowed", "模拟模式下无实时集群状态，未修改平台配置")
		unlockWrite()
		s.mu.Unlock()
		report, e := s.GetEnvDriftReport(ctx, appCode, envCode)
		return &SyncDriftResult{Report: report, Logs: []cd.LogEntry{}, LiveMode: false, SyncedAt: time.Now()}, e
	}
	s.mu.Unlock()
	defer func() { s.mu.Lock(); unlockWrite(); s.mu.Unlock() }()
	live, e := d.CaptureLiveEnvState(ctx, spec)
	if e != nil {
		return nil, e
	}
	s.mu.Lock()
	env = findEnv(s.apps[appCode], envCode)
	if env == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("environment %q no longer exists", envCode)
	}
	if live.Replicas >= 0 {
		env.Replicas = live.Replicas
	}
	if live.Image != "" {
		env.CurrentImage = live.Image
	}
	if live.CPULimit != "" {
		env.Manifest.CPULimit = live.CPULimit
	}
	if live.MemoryLimit != "" {
		env.Manifest.MemoryLimit = live.MemoryLimit
	}
	if live.ContainerPort > 0 {
		env.Manifest.Port = live.ContainerPort
	}
	env.Manifest.EnableIngress = live.EnableIngress
	env.Manifest.IngressHost = live.IngressHost
	updated := cd.DeploySpec{AppCode: appCode, Environment: envCode, Namespace: env.Namespace, WorkloadName: appCode, Image: env.CurrentImage, Strategy: env.Strategy, ActiveColor: env.ActiveColor, Replicas: env.Replicas, Manifest: env.Manifest}
	targetColor := ""
	if env.Strategy == cd.StrategyBlueGreen {
		targetColor = env.ActiveColor
	}
	env.LiveYAML = cd.RenderDeploymentYAML(updated, targetColor)
	s.recordAuditLocked(name, role, "adopt_live_drift", fmt.Sprintf("app/%s/%s", appCode, envCode), "allowed", fmt.Sprintf("从线上 %s 吸收副本、镜像及资源配置", live.WorkloadName))
	s.persistAsyncLocked()
	s.mu.Unlock()
	report, e := d.InspectDriftAndTree(ctx, updated)
	if e != nil {
		return nil, e
	}
	return &SyncDriftResult{Report: report, Logs: []cd.LogEntry{}, LiveMode: true, SyncedAt: time.Now()}, nil
}

func (s *KubeDockService) driftGuardLocked(app *AppSummary, envCode, actor, action string) string {
	appCode := app.Code
	blocked := ""
	if s.appDecisionLocked(actor, appCode, envCode, action).Decision != Allow {
		blocked = "当前用户无权修改环境配置"
	} else if envCode == "prod" && s.freeze.Enabled {
		blocked = "全局生产封网生效中：禁止同步或吸收线上配置"
	} else if envCode == "prod" && s.computeOrphanWarningLocked(app) != "" {
		blocked = "孤儿服务拦截：" + s.computeOrphanWarningLocked(app)
	}
	return blocked
}
