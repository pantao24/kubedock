package cd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	defaultDrainGracePeriod int64 = 30
	maxDownloadLogBytes     int64 = 10 << 20 // 10 MiB safety cap for full log downloads
)

// ErrNoPreviousContainerLog indicates the target container has not restarted and has no previous terminated log.
var ErrNoPreviousContainerLog = errors.New("该容器尚未发生崩溃重启，暂无上一次终止容器的日志")

// NodeTaintInfo represents a single Kubernetes Node taint.
type NodeTaintInfo struct {
	Key    string `json:"key"`
	Value  string `json:"value,omitempty"`
	Effect string `json:"effect"`
}

// NodeConditionSummary summarizes one Kubernetes Node condition entry.
type NodeConditionSummary struct {
	Type    string `json:"type"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
}

// NodeDrainOptions configures a safe Kubernetes node drain operation.
type NodeDrainOptions struct {
	IgnoreDaemonSets   bool   `json:"ignore_daemonsets"`
	DeleteEmptyDirData bool   `json:"delete_empty_dir_data"`
	GracePeriodSeconds *int64 `json:"grace_period_seconds,omitempty"`
	DryRun             bool   `json:"dry_run"`
}

// DrainPodItem describes a Pod affected or skipped during node drain.
type DrainPodItem struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	OwnerKind string `json:"owner_kind,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

// NodeDrainResult captures the complete outcome (or dry-run preview) of draining a node.
type NodeDrainResult struct {
	NodeName    string         `json:"node_name"`
	Cordoned    bool           `json:"cordoned"`
	DryRun      bool           `json:"dry_run"`
	EvictedPods []DrainPodItem `json:"evicted_pods"`
	SkippedPods []DrainPodItem `json:"skipped_pods"`
	Errors      []string       `json:"errors"`
}

// PodLogOptions configures bounded, previous, timestamped, time-windowed, or full-download Pod log retrieval.
type PodLogOptions struct {
	Container    string
	TailLines    int64
	HasTailLines bool
	Previous     bool
	Timestamps   bool
	SinceSeconds *int64
	Follow       bool
	Download     bool
}

// DryRunResourceResult summarizes one manifest validated via K8s Server-Side Dry-Run.
type DryRunResourceResult struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name"`
	Action    string `json:"action,omitempty"`
	Valid     bool   `json:"valid"`
	Error     string `json:"error,omitempty"`
}

// DryRunApplyResult aggregates Server-Side Dry-Run validation outcomes without mutating cluster state.
type DryRunApplyResult struct {
	DryRun    bool                   `json:"dry_run"`
	Valid     bool                   `json:"valid"`
	Resources []DryRunResourceResult `json:"resources"`
	Warnings  []string               `json:"warnings"`
	Error     string                 `json:"error,omitempty"`
}

// ClusterEventsQuery specifies multi-dimensional filtering parameters for Cluster Events.
type ClusterEventsQuery struct {
	Namespace  string
	Type       string // Warning / Normal
	ObjectKind string
	ObjectName string
	Query      string
	Limit      int
}

// ClusterEventsResponse returns filtered events alongside Warning/Normal/Total summary counts.
type ClusterEventsResponse struct {
	Events       []ClusterEventInfo `json:"events"`
	WarningCount int                `json:"warning_count"`
	NormalCount  int                `json:"normal_count"`
	Total        int                `json:"total"`
}

func isMirrorPod(pod corev1.Pod) bool {
	if pod.Annotations == nil {
		return false
	}
	_, ok := pod.Annotations[corev1.MirrorPodAnnotationKey]
	return ok
}

func podOwnerKind(pod corev1.Pod) string {
	if ctrl := metav1.GetControllerOf(&pod); ctrl != nil {
		return ctrl.Kind
	}
	if len(pod.OwnerReferences) > 0 {
		return pod.OwnerReferences[0].Kind
	}
	return ""
}

func isDaemonSetPod(pod corev1.Pod) bool {
	if ctrl := metav1.GetControllerOf(&pod); ctrl != nil && ctrl.Kind == "DaemonSet" {
		return true
	}
	for _, ref := range pod.OwnerReferences {
		if ref.Kind == "DaemonSet" {
			return true
		}
	}
	return false
}

func podUsesEmptyDir(pod corev1.Pod) bool {
	for _, vol := range pod.Spec.Volumes {
		if vol.EmptyDir != nil {
			return true
		}
	}
	return false
}

// DrainNode safely cordons a node and evicts non-terminal workload Pods using the policy/v1 Eviction API.
// When opts.DryRun is true, neither the Node nor any Pod is mutated; only the preview plan is returned.
func (d *K8sDeployer) DrainNode(ctx context.Context, nodeName string, opts NodeDrainOptions) (*NodeDrainResult, error) {
	if d == nil || d.client == nil {
		return nil, errors.New("kubernetes client is not initialized")
	}
	nodeName = strings.TrimSpace(nodeName)
	if nodeName == "" {
		return nil, errors.New("节点名称不能为空")
	}
	grace := defaultDrainGracePeriod
	if opts.GracePeriodSeconds != nil {
		if *opts.GracePeriodSeconds < 0 {
			return nil, errors.New("grace_period_seconds 不能为负数")
		}
		grace = *opts.GracePeriodSeconds
	}

	node, err := d.client.CoreV1().Nodes().Get(ctx, nodeName, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("get node %q: %w", nodeName, err)
	}

	res := &NodeDrainResult{
		NodeName:    nodeName,
		Cordoned:    node.Spec.Unschedulable,
		DryRun:      opts.DryRun,
		EvictedPods: []DrainPodItem{},
		SkippedPods: []DrainPodItem{},
		Errors:      []string{},
	}

	podList, err := d.client.CoreV1().Pods(metav1.NamespaceAll).List(ctx, metav1.ListOptions{
		FieldSelector: "spec.nodeName=" + nodeName,
	})
	if err != nil {
		return nil, fmt.Errorf("list pods on node %q: %w", nodeName, err)
	}

	// Filter in Go as well because client-go fake clientset ignores FieldSelector.
	nodePods := make([]corev1.Pod, 0, len(podList.Items))
	for _, pod := range podList.Items {
		if pod.Spec.NodeName != nodeName {
			continue
		}
		if pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
			continue
		}
		nodePods = append(nodePods, pod)
	}
	sort.Slice(nodePods, func(i, j int) bool {
		if nodePods[i].Namespace != nodePods[j].Namespace {
			return nodePods[i].Namespace < nodePods[j].Namespace
		}
		return nodePods[i].Name < nodePods[j].Name
	})

	var toEvict []corev1.Pod
	for _, pod := range nodePods {
		ownerKind := podOwnerKind(pod)
		if isMirrorPod(pod) {
			res.SkippedPods = append(res.SkippedPods, DrainPodItem{
				Namespace: pod.Namespace,
				Name:      pod.Name,
				OwnerKind: "StaticPod",
				Reason:    "kube-system/静态 Mirror Pod，自动跳过",
			})
			continue
		}
		if isDaemonSetPod(pod) {
			if opts.IgnoreDaemonSets {
				res.SkippedPods = append(res.SkippedPods, DrainPodItem{
					Namespace: pod.Namespace,
					Name:      pod.Name,
					OwnerKind: "DaemonSet",
					Reason:    "DaemonSet 托管 Pod（ignore_daemonsets=true），自动跳过",
				})
			} else {
				msg := fmt.Sprintf("Pod %s/%s 由 DaemonSet 托管且未开启 ignore_daemonsets，跳过驱逐", pod.Namespace, pod.Name)
				res.SkippedPods = append(res.SkippedPods, DrainPodItem{
					Namespace: pod.Namespace,
					Name:      pod.Name,
					OwnerKind: "DaemonSet",
					Reason:    "DaemonSet 托管 Pod 且未启用 ignore_daemonsets",
				})
				res.Errors = append(res.Errors, msg)
			}
			continue
		}
		if !opts.DeleteEmptyDirData && podUsesEmptyDir(pod) {
			msg := fmt.Sprintf("Pod %s/%s 使用了 emptyDir 本地卷且 delete_empty_dir_data=false，跳过驱逐", pod.Namespace, pod.Name)
			res.SkippedPods = append(res.SkippedPods, DrainPodItem{
				Namespace: pod.Namespace,
				Name:      pod.Name,
				OwnerKind: ownerKind,
				Reason:    "使用 emptyDir 本地数据卷且未开启 delete_empty_dir_data",
			})
			res.Errors = append(res.Errors, msg)
			continue
		}
		toEvict = append(toEvict, pod)
	}

	if opts.DryRun {
		for _, pod := range toEvict {
			res.EvictedPods = append(res.EvictedPods, DrainPodItem{
				Namespace: pod.Namespace,
				Name:      pod.Name,
				OwnerKind: podOwnerKind(pod),
				Reason:    "预演：将通过 policy/v1 Eviction 驱逐",
			})
		}
		return res, nil
	}

	// Ensure the node is cordoned before starting eviction.
	if !node.Spec.Unschedulable {
		updated, cordonErr := d.SetNodeCordoned(ctx, nodeName, true)
		if cordonErr != nil {
			return nil, fmt.Errorf("自动 Cordon 节点 %q 失败：%w", nodeName, cordonErr)
		}
		res.Cordoned = updated.Unschedulable
	}

	for _, pod := range toEvict {
		eviction := &policyv1.Eviction{
			ObjectMeta: metav1.ObjectMeta{
				Name:      pod.Name,
				Namespace: pod.Namespace,
			},
			DeleteOptions: &metav1.DeleteOptions{
				GracePeriodSeconds: &grace,
			},
		}
		evictErr := d.client.PolicyV1().Evictions(pod.Namespace).Evict(ctx, eviction)
		if evictErr != nil {
			if apierrors.IsNotFound(evictErr) {
				res.SkippedPods = append(res.SkippedPods, DrainPodItem{
					Namespace: pod.Namespace,
					Name:      pod.Name,
					OwnerKind: podOwnerKind(pod),
					Reason:    "Pod 在驱逐前已退出",
				})
				continue
			}
			res.Errors = append(res.Errors, fmt.Sprintf("驱逐 Pod %s/%s 失败：%v", pod.Namespace, pod.Name, evictErr))
			continue
		}
		res.EvictedPods = append(res.EvictedPods, DrainPodItem{
			Namespace: pod.Namespace,
			Name:      pod.Name,
			OwnerKind: podOwnerKind(pod),
		})
	}
	return res, nil
}

func isNoPreviousContainerErr(err error) bool {
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "previous terminated container") ||
		(strings.Contains(lower, "previous") && strings.Contains(lower, "not found"))
}

func podHasPreviousContainer(pod *corev1.Pod, container string) bool {
	if pod == nil {
		return false
	}
	allStatuses := make([]corev1.ContainerStatus, 0, len(pod.Status.ContainerStatuses)+len(pod.Status.InitContainerStatuses)+len(pod.Status.EphemeralContainerStatuses))
	allStatuses = append(allStatuses, pod.Status.ContainerStatuses...)
	allStatuses = append(allStatuses, pod.Status.InitContainerStatuses...)
	allStatuses = append(allStatuses, pod.Status.EphemeralContainerStatuses...)
	if len(allStatuses) == 0 {
		return false
	}
	target := strings.TrimSpace(container)
	if target == "" && len(pod.Spec.Containers) > 0 {
		target = pod.Spec.Containers[0].Name
	}
	for _, cs := range allStatuses {
		if target != "" && cs.Name != target {
			continue
		}
		if cs.RestartCount > 0 || cs.LastTerminationState.Terminated != nil {
			return true
		}
		if target != "" {
			return false
		}
	}
	return false
}

func buildK8sPodLogOptions(opts PodLogOptions, streaming bool) (*corev1.PodLogOptions, int64, error) {
	if opts.SinceSeconds != nil && *opts.SinceSeconds <= 0 {
		return nil, 0, errors.New("since_seconds 必须为正整数")
	}
	k8sOpts := &corev1.PodLogOptions{
		Container:  strings.TrimSpace(opts.Container),
		Previous:   opts.Previous,
		Timestamps: opts.Timestamps,
		Follow:     opts.Follow && !opts.Previous, // Kubernetes forbids follow=true with previous=true
	}
	if opts.SinceSeconds != nil {
		s := *opts.SinceSeconds
		k8sOpts.SinceSeconds = &s
	}

	limitBytes := int64(maxPodLogBytes)
	if opts.Download {
		limitBytes = maxDownloadLogBytes
		if opts.HasTailLines && opts.TailLines > 0 {
			tail := opts.TailLines
			if tail > 50000 {
				tail = 50000
			}
			k8sOpts.TailLines = &tail
		}
		k8sOpts.LimitBytes = &limitBytes
		return k8sOpts, limitBytes, nil
	}

	tail := opts.TailLines
	if streaming {
		if tail <= 0 {
			tail = 200
		}
		if tail > 2000 {
			tail = 2000
		}
		k8sOpts.TailLines = &tail
		return k8sOpts, limitBytes, nil
	}

	if tail <= 0 || tail > 5000 {
		tail = 200
	}
	k8sOpts.TailLines = &tail
	k8sOpts.LimitBytes = &limitBytes
	return k8sOpts, limitBytes, nil
}

func (d *K8sDeployer) ensurePreviousContainerExists(ctx context.Context, namespace, podName, container string) error {
	pod, err := d.client.CoreV1().Pods(namespace).Get(ctx, podName, metav1.GetOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) {
			return fmt.Errorf("Pod %s/%s 不存在", namespace, podName)
		}
		// If RBAC prevents Pod GET but allows pods/log, let GetLogs decide.
		return nil
	}
	if !podHasPreviousContainer(pod, container) {
		return ErrNoPreviousContainerLog
	}
	return nil
}

// GetClusterPodLogsWithOptions fetches Pod logs supporting previous=true, timestamps, since_seconds, and full download.
func (d *K8sDeployer) GetClusterPodLogsWithOptions(ctx context.Context, namespace, podName string, opts PodLogOptions) (string, error) {
	if d == nil || d.client == nil {
		return "", errors.New("kubernetes client is not initialized")
	}
	ns := strings.TrimSpace(namespace)
	pod := strings.TrimSpace(podName)
	if ns == "" || pod == "" {
		return "", errors.New("命名空间和 Pod 名称不能为空")
	}
	k8sOpts, limitBytes, err := buildK8sPodLogOptions(opts, false)
	if err != nil {
		return "", err
	}
	if opts.Previous {
		if err := d.ensurePreviousContainerExists(ctx, ns, pod, opts.Container); err != nil {
			return "", err
		}
	}

	stream, err := d.client.CoreV1().Pods(ns).GetLogs(pod, k8sOpts).Stream(ctx)
	if err != nil {
		if opts.Previous && isNoPreviousContainerErr(err) {
			return "", ErrNoPreviousContainerLog
		}
		return "", fmt.Errorf("get pod logs %s/%s: %w", ns, pod, err)
	}
	defer stream.Close()

	data, err := io.ReadAll(io.LimitReader(stream, limitBytes+1))
	if err != nil {
		return "", fmt.Errorf("read pod logs: %w", err)
	}
	out := string(data)
	if int64(len(data)) > limitBytes {
		out = string(data[:limitBytes]) + fmt.Sprintf("\n...[日志超过 %dMiB 已自动截断]", limitBytes>>20)
	}
	return out, nil
}

// StreamPodLogsWithOptions opens a live or bounded Pod log stream with full option support and friendly previous errors.
func (d *K8sDeployer) StreamPodLogsWithOptions(ctx context.Context, namespace, podName string, opts PodLogOptions) (io.ReadCloser, error) {
	if d == nil || d.client == nil {
		return nil, errors.New("kubernetes client is not initialized")
	}
	ns := strings.TrimSpace(namespace)
	pod := strings.TrimSpace(podName)
	if ns == "" || pod == "" {
		return nil, errors.New("命名空间和 Pod 名称不能为空")
	}
	k8sOpts, _, err := buildK8sPodLogOptions(opts, true)
	if err != nil {
		return nil, err
	}
	if opts.Previous {
		if err := d.ensurePreviousContainerExists(ctx, ns, pod, opts.Container); err != nil {
			return nil, err
		}
	}
	stream, err := d.client.CoreV1().Pods(ns).GetLogs(pod, k8sOpts).Stream(ctx)
	if err != nil {
		if opts.Previous && isNoPreviousContainerErr(err) {
			return nil, ErrNoPreviousContainerLog
		}
		return nil, fmt.Errorf("打开容器日志流失败：%w", err)
	}
	return stream, nil
}

// GetEnvPodLogsWithOptions verifies app ownership of a Pod and retrieves its logs with previous/container/timestamps/since_seconds support.
func (d *K8sDeployer) GetEnvPodLogsWithOptions(ctx context.Context, namespace, appCode, podName string, opts PodLogOptions) (string, error) {
	if d == nil || d.client == nil {
		return "", errors.New("kubernetes client is not initialized")
	}
	ns := strings.TrimSpace(namespace)
	if ns == "" {
		ns = "default"
	}
	name := strings.TrimSpace(podName)
	if name == "" {
		return "", errors.New("podName is required")
	}
	k8sOpts, limitBytes, err := buildK8sPodLogOptions(opts, false)
	if err != nil {
		return "", err
	}

	pod, err := d.client.CoreV1().Pods(ns).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return "", fmt.Errorf("verify pod ownership: %w", err)
	}
	if appCode == "" || (pod.Labels["app"] != appCode && pod.Labels["app.kubernetes.io/name"] != appCode) {
		return "", errors.New("pod does not belong to this application")
	}
	if opts.Previous && !podHasPreviousContainer(pod, opts.Container) {
		return "", ErrNoPreviousContainerLog
	}

	stream, err := d.client.CoreV1().Pods(ns).GetLogs(name, k8sOpts).Stream(ctx)
	if err != nil {
		if opts.Previous && isNoPreviousContainerErr(err) {
			return "", ErrNoPreviousContainerLog
		}
		return "", fmt.Errorf("stream logs for pod %s/%s: %w", ns, name, err)
	}
	defer stream.Close()

	data, err := io.ReadAll(io.LimitReader(stream, limitBytes+1))
	if err != nil {
		return "", fmt.Errorf("read logs for pod %s/%s: %w", ns, name, err)
	}
	out := string(data)
	if int64(len(data)) > limitBytes {
		out = string(data[:limitBytes]) + fmt.Sprintf("\n...[日志超过 %dMiB 已自动截断]", limitBytes>>20)
	}
	return out, nil
}

// SplitYAMLDocuments splits a raw YAML payload on standard "---" document separators, ignoring empty chunks.
func SplitYAMLDocuments(rawYAML string) []string {
	lines := strings.Split(strings.ReplaceAll(rawYAML, "\r\n", "\n"), "\n")
	var docs []string
	var cur []string
	flush := func() {
		doc := strings.TrimSpace(strings.Join(cur, "\n"))
		if doc != "" && doc != "..." {
			docs = append(docs, doc)
		}
		cur = nil
	}
	for _, line := range lines {
		if strings.TrimSpace(line) == "---" {
			flush()
			continue
		}
		cur = append(cur, line)
	}
	flush()
	return docs
}

// ParseResourceYAMLs parses one or more YAML documents separated by "---".
func ParseResourceYAMLs(rawYAML, defaultNamespace string) ([]*ResourceManifest, error) {
	docs := SplitYAMLDocuments(rawYAML)
	if len(docs) == 0 {
		return nil, errors.New("YAML 内容不能为空")
	}
	out := make([]*ResourceManifest, 0, len(docs))
	for i, doc := range docs {
		m, err := ParseResourceYAML(doc, defaultNamespace)
		if err != nil {
			if len(docs) > 1 {
				return nil, fmt.Errorf("第 %d 份清单解析失败：%w", i+1, err)
			}
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// InspectManifestWarnings checks parsed manifests for common production safety warnings during dry-run.
func InspectManifestWarnings(m *ResourceManifest) []string {
	if m == nil {
		return nil
	}
	var warnings []string
	kind, ns, name := m.Target()
	if kind == "Deployment" {
		var dep appsv1.Deployment
		if json.Unmarshal(m.data, &dep) == nil {
			for _, c := range dep.Spec.Template.Spec.Containers {
				if strings.HasSuffix(c.Image, ":latest") || (!strings.Contains(c.Image, ":") && !strings.Contains(c.Image, "@")) {
					warnings = append(warnings, fmt.Sprintf("Deployment %s/%s 容器 %q 使用了未固定版本的镜像 %q", ns, name, c.Name, c.Image))
				}
				if len(c.Resources.Limits) == 0 {
					warnings = append(warnings, fmt.Sprintf("Deployment %s/%s 容器 %q 未配置 CPU/Memory Limits", ns, name, c.Name))
				}
			}
		}
	}
	return warnings
}

// DryRunApplyManifests validates one or more parsed manifests via Kubernetes Server-Side Dry-Run (DryRun=All).
func (d *K8sDeployer) DryRunApplyManifests(ctx context.Context, manifests []*ResourceManifest, operator string) *DryRunApplyResult {
	res := &DryRunApplyResult{
		DryRun:    true,
		Valid:     true,
		Resources: make([]DryRunResourceResult, 0, len(manifests)),
		Warnings:  []string{},
	}
	if len(manifests) == 0 {
		res.Valid = false
		res.Error = "YAML 内容不能为空"
		return res
	}
	var errs []string
	for _, m := range manifests {
		kind, ns, name := m.Target()
		res.Warnings = append(res.Warnings, InspectManifestWarnings(m)...)
		applied, err := d.ApplyManifestWithOptions(ctx, m, operator, true)
		if err != nil {
			res.Valid = false
			errs = append(errs, err.Error())
			res.Resources = append(res.Resources, DryRunResourceResult{
				Kind:      kind,
				Namespace: ns,
				Name:      name,
				Valid:     false,
				Error:     err.Error(),
			})
			continue
		}
		res.Resources = append(res.Resources, DryRunResourceResult{
			Kind:      applied.Kind,
			Namespace: applied.Namespace,
			Name:      applied.Name,
			Action:    applied.Action,
			Valid:     true,
		})
	}
	if len(errs) > 0 {
		res.Error = strings.Join(errs, "；")
	}
	return res
}

// ListClusterEventsWithQuery filters cluster events by type, namespace, kind, object name, and keyword,
// returning newest-first results along with Warning/Normal/Total counts.
func (d *K8sDeployer) ListClusterEventsWithQuery(ctx context.Context, q ClusterEventsQuery, visible func(ClusterEventInfo) bool) (*ClusterEventsResponse, error) {
	if d == nil || d.client == nil {
		return nil, errors.New("kubernetes client is not initialized")
	}
	ns := strings.TrimSpace(q.Namespace)
	if ns == "" || ns == "all" {
		ns = metav1.NamespaceAll
	}
	limit := q.Limit
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	typeFilter := strings.TrimSpace(q.Type)
	if strings.EqualFold(typeFilter, "all") {
		typeFilter = ""
	}
	kindFilter := strings.TrimSpace(q.ObjectKind)
	if strings.EqualFold(kindFilter, "all") {
		kindFilter = ""
	}
	nameFilter := strings.TrimSpace(q.ObjectName)
	kw := strings.ToLower(strings.TrimSpace(q.Query))

	evList, err := d.client.CoreV1().Events(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list events: %w", err)
	}

	matched := make([]ClusterEventInfo, 0, len(evList.Items))
	warningCount := 0
	normalCount := 0
	for _, ev := range evList.Items {
		if typeFilter != "" && !strings.EqualFold(ev.Type, typeFilter) {
			continue
		}
		if kindFilter != "" && !strings.EqualFold(ev.InvolvedObject.Kind, kindFilter) {
			continue
		}
		if nameFilter != "" && ev.InvolvedObject.Name != nameFilter {
			continue
		}
		if kw != "" {
			involved := strings.ToLower(ev.InvolvedObject.Kind + "/" + ev.InvolvedObject.Name)
			if !strings.Contains(strings.ToLower(ev.Reason), kw) &&
				!strings.Contains(strings.ToLower(ev.Message), kw) &&
				!strings.Contains(strings.ToLower(ev.InvolvedObject.Name), kw) &&
				!strings.Contains(strings.ToLower(ev.InvolvedObject.Kind), kw) &&
				!strings.Contains(involved, kw) {
				continue
			}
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
		if visible != nil && !visible(item) {
			continue
		}
		if strings.EqualFold(item.Type, corev1.EventTypeWarning) {
			warningCount++
		} else if strings.EqualFold(item.Type, corev1.EventTypeNormal) {
			normalCount++
		}
		matched = append(matched, item)
	}

	sort.Slice(matched, func(i, j int) bool {
		return matched[i].LastTimestamp.After(matched[j].LastTimestamp)
	})
	total := len(matched)
	if len(matched) > limit {
		matched = matched[:limit]
	}

	return &ClusterEventsResponse{
		Events:       matched,
		WarningCount: warningCount,
		NormalCount:  normalCount,
		Total:        total,
	}, nil
}
