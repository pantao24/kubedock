package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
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
	return s.CreateClusterNamespaceWithLabels(ctx, id, name, nil, actor)
}

// CreateClusterNamespaceWithLabels creates a new Namespace with optional custom K8s labels (Platform Admin only).
func (s *KubeDockService) CreateClusterNamespaceWithLabels(ctx context.Context, id int64, name string, extraLabels map[string]string, actor string) (*cd.NamespaceInfo, error) {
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

	labels := map[string]string{
		"kubedock.io/created-by": actorName,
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
	created, err := d.CreateNamespace(qctx, name, labels)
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

// GetClusterResourceYAML returns clean YAML for Deployment, Pod, Service, Ingress, ConfigMap, or PVC.
func (s *KubeDockService) GetClusterResourceYAML(ctx context.Context, id int64, kind, namespace, name string) (string, error) {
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

// ApplyClusterYAML applies a Kubernetes YAML manifest (Platform Admin only, audited).
func (s *KubeDockService) ApplyClusterYAML(ctx context.Context, id int64, rawYAML, defaultNamespace, actor string) (*cd.ApplyYAMLResult, error) {
	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	cfg, d, err := s.clusterByIDLocked(id)
	if actorRole != RolePlatformAdmin {
		s.recordAuditLocked(actorName, actorRole, "cluster_apply_yaml", fmt.Sprintf("cluster/%d", id), "blocked", "仅平台管理员可下发集群 YAML")
		s.mu.Unlock()
		return nil, errors.New("权限不足：仅平台管理员可执行 YAML 创建或更新")
	}
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}

	qctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	res, err := d.ApplyResourceYAML(qctx, rawYAML, defaultNamespace)

	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_apply_yaml", fmt.Sprintf("cluster/%s", cfg.Name), "blocked", fmt.Sprintf("YAML Apply 失败：%v", err))
		return nil, err
	}
	target := fmt.Sprintf("cluster/%s/%s/%s/%s", cfg.Name, res.Kind, res.Namespace, res.Name)
	s.recordAuditLocked(actorName, actorRole, "cluster_apply_yaml", target, "allowed", fmt.Sprintf("YAML %s %s %s/%s 成功", res.Action, res.Kind, res.Namespace, res.Name))
	return res, nil
}

// UpsertClusterConfigMap creates or updates a ConfigMap (Platform Admin only, audited).
func (s *KubeDockService) UpsertClusterConfigMap(ctx context.Context, id int64, namespace, name string, data map[string]string, actor string) (*cd.ClusterConfigMapInfo, string, error) {
	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	cfg, d, err := s.clusterByIDLocked(id)
	if actorRole != RolePlatformAdmin {
		s.recordAuditLocked(actorName, actorRole, "cluster_upsert_configmap", fmt.Sprintf("cluster/%d/%s/%s", id, namespace, name), "blocked", "仅平台管理员可创建或修改 ConfigMap")
		s.mu.Unlock()
		return nil, "", errors.New("权限不足：仅平台管理员可创建或编辑 ConfigMap")
	}
	s.mu.Unlock()
	if err != nil {
		return nil, "", err
	}

	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cm, action, err := d.UpsertConfigMap(qctx, namespace, name, data)

	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_upsert_configmap", fmt.Sprintf("cluster/%s/%s/%s", cfg.Name, namespace, name), "blocked", fmt.Sprintf("写入 ConfigMap 失败：%v", err))
		return nil, "", err
	}
	s.recordAuditLocked(actorName, actorRole, "cluster_upsert_configmap", fmt.Sprintf("cluster/%s/%s/%s", cfg.Name, cm.Namespace, cm.Name), "allowed", fmt.Sprintf("%s ConfigMap（共 %d 项配置键）", action, len(cm.DataKeys)))
	return cm, action, nil
}

// UpsertClusterSecret creates or patches a Secret (Platform Admin only; audit log NEVER contains secret values).
func (s *KubeDockService) UpsertClusterSecret(ctx context.Context, id int64, namespace, name, secretType string, setData map[string]string, deleteKeys []string, actor string) (*cd.ClusterSecretInfo, string, error) {
	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	cfg, d, err := s.clusterByIDLocked(id)
	if actorRole != RolePlatformAdmin {
		s.recordAuditLocked(actorName, actorRole, "cluster_upsert_secret", fmt.Sprintf("cluster/%d/%s/%s", id, namespace, name), "blocked", "仅平台管理员可创建或修改 Secret")
		s.mu.Unlock()
		return nil, "", errors.New("权限不足：仅平台管理员可创建或编辑 Secret")
	}
	s.mu.Unlock()
	if err != nil {
		return nil, "", err
	}

	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	sec, action, err := d.UpsertSecret(qctx, namespace, name, secretType, setData, deleteKeys)

	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_upsert_secret", fmt.Sprintf("cluster/%s/%s/%s", cfg.Name, namespace, name), "blocked", "写入 Secret 失败")
		return nil, "", err
	}
	s.recordAuditLocked(actorName, actorRole, "cluster_upsert_secret", fmt.Sprintf("cluster/%s/%s/%s", cfg.Name, sec.Namespace, sec.Name), "allowed", fmt.Sprintf("%s Secret（当前共 %d 个脱敏键）", action, sec.KeyCount))
	return sec, action, nil
}

// CreateClusterPVC creates a PersistentVolumeClaim (Platform Admin only, audited).
func (s *KubeDockService) CreateClusterPVC(ctx context.Context, id int64, namespace, name, storageClass, size string, accessModes []string, actor string) (*cd.ClusterPVCInfo, error) {
	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	cfg, d, err := s.clusterByIDLocked(id)
	if actorRole != RolePlatformAdmin {
		s.recordAuditLocked(actorName, actorRole, "cluster_create_pvc", fmt.Sprintf("cluster/%d/%s/%s", id, namespace, name), "blocked", "仅平台管理员可创建存储卷 PVC")
		s.mu.Unlock()
		return nil, errors.New("权限不足：仅平台管理员可创建 PVC")
	}
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}

	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	pvc, err := d.CreatePVC(qctx, namespace, name, storageClass, size, accessModes)

	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_create_pvc", fmt.Sprintf("cluster/%s/%s/%s", cfg.Name, namespace, name), "blocked", fmt.Sprintf("创建 PVC 失败：%v", err))
		return nil, err
	}
	s.recordAuditLocked(actorName, actorRole, "cluster_create_pvc", fmt.Sprintf("cluster/%s/%s/%s", cfg.Name, pvc.Namespace, pvc.Name), "allowed", fmt.Sprintf("创建 PVC %s/%s（%s）", pvc.Namespace, pvc.Name, pvc.Capacity))
	return pvc, nil
}

// DeleteClusterResource deletes a supported K8s resource with system-namespace guardrails (Platform Admin only).
func (s *KubeDockService) DeleteClusterResource(ctx context.Context, id int64, kind, namespace, name, actor string) error {
	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	cfg, d, err := s.clusterByIDLocked(id)
	if actorRole != RolePlatformAdmin {
		s.recordAuditLocked(actorName, actorRole, "cluster_delete_resource", fmt.Sprintf("cluster/%d/%s/%s/%s", id, kind, namespace, name), "blocked", "仅平台管理员可删除集群资源")
		s.mu.Unlock()
		return errors.New("权限不足：仅平台管理员可删除集群资源")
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
		s.recordAuditLocked(actorName, actorRole, "cluster_delete_resource", fmt.Sprintf("cluster/%s/%s/%s/%s", cfg.Name, kind, namespace, name), "blocked", fmt.Sprintf("删除资源失败：%v", err))
		return err
	}
	s.recordAuditLocked(actorName, actorRole, "cluster_delete_resource", fmt.Sprintf("cluster/%s/%s/%s/%s", cfg.Name, kind, namespace, name), "allowed", fmt.Sprintf("已删除 %s %s/%s", kind, namespace, name))
	return nil
}

const execTicketTTL = 30 * time.Second

// ClusterExecTicket represents a short-lived, single-use credential authorizing one Pod WebSocket exec session.
type ClusterExecTicket struct {
	Ticket      string
	ClusterID   int64
	ClusterName string
	Namespace   string
	PodName     string
	Container   string
	Shell       string
	ActorName   string
	ActorRole   Role
	ExpiresAt   time.Time
}

// ClusterExecTicketResponse is returned to the frontend so it can open an authenticated WebSocket stream.
type ClusterExecTicketResponse struct {
	Ticket           string `json:"ticket"`
	ExpiresInSeconds int    `json:"expires_in_seconds"`
	WSPath           string `json:"ws_path"`
}

func isProtectedExecNamespace(ns string) bool {
	switch strings.TrimSpace(ns) {
	case "kube-system", "kube-public", "kube-node-lease":
		return true
	default:
		return false
	}
}

// OpenClusterPodLogStream opens a real-time follow (or bounded) Pod log stream (Platform Admin only).
func (s *KubeDockService) OpenClusterPodLogStream(ctx context.Context, id int64, namespace, podName, container string, tailLines int64, follow, previous, timestamps bool, actor string) (io.ReadCloser, error) {
	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	cfg, d, err := s.clusterByIDLocked(id)
	if actorRole != RolePlatformAdmin {
		s.recordAuditLocked(actorName, actorRole, "cluster_pod_logs_stream", fmt.Sprintf("cluster/%d/%s/%s", id, namespace, podName), "blocked", "仅平台管理员可查看集群容器实时日志流")
		s.mu.Unlock()
		return nil, errors.New("权限不足：仅平台管理员可查看集群 Pod 实时日志流")
	}
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}

	stream, err := d.StreamPodLogs(ctx, namespace, podName, container, tailLines, follow, previous, timestamps)
	if err != nil {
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
	if actorRole != RolePlatformAdmin {
		s.recordAuditLocked(actorName, actorRole, "cluster_pod_exec", fmt.Sprintf("cluster/%d/%s/%s", id, ns, pod), "blocked", "仅平台管理员可进入容器在线终端")
		return nil, errors.New("权限不足：仅平台管理员可进入容器在线终端")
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
	if isProtectedExecNamespace(ns) {
		s.recordAuditLocked(actorName, actorRole, "cluster_pod_exec", fmt.Sprintf("cluster/%s/%s/%s", cfg.Name, ns, pod), "blocked", fmt.Sprintf("系统命名空间 %s 禁止通过 Web 终端接入", ns))
		return nil, fmt.Errorf("安全保护：禁止进入系统核心命名空间 %s 的容器终端", ns)
	}
	if _, err := cd.ResolveExecShellCommand(sh); err != nil {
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
