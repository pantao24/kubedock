package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/kubedock/kubedock/internal/engine/cd"
)

// ClusterMetricPoint records one real sampled cluster utilization point for trend charts.
type ClusterMetricPoint struct {
	Timestamp            time.Time `json:"timestamp"`
	Label                string    `json:"label"`
	CPURequestPct        float64   `json:"cpu_request_pct"`
	CPULimitPct          float64   `json:"cpu_limit_pct"`
	MemoryRequestPct     float64   `json:"memory_request_pct"`
	MemoryLimitPct       float64   `json:"memory_limit_pct"`
	PodUsagePct          float64   `json:"pod_usage_pct"`
	PodsRunning          int       `json:"pods_running"`
	PodsPending          int       `json:"pods_pending"`
	PodsFailed           int       `json:"pods_failed"`
	WarningEvents        int       `json:"warning_events"`
	CPURequestedMillis   int64     `json:"cpu_requested_millis"`
	MemoryRequestedBytes int64     `json:"memory_requested_bytes"`
}

// ClusterDetailResponse combines stored cluster metadata, SRE bindings, and live K8s telemetry.
type ClusterDetailResponse struct {
	Cluster   ClusterConfig        `json:"cluster"`
	BoundEnvs []string             `json:"bound_envs"`
	Live      bool                 `json:"live"`
	Error     string               `json:"error,omitempty"`
	Overview  *cd.ClusterOverview  `json:"overview,omitempty"`
	Nodes     []cd.NodeInfo        `json:"nodes"`
	History   []ClusterMetricPoint `json:"history"`
}

func roundPct(used, total int64) float64 {
	if total <= 0 {
		return 0
	}
	v := float64(used) * 100.0 / float64(total)
	if v > 200 {
		v = 200
	}
	return float64(int(v*10+0.5)) / 10.0
}

func (s *KubeDockService) clusterByIDLocked(id int64) (ClusterConfig, *cd.K8sDeployer, error) {
	for _, c := range s.clusters {
		if c.ID != id {
			continue
		}
		if d := s.clusterDeployers[c.ID]; d != nil {
			return c, d, nil
		}
		if c.ID == 1 && c.Name == localCluster && s.k8sDeployer != nil {
			return c, s.k8sDeployer, nil
		}
		return c, nil, fmt.Errorf("集群 %q 未连接真实 K8s，请配置并测试目标集群的 kubeconfig", c.Name)
	}
	return ClusterConfig{}, nil, fmt.Errorf("cluster %d not found", id)
}

func (s *KubeDockService) boundEnvCodesLocked(clusterName string) []string {
	var out []string
	for _, tpl := range s.envCatalog {
		if tpl.Cluster == clusterName {
			out = append(out, tpl.Code)
		}
	}
	return out
}

// consoleRead authorizes explicit targets before contacting Kubernetes. Collection
// reads with no target are narrowed by the returned visibility map.
func (s *KubeDockService) consoleRead(id int64, ns, actor, operation string, collection bool, deployment ...string) (*ClusterPermissionSummary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.resolveClusterPermissionsLocked(id, actor, ns)
	if err != nil {
		return nil, err
	}
	if p.RoleCode == "" {
		err = errors.New("权限不足：需要有效的在职成员及角色")
	} else if !collection || (strings.TrimSpace(ns) != "" && strings.TrimSpace(ns) != "all") {
		err = p.authorize(ns, "read")
		if !collection && p.Namespaces[ns].shared && (len(deployment) == 0 || p.Namespaces[ns].deployments[deployment[0]] == "") {
			err = errors.New("权限不足：共享空间未验证资源归属")
		}
	}
	name, role := s.resolveActorLocked(actor)
	target := fmt.Sprintf("cluster/%d/%s", id, ns)
	if err != nil {
		s.recordAuditLocked(name, role, operation, target, "blocked", err.Error())
		return nil, err
	}
	s.recordAuditLocked(name, role, operation, target, "allowed", "已校验命名空间读取范围")
	return p, nil
}

// GetClusterOverview returns live node & capacity telemetry for one registered cluster.
func (s *KubeDockService) GetClusterOverview(ctx context.Context, id int64, actor string) (*ClusterDetailResponse, error) {
	perms, err := s.consoleRead(id, "", actor, "get_cluster_overview", true)
	if err != nil {
		return nil, err
	}
	s.mu.RLock()
	cfg, d, err := s.clusterByIDLocked(id)
	bound := s.boundEnvCodesLocked(cfg.Name)
	s.mu.RUnlock()

	if cfg.ID == 0 {
		return nil, err
	}
	resp := &ClusterDetailResponse{
		Cluster:   cfg,
		BoundEnvs: bound,
		Nodes:     []cd.NodeInfo{},
		History:   []ClusterMetricPoint{},
	}
	if d == nil {
		resp.Live = false
		resp.Error = err.Error()
		return resp, nil
	}

	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	ov, nodes, qerr := d.GetClusterOverview(qctx)
	if qerr != nil {
		resp.Live = false
		resp.Error = fmt.Sprintf("查询集群实时状态失败：%v", qerr)
		return resp, nil
	}
	resp.Live = true
	ov.NamespaceUsage = slices.DeleteFunc(ov.NamespaceUsage, func(v cd.NamespaceUsage) bool {
		return !perms.canRead(v.Namespace) || perms.Namespaces[v.Namespace].shared
	})
	resp.Overview = ov
	resp.Nodes = nodes

	point := ClusterMetricPoint{
		Timestamp:            ov.CheckedAt,
		Label:                ov.CheckedAt.Format("15:04:05"),
		CPURequestPct:        roundPct(ov.CPURequestedMillis, ov.CPUAllocatableMillis),
		CPULimitPct:          roundPct(ov.CPULimitMillis, ov.CPUAllocatableMillis),
		MemoryRequestPct:     roundPct(ov.MemoryRequestedBytes, ov.MemoryAllocatableBytes),
		MemoryLimitPct:       roundPct(ov.MemoryLimitBytes, ov.MemoryAllocatableBytes),
		PodUsagePct:          roundPct(int64(ov.PodTotal), ov.PodCapacityTotal),
		PodsRunning:          ov.PodRunning,
		PodsPending:          ov.PodPending,
		PodsFailed:           ov.PodFailed,
		WarningEvents:        ov.WarningEvents,
		CPURequestedMillis:   ov.CPURequestedMillis,
		MemoryRequestedBytes: ov.MemoryRequestedBytes,
	}

	// Sync freshly observed version and node count back onto cluster metadata and append telemetry sample.
	s.mu.Lock()
	for i := range s.clusters {
		if s.clusters[i].ID == id {
			if ov.K8sVersion != "" {
				s.clusters[i].K8sVersion = ov.K8sVersion
			}
			s.clusters[i].NodeCount = ov.NodeCount
			s.clusters[i].Status = "connected"
			s.clusters[i].LastCheckedAt = ov.CheckedAt
			resp.Cluster = s.clusters[i]
			break
		}
	}
	if s.clusterMetrics == nil {
		s.clusterMetrics = make(map[int64][]ClusterMetricPoint)
	}
	hist := s.clusterMetrics[id]
	if len(hist) == 0 || point.Timestamp.Sub(hist[len(hist)-1].Timestamp) >= 4*time.Second {
		hist = append(hist, point)
		if len(hist) > 36 {
			hist = hist[len(hist)-36:]
		}
		s.clusterMetrics[id] = hist
	}
	resp.History = append([]ClusterMetricPoint(nil), hist...)
	s.mu.Unlock()
	return resp, nil
}

// SetClusterNodeCordoned toggles scheduling on a cluster node.
func (s *KubeDockService) SetClusterNodeCordoned(ctx context.Context, id int64, nodeName string, cordoned bool, actor string) (*cd.NodeInfo, error) {
	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	cfg, d, err := s.clusterByIDLocked(id)
	authErr := s.authorizeClusterActionLocked(id, "", "cluster:node_cordon", actor)
	if authErr != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_node_cordon", fmt.Sprintf("cluster/%d/node/%s", id, nodeName), "blocked", authErr.Error())
		s.mu.Unlock()
		return nil, authErr
	}
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}

	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	info, err := d.SetNodeCordoned(qctx, nodeName, cordoned)
	actionText := "恢复调度 (Uncordon)"
	if cordoned {
		actionText = "禁止调度 (Cordon)"
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_node_cordon", fmt.Sprintf("cluster/%s/node/%s", cfg.Name, nodeName), "blocked", fmt.Sprintf("%s 失败：%v", actionText, err))
		return nil, err
	}
	s.recordAuditLocked(actorName, actorRole, "cluster_node_cordon", fmt.Sprintf("cluster/%s/node/%s", cfg.Name, nodeName), "allowed", fmt.Sprintf("已对节点 %s 执行 %s", nodeName, actionText))
	return info, nil
}

// ListClusterNamespaces lists all Namespaces in a live cluster.
func (s *KubeDockService) ListClusterNamespaces(ctx context.Context, id int64, actor string) ([]cd.NamespaceInfo, error) {
	perms, err := s.consoleRead(id, "", actor, "list_cluster_namespaces", true)
	if err != nil {
		return nil, err
	}
	s.mu.RLock()
	_, d, err := s.clusterByIDLocked(id)
	s.mu.RUnlock()
	if err != nil {
		return nil, err
	}
	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	items, err := d.ListNamespaces(qctx)
	return slices.DeleteFunc(items, func(v cd.NamespaceInfo) bool { return !perms.canRead(v.Name) }), err
}

// CreateClusterNamespace creates a new Namespace in a live cluster.
func (s *KubeDockService) CreateClusterNamespace(ctx context.Context, id int64, name, actor string) (*cd.NamespaceInfo, error) {
	return s.CreateClusterNamespaceWithLabels(ctx, id, name, nil, actor)
}

// CreateClusterNamespaceWithLabels creates a new Namespace with optional custom K8s labels.
func (s *KubeDockService) CreateClusterNamespaceWithLabels(ctx context.Context, id int64, name string, extraLabels map[string]string, actor string) (*cd.NamespaceInfo, error) {
	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	cfg, d, err := s.clusterByIDLocked(id)
	authErr := s.authorizeClusterActionLocked(id, name, "cluster:namespace_create", actor)
	if authErr != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_create_namespace", fmt.Sprintf("cluster/%d/ns/%s", id, name), "blocked", authErr.Error())
		s.mu.Unlock()
		return nil, authErr
	}
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}

	labels := map[string]string{
		"kubedock.io/created-by": actor,
	}
	for k, v := range extraLabels {
		kk := strings.TrimSpace(k)
		vv := strings.TrimSpace(v)
		if kk != "" && vv != "" && kk != "kubedock.io/created-by" {
			labels[kk] = vv
		}
	}

	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	created, err := d.CreateNamespace(qctx, name, labels, actor)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_create_namespace", fmt.Sprintf("cluster/%s/ns/%s", cfg.Name, name), "blocked", fmt.Sprintf("创建命名空间失败：%v", err))
		return nil, err
	}
	s.recordAuditLocked(actorName, actorRole, "cluster_create_namespace", fmt.Sprintf("cluster/%s/ns/%s", cfg.Name, created.Name), "allowed", fmt.Sprintf("在集群 %s 中新建命名空间 %s", cfg.Name, created.Name))
	return created, nil
}

// ListClusterWorkloads lists Deployments and Pods for a cluster/namespace.
func (s *KubeDockService) ListClusterWorkloads(ctx context.Context, id int64, namespace, actor string) ([]cd.ClusterDeploymentInfo, []cd.ClusterPodInfo, error) {
	perms, err := s.consoleRead(id, namespace, actor, "list_cluster_workloads", true)
	if err != nil {
		return nil, nil, err
	}
	s.mu.RLock()
	_, d, err := s.clusterByIDLocked(id)
	s.mu.RUnlock()
	if err != nil {
		return nil, nil, err
	}
	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	deps, pods, err := d.ListClusterWorkloads(qctx, namespace)
	deps = slices.DeleteFunc(deps, func(v cd.ClusterDeploymentInfo) bool {
		return !perms.canRead(v.Namespace) || perms.Namespaces[v.Namespace].shared && (perms.Namespaces[v.Namespace].deployments[v.Name] == "" || perms.Namespaces[v.Namespace].deployments[v.Name] != v.Labels["app"] || !v.ManagedByKubeDock)
	})
	pods = slices.DeleteFunc(pods, func(v cd.ClusterPodInfo) bool {
		return !perms.canRead(v.Namespace) || perms.Namespaces[v.Namespace].shared
	})
	return deps, pods, err
}

// ListClusterWorkloadsBundle lists Deployments, StatefulSets, DaemonSets, Jobs, CronJobs, and Pods.
func (s *KubeDockService) ListClusterWorkloadsBundle(ctx context.Context, id int64, namespace, actor string) (*cd.ClusterWorkloadsBundle, error) {
	perms, err := s.consoleRead(id, namespace, actor, "list_cluster_workloads_bundle", true)
	if err != nil {
		return nil, err
	}
	s.mu.RLock()
	_, d, err := s.clusterByIDLocked(id)
	s.mu.RUnlock()
	if err != nil {
		return nil, err
	}
	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	b, err := d.ListClusterWorkloadsBundle(qctx, namespace)
	if err != nil {
		return nil, err
	}
	b.Deployments = slices.DeleteFunc(b.Deployments, func(v cd.ClusterDeploymentInfo) bool {
		return !perms.canRead(v.Namespace) || perms.Namespaces[v.Namespace].shared && (perms.Namespaces[v.Namespace].deployments[v.Name] == "" || perms.Namespaces[v.Namespace].deployments[v.Name] != v.Labels["app"] || !v.ManagedByKubeDock)
	})
	b.StatefulSets = slices.DeleteFunc(b.StatefulSets, func(v cd.ClusterStatefulSetInfo) bool {
		return !perms.canRead(v.Namespace) || perms.Namespaces[v.Namespace].shared
	})
	b.DaemonSets = slices.DeleteFunc(b.DaemonSets, func(v cd.ClusterDaemonSetInfo) bool {
		return !perms.canRead(v.Namespace) || perms.Namespaces[v.Namespace].shared
	})
	b.Jobs = slices.DeleteFunc(b.Jobs, func(v cd.ClusterJobInfo) bool {
		return !perms.canRead(v.Namespace) || perms.Namespaces[v.Namespace].shared
	})
	b.CronJobs = slices.DeleteFunc(b.CronJobs, func(v cd.ClusterCronJobInfo) bool {
		return !perms.canRead(v.Namespace) || perms.Namespaces[v.Namespace].shared
	})
	b.Pods = slices.DeleteFunc(b.Pods, func(v cd.ClusterPodInfo) bool {
		return !perms.canRead(v.Namespace) || perms.Namespaces[v.Namespace].shared
	})
	return b, nil
}

// ScaleClusterDeployment scales a Deployment inside a live cluster.
func (s *KubeDockService) ScaleClusterDeployment(ctx context.Context, id int64, namespace, name string, replicas int32, actor string) (*cd.ClusterDeploymentInfo, error) {
	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	cfg, d, err := s.clusterByIDLocked(id)
	authErr := s.evaluateTargetLocked(id, namespace, "resource:scale", actor, name).direct()
	a, env, unique := s.bindingLocked(cfg.Name, namespace, name)
	keys := scaleKeys(cfg.Name, namespace, name, a, env)
	if authErr == nil && (!unique || s.busyLocked(keys)) {
		authErr = errors.New("部署目标冲突或已有操作正在执行")
	}
	if authErr == nil && s.freeze.Enabled && (cfg.Environment == "prod" || strings.HasPrefix(namespace, "prod-") || env != nil && env.Code == "prod") {
		authErr = errors.New("生产封网中")
	}
	if authErr != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_scale_deployment", fmt.Sprintf("cluster/%d/%s/%s", id, namespace, name), "blocked", authErr.Error())
		s.mu.Unlock()
		return nil, authErr
	}
	release := s.claimLocked(keys)
	if release == nil {
		s.mu.Unlock()
		return nil, errors.New("目标正在变更或无法取得写锁")
	}
	defer func() { s.mu.Lock(); release(); s.mu.Unlock() }()
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}

	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	base, err := d.ReadScaleBase(qctx, namespace, name)
	var dep *cd.ClusterDeploymentInfo
	if err == nil && a != nil && (!base.Managed || base.App != a.Code) {
		err = errors.New("权限不足：无法验证部署归属")
	}
	if err == nil {
		dep, err = d.ScaleIfUnchanged(qctx, namespace, name, base, replicas, actor, "", 0)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_scale_deployment", fmt.Sprintf("cluster/%s/%s/%s", cfg.Name, namespace, name), "blocked", "扩缩容失败")
		return nil, err
	}
	a, env, _ = s.bindingLocked(cfg.Name, namespace, name)
	syncScale(a, env, replicas)
	s.persistAsyncLocked()
	s.recordAuditLocked(actorName, actorRole, "cluster_scale_deployment", fmt.Sprintf("cluster/%s/%s/%s", cfg.Name, namespace, name), "allowed", fmt.Sprintf("调整副本数为 %d", replicas))
	return dep, nil
}

// RestartClusterDeployment triggers a rolling restart on a Deployment.
func (s *KubeDockService) RestartClusterDeployment(ctx context.Context, id int64, namespace, name, actor string) error {
	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	cfg, d, err := s.clusterByIDLocked(id)
	authErr := s.evaluateTargetLocked(id, namespace, "resource:restart", actor, name).direct()
	var expected string
	if authErr == nil {
		perms, _ := s.resolveClusterPermissionsLocked(id, actor, namespace)
		expected = perms.Namespaces[namespace].deployments[name]
	}
	if authErr == nil {
		var release func()
		release, authErr = s.claimConsoleLocked(cfg.Name, namespace, "deployment", name)
		if release != nil {
			defer release()
		}
	}
	if authErr != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_restart_deployment", fmt.Sprintf("cluster/%d/%s/%s", id, namespace, name), "blocked", authErr.Error())
		s.mu.Unlock()
		return authErr
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}

	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	err = d.RestartDeployment(qctx, namespace, name, actor, expected)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_restart_deployment", fmt.Sprintf("cluster/%s/%s/%s", cfg.Name, namespace, name), "blocked", "滚动重启失败")
		return err
	}
	s.recordAuditLocked(actorName, actorRole, "cluster_restart_deployment", fmt.Sprintf("cluster/%s/%s/%s", cfg.Name, namespace, name), "allowed", "触发 Deployment 滚动重启")
	return nil
}

// GetClusterDeploymentYAML fetches live YAML of a Deployment.
func (s *KubeDockService) GetClusterDeploymentYAML(ctx context.Context, id int64, namespace, name, actor string) (string, error) {
	perms, err := s.consoleRead(id, namespace, actor, "get_cluster_deployment_yaml", false, name)
	if err != nil {
		return "", err
	}
	s.mu.RLock()
	_, d, err := s.clusterByIDLocked(id)
	s.mu.RUnlock()
	if err != nil {
		return "", err
	}
	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return d.GetDeploymentYAML(qctx, namespace, name, perms.Namespaces[namespace].deployments[name])
}

// GetClusterPodYAML fetches live YAML of a Pod.
func (s *KubeDockService) GetClusterPodYAML(ctx context.Context, id int64, namespace, podName, actor string) (string, error) {
	_, err := s.consoleRead(id, namespace, actor, "get_cluster_pod_yaml", false)
	if err != nil {
		return "", err
	}
	s.mu.RLock()
	_, d, err := s.clusterByIDLocked(id)
	s.mu.RUnlock()
	if err != nil {
		return "", err
	}
	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return d.GetClusterPodYAML(qctx, namespace, podName)
}

// GetClusterPodLogs fetches container logs of any Pod in a cluster.
func (s *KubeDockService) GetClusterPodLogs(ctx context.Context, id int64, namespace, podName, container string, tailLines int64, actor string) (string, error) {
	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	_, d, err := s.clusterByIDLocked(id)
	authErr := s.authorizeClusterActionLocked(id, namespace, "logs", actor)
	if authErr != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_pod_logs", fmt.Sprintf("cluster/%d/%s/%s", id, namespace, podName), "blocked", authErr.Error())
		s.mu.Unlock()
		return "", authErr
	}
	s.mu.Unlock()
	if err != nil {
		return "", err
	}
	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	logs, err := d.GetClusterPodLogs(qctx, namespace, podName, container, tailLines)
	s.mu.Lock()
	defer s.mu.Unlock()
	status := "allowed"
	if err != nil {
		status = "blocked"
	}
	s.recordAuditLocked(actorName, actorRole, "cluster_pod_logs", fmt.Sprintf("cluster/%d/%s/%s", id, namespace, podName), status, "读取容器日志")
	return logs, err
}

// DeleteClusterPod deletes a Pod in a cluster.
func (s *KubeDockService) DeleteClusterPod(ctx context.Context, id int64, namespace, podName, actor string) error {
	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	cfg, d, err := s.clusterByIDLocked(id)
	authErr := s.authorizeClusterActionLocked(id, namespace, "resource:delete_pod", actor)
	if authErr == nil {
		var release func()
		release, authErr = s.claimConsoleLocked(cfg.Name, namespace, "pod", podName)
		if release != nil {
			defer release()
		}
	}
	if authErr != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_delete_pod", fmt.Sprintf("cluster/%d/%s/%s", id, namespace, podName), "blocked", authErr.Error())
		s.mu.Unlock()
		return authErr
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}

	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	err = d.DeletePod(qctx, namespace, podName)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_delete_pod", fmt.Sprintf("cluster/%s/%s/%s", cfg.Name, namespace, podName), "blocked", fmt.Sprintf("删除 Pod 失败：%v", err))
		return err
	}
	s.recordAuditLocked(actorName, actorRole, "cluster_delete_pod", fmt.Sprintf("cluster/%s/%s/%s", cfg.Name, namespace, podName), "allowed", "已删除 Pod（由控制器重建）")
	return nil
}

// ListClusterNetworkConfig lists Services, Ingresses, ConfigMaps, and redacted Secrets metadata.
func (s *KubeDockService) ListClusterNetworkConfig(ctx context.Context, id int64, namespace, actor string) (*cd.ClusterNetworkConfig, error) {
	perms, err := s.consoleRead(id, namespace, actor, "list_cluster_network_config", true)
	if err != nil {
		return nil, err
	}
	s.mu.RLock()
	_, d, err := s.clusterByIDLocked(id)
	s.mu.RUnlock()
	if err != nil {
		return nil, err
	}
	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	b, err := d.ListClusterNetworkAndConfig(qctx, namespace)
	if err != nil {
		return nil, err
	}
	b.Services = slices.DeleteFunc(b.Services, func(v cd.ClusterServiceInfo) bool {
		return !perms.canRead(v.Namespace) || perms.Namespaces[v.Namespace].shared
	})
	b.Ingresses = slices.DeleteFunc(b.Ingresses, func(v cd.ClusterIngressInfo) bool {
		return !perms.canRead(v.Namespace) || perms.Namespaces[v.Namespace].shared
	})
	b.ConfigMaps = slices.DeleteFunc(b.ConfigMaps, func(v cd.ClusterConfigMapInfo) bool {
		return !perms.canRead(v.Namespace) || perms.Namespaces[v.Namespace].shared
	})
	b.Secrets = slices.DeleteFunc(b.Secrets, func(v cd.ClusterSecretInfo) bool {
		return !perms.canRead(v.Namespace) || perms.Namespaces[v.Namespace].shared
	})
	b.PVCs = slices.DeleteFunc(b.PVCs, func(v cd.ClusterPVCInfo) bool {
		return !perms.canRead(v.Namespace) || perms.Namespaces[v.Namespace].shared
	})
	return b, nil
}

// ListClusterEvents lists recent cluster events with Chinese hints, optionally filtered by object.
func (s *KubeDockService) ListClusterEvents(ctx context.Context, id int64, namespace string, limit int, actor string) ([]cd.ClusterEventInfo, error) {
	return s.ListClusterEventsFiltered(ctx, id, namespace, "", "", limit, actor)
}

// ListClusterEventsFiltered lists recent cluster events filtered by involved object kind and name.
func (s *KubeDockService) ListClusterEventsFiltered(ctx context.Context, id int64, namespace, objectKind, objectName string, limit int, actor string) ([]cd.ClusterEventInfo, error) {
	perms, err := s.consoleRead(id, namespace, actor, "list_cluster_events_filtered", true)
	if err != nil {
		return nil, err
	}
	s.mu.RLock()
	_, d, err := s.clusterByIDLocked(id)
	s.mu.RUnlock()
	if err != nil {
		return nil, err
	}
	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return d.ListVisibleEvents(qctx, namespace, objectKind, objectName, limit, func(ev cd.ClusterEventInfo) bool {
		return perms.AllNamespaces || ev.Namespace != "" && !strings.EqualFold(ev.ObjectKind, "Node") && perms.canRead(ev.Namespace) && !perms.Namespaces[ev.Namespace].shared
	})
}

// FormatClusterActionErr extracts HTTP status hint for cluster console errors.
func IsPermissionDeniedErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), "权限不足")
}

// GetClusterResourceYAML returns clean YAML for Deployment, Pod, Service, Ingress, ConfigMap, or PVC.
func (s *KubeDockService) GetClusterResourceYAML(ctx context.Context, id int64, kind, namespace, name, actor string) (string, error) {
	_, err := s.consoleRead(id, namespace, actor, "get_cluster_resource_yaml", false)
	if err != nil {
		return "", err
	}
	s.mu.RLock()
	_, d, err := s.clusterByIDLocked(id)
	s.mu.RUnlock()
	if err != nil {
		return "", err
	}
	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return d.GetResourceYAML(qctx, kind, namespace, name)
}

// ApplyClusterYAML applies a Kubernetes YAML manifest (audited).
func (s *KubeDockService) ApplyClusterYAML(ctx context.Context, id int64, rawYAML, defaultNamespace, actor string) (*cd.ApplyYAMLResult, error) {
	manifest, parseErr := cd.ParseResourceYAML(rawYAML, defaultNamespace)
	if parseErr != nil {
		s.mu.Lock()
		name, role := s.resolveActorLocked(actor)
		s.recordAuditLocked(name, role, "cluster_apply_yaml", fmt.Sprintf("cluster/%d", id), "blocked", "YAML 解析失败")
		s.mu.Unlock()
		return nil, parseErr
	}
	kind, ns, name := manifest.Target()
	action := "cluster:yaml_apply"
	if kind == "Namespace" {
		action = "cluster:namespace_create"
		ns = name
	}
	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	cfg, d, err := s.clusterByIDLocked(id)
	authErr := s.authorizeClusterActionLocked(id, ns, action, actor)
	if authErr == nil && kind == "Namespace" && !s.hasPermissionLocked(actor, "cluster:yaml_apply") {
		authErr = errors.New("权限不足：缺少下发清单权限")
	}
	if authErr == nil && kind == "Deployment" {
		a, env, unique := s.bindingLocked(cfg.Name, ns, name)
		ec := "dev"
		if env != nil {
			ec = env.Code
		}
		if !unique || a != nil && s.appDecisionLocked(actor, a.Code, ec, "release:deploy").Decision != Allow {
			authErr = errors.New("权限不足：托管工作负载需要发布权限或审批")
		}
	}
	if authErr == nil && kind != "Namespace" {
		required := map[string][]string{"ConfigMap": {"resource:configmap_write"}, "Secret": {"resource:secret_rotate"}, "PersistentVolumeClaim": {"resource:pvc_create"}, "Service": {"resource:service_write"}, "Ingress": {"resource:ingress_write"}, "Deployment": {"resource:edit_workload_spec", "resource:edit_compute", "resource:edit_env", "resource:scale", "resource:pvc_mount", "resource:restart"}}[kind]
		if len(required) == 0 {
			authErr = errors.New("权限不足：未授权的资源类型")
		}
		for _, c := range required {
			if authErr = s.authorizeClusterActionLocked(id, ns, c, actor); authErr != nil {
				decision := s.evaluateTargetLocked(id, ns, c, actor, name)
				if decision.Decision == Approve {
					switch c {
					case "resource:edit_compute":
						authErr = &ApprovalRequiredError{Kind: "prod_edit_compute", Policy: decision}
					case "resource:edit_env":
						authErr = &ApprovalRequiredError{Kind: "prod_edit_env", Policy: decision}
					case "resource:configmap_write":
						authErr = &ApprovalRequiredError{Kind: "prod_configmap_write", Policy: decision}
					}
				}
				break
			}
		}
	}
	if cd.IsProtectedService(kind, ns, name) {
		authErr = errors.New("权限不足：禁止修改或删除 default/kubernetes 服务")
	}
	if authErr == nil {
		var release func()
		release, authErr = s.claimConsoleLocked(cfg.Name, ns, kind, name)
		if release != nil {
			defer release()
		}
	}
	if authErr != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_apply_yaml", fmt.Sprintf("cluster/%d", id), "blocked", authErr.Error())
		s.mu.Unlock()
		return nil, authErr
	}
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}

	qctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	res, err := d.ApplyManifest(qctx, manifest, actor)

	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_apply_yaml", fmt.Sprintf("cluster/%s", cfg.Name), "blocked", "YAML Apply 失败")
		return nil, err
	}
	target := fmt.Sprintf("cluster/%s/%s/%s/%s", cfg.Name, res.Kind, res.Namespace, res.Name)
	s.recordAuditLocked(actorName, actorRole, "cluster_apply_yaml", target, "allowed", fmt.Sprintf("YAML %s %s %s/%s 成功", res.Action, res.Kind, res.Namespace, res.Name))
	return res, nil
}

// UpsertClusterConfigMap creates or updates a ConfigMap (audited).
func (s *KubeDockService) UpsertClusterConfigMap(ctx context.Context, id int64, namespace, name string, data map[string]string, actor string) (*cd.ClusterConfigMapInfo, string, error) {
	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	cfg, d, err := s.clusterByIDLocked(id)
	authErr := s.authorizeClusterActionLocked(id, namespace, "resource:configmap_write", actor)
	if decision := s.evaluateTargetLocked(id, namespace, "resource:configmap_write", actor, ""); decision.Decision == Approve {
		authErr = &ApprovalRequiredError{Kind: "prod_configmap_write", Policy: decision}
	}
	if authErr == nil {
		var release func()
		release, authErr = s.claimConsoleLocked(cfg.Name, namespace, "configmap", name)
		if release != nil {
			defer release()
		}
	}
	if authErr != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_upsert_configmap", fmt.Sprintf("cluster/%d/%s/%s", id, namespace, name), "blocked", authErr.Error())
		s.mu.Unlock()
		return nil, "", authErr
	}
	s.mu.Unlock()
	if err != nil {
		return nil, "", err
	}

	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cm, action, err := d.UpsertConfigMap(qctx, namespace, name, data, actor)

	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_upsert_configmap", fmt.Sprintf("cluster/%s/%s/%s", cfg.Name, namespace, name), "blocked", "写入 ConfigMap 失败")
		return nil, "", err
	}
	s.recordAuditLocked(actorName, actorRole, "cluster_upsert_configmap", fmt.Sprintf("cluster/%s/%s/%s", cfg.Name, cm.Namespace, cm.Name), "allowed", fmt.Sprintf("%s ConfigMap（共 %d 项配置键）", action, len(cm.DataKeys)))
	return cm, action, nil
}

// UpsertClusterSecret creates or patches a Secret (audit log NEVER contains secret values).
func (s *KubeDockService) UpsertClusterSecret(ctx context.Context, id int64, namespace, name, secretType string, setData map[string]string, deleteKeys []string, actor string) (*cd.ClusterSecretInfo, string, error) {
	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	cfg, d, err := s.clusterByIDLocked(id)
	authErr := s.authorizeClusterActionLocked(id, namespace, "resource:secret_rotate", actor)
	if authErr == nil {
		var release func()
		release, authErr = s.claimConsoleLocked(cfg.Name, namespace, "secret", name)
		if release != nil {
			defer release()
		}
	}
	if authErr != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_upsert_secret", fmt.Sprintf("cluster/%d/%s/%s", id, namespace, name), "blocked", authErr.Error())
		s.mu.Unlock()
		return nil, "", authErr
	}
	s.mu.Unlock()
	if err != nil {
		return nil, "", err
	}

	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	sec, action, err := d.UpsertSecret(qctx, namespace, name, secretType, setData, deleteKeys, actor)

	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_upsert_secret", fmt.Sprintf("cluster/%s/%s/%s", cfg.Name, namespace, name), "blocked", "写入 Secret 失败")
		return nil, "", err
	}
	s.recordAuditLocked(actorName, actorRole, "cluster_upsert_secret", fmt.Sprintf("cluster/%s/%s/%s", cfg.Name, sec.Namespace, sec.Name), "allowed", fmt.Sprintf("%s Secret（当前共 %d 个脱敏键）", action, sec.KeyCount))
	return sec, action, nil
}

// CreateClusterPVC creates a PersistentVolumeClaim (audited).
func (s *KubeDockService) CreateClusterPVC(ctx context.Context, id int64, namespace, name, storageClass, size string, accessModes []string, actor string) (*cd.ClusterPVCInfo, error) {
	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	cfg, d, err := s.clusterByIDLocked(id)
	authErr := s.authorizeClusterActionLocked(id, namespace, "resource:pvc_create", actor)
	if authErr == nil {
		var release func()
		release, authErr = s.claimConsoleLocked(cfg.Name, namespace, "persistentvolumeclaim", name)
		if release != nil {
			defer release()
		}
	}
	if authErr != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_create_pvc", fmt.Sprintf("cluster/%d/%s/%s", id, namespace, name), "blocked", authErr.Error())
		s.mu.Unlock()
		return nil, authErr
	}
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}

	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	pvc, err := d.CreatePVC(qctx, namespace, name, storageClass, size, accessModes, actor)

	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_create_pvc", fmt.Sprintf("cluster/%s/%s/%s", cfg.Name, namespace, name), "blocked", fmt.Sprintf("创建 PVC 失败：%v", err))
		return nil, err
	}
	s.recordAuditLocked(actorName, actorRole, "cluster_create_pvc", fmt.Sprintf("cluster/%s/%s/%s", cfg.Name, pvc.Namespace, pvc.Name), "allowed", fmt.Sprintf("创建 PVC %s/%s（%s）", pvc.Namespace, pvc.Name, pvc.Capacity))
	return pvc, nil
}

// DeleteClusterResource deletes a supported K8s resource with system-namespace guardrails.
func (s *KubeDockService) DeleteClusterResource(ctx context.Context, id int64, kind, namespace, name, actor string) error {
	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	cfg, d, err := s.clusterByIDLocked(id)
	action := "resource:delete"
	if cd.NormalizeResourceKind(kind) == "Pod" {
		action = "resource:delete_pod"
	}
	authErr := s.authorizeClusterActionLocked(id, namespace, action, actor)
	if cd.IsProtectedService(kind, namespace, name) {
		authErr = errors.New("权限不足：禁止修改或删除 default/kubernetes 服务")
	}
	if authErr == nil {
		var release func()
		release, authErr = s.claimConsoleLocked(cfg.Name, namespace, kind, name)
		if release != nil {
			defer release()
		}
	}
	if authErr != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_delete_resource", fmt.Sprintf("cluster/%d/%s/%s/%s", id, kind, namespace, name), "blocked", authErr.Error())
		s.mu.Unlock()
		return authErr
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}

	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	err = d.DeleteResource(qctx, kind, namespace, name)

	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_delete_resource", fmt.Sprintf("cluster/%s/%s/%s/%s", cfg.Name, kind, namespace, name), "blocked", "删除资源失败")
		return err
	}
	s.recordAuditLocked(actorName, actorRole, "cluster_delete_resource", fmt.Sprintf("cluster/%s/%s/%s/%s", cfg.Name, kind, namespace, name), "allowed", fmt.Sprintf("已删除 %s %s/%s", kind, namespace, name))
	return nil
}

const execTicketTTL = 30 * time.Second

// ClusterExecTicket represents a short-lived, single-use credential authorizing one Pod WebSocket exec session.
type ClusterExecTicket struct {
	ApprovalUntil time.Time

	Ticket        string
	ClusterID     int64
	ClusterName   string
	Namespace     string
	PodName       string
	Container     string
	Shell         string
	ActorName     string
	ActorUsername string
	MemberID      int64
	ActorRole     Role
	ExpiresAt     time.Time
}

// ClusterExecTicketResponse is returned to the frontend so it can open an authenticated WebSocket stream.
type ClusterExecTicketResponse struct {
	Ticket           string `json:"ticket"`
	ExpiresInSeconds int    `json:"expires_in_seconds"`
	WSPath           string `json:"ws_path"`
}

func isSystemNamespace(ns string) bool {
	switch strings.TrimSpace(ns) {
	case "kube-system", "kube-public", "kube-node-lease":
		return true
	default:
		return false
	}
}

// OpenClusterPodLogStream opens a real-time follow (or bounded) Pod log stream.
func (s *KubeDockService) OpenClusterPodLogStream(ctx context.Context, id int64, namespace, podName, container string, tailLines int64, follow, previous, timestamps bool, actor string) (io.ReadCloser, error) {
	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	cfg, d, err := s.clusterByIDLocked(id)
	authErr := s.authorizeClusterActionLocked(id, namespace, "logs", actor)
	if authErr != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_pod_logs_stream", fmt.Sprintf("cluster/%d/%s/%s", id, namespace, podName), "blocked", authErr.Error())
		s.mu.Unlock()
		return nil, authErr
	}
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}

	stream, err := d.StreamPodLogs(ctx, namespace, podName, container, tailLines, follow, previous, timestamps)
	if err != nil {
		s.mu.Lock()
		s.recordAuditLocked(actorName, actorRole, "cluster_pod_logs_stream", fmt.Sprintf("cluster/%d/%s/%s", id, namespace, podName), "blocked", "开启容器日志流失败")
		s.mu.Unlock()
		return nil, err
	}
	s.mu.Lock()
	s.recordAuditLocked(actorName, actorRole, "cluster_pod_logs_stream", fmt.Sprintf("cluster/%s/%s/%s", cfg.Name, namespace, podName), "allowed", fmt.Sprintf("开启容器日志流（container=%s, follow=%v, previous=%v）", container, follow, previous))
	s.mu.Unlock()
	return stream, nil
}

// IssueClusterPodExecTicket validates RBAC & system-namespace guardrails and issues a 30s single-use WebSocket ticket.
func (s *KubeDockService) IssueClusterPodExecTicket(id int64, namespace, podName, container, shell, actor string) (*ClusterExecTicketResponse, error) {
	ns := strings.TrimSpace(namespace)
	pod := strings.TrimSpace(podName)
	ctr := strings.TrimSpace(container)
	sh := strings.TrimSpace(shell)
	if sh == "" {
		sh = "auto"
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	actorName, actorRole := s.resolveActorLocked(actor)
	cfg, d, err := s.clusterByIDLocked(id)
	decision := s.execDecisionLocked(id, ns, actor)
	member, _ := s.activeMemberLocked(actor)
	authErr := decision.direct()
	var approvalUntil time.Time
	if decision.Decision == Approve && err == nil && d != nil {
		approvalUntil, authErr = s.execApprovalLocked(ClusterExecTicket{ActorUsername: member.Username, MemberID: member.ID, ClusterID: id, ClusterName: cfg.Name, Namespace: ns, PodName: pod, Container: ctr}, decision, d)
		if authErr == nil && approvalUntil.IsZero() {
			authErr = &ApprovalRequiredError{Kind: "prod_exec", Policy: decision}
		}
	}
	if authErr != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_pod_exec", fmt.Sprintf("cluster/%d/%s/%s", id, ns, pod), "blocked", authErr.Error())
		return nil, authErr
	}
	if err != nil || d == nil {
		if err == nil {
			err = errors.New("目标集群未连通真实 K8s")
		}
		return nil, err
	}
	if ns == "" || pod == "" {
		return nil, errors.New("命名空间和 Pod 名称不能为空")
	}
	if _, err := cd.ResolveExecShellCommand(sh); err != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_pod_exec", fmt.Sprintf("cluster/%d/%s/%s", id, ns, pod), "blocked", "不支持的终端类型")
		return nil, err
	}

	// Purge expired tickets before minting a new one.
	now := time.Now()
	if s.execTickets == nil {
		s.execTickets = make(map[string]ClusterExecTicket)
	}
	for k, t := range s.execTickets {
		if now.After(t.ExpiresAt) {
			delete(s.execTickets, k)
		}
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, fmt.Errorf("生成终端票据失败：%w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)

	s.execTickets[token] = ClusterExecTicket{
		ActorUsername: member.Username, MemberID: member.ID, ApprovalUntil: approvalUntil,
		Ticket:      token,
		ClusterID:   id,
		ClusterName: cfg.Name,
		Namespace:   ns,
		PodName:     pod,
		Container:   ctr,
		Shell:       sh,
		ActorName:   actorName,
		ActorRole:   actorRole,
		ExpiresAt:   now.Add(execTicketTTL),
	}
	s.recordAuditLocked(actorName, actorRole, "cluster_pod_exec_ticket", fmt.Sprintf("cluster/%s/%s/%s", cfg.Name, ns, pod), "allowed", fmt.Sprintf("签发 30s 一次性容器终端票据（container=%s, shell=%s）", ctr, sh))

	return &ClusterExecTicketResponse{
		Ticket:           token,
		ExpiresInSeconds: int(execTicketTTL.Seconds()),
		WSPath:           fmt.Sprintf("/api/v1/clusters/%d/pods/%s/%s/exec/ws", id, ns, pod),
	}, nil
}

// ConsumeClusterPodExecTicket atomically validates and burns a single-use exec ticket.
func (s *KubeDockService) ConsumeClusterPodExecTicket(ticket string, clusterID int64, namespace, podName string) (ClusterExecTicket, *cd.K8sDeployer, error) {
	token := strings.TrimSpace(ticket)
	if token == "" {
		return ClusterExecTicket{}, nil, errors.New("缺少一次性终端票据")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	t, ok := s.execTickets[token]
	if !ok {
		return ClusterExecTicket{}, nil, errors.New("终端票据无效或已被使用")
	}
	// Burn immediately on first consumption so replay is impossible.
	delete(s.execTickets, token)

	if time.Now().After(t.ExpiresAt) {
		return ClusterExecTicket{}, nil, errors.New("终端票据已过期，请重新连接")
	}
	if t.ClusterID != clusterID || t.Namespace != strings.TrimSpace(namespace) || t.PodName != strings.TrimSpace(podName) {
		return ClusterExecTicket{}, nil, errors.New("终端票据与目标容器不匹配")
	}
	if !s.execAuthorizedLocked(t) {
		s.recordAuditLocked(t.ActorName, t.ActorRole, "cluster_pod_exec", fmt.Sprintf("cluster/%d/%s/%s", clusterID, namespace, podName), "blocked", "终端权限已失效")
		return ClusterExecTicket{}, nil, errors.New("权限不足：终端权限已失效")
	}
	_, d, err := s.clusterByIDLocked(clusterID)
	if err != nil || d == nil {
		if err == nil {
			err = errors.New("目标集群未连通真实 K8s")
		}
		return ClusterExecTicket{}, nil, err
	}
	return t, d, nil
}

// RecordClusterPodExecAudit writes an audit entry summarizing a completed container terminal session.
func (s *KubeDockService) RecordClusterPodExecAudit(t ClusterExecTicket, startedAt time.Time, exitReason string) {
	dur := time.Since(startedAt).Round(time.Second)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recordAuditLocked(
		t.ActorName,
		t.ActorRole,
		"cluster_pod_exec_session",
		fmt.Sprintf("cluster/%s/%s/%s", t.ClusterName, t.Namespace, t.PodName),
		"allowed",
		fmt.Sprintf("容器终端会话结束（container=%s, shell=%s, 持续 %s, 原因：%s）", t.Container, t.Shell, dur, exitReason),
	)
}

func (s *KubeDockService) execAuthorizedLocked(t ClusterExecTicket) bool {
	m, ok := s.activeMemberLocked(t.ActorUsername)
	if !ok || m.ID != t.MemberID {
		return false
	}
	decision := s.execDecisionLocked(t.ClusterID, t.Namespace, m.Username)
	if decision.Decision == Allow {
		return true
	}
	if decision.Decision != Approve || !time.Now().Before(t.ApprovalUntil) {
		return false
	}
	cfg, d, err := s.clusterByIDLocked(t.ClusterID)
	if err != nil || cfg.Name != t.ClusterName || d == nil {
		return false
	}
	until, err := s.execApprovalLocked(t, decision, d)
	return err == nil && time.Now().Before(until)
}

func (s *KubeDockService) ClusterExecAuthorized(t ClusterExecTicket) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.execAuthorizedLocked(t)
}
