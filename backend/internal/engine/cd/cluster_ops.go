package cd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/yaml"
)

var dns1123LabelRe = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)

// NamespaceUsage captures aggregated resource requests and Pod counts for one Namespace.
type NamespaceUsage struct {
	Namespace          string `json:"namespace"`
	PodCount           int    `json:"pod_count"`
	DeploymentCount    int    `json:"deployment_count"`
	CPURequestMillis   int64  `json:"cpu_request_millis"`
	MemoryRequestBytes int64  `json:"memory_request_bytes"`
	IsSystem           bool   `json:"is_system"`
}

// ClusterOverview aggregates real-time capacity and workload health for a Kubernetes cluster.
type ClusterOverview struct {
	MetricsAvailable       bool             `json:"metrics_available"`
	MetricsSource          string           `json:"metrics_source"`
	MetricsNote            string           `json:"metrics_note"`
	CPUUsageMillis         int64            `json:"cpu_usage_millis"`
	MemoryUsageBytes       int64            `json:"memory_usage_bytes"`
	CPUUsagePct            float64          `json:"cpu_usage_pct"`
	MemoryUsagePct         float64          `json:"memory_usage_pct"`
	K8sVersion             string           `json:"k8s_version"`
	NodeCount              int              `json:"node_count"`
	ReadyNodeCount         int              `json:"ready_node_count"`
	NamespaceCount         int              `json:"namespace_count"`
	DeploymentCount        int              `json:"deployment_count"`
	DeploymentReadyCount   int              `json:"deployment_ready_count"`
	StatefulSetCount       int              `json:"statefulset_count"`
	StatefulSetReadyCount  int              `json:"statefulset_ready_count"`
	DaemonSetCount         int              `json:"daemonset_count"`
	DaemonSetReadyCount    int              `json:"daemonset_ready_count"`
	JobCount               int              `json:"job_count"`
	JobSucceededCount      int              `json:"job_succeeded_count"`
	CronJobCount           int              `json:"cronjob_count"`
	PVCCount               int              `json:"pvc_count"`
	PVCBoundCount          int              `json:"pvc_bound_count"`
	PodTotal               int              `json:"pod_total"`
	PodRunning             int              `json:"pod_running"`
	PodPending             int              `json:"pod_pending"`
	PodSucceeded           int              `json:"pod_succeeded"`
	PodFailed              int              `json:"pod_failed"`
	PodCapacityTotal       int64            `json:"pod_capacity_total"`
	CPUCapacityMillis      int64            `json:"cpu_capacity_millis"`
	CPUAllocatableMillis   int64            `json:"cpu_allocatable_millis"`
	CPURequestedMillis     int64            `json:"cpu_requested_millis"`
	CPULimitMillis         int64            `json:"cpu_limit_millis"`
	MemoryCapacityBytes    int64            `json:"memory_capacity_bytes"`
	MemoryAllocatableBytes int64            `json:"memory_allocatable_bytes"`
	MemoryRequestedBytes   int64            `json:"memory_requested_bytes"`
	MemoryLimitBytes       int64            `json:"memory_limit_bytes"`
	WarningEvents          int              `json:"warning_events"`
	NamespaceUsage         []NamespaceUsage `json:"namespace_usage"`
	CheckedAt              time.Time        `json:"checked_at"`
}

// NodeInfo summarizes one Kubernetes node's health, roles, version, and resource allocation.
type NodeInfo struct {
	CPUUsageMillis         int64             `json:"cpu_usage_millis"`
	MemoryUsageBytes       int64             `json:"memory_usage_bytes"`
	CPUUsagePct            float64           `json:"cpu_usage_pct"`
	MemoryUsagePct         float64           `json:"memory_usage_pct"`
	Name                   string            `json:"name"`
	Status                 string            `json:"status"` // Ready / NotReady
	Unschedulable          bool              `json:"unschedulable"`
	Roles                  []string               `json:"roles"`
	Labels                 map[string]string      `json:"labels,omitempty"`
	Taints                 []NodeTaintInfo        `json:"taints"`
	Conditions             []NodeConditionSummary `json:"conditions"`
	InternalIP             string                 `json:"internal_ip"`
	KubeletVersion         string            `json:"kubelet_version"`
	OSImage                string            `json:"os_image"`
	ContainerRuntime       string            `json:"container_runtime"`
	Architecture           string            `json:"architecture"`
	PodCount               int               `json:"pod_count"`
	PodCapacity            int64             `json:"pod_capacity"`
	CPUCapacityMillis      int64             `json:"cpu_capacity_millis"`
	CPUAllocatableMillis   int64             `json:"cpu_allocatable_millis"`
	CPURequestedMillis     int64             `json:"cpu_requested_millis"`
	MemoryCapacityBytes    int64             `json:"memory_capacity_bytes"`
	MemoryAllocatableBytes int64             `json:"memory_allocatable_bytes"`
	MemoryRequestedBytes   int64             `json:"memory_requested_bytes"`
	CreatedAt              time.Time         `json:"created_at"`
}

// NamespaceInfo summarizes one Namespace in the cluster.
type NamespaceInfo struct {
	Name            string            `json:"name"`
	Status          string            `json:"status"`
	Labels          map[string]string `json:"labels,omitempty"`
	PodCount        int               `json:"pod_count"`
	DeploymentCount int               `json:"deployment_count"`
	IsSystem        bool              `json:"is_system"`
	CreatedAt       time.Time         `json:"created_at"`
}

// ClusterDeploymentInfo summarizes a Deployment anywhere in the cluster.
type ClusterDeploymentInfo struct {
	Namespace         string            `json:"namespace"`
	Name              string            `json:"name"`
	Images            []string          `json:"images"`
	DesiredReplicas   int32             `json:"desired_replicas"`
	ReadyReplicas     int32             `json:"ready_replicas"`
	AvailableReplicas int32             `json:"available_replicas"`
	Strategy          string            `json:"strategy"`
	ManagedByKubeDock bool              `json:"managed_by_kubedock"`
	Labels            map[string]string `json:"labels,omitempty"`
	CreatedAt         time.Time         `json:"created_at"`
}

// ClusterPodInfo summarizes a Pod anywhere in the cluster with plain-Chinese diagnostics.
type ClusterPodInfo struct {
	CPUUsageMillis     int64             `json:"cpu_usage_millis"`
	MemoryUsageBytes   int64             `json:"memory_usage_bytes"`
	Namespace          string            `json:"namespace"`
	Name               string            `json:"name"`
	Phase              string            `json:"phase"`
	Ready              bool              `json:"ready"`
	ReadyCount         string            `json:"ready_count"`
	Restarts           int32             `json:"restarts"`
	NodeName           string            `json:"node_name"`
	PodIP              string            `json:"pod_ip"`
	Images             []string          `json:"images"`
	Containers         []string          `json:"containers"`
	Labels             map[string]string `json:"labels,omitempty"`
	CPURequestMillis   int64             `json:"cpu_request_millis"`
	CPULimitMillis     int64             `json:"cpu_limit_millis"`
	MemoryRequestBytes int64             `json:"memory_request_bytes"`
	MemoryLimitBytes   int64             `json:"memory_limit_bytes"`
	Reason             string            `json:"reason"`
	Diagnosis          string            `json:"diagnosis"`
	Suggestion         string            `json:"suggestion"`
	CreatedAt          time.Time         `json:"created_at"`
}

// ClusterStatefulSetInfo summarizes a Kubernetes StatefulSet.
type ClusterStatefulSetInfo struct {
	Namespace       string    `json:"namespace"`
	Name            string    `json:"name"`
	ServiceName     string    `json:"service_name"`
	Images          []string  `json:"images"`
	DesiredReplicas int32     `json:"desired_replicas"`
	ReadyReplicas   int32     `json:"ready_replicas"`
	CreatedAt       time.Time `json:"created_at"`
}

// ClusterDaemonSetInfo summarizes a Kubernetes DaemonSet.
type ClusterDaemonSetInfo struct {
	Namespace              string    `json:"namespace"`
	Name                   string    `json:"name"`
	Images                 []string  `json:"images"`
	DesiredNumberScheduled int32     `json:"desired_number_scheduled"`
	NumberReady            int32     `json:"number_ready"`
	CreatedAt              time.Time `json:"created_at"`
}

// ClusterJobInfo summarizes a Kubernetes batch Job (including CI Kaniko builds).
type ClusterJobInfo struct {
	Namespace   string    `json:"namespace"`
	Name        string    `json:"name"`
	Active      int32     `json:"active"`
	Succeeded   int32     `json:"succeeded"`
	Failed      int32     `json:"failed"`
	Completions int32     `json:"completions"`
	Status      string    `json:"status"` // Running / Complete / Failed
	CreatedAt   time.Time `json:"created_at"`
}

// ClusterCronJobInfo summarizes a Kubernetes CronJob.
type ClusterCronJobInfo struct {
	Namespace        string     `json:"namespace"`
	Name             string     `json:"name"`
	Schedule         string     `json:"schedule"`
	Suspend          bool       `json:"suspend"`
	ActiveCount      int        `json:"active_count"`
	LastScheduleTime *time.Time `json:"last_schedule_time,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
}

// ClusterPVCInfo summarizes a PersistentVolumeClaim.
type ClusterPVCInfo struct {
	Namespace    string    `json:"namespace"`
	Name         string    `json:"name"`
	Status       string    `json:"status"`
	VolumeName   string    `json:"volume_name"`
	StorageClass string    `json:"storage_class"`
	Capacity     string    `json:"capacity"`
	AccessModes  []string  `json:"access_modes"`
	CreatedAt    time.Time `json:"created_at"`
}

// ClusterWorkloadsBundle groups all workload controllers and Pods for a namespace filter.
type ClusterWorkloadsBundle struct {
	Deployments  []ClusterDeploymentInfo  `json:"deployments"`
	StatefulSets []ClusterStatefulSetInfo `json:"statefulsets"`
	DaemonSets   []ClusterDaemonSetInfo   `json:"daemonsets"`
	Jobs         []ClusterJobInfo         `json:"jobs"`
	CronJobs     []ClusterCronJobInfo     `json:"cronjobs"`
	Pods         []ClusterPodInfo         `json:"pods"`
}

// ClusterServiceInfo summarizes a Kubernetes Service.
type ClusterServiceInfo struct {
	Namespace string            `json:"namespace"`
	Name      string            `json:"name"`
	Type      string            `json:"type"`
	ClusterIP string            `json:"cluster_ip"`
	Ports     []string          `json:"ports"`
	Selector  map[string]string `json:"selector,omitempty"`
	CreatedAt time.Time         `json:"created_at"`
}

// ClusterIngressInfo summarizes a Kubernetes Ingress.
type ClusterIngressInfo struct {
	Namespace string    `json:"namespace"`
	Name      string    `json:"name"`
	ClassName string    `json:"class_name,omitempty"`
	Hosts     []string  `json:"hosts"`
	Paths     []string  `json:"paths"`
	TLS       bool      `json:"tls"`
	CreatedAt time.Time `json:"created_at"`
}

// ClusterConfigMapInfo summarizes a Kubernetes ConfigMap.
type ClusterConfigMapInfo struct {
	Namespace string            `json:"namespace"`
	Name      string            `json:"name"`
	DataKeys  []string          `json:"data_keys"`
	Data      map[string]string `json:"data,omitempty"`
	CreatedAt time.Time         `json:"created_at"`
}

// ClusterSecretInfo exposes metadata and key names only — Secret values are NEVER returned.
type ClusterSecretInfo struct {
	Namespace string    `json:"namespace"`
	Name      string    `json:"name"`
	Type      string    `json:"type"`
	DataKeys  []string  `json:"data_keys"`
	KeyCount  int       `json:"key_count"`
	CreatedAt time.Time `json:"created_at"`
}

// ClusterNetworkConfig bundles networking and configuration resources for a namespace (or all namespaces).
type ClusterNetworkConfig struct {
	Services   []ClusterServiceInfo   `json:"services"`
	Ingresses  []ClusterIngressInfo   `json:"ingresses"`
	ConfigMaps []ClusterConfigMapInfo `json:"configmaps"`
	Secrets    []ClusterSecretInfo    `json:"secrets"`
	PVCs       []ClusterPVCInfo       `json:"pvcs"`
}

// ClusterEventInfo represents a Kubernetes Event enriched with a plain-Chinese hint.
type ClusterEventInfo struct {
	Namespace     string    `json:"namespace"`
	Type          string    `json:"type"` // Warning / Normal
	Reason        string    `json:"reason"`
	ObjectKind    string    `json:"object_kind"`
	ObjectName    string    `json:"object_name"`
	Message       string    `json:"message"`
	Diagnosis     string    `json:"diagnosis"`
	Count         int32     `json:"count"`
	LastTimestamp time.Time `json:"last_timestamp"`
}

// TranslateEventMessage returns a beginner-friendly Chinese explanation for common K8s Event reasons.
func TranslateEventMessage(reason, message string) string {
	lower := strings.ToLower(message)
	switch reason {
	case "FailedScheduling":
		if strings.Contains(lower, "insufficient cpu") || strings.Contains(lower, "insufficient memory") {
			return "节点剩余 CPU 或内存不足，Pod 无法调度；建议适当下调 Requests 或扩容节点。"
		}
		if strings.Contains(lower, "unschedulable") || strings.Contains(lower, "taint") {
			return "目标节点被标记为不可调度（Cordon）或存在未容忍的污点（Taint）。"
		}
		return "调度器未找到满足条件的节点，请检查节点健康状态、污点或亲和性约束。"
	case "BackOff":
		return "容器反复退出进入退避重启状态，请查看容器实时日志定位应用启动异常。"
	case "Failed":
		if strings.Contains(lower, "pull") || strings.Contains(lower, "image") {
			return "镜像拉取失败，请检查镜像名称/Tag、镜像仓库网络连通性或 imagePullSecrets。"
		}
		return "容器创建或启动失败，请核对启动命令、环境变量与 ConfigMap/Secret 挂载。"
	case "Unhealthy":
		return "健康检查探针（Liveness/Readiness）未通过，请确认应用监听端口与探针路径一致。"
	case "OOMKilling":
		return "容器内存使用超过上限被系统 OOM 终止，建议适当调高 Memory Limit。"
	case "FailedMount", "FailedAttachVolume":
		return "存储卷或 ConfigMap/Secret 挂载失败，请确认引用的资源已在同命名空间存在。"
	case "Scheduled":
		return "Pod 已成功分配到目标节点。"
	case "Pulling":
		return "正在拉取容器镜像。"
	case "Pulled":
		return "容器镜像拉取完成。"
	case "Created":
		return "容器已创建完成。"
	case "Started":
		return "容器已启动运行。"
	case "ScalingReplicaSet":
		return "Deployment 正在调整副本数。"
	case "Killing":
		return "正在优雅停止旧容器。"
	default:
		if strings.Contains(lower, "oom") {
			return "检测到内存不足（OOM），建议检查容器内存上限。"
		}
		return ""
	}
}

func isSystemNamespace(ns string) bool {
	switch ns {
	case "kube-system", "kube-public", "kube-node-lease", "default":
		return true
	default:
		return false
	}
}

func extractNodeRoles(labels map[string]string) []string {
	var roles []string
	for k := range labels {
		if strings.HasPrefix(k, "node-role.kubernetes.io/") {
			r := strings.TrimPrefix(k, "node-role.kubernetes.io/")
			if r != "" {
				roles = append(roles, r)
			}
		}
	}
	if len(roles) == 0 {
		roles = []string{"worker"}
	}
	sort.Strings(roles)
	return roles
}

func podResourceRequestsAndLimits(pod corev1.Pod) (reqCPU, limCPU, reqMem, limMem int64) {
	for _, c := range pod.Spec.Containers {
		if q, ok := c.Resources.Requests[corev1.ResourceCPU]; ok {
			reqCPU += q.MilliValue()
		}
		if q, ok := c.Resources.Limits[corev1.ResourceCPU]; ok {
			limCPU += q.MilliValue()
		}
		if q, ok := c.Resources.Requests[corev1.ResourceMemory]; ok {
			reqMem += q.Value()
		}
		if q, ok := c.Resources.Limits[corev1.ResourceMemory]; ok {
			limMem += q.Value()
		}
	}
	return reqCPU, limCPU, reqMem, limMem
}

func buildNodeInfo(node corev1.Node, podCount int, reqCPU, reqMem int64) NodeInfo {
	status := "NotReady"
	conditions := make([]NodeConditionSummary, 0, len(node.Status.Conditions))
	for _, cond := range node.Status.Conditions {
		if cond.Type == corev1.NodeReady && cond.Status == corev1.ConditionTrue {
			status = "Ready"
		}
		conditions = append(conditions, NodeConditionSummary{
			Type:    string(cond.Type),
			Status:  string(cond.Status),
			Reason:  cond.Reason,
			Message: cond.Message,
		})
	}
	taints := make([]NodeTaintInfo, 0, len(node.Spec.Taints))
	for _, t := range node.Spec.Taints {
		taints = append(taints, NodeTaintInfo{
			Key:    t.Key,
			Value:  t.Value,
			Effect: string(t.Effect),
		})
	}
	internalIP := ""
	for _, addr := range node.Status.Addresses {
		if addr.Type == corev1.NodeInternalIP {
			internalIP = addr.Address
			break
		}
	}
	return NodeInfo{
		Name:                   node.Name,
		Status:                 status,
		Unschedulable:          node.Spec.Unschedulable,
		Roles:                  extractNodeRoles(node.Labels),
		Labels:                 node.Labels,
		Taints:                 taints,
		Conditions:             conditions,
		InternalIP:             internalIP,
		KubeletVersion:         node.Status.NodeInfo.KubeletVersion,
		OSImage:                node.Status.NodeInfo.OSImage,
		ContainerRuntime:       node.Status.NodeInfo.ContainerRuntimeVersion,
		Architecture:           node.Status.NodeInfo.Architecture,
		PodCount:               podCount,
		PodCapacity:            node.Status.Allocatable.Pods().Value(),
		CPUCapacityMillis:      node.Status.Capacity.Cpu().MilliValue(),
		CPUAllocatableMillis:   node.Status.Allocatable.Cpu().MilliValue(),
		CPURequestedMillis:     reqCPU,
		MemoryCapacityBytes:    node.Status.Capacity.Memory().Value(),
		MemoryAllocatableBytes: node.Status.Allocatable.Memory().Value(),
		MemoryRequestedBytes:   reqMem,
		CreatedAt:              node.CreationTimestamp.Time,
	}
}

// GetClusterOverview returns live capacity, health metrics, and node summaries across the cluster.
func (d *K8sDeployer) GetClusterOverview(ctx context.Context) (*ClusterOverview, []NodeInfo, error) {
	if d == nil || d.client == nil {
		return nil, nil, errors.New("kubernetes client is not initialized")
	}

	versionStr := ""
	if sv, err := d.client.Discovery().ServerVersion(); err == nil && sv != nil {
		versionStr = sv.GitVersion
	} else if raw, err := d.client.Discovery().RESTClient().Get().AbsPath("/version").Do(ctx).Raw(); err == nil {
		var parsed struct {
			GitVersion string `json:"gitVersion"`
		}
		if json.Unmarshal(raw, &parsed) == nil {
			versionStr = parsed.GitVersion
		}
	}

	nodeList, err := d.client.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, nil, fmt.Errorf("list nodes: %w", err)
	}
	nsList, err := d.client.CoreV1().Namespaces().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, nil, fmt.Errorf("list namespaces: %w", err)
	}
	depList, err := d.client.AppsV1().Deployments(metav1.NamespaceAll).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, nil, fmt.Errorf("list deployments: %w", err)
	}
	podList, err := d.client.CoreV1().Pods(metav1.NamespaceAll).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, nil, fmt.Errorf("list pods: %w", err)
	}
	evList, _ := d.client.CoreV1().Events(metav1.NamespaceAll).List(ctx, metav1.ListOptions{})
	stsList, _ := d.client.AppsV1().StatefulSets(metav1.NamespaceAll).List(ctx, metav1.ListOptions{})
	dsList, _ := d.client.AppsV1().DaemonSets(metav1.NamespaceAll).List(ctx, metav1.ListOptions{})
	jobList, _ := d.client.BatchV1().Jobs(metav1.NamespaceAll).List(ctx, metav1.ListOptions{})
	cjList, _ := d.client.BatchV1().CronJobs(metav1.NamespaceAll).List(ctx, metav1.ListOptions{})
	pvcList, _ := d.client.CoreV1().PersistentVolumeClaims(metav1.NamespaceAll).List(ctx, metav1.ListOptions{})

	ov := &ClusterOverview{
		K8sVersion:      versionStr,
		NodeCount:       len(nodeList.Items),
		NamespaceCount:  len(nsList.Items),
		DeploymentCount: len(depList.Items),
		PodTotal:        len(podList.Items),
		CheckedAt:       time.Now(),
	}

	nsUsageMap := make(map[string]*NamespaceUsage, len(nsList.Items))
	getNSUsage := func(nsName string) *NamespaceUsage {
		u, ok := nsUsageMap[nsName]
		if !ok {
			u = &NamespaceUsage{Namespace: nsName, IsSystem: isSystemNamespace(nsName)}
			nsUsageMap[nsName] = u
		}
		return u
	}
	for _, ns := range nsList.Items {
		getNSUsage(ns.Name)
	}
	for _, dep := range depList.Items {
		var desired int32 = 1
		if dep.Spec.Replicas != nil {
			desired = *dep.Spec.Replicas
		}
		if dep.Status.ReadyReplicas >= desired {
			ov.DeploymentReadyCount++
		}
		getNSUsage(dep.Namespace).DeploymentCount++
	}
	if stsList != nil {
		ov.StatefulSetCount = len(stsList.Items)
		for _, sts := range stsList.Items {
			var desired int32 = 1
			if sts.Spec.Replicas != nil {
				desired = *sts.Spec.Replicas
			}
			if sts.Status.ReadyReplicas >= desired {
				ov.StatefulSetReadyCount++
			}
		}
	}
	if dsList != nil {
		ov.DaemonSetCount = len(dsList.Items)
		for _, ds := range dsList.Items {
			if ds.Status.NumberReady >= ds.Status.DesiredNumberScheduled {
				ov.DaemonSetReadyCount++
			}
		}
	}
	if jobList != nil {
		ov.JobCount = len(jobList.Items)
		for _, j := range jobList.Items {
			if j.Status.Succeeded > 0 && j.Status.Active == 0 {
				ov.JobSucceededCount++
			}
		}
	}
	if cjList != nil {
		ov.CronJobCount = len(cjList.Items)
	}
	if pvcList != nil {
		ov.PVCCount = len(pvcList.Items)
		for _, pvc := range pvcList.Items {
			if pvc.Status.Phase == corev1.ClaimBound {
				ov.PVCBoundCount++
			}
		}
	}

	nodePodCounts := make(map[string]int, len(nodeList.Items))
	nodeCPUReq := make(map[string]int64, len(nodeList.Items))
	nodeMemReq := make(map[string]int64, len(nodeList.Items))

	for _, pod := range podList.Items {
		nsU := getNSUsage(pod.Namespace)
		nsU.PodCount++
		switch pod.Status.Phase {
		case corev1.PodRunning:
			ov.PodRunning++
		case corev1.PodPending:
			ov.PodPending++
		case corev1.PodSucceeded:
			ov.PodSucceeded++
		case corev1.PodFailed:
			ov.PodFailed++
		}
		// Only non-terminal pods occupy node capacity
		if pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
			continue
		}
		rCPU, lCPU, rMem, lMem := podResourceRequestsAndLimits(pod)
		ov.CPURequestedMillis += rCPU
		ov.CPULimitMillis += lCPU
		ov.MemoryRequestedBytes += rMem
		ov.MemoryLimitBytes += lMem
		nsU.CPURequestMillis += rCPU
		nsU.MemoryRequestBytes += rMem
		if pod.Spec.NodeName != "" {
			nodePodCounts[pod.Spec.NodeName]++
			nodeCPUReq[pod.Spec.NodeName] += rCPU
			nodeMemReq[pod.Spec.NodeName] += rMem
		}
	}

	if evList != nil {
		for _, ev := range evList.Items {
			if ev.Type == corev1.EventTypeWarning {
				ov.WarningEvents++
			}
		}
	}

	nodes := make([]NodeInfo, 0, len(nodeList.Items))
	for _, node := range nodeList.Items {
		ni := buildNodeInfo(node, nodePodCounts[node.Name], nodeCPUReq[node.Name], nodeMemReq[node.Name])
		if ni.Status == "Ready" {
			ov.ReadyNodeCount++
		}
		ov.PodCapacityTotal += ni.PodCapacity
		ov.CPUCapacityMillis += ni.CPUCapacityMillis
		ov.CPUAllocatableMillis += ni.CPUAllocatableMillis
		ov.MemoryCapacityBytes += ni.MemoryCapacityBytes
		ov.MemoryAllocatableBytes += ni.MemoryAllocatableBytes
		nodes = append(nodes, ni)
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].Name < nodes[j].Name })

	nsUsage := make([]NamespaceUsage, 0, len(nsUsageMap))
	for _, u := range nsUsageMap {
		if u.PodCount > 0 || u.DeploymentCount > 0 || u.CPURequestMillis > 0 || u.MemoryRequestBytes > 0 {
			nsUsage = append(nsUsage, *u)
		}
	}
	sort.Slice(nsUsage, func(i, j int) bool {
		if nsUsage[i].CPURequestMillis != nsUsage[j].CPURequestMillis {
			return nsUsage[i].CPURequestMillis > nsUsage[j].CPURequestMillis
		}
		if nsUsage[i].MemoryRequestBytes != nsUsage[j].MemoryRequestBytes {
			return nsUsage[i].MemoryRequestBytes > nsUsage[j].MemoryRequestBytes
		}
		return nsUsage[i].PodCount > nsUsage[j].PodCount
	})
	ov.NamespaceUsage = nsUsage

	return ov, nodes, nil
}

// SetNodeCordoned toggles Spec.Unschedulable (Cordon / Uncordon) on a node.
func (d *K8sDeployer) SetNodeCordoned(ctx context.Context, nodeName string, cordoned bool) (*NodeInfo, error) {
	if d == nil || d.client == nil {
		return nil, errors.New("kubernetes client is not initialized")
	}
	nodeName = strings.TrimSpace(nodeName)
	if nodeName == "" {
		return nil, errors.New("节点名称不能为空")
	}
	node, err := d.client.CoreV1().Nodes().Get(ctx, nodeName, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("get node %q: %w", nodeName, err)
	}
	nodeCopy := node.DeepCopy()
	nodeCopy.Spec.Unschedulable = cordoned
	updated, err := d.client.CoreV1().Nodes().Update(ctx, nodeCopy, metav1.UpdateOptions{})
	if err != nil {
		return nil, fmt.Errorf("update node %q: %w", nodeName, err)
	}
	info := buildNodeInfo(*updated, 0, 0, 0)
	return &info, nil
}

// ListNamespaces returns all namespaces with Pod and Deployment counts.
func (d *K8sDeployer) ListNamespaces(ctx context.Context) ([]NamespaceInfo, error) {
	if d == nil || d.client == nil {
		return nil, errors.New("kubernetes client is not initialized")
	}
	nsList, err := d.client.CoreV1().Namespaces().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list namespaces: %w", err)
	}
	podCounts := map[string]int{}
	if pods, err := d.client.CoreV1().Pods(metav1.NamespaceAll).List(ctx, metav1.ListOptions{}); err == nil {
		for _, p := range pods.Items {
			podCounts[p.Namespace]++
		}
	}
	depCounts := map[string]int{}
	if deps, err := d.client.AppsV1().Deployments(metav1.NamespaceAll).List(ctx, metav1.ListOptions{}); err == nil {
		for _, dep := range deps.Items {
			depCounts[dep.Namespace]++
		}
	}

	out := make([]NamespaceInfo, 0, len(nsList.Items))
	for _, ns := range nsList.Items {
		status := string(ns.Status.Phase)
		if status == "" {
			status = "Active"
		}
		out = append(out, NamespaceInfo{
			Name:            ns.Name,
			Status:          status,
			Labels:          ns.Labels,
			PodCount:        podCounts[ns.Name],
			DeploymentCount: depCounts[ns.Name],
			IsSystem:        isSystemNamespace(ns.Name),
			CreatedAt:       ns.CreationTimestamp.Time,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsSystem != out[j].IsSystem {
			return !out[i].IsSystem
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// CreateNamespace validates and creates a new Kubernetes Namespace.
func (d *K8sDeployer) CreateNamespace(ctx context.Context, name string, labels map[string]string, operator string) (*NamespaceInfo, error) {
	if d == nil || d.client == nil {
		return nil, errors.New("kubernetes client is not initialized")
	}
	name = strings.TrimSpace(name)
	if !dns1123LabelRe.MatchString(name) {
		return nil, errors.New("命名空间必须为小写字母、数字或连字符（最长 63 位，且不能以连字符开头或结尾）")
	}
	mergedLabels := map[string]string{
		labelManagedBy: labelManagedByValue,
	}
	for k, v := range labels {
		mergedLabels[k] = v
	}
	ns := &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name:   name,
			Labels: mergedLabels,
		},
	}
	stampOperatorAnnotations(&ns.ObjectMeta, operator)
	created, err := d.client.CoreV1().Namespaces().Create(ctx, ns, metav1.CreateOptions{})
	if err != nil {
		return nil, fmt.Errorf("create namespace %q: %w", name, err)
	}
	status := string(created.Status.Phase)
	if status == "" {
		status = "Active"
	}
	return &NamespaceInfo{
		Name:      created.Name,
		Status:    status,
		Labels:    created.Labels,
		IsSystem:  isSystemNamespace(created.Name),
		CreatedAt: created.CreationTimestamp.Time,
	}, nil
}

// ListClusterWorkloads lists Deployments and Pods across a namespace (or all namespaces when empty).
func (d *K8sDeployer) ListClusterWorkloads(ctx context.Context, namespace string) ([]ClusterDeploymentInfo, []ClusterPodInfo, error) {
	if d == nil || d.client == nil {
		return nil, nil, errors.New("kubernetes client is not initialized")
	}
	ns := strings.TrimSpace(namespace)
	if ns == "" || ns == "all" {
		ns = metav1.NamespaceAll
	}
	depList, err := d.client.AppsV1().Deployments(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, nil, fmt.Errorf("list deployments: %w", err)
	}
	podList, err := d.client.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, nil, fmt.Errorf("list pods: %w", err)
	}

	deps := make([]ClusterDeploymentInfo, 0, len(depList.Items))
	for _, dep := range depList.Items {
		deps = append(deps, buildDeploymentInfo(dep))
	}
	sort.Slice(deps, func(i, j int) bool {
		if deps[i].Namespace != deps[j].Namespace {
			return deps[i].Namespace < deps[j].Namespace
		}
		return deps[i].Name < deps[j].Name
	})

	pods := make([]ClusterPodInfo, 0, len(podList.Items))
	for _, pod := range podList.Items {
		pods = append(pods, buildClusterPodInfo(pod))
	}
	sort.Slice(pods, func(i, j int) bool {
		if pods[i].Namespace != pods[j].Namespace {
			return pods[i].Namespace < pods[j].Namespace
		}
		return pods[i].Name < pods[j].Name
	})
	return deps, pods, nil
}

func buildDeploymentInfo(dep appsv1.Deployment) ClusterDeploymentInfo {
	var desired int32 = 1
	if dep.Spec.Replicas != nil {
		desired = *dep.Spec.Replicas
	}
	images := make([]string, 0, len(dep.Spec.Template.Spec.Containers))
	for _, c := range dep.Spec.Template.Spec.Containers {
		images = append(images, c.Image)
	}
	strategy := string(dep.Spec.Strategy.Type)
	if strategy == "" {
		strategy = "RollingUpdate"
	}
	return ClusterDeploymentInfo{
		Namespace:         dep.Namespace,
		Name:              dep.Name,
		Images:            images,
		DesiredReplicas:   desired,
		ReadyReplicas:     dep.Status.ReadyReplicas,
		AvailableReplicas: dep.Status.AvailableReplicas,
		Strategy:          strategy,
		ManagedByKubeDock: dep.Labels[labelManagedBy] == labelManagedByValue,
		Labels:            dep.Labels,
		CreatedAt:         dep.CreationTimestamp.Time,
	}
}

func buildClusterPodInfo(pod corev1.Pod) ClusterPodInfo {
	images := make([]string, 0, len(pod.Spec.Containers))
	containers := make([]string, 0, len(pod.Spec.Containers))
	for _, c := range pod.Spec.Containers {
		images = append(images, c.Image)
		containers = append(containers, c.Name)
	}
	reqCPU, limCPU, reqMem, limMem := podResourceRequestsAndLimits(pod)

	var restarts int32
	readyContainers := 0
	var waitingReason, waitingMsg, termReason string
	var exitCode int32

	for _, cs := range pod.Status.ContainerStatuses {
		restarts += cs.RestartCount
		if cs.Ready {
			readyContainers++
		}
		if cs.State.Waiting != nil && waitingReason == "" {
			waitingReason = cs.State.Waiting.Reason
			waitingMsg = cs.State.Waiting.Message
		}
		if cs.State.Terminated != nil && termReason == "" {
			termReason = cs.State.Terminated.Reason
			exitCode = cs.State.Terminated.ExitCode
		}
		if cs.LastTerminationState.Terminated != nil && cs.LastTerminationState.Terminated.Reason == "OOMKilled" {
			termReason = "OOMKilled"
			exitCode = cs.LastTerminationState.Terminated.ExitCode
		}
	}
	if waitingReason == "" {
		for _, cond := range pod.Status.Conditions {
			if cond.Type == corev1.PodScheduled && cond.Status == corev1.ConditionFalse {
				waitingReason = cond.Reason
				waitingMsg = cond.Message
				break
			}
		}
	}

	totalContainers := len(pod.Spec.Containers)
	ready := totalContainers > 0 && readyContainers == totalContainers && pod.Status.Phase == corev1.PodRunning
	reason := waitingReason
	if reason == "" {
		reason = termReason
	}
	if reason == "" {
		reason = string(pod.Status.Phase)
	}
	diag, sugg := TranslatePodProblem(string(pod.Status.Phase), waitingReason, waitingMsg, termReason, exitCode)

	return ClusterPodInfo{
		Namespace:          pod.Namespace,
		Name:               pod.Name,
		Phase:              string(pod.Status.Phase),
		Ready:              ready,
		ReadyCount:         fmt.Sprintf("%d/%d", readyContainers, totalContainers),
		Restarts:           restarts,
		NodeName:           pod.Spec.NodeName,
		PodIP:              pod.Status.PodIP,
		Images:             images,
		Containers:         containers,
		Labels:             pod.Labels,
		CPURequestMillis:   reqCPU,
		CPULimitMillis:     limCPU,
		MemoryRequestBytes: reqMem,
		MemoryLimitBytes:   limMem,
		Reason:             reason,
		Diagnosis:          diag,
		Suggestion:         sugg,
		CreatedAt:          pod.CreationTimestamp.Time,
	}
}

// ScaleDeployment updates the replica count of a Deployment.
func (d *K8sDeployer) ScaleDeployment(ctx context.Context, namespace, name string, replicas int32, operator string) (*ClusterDeploymentInfo, error) {
	if d == nil || d.client == nil {
		return nil, errors.New("kubernetes client is not initialized")
	}
	if replicas < 0 || replicas > 100 {
		return nil, errors.New("副本数必须在 0 到 100 之间")
	}
	dep, err := d.client.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("get deployment %s/%s: %w", namespace, name, err)
	}
	cp := dep.DeepCopy()
	stampOperatorAnnotations(&cp.ObjectMeta, operator)
	cp.Spec.Replicas = &replicas
	updated, err := d.client.AppsV1().Deployments(namespace).Update(ctx, cp, metav1.UpdateOptions{})
	if err != nil {
		return nil, fmt.Errorf("scale deployment %s/%s: %w", namespace, name, err)
	}
	info := buildDeploymentInfo(*updated)
	return &info, nil
}

// RestartDeployment triggers a rolling restart by stamping a restartedAt annotation on the Pod template.
func (d *K8sDeployer) RestartDeployment(ctx context.Context, namespace, name string, operator string, expectedApp ...string) error {
	if d == nil || d.client == nil {
		return errors.New("kubernetes client is not initialized")
	}
	dep, err := d.client.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("get deployment %s/%s: %w", namespace, name, err)
	}
	if len(expectedApp) > 0 && expectedApp[0] != "" && (dep.Labels[labelManagedBy] != labelManagedByValue || dep.Labels["app"] != expectedApp[0]) {
		return errors.New("权限不足：部署归属不匹配")
	}
	cp := dep.DeepCopy()
	stampOperatorAnnotations(&cp.ObjectMeta, operator)
	if cp.Spec.Template.Annotations == nil {
		cp.Spec.Template.Annotations = map[string]string{}
	}
	cp.Spec.Template.Annotations["kubedock.io/restartedAt"] = time.Now().UTC().Format(time.RFC3339)
	if _, err := d.client.AppsV1().Deployments(namespace).Update(ctx, cp, metav1.UpdateOptions{}); err != nil {
		return fmt.Errorf("restart deployment %s/%s: %w", namespace, name, err)
	}
	return nil
}

// GetDeploymentYAML returns clean YAML for a Deployment (managedFields stripped).
func (d *K8sDeployer) GetDeploymentYAML(ctx context.Context, namespace, name string, expectedApp ...string) (string, error) {
	if d == nil || d.client == nil {
		return "", errors.New("kubernetes client is not initialized")
	}
	dep, err := d.client.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return "", fmt.Errorf("get deployment %s/%s: %w", namespace, name, err)
	}
	if len(expectedApp) > 0 && expectedApp[0] != "" && (dep.Labels[labelManagedBy] != labelManagedByValue || dep.Labels["app"] != expectedApp[0]) {
		return "", errors.New("权限不足：部署归属不匹配")
	}
	cp := dep.DeepCopy()
	cp.ManagedFields = nil
	if cp.APIVersion == "" {
		cp.APIVersion = "apps/v1"
	}
	if cp.Kind == "" {
		cp.Kind = "Deployment"
	}
	raw, err := yaml.Marshal(cp)
	if err != nil {
		return "", fmt.Errorf("marshal deployment yaml: %w", err)
	}
	return string(raw), nil
}

// GetClusterPodYAML returns clean YAML for a Pod (managedFields stripped).
func (d *K8sDeployer) GetClusterPodYAML(ctx context.Context, namespace, podName string) (string, error) {
	if d == nil || d.client == nil {
		return "", errors.New("kubernetes client is not initialized")
	}
	pod, err := d.client.CoreV1().Pods(namespace).Get(ctx, podName, metav1.GetOptions{})
	if err != nil {
		return "", fmt.Errorf("get pod %s/%s: %w", namespace, podName, err)
	}
	cp := pod.DeepCopy()
	cp.ManagedFields = nil
	if cp.APIVersion == "" {
		cp.APIVersion = "v1"
	}
	if cp.Kind == "" {
		cp.Kind = "Pod"
	}
	raw, err := yaml.Marshal(cp)
	if err != nil {
		return "", fmt.Errorf("marshal pod yaml: %w", err)
	}
	return string(raw), nil
}

// GetClusterPodLogs fetches bounded container logs for any Pod in the cluster.
func (d *K8sDeployer) GetClusterPodLogs(ctx context.Context, namespace, podName, container string, tailLines int64) (string, error) {
	if d == nil || d.client == nil {
		return "", errors.New("kubernetes client is not initialized")
	}
	if tailLines <= 0 || tailLines > 5000 {
		tailLines = 200
	}
	limitBytes := int64(maxPodLogBytes)
	opts := &corev1.PodLogOptions{
		TailLines:  &tailLines,
		LimitBytes: &limitBytes,
	}
	if strings.TrimSpace(container) != "" {
		opts.Container = strings.TrimSpace(container)
	}
	stream, err := d.client.CoreV1().Pods(namespace).GetLogs(podName, opts).Stream(ctx)
	if err != nil {
		return "", fmt.Errorf("get pod logs %s/%s: %w", namespace, podName, err)
	}
	defer stream.Close()
	data, err := io.ReadAll(io.LimitReader(stream, maxPodLogBytes+1))
	if err != nil {
		return "", fmt.Errorf("read pod logs: %w", err)
	}
	out := string(data)
	if len(data) > maxPodLogBytes {
		out = string(data[:maxPodLogBytes]) + "\n...[日志超过 2MiB 已自动截断]"
	}
	return out, nil
}

// DeletePod deletes a Pod (allowing its controller to recreate a clean instance).
func (d *K8sDeployer) DeletePod(ctx context.Context, namespace, podName string) error {
	if d == nil || d.client == nil {
		return errors.New("kubernetes client is not initialized")
	}
	if err := d.client.CoreV1().Pods(namespace).Delete(ctx, podName, metav1.DeleteOptions{}); err != nil {
		return fmt.Errorf("delete pod %s/%s: %w", namespace, podName, err)
	}
	return nil
}

// ListClusterNetworkAndConfig lists Services, Ingresses, ConfigMaps, and redacted Secret metadata.
func (d *K8sDeployer) ListClusterNetworkAndConfig(ctx context.Context, namespace string) (*ClusterNetworkConfig, error) {
	if d == nil || d.client == nil {
		return nil, errors.New("kubernetes client is not initialized")
	}
	ns := strings.TrimSpace(namespace)
	if ns == "" || ns == "all" {
		ns = metav1.NamespaceAll
	}
	svcList, err := d.client.CoreV1().Services(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}
	ingList, err := d.client.NetworkingV1().Ingresses(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list ingresses: %w", err)
	}
	cmList, err := d.client.CoreV1().ConfigMaps(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list configmaps: %w", err)
	}
	secList, err := d.client.CoreV1().Secrets(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list secrets: %w", err)
	}

	pvcList, _ := d.client.CoreV1().PersistentVolumeClaims(ns).List(ctx, metav1.ListOptions{})

	res := &ClusterNetworkConfig{
		Services:   make([]ClusterServiceInfo, 0, len(svcList.Items)),
		Ingresses:  make([]ClusterIngressInfo, 0, len(ingList.Items)),
		ConfigMaps: make([]ClusterConfigMapInfo, 0, len(cmList.Items)),
		Secrets:    make([]ClusterSecretInfo, 0, len(secList.Items)),
		PVCs:       make([]ClusterPVCInfo, 0),
	}

	for _, s := range svcList.Items {
		ports := make([]string, 0, len(s.Spec.Ports))
		for _, p := range s.Spec.Ports {
			if p.NodePort > 0 {
				ports = append(ports, fmt.Sprintf("%d:%d/%s", p.Port, p.NodePort, p.Protocol))
			} else {
				ports = append(ports, fmt.Sprintf("%d→%s/%s", p.Port, p.TargetPort.String(), p.Protocol))
			}
		}
		res.Services = append(res.Services, ClusterServiceInfo{
			Namespace: s.Namespace,
			Name:      s.Name,
			Type:      string(s.Spec.Type),
			ClusterIP: s.Spec.ClusterIP,
			Ports:     ports,
			Selector:  s.Spec.Selector,
			CreatedAt: s.CreationTimestamp.Time,
		})
	}

	for _, ing := range ingList.Items {
		res.Ingresses = append(res.Ingresses, buildIngressInfo(ing))
	}

	for _, cm := range cmList.Items {
		keys := make([]string, 0, len(cm.Data))
		safeData := make(map[string]string, len(cm.Data))
		for k, v := range cm.Data {
			keys = append(keys, k)
			if len(v) > 65536 {
				safeData[k] = v[:65536] + "\n...[已截断]"
			} else {
				safeData[k] = v
			}
		}
		sort.Strings(keys)
		res.ConfigMaps = append(res.ConfigMaps, ClusterConfigMapInfo{
			Namespace: cm.Namespace,
			Name:      cm.Name,
			DataKeys:  keys,
			Data:      safeData,
			CreatedAt: cm.CreationTimestamp.Time,
		})
	}

	for _, sec := range secList.Items {
		keys := make([]string, 0, len(sec.Data))
		for k := range sec.Data {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		res.Secrets = append(res.Secrets, ClusterSecretInfo{
			Namespace: sec.Namespace,
			Name:      sec.Name,
			Type:      string(sec.Type),
			DataKeys:  keys,
			KeyCount:  len(keys),
			CreatedAt: sec.CreationTimestamp.Time,
		})
	}

	if pvcList != nil {
		for _, pvc := range pvcList.Items {
			sc := ""
			if pvc.Spec.StorageClassName != nil {
				sc = *pvc.Spec.StorageClassName
			}
			capStr := ""
			if q, ok := pvc.Status.Capacity[corev1.ResourceStorage]; ok {
				capStr = q.String()
			} else if q, ok := pvc.Spec.Resources.Requests[corev1.ResourceStorage]; ok {
				capStr = q.String()
			}
			modes := make([]string, 0, len(pvc.Spec.AccessModes))
			for _, m := range pvc.Spec.AccessModes {
				modes = append(modes, string(m))
			}
			res.PVCs = append(res.PVCs, ClusterPVCInfo{
				Namespace:    pvc.Namespace,
				Name:         pvc.Name,
				Status:       string(pvc.Status.Phase),
				VolumeName:   pvc.Spec.VolumeName,
				StorageClass: sc,
				Capacity:     capStr,
				AccessModes:  modes,
				CreatedAt:    pvc.CreationTimestamp.Time,
			})
		}
	}

	return res, nil
}

// ListClusterWorkloadsBundle lists Deployments, StatefulSets, DaemonSets, Jobs, CronJobs, and Pods.
func (d *K8sDeployer) ListClusterWorkloadsBundle(ctx context.Context, namespace string) (*ClusterWorkloadsBundle, error) {
	deps, pods, err := d.ListClusterWorkloads(ctx, namespace)
	if err != nil {
		return nil, err
	}
	ns := strings.TrimSpace(namespace)
	if ns == "" || ns == "all" {
		ns = metav1.NamespaceAll
	}
	bundle := &ClusterWorkloadsBundle{
		Deployments:  deps,
		StatefulSets: []ClusterStatefulSetInfo{},
		DaemonSets:   []ClusterDaemonSetInfo{},
		Jobs:         []ClusterJobInfo{},
		CronJobs:     []ClusterCronJobInfo{},
		Pods:         pods,
	}

	if stsList, err := d.client.AppsV1().StatefulSets(ns).List(ctx, metav1.ListOptions{}); err == nil {
		for _, sts := range stsList.Items {
			var desired int32 = 1
			if sts.Spec.Replicas != nil {
				desired = *sts.Spec.Replicas
			}
			imgs := make([]string, 0, len(sts.Spec.Template.Spec.Containers))
			for _, c := range sts.Spec.Template.Spec.Containers {
				imgs = append(imgs, c.Image)
			}
			bundle.StatefulSets = append(bundle.StatefulSets, ClusterStatefulSetInfo{
				Namespace:       sts.Namespace,
				Name:            sts.Name,
				ServiceName:     sts.Spec.ServiceName,
				Images:          imgs,
				DesiredReplicas: desired,
				ReadyReplicas:   sts.Status.ReadyReplicas,
				CreatedAt:       sts.CreationTimestamp.Time,
			})
		}
	}
	if dsList, err := d.client.AppsV1().DaemonSets(ns).List(ctx, metav1.ListOptions{}); err == nil {
		for _, ds := range dsList.Items {
			imgs := make([]string, 0, len(ds.Spec.Template.Spec.Containers))
			for _, c := range ds.Spec.Template.Spec.Containers {
				imgs = append(imgs, c.Image)
			}
			bundle.DaemonSets = append(bundle.DaemonSets, ClusterDaemonSetInfo{
				Namespace:              ds.Namespace,
				Name:                   ds.Name,
				Images:                 imgs,
				DesiredNumberScheduled: ds.Status.DesiredNumberScheduled,
				NumberReady:            ds.Status.NumberReady,
				CreatedAt:              ds.CreationTimestamp.Time,
			})
		}
	}
	if jobList, err := d.client.BatchV1().Jobs(ns).List(ctx, metav1.ListOptions{}); err == nil {
		for _, j := range jobList.Items {
			bundle.Jobs = append(bundle.Jobs, buildJobInfo(j))
		}
		sort.Slice(bundle.Jobs, func(i, j int) bool {
			return bundle.Jobs[i].CreatedAt.After(bundle.Jobs[j].CreatedAt)
		})
	}
	if cjList, err := d.client.BatchV1().CronJobs(ns).List(ctx, metav1.ListOptions{}); err == nil {
		for _, cj := range cjList.Items {
			suspend := cj.Spec.Suspend != nil && *cj.Spec.Suspend
			var last *time.Time
			if cj.Status.LastScheduleTime != nil {
				t := cj.Status.LastScheduleTime.Time
				last = &t
			}
			bundle.CronJobs = append(bundle.CronJobs, ClusterCronJobInfo{
				Namespace:        cj.Namespace,
				Name:             cj.Name,
				Schedule:         cj.Spec.Schedule,
				Suspend:          suspend,
				ActiveCount:      len(cj.Status.Active),
				LastScheduleTime: last,
				CreatedAt:        cj.CreationTimestamp.Time,
			})
		}
	}
	return bundle, nil
}

func buildJobInfo(j batchv1.Job) ClusterJobInfo {
	var completions int32 = 1
	if j.Spec.Completions != nil {
		completions = *j.Spec.Completions
	}
	status := "Running"
	if j.Status.Succeeded >= completions && j.Status.Active == 0 {
		status = "Complete"
	} else if j.Status.Failed > 0 && j.Status.Active == 0 {
		status = "Failed"
	}
	return ClusterJobInfo{
		Namespace:   j.Namespace,
		Name:        j.Name,
		Active:      j.Status.Active,
		Succeeded:   j.Status.Succeeded,
		Failed:      j.Status.Failed,
		Completions: completions,
		Status:      status,
		CreatedAt:   j.CreationTimestamp.Time,
	}
}

func buildIngressInfo(ing networkingv1.Ingress) ClusterIngressInfo {
	var hosts []string
	var paths []string
	for _, r := range ing.Spec.Rules {
		if r.Host != "" {
			hosts = append(hosts, r.Host)
		}
		if r.HTTP != nil {
			for _, p := range r.HTTP.Paths {
				backend := ""
				if p.Backend.Service != nil {
					backend = p.Backend.Service.Name
				}
				paths = append(paths, fmt.Sprintf("%s%s → %s", r.Host, p.Path, backend))
			}
		}
	}
	className := ""
	if ing.Spec.IngressClassName != nil {
		className = *ing.Spec.IngressClassName
	}
	return ClusterIngressInfo{
		Namespace: ing.Namespace,
		Name:      ing.Name,
		ClassName: className,
		Hosts:     hosts,
		Paths:     paths,
		TLS:       len(ing.Spec.TLS) > 0,
		CreatedAt: ing.CreationTimestamp.Time,
	}
}

// ListClusterEvents returns recent Kubernetes Events ordered newest-first with plain-Chinese hints.
func (d *K8sDeployer) ListClusterEvents(ctx context.Context, namespace string, limit int) ([]ClusterEventInfo, error) {
	return d.ListClusterEventsFiltered(ctx, namespace, "", "", limit)
}

// ListClusterEventsFiltered returns recent Kubernetes Events optionally filtered by InvolvedObject kind & name.
func (d *K8sDeployer) ListClusterEventsFiltered(ctx context.Context, namespace, objectKind, objectName string, limit int) ([]ClusterEventInfo, error) {
	return d.ListVisibleEvents(ctx, namespace, objectKind, objectName, limit, nil)
}

// ListVisibleEvents applies visibility before the result limit so unrelated events cannot crowd out matching events.
func (d *K8sDeployer) ListVisibleEvents(ctx context.Context, namespace, objectKind, objectName string, limit int, visible func(ClusterEventInfo) bool) ([]ClusterEventInfo, error) {
	if d == nil || d.client == nil {
		return nil, errors.New("kubernetes client is not initialized")
	}
	ns := strings.TrimSpace(namespace)
	if ns == "" || ns == "all" {
		ns = metav1.NamespaceAll
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	kindFilter := strings.TrimSpace(objectKind)
	nameFilter := strings.TrimSpace(objectName)
	evList, err := d.client.CoreV1().Events(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list events: %w", err)
	}
	out := make([]ClusterEventInfo, 0, len(evList.Items))
	for _, ev := range evList.Items {
		if kindFilter != "" && !strings.EqualFold(ev.InvolvedObject.Kind, kindFilter) {
			continue
		}
		if nameFilter != "" && ev.InvolvedObject.Name != nameFilter {
			continue
		}
		ts := ev.LastTimestamp.Time
		if ts.IsZero() {
			ts = ev.EventTime.Time
		}
		if ts.IsZero() {
			ts = ev.CreationTimestamp.Time
		}
		count := ev.Count
		if count <= 0 {
			count = 1
		}
		item := ClusterEventInfo{
			Namespace:     ev.Namespace,
			Type:          ev.Type,
			Reason:        ev.Reason,
			ObjectKind:    ev.InvolvedObject.Kind,
			ObjectName:    ev.InvolvedObject.Name,
			Message:       ev.Message,
			Diagnosis:     TranslateEventMessage(ev.Reason, ev.Message),
			Count:         count,
			LastTimestamp: ts,
		}
		if visible == nil || visible(item) {
			out = append(out, item)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].LastTimestamp.After(out[j].LastTimestamp)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
