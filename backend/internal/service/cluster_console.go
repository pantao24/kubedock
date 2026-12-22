package service

import (
	"context"
	"errors"
	"fmt"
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

// GetClusterOverview returns live node & capacity telemetry for one registered cluster.
func (s *KubeDockService) GetClusterOverview(ctx context.Context, id int64) (*ClusterDetailResponse, error) {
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

// SetClusterNodeCordoned toggles scheduling on a cluster node (Platform Admin only).
func (s *KubeDockService) SetClusterNodeCordoned(ctx context.Context, id int64, nodeName string, cordoned bool, actor string) (*cd.NodeInfo, error) {
	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	cfg, d, err := s.clusterByIDLocked(id)
	if actorRole != RolePlatformAdmin {
		s.recordAuditLocked(actorName, actorRole, "cluster_node_cordon", fmt.Sprintf("cluster/%d/node/%s", id, nodeName), "blocked", "仅平台管理员可变更节点调度状态")
		s.mu.Unlock()
		return nil, errors.New("权限不足：仅平台管理员可执行节点禁止/恢复调度操作")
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
func (s *KubeDockService) ListClusterNamespaces(ctx context.Context, id int64) ([]cd.NamespaceInfo, error) {
	s.mu.RLock()
	_, d, err := s.clusterByIDLocked(id)
	s.mu.RUnlock()
	if err != nil {
		return nil, err
	}
	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return d.ListNamespaces(qctx)
}

// CreateClusterNamespace creates a new Namespace in a live cluster (Platform Admin only).
func (s *KubeDockService) CreateClusterNamespace(ctx context.Context, id int64, name, actor string) (*cd.NamespaceInfo, error) {
	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	cfg, d, err := s.clusterByIDLocked(id)
	if actorRole != RolePlatformAdmin {
		s.recordAuditLocked(actorName, actorRole, "cluster_create_namespace", fmt.Sprintf("cluster/%d/ns/%s", id, name), "blocked", "仅平台管理员可创建集群命名空间")
		s.mu.Unlock()
		return nil, errors.New("权限不足：仅平台管理员可创建命名空间")
	}
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}

	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	created, err := d.CreateNamespace(qctx, name, map[string]string{
		"kubedock.io/created-by": actorName,
	})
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
func (s *KubeDockService) ListClusterWorkloads(ctx context.Context, id int64, namespace string) ([]cd.ClusterDeploymentInfo, []cd.ClusterPodInfo, error) {
	s.mu.RLock()
	_, d, err := s.clusterByIDLocked(id)
	s.mu.RUnlock()
	if err != nil {
		return nil, nil, err
	}
	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return d.ListClusterWorkloads(qctx, namespace)
}

// ListClusterWorkloadsBundle lists Deployments, StatefulSets, DaemonSets, Jobs, CronJobs, and Pods.
func (s *KubeDockService) ListClusterWorkloadsBundle(ctx context.Context, id int64, namespace string) (*cd.ClusterWorkloadsBundle, error) {
	s.mu.RLock()
	_, d, err := s.clusterByIDLocked(id)
	s.mu.RUnlock()
	if err != nil {
		return nil, err
	}
	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return d.ListClusterWorkloadsBundle(qctx, namespace)
}

// ScaleClusterDeployment scales a Deployment inside a live cluster (Platform Admin only).
func (s *KubeDockService) ScaleClusterDeployment(ctx context.Context, id int64, namespace, name string, replicas int32, actor string) (*cd.ClusterDeploymentInfo, error) {
	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	cfg, d, err := s.clusterByIDLocked(id)
	if actorRole != RolePlatformAdmin {
		s.recordAuditLocked(actorName, actorRole, "cluster_scale_deployment", fmt.Sprintf("cluster/%d/%s/%s", id, namespace, name), "blocked", "仅平台管理员可在集群控制台直接扩缩容")
		s.mu.Unlock()
		return nil, errors.New("权限不足：仅平台管理员可执行集群级扩缩容")
	}
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}

	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	dep, err := d.ScaleDeployment(qctx, namespace, name, replicas)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_scale_deployment", fmt.Sprintf("cluster/%s/%s/%s", cfg.Name, namespace, name), "blocked", fmt.Sprintf("扩缩容失败：%v", err))
		return nil, err
	}
	s.recordAuditLocked(actorName, actorRole, "cluster_scale_deployment", fmt.Sprintf("cluster/%s/%s/%s", cfg.Name, namespace, name), "allowed", fmt.Sprintf("调整副本数为 %d", replicas))
	return dep, nil
}

// RestartClusterDeployment triggers a rolling restart on a Deployment (Platform Admin only).
func (s *KubeDockService) RestartClusterDeployment(ctx context.Context, id int64, namespace, name, actor string) error {
	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	cfg, d, err := s.clusterByIDLocked(id)
	if actorRole != RolePlatformAdmin {
		s.recordAuditLocked(actorName, actorRole, "cluster_restart_deployment", fmt.Sprintf("cluster/%d/%s/%s", id, namespace, name), "blocked", "仅平台管理员可执行集群级滚动重启")
		s.mu.Unlock()
		return errors.New("权限不足：仅平台管理员可执行集群级滚动重启")
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}

	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	err = d.RestartDeployment(qctx, namespace, name)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_restart_deployment", fmt.Sprintf("cluster/%s/%s/%s", cfg.Name, namespace, name), "blocked", fmt.Sprintf("滚动重启失败：%v", err))
		return err
	}
	s.recordAuditLocked(actorName, actorRole, "cluster_restart_deployment", fmt.Sprintf("cluster/%s/%s/%s", cfg.Name, namespace, name), "allowed", "触发 Deployment 滚动重启")
	return nil
}

// GetClusterDeploymentYAML fetches live YAML of a Deployment.
func (s *KubeDockService) GetClusterDeploymentYAML(ctx context.Context, id int64, namespace, name string) (string, error) {
	s.mu.RLock()
	_, d, err := s.clusterByIDLocked(id)
	s.mu.RUnlock()
	if err != nil {
		return "", err
	}
	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return d.GetDeploymentYAML(qctx, namespace, name)
}

// GetClusterPodYAML fetches live YAML of a Pod.
func (s *KubeDockService) GetClusterPodYAML(ctx context.Context, id int64, namespace, podName string) (string, error) {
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

// GetClusterPodLogs fetches container logs of any Pod in a cluster (Platform Admin only).
func (s *KubeDockService) GetClusterPodLogs(ctx context.Context, id int64, namespace, podName, container string, tailLines int64, actor string) (string, error) {
	s.mu.RLock()
	_, actorRole := s.resolveActorLocked(actor)
	_, d, err := s.clusterByIDLocked(id)
	s.mu.RUnlock()
	if actorRole != RolePlatformAdmin {
		return "", errors.New("权限不足：仅平台管理员可在集群控制台查看任意命名空间 Pod 日志")
	}
	if err != nil {
		return "", err
	}
	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return d.GetClusterPodLogs(qctx, namespace, podName, container, tailLines)
}

// DeleteClusterPod deletes a Pod in a cluster (Platform Admin only).
func (s *KubeDockService) DeleteClusterPod(ctx context.Context, id int64, namespace, podName, actor string) error {
	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	cfg, d, err := s.clusterByIDLocked(id)
	if actorRole != RolePlatformAdmin {
		s.recordAuditLocked(actorName, actorRole, "cluster_delete_pod", fmt.Sprintf("cluster/%d/%s/%s", id, namespace, podName), "blocked", "仅平台管理员可删除集群 Pod")
		s.mu.Unlock()
		return errors.New("权限不足：仅平台管理员可删除/重建 Pod")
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
func (s *KubeDockService) ListClusterNetworkConfig(ctx context.Context, id int64, namespace string) (*cd.ClusterNetworkConfig, error) {
	s.mu.RLock()
	_, d, err := s.clusterByIDLocked(id)
	s.mu.RUnlock()
	if err != nil {
		return nil, err
	}
	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return d.ListClusterNetworkAndConfig(qctx, namespace)
}

// ListClusterEvents lists recent cluster events with Chinese hints, optionally filtered by object.
func (s *KubeDockService) ListClusterEvents(ctx context.Context, id int64, namespace string, limit int) ([]cd.ClusterEventInfo, error) {
	return s.ListClusterEventsFiltered(ctx, id, namespace, "", "", limit)
}

// ListClusterEventsFiltered lists recent cluster events filtered by involved object kind and name.
func (s *KubeDockService) ListClusterEventsFiltered(ctx context.Context, id int64, namespace, objectKind, objectName string, limit int) ([]cd.ClusterEventInfo, error) {
	s.mu.RLock()
	_, d, err := s.clusterByIDLocked(id)
	s.mu.RUnlock()
	if err != nil {
		return nil, err
	}
	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return d.ListClusterEventsFiltered(qctx, namespace, objectKind, objectName, limit)
}

// FormatClusterActionErr extracts HTTP status hint for cluster console errors.
func IsPermissionDeniedErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), "权限不足")
}
