package cd

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

const metricsAPI = "/apis/metrics.k8s.io/v1beta1"

type usage struct {
	cpuMillis, memoryBytes int64
}

type metricsItem struct {
	metav1.ObjectMeta `json:"metadata"`
	Usage             corev1.ResourceList `json:"usage"`
	Containers        []struct {
		Usage corev1.ResourceList `json:"usage"`
	} `json:"containers"`
}

// ResourceList unmarshals each quantity using Kubernetes' quantity parser.
func (d *K8sDeployer) listMetrics(ctx context.Context, path ...string) ([]metricsItem, error) {
	client := d.client.Discovery().RESTClient()
	if client == nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	data, err := client.Get().AbsPath(append([]string{metricsAPI}, path...)...).
		SetHeader("Accept", "application/json").DoRaw(ctx)
	if err != nil {
		return nil, err
	}
	var list struct {
		Items []metricsItem `json:"items"`
	}
	err = json.Unmarshal(data, &list)
	return list.Items, err
}

func usagePercent(used, capacity int64) float64 {
	if capacity <= 0 {
		return 0
	}
	return float64(used) * 100 / float64(capacity)
}

// EnrichOverviewMetrics adds node usage and falls back to allocation percentages when coverage is incomplete.
func (d *K8sDeployer) EnrichOverviewMetrics(ctx context.Context, ov *ClusterOverview, nodes []NodeInfo) {
	ov.MetricsSource = "requests_fallback"
	ov.MetricsNote = "未获取到完整的 metrics-server 节点指标，当前显示配额分配率"
	ov.CPUUsagePct = usagePercent(ov.CPURequestedMillis, ov.CPUAllocatableMillis)
	ov.MemoryUsagePct = usagePercent(ov.MemoryRequestedBytes, ov.MemoryAllocatableBytes)
	items, err := d.listMetrics(ctx, "nodes")
	if err != nil || len(items) == 0 {
		return
	}
	byName := make(map[string]corev1.ResourceList, len(items))
	for _, item := range items {
		byName[item.Name] = item.Usage
	}
	var total usage
	matched := 0
	for i := range nodes {
		node := &nodes[i]
		resources := byName[node.Name]
		cpu, hasCPU := resources[corev1.ResourceCPU]
		memory, hasMemory := resources[corev1.ResourceMemory]
		if !hasCPU || !hasMemory {
			continue
		}
		matched++
		node.CPUUsageMillis = cpu.MilliValue()
		node.MemoryUsageBytes = memory.Value()
		node.CPUUsagePct = usagePercent(node.CPUUsageMillis, node.CPUCapacityMillis)
		node.MemoryUsagePct = usagePercent(node.MemoryUsageBytes, node.MemoryCapacityBytes)
		total.cpuMillis += node.CPUUsageMillis
		total.memoryBytes += node.MemoryUsageBytes
	}
	if matched == 0 || matched != len(nodes) {
		return
	}
	ov.MetricsAvailable = true
	ov.MetricsSource = "metrics-server"
	ov.MetricsNote = ""
	ov.CPUUsageMillis = total.cpuMillis
	ov.MemoryUsageBytes = total.memoryBytes
	ov.CPUUsagePct = usagePercent(total.cpuMillis, ov.CPUCapacityMillis)
	ov.MemoryUsagePct = usagePercent(total.memoryBytes, ov.MemoryCapacityBytes)
}

// EnrichPodMetrics fills usage for Pods already selected by the workload read.
func (d *K8sDeployer) EnrichPodMetrics(ctx context.Context, namespace string, pods []ClusterPodInfo) {
	if len(pods) == 0 {
		return
	}
	ns := strings.TrimSpace(namespace)
	if ns == "all" {
		ns = ""
	}
	byPod := d.podMetrics(ctx, ns)
	for i := range pods {
		pod := &pods[i]
		current := byPod[types.NamespacedName{Namespace: pod.Namespace, Name: pod.Name}]
		pod.CPUUsageMillis = current.cpuMillis
		pod.MemoryUsageBytes = current.memoryBytes
	}
}

func (d *K8sDeployer) podMetrics(ctx context.Context, namespace string) map[types.NamespacedName]usage {
	path := []string{"pods"}
	if namespace != "" {
		path = []string{"namespaces", namespace, "pods"}
	}
	items, err := d.listMetrics(ctx, path...)
	if err != nil {
		return nil
	}
	byPod := make(map[types.NamespacedName]usage, len(items))
	for _, item := range items {
		var cpu, memory resource.Quantity
		for _, container := range item.Containers {
			cpu.Add(container.Usage[corev1.ResourceCPU])
			memory.Add(container.Usage[corev1.ResourceMemory])
		}
		byPod[types.NamespacedName{Namespace: item.Namespace, Name: item.Name}] = usage{cpu.MilliValue(), memory.Value()}
	}
	return byPod
}
