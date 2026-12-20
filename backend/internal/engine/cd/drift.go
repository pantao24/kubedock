package cd

import (
	"context"
	"fmt"
	"maps"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
)

type DriftItem struct {
	Field    string `json:"field"`
	Label    string `json:"label"`
	Desired  string `json:"desired"`
	Actual   string `json:"actual"`
	Severity string `json:"severity"`
	Summary  string `json:"summary"`
}
type ResourceNode struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Status    string `json:"status"`
	Detail    string `json:"detail"`
	ParentID  string `json:"parent_id,omitempty"`
}
type DriftReport struct {
	SyncStatus   string         `json:"sync_status"`
	LiveK8s      bool           `json:"live_k8s"`
	Namespace    string         `json:"namespace"`
	WorkloadName string         `json:"workload_name"`
	CheckedAt    time.Time      `json:"checked_at"`
	Summary      string         `json:"summary"`
	Drifts       []DriftItem    `json:"drifts"`
	Resources    []ResourceNode `json:"resources"`
}

type LiveAdoptedState struct {
	Replicas      int32
	Image         string
	CPULimit      string
	MemoryLimit   string
	ContainerPort int32
	EnableIngress bool
	IngressHost   string
	WorkloadName  string
}

func (d *K8sDeployer) CaptureLiveEnvState(ctx context.Context, s DeploySpec) (*LiveAdoptedState, error) {
	name := s.WorkloadName
	var dep *appsv1.Deployment
	if s.Strategy == StrategyBlueGreen && s.ActiveColor != "" {
		x, e := d.client.AppsV1().Deployments(s.Namespace).Get(ctx, name+"-"+s.ActiveColor, metav1.GetOptions{})
		if e == nil {
			dep = x
			name = x.Name
		} else if !errors.IsNotFound(e) {
			return nil, e
		}
	}
	if dep == nil {
		x, e := d.client.AppsV1().Deployments(s.Namespace).Get(ctx, name, metav1.GetOptions{})
		if e != nil {
			return nil, fmt.Errorf("get live deployment %s/%s: %w", s.Namespace, name, e)
		}
		dep = x
	}
	state := &LiveAdoptedState{WorkloadName: name, Replicas: 1}
	if dep.Spec.Replicas != nil {
		state.Replicas = *dep.Spec.Replicas
	}
	if len(dep.Spec.Template.Spec.Containers) > 0 {
		c := dep.Spec.Template.Spec.Containers[0]
		state.Image = c.Image
		if q, ok := c.Resources.Limits[corev1.ResourceCPU]; ok {
			state.CPULimit = q.String()
		}
		if q, ok := c.Resources.Limits[corev1.ResourceMemory]; ok {
			state.MemoryLimit = q.String()
		}
		if len(c.Ports) > 0 {
			state.ContainerPort = c.Ports[0].ContainerPort
		}
	}
	ing, e := d.client.NetworkingV1().Ingresses(s.Namespace).Get(ctx, s.WorkloadName, metav1.GetOptions{})
	if e == nil {
		state.EnableIngress = true
		if len(ing.Spec.Rules) > 0 {
			state.IngressHost = ing.Spec.Rules[0].Host
		}
	} else if !errors.IsNotFound(e) {
		return nil, e
	}
	return state, nil
}

func (d *K8sDeployer) InspectDriftAndTree(ctx context.Context, s DeploySpec) (*DriftReport, error) {
	r := &DriftReport{SyncStatus: "Synced", LiveK8s: true, Namespace: s.Namespace, WorkloadName: s.WorkloadName, CheckedAt: time.Now(), Drifts: []DriftItem{}, Resources: []ResourceNode{}}
	name := s.WorkloadName
	var dep *appsv1.Deployment
	if s.Strategy == StrategyBlueGreen && s.ActiveColor != "" {
		if x, e := d.client.AppsV1().Deployments(s.Namespace).Get(ctx, name+"-"+s.ActiveColor, metav1.GetOptions{}); e == nil {
			dep = x
			name = x.Name
		} else if !errors.IsNotFound(e) {
			return nil, e
		}
	}
	if dep == nil {
		x, e := d.client.AppsV1().Deployments(s.Namespace).Get(ctx, name, metav1.GetOptions{})
		if errors.IsNotFound(e) {
			x = nil
		} else if e != nil {
			return nil, e
		}
		dep = x
	}
	add := func(f, l, w, a, sev, sum string) { r.Drifts = append(r.Drifts, DriftItem{f, l, w, a, sev, sum}) }
	service, e := d.client.CoreV1().Services(s.Namespace).Get(ctx, s.WorkloadName, metav1.GetOptions{})
	if e != nil && !errors.IsNotFound(e) {
		return nil, e
	}
	if errors.IsNotFound(e) {
		service = nil
	}
	app := s.AppCode
	if app == "" {
		app = s.WorkloadName
	}
	want := stableSelector(app)
	if s.Strategy == StrategyBlueGreen && s.ActiveColor != "" {
		want = map[string]string{"app": app, "color": s.ActiveColor}
	}
	if service == nil {
		add("service", "主服务", "Service 存在", "缺失", "critical", "线上主 Service 不存在")
	} else {
		status := "Healthy"
		if !maps.Equal(service.Spec.Selector, want) {
			add("service_selector", "流量选择器", labels.Set(want).String(), labels.Set(service.Spec.Selector).String(), "critical", "主 Service 未指向期望版本")
			status = "OutOfSync"
		}
		if len(service.Spec.Ports) == 0 || service.Spec.Ports[0].Port != 80 {
			actual := "缺失"
			if len(service.Spec.Ports) > 0 {
				actual = fmt.Sprint(service.Spec.Ports[0].Port)
			}
			add("service_port", "主服务端口", "80", actual, "critical", "主 Service 未在 80 端口提供服务")
			status = "OutOfSync"
		}
		if s.Manifest.Port > 0 {
			actual := "未设置"
			if len(service.Spec.Ports) > 0 {
				actual = service.Spec.Ports[0].TargetPort.String()
			}
			if actual != fmt.Sprint(s.Manifest.Port) {
				add("service_target_port", "服务目标端口", fmt.Sprint(s.Manifest.Port), actual, "critical", "主 Service 目标端口与平台期望不一致")
				status = "OutOfSync"
			}
		}
		detail := service.Spec.ClusterIP
		if len(service.Spec.Ports) > 0 {
			detail += fmt.Sprintf(":%d", service.Spec.Ports[0].Port)
		}
		r.Resources = append(r.Resources, ResourceNode{ID: "service/" + service.Name, Kind: "Service", Name: service.Name, Namespace: s.Namespace, Status: status, Detail: detail})
	}
	if s.Manifest.EnableIngress && s.Manifest.IngressHost != "" {
		ing, e := d.client.NetworkingV1().Ingresses(s.Namespace).Get(ctx, s.WorkloadName, metav1.GetOptions{})
		if errors.IsNotFound(e) {
			add("ingress_host", "Ingress 域名", s.Manifest.IngressHost, "Ingress 缺失", "warning", "线上 Ingress 不存在")
		} else if e != nil {
			return nil, e
		} else {
			host := ""
			if len(ing.Spec.Rules) > 0 {
				host = ing.Spec.Rules[0].Host
			}
			if host != s.Manifest.IngressHost {
				add("ingress_host", "Ingress 域名", s.Manifest.IngressHost, host, "warning", "线上 Ingress 域名与平台期望不一致")
			}
			r.Resources = append([]ResourceNode{{ID: "ingress/" + ing.Name, Kind: "Ingress", Name: ing.Name, Namespace: s.Namespace, Status: "Healthy", Detail: host}}, r.Resources...)
		}
	}
	if !s.Manifest.EnableIngress {
		ing, err := d.client.NetworkingV1().Ingresses(s.Namespace).Get(ctx, s.WorkloadName, metav1.GetOptions{})
		if err != nil && !errors.IsNotFound(err) {
			return nil, err
		}
		if err == nil && ing.Labels[labelManagedBy] == labelManagedByValue && ing.Labels["app"] == app {
			add("ingress", "外部访问", "关闭", ing.Name, "critical", "平台已关闭外部访问，集群仍存在受管 Ingress")
			r.Resources = append(r.Resources, ResourceNode{ID: "ingress/" + ing.Name, Kind: "Ingress", Name: ing.Name, Namespace: s.Namespace, Status: "OutOfSync"})
		}
	}
	if dep == nil {
		r.SyncStatus = "Missing"
		add("workload", "工作负载", "Deployment 存在", "缺失", "critical", "线上集群中未找到目标 Deployment，需要同步部署")
		r.Summary = "未找到目标 Deployment"
		return r, nil
	}
	r.WorkloadName = name
	actualRep := int32(1)
	if dep.Spec.Replicas != nil {
		actualRep = *dep.Spec.Replicas
	}
	if actualRep != s.Replicas {
		add("replicas", "副本数 (Replicas)", fmt.Sprint(s.Replicas), fmt.Sprint(actualRep), "critical", "线上副本数与平台期望不一致")
	}
	if len(dep.Spec.Template.Spec.Containers) > 0 {
		c := dep.Spec.Template.Spec.Containers[0]
		if c.Image != s.Image {
			add("image", "容器镜像 (Image)", s.Image, c.Image, "critical", "线上镜像与平台期望不一致")
		}
		if s.Manifest.Port > 0 && len(c.Ports) > 0 && c.Ports[0].ContainerPort != s.Manifest.Port {
			add("container_port", "容器端口", fmt.Sprint(s.Manifest.Port), fmt.Sprint(c.Ports[0].ContainerPort), "warning", "线上容器端口与平台期望不一致")
		}
		for _, x := range []struct{ k, want, label string }{{"cpu", s.Manifest.CPULimit, "CPU 上限"}, {"memory", s.Manifest.MemoryLimit, "内存上限"}} {
			if x.want == "" {
				continue
			}
			want, e1 := resource.ParseQuantity(x.want)
			got, ok := c.Resources.Limits[resourceName(x.k)]
			if e1 == nil && (!ok || want.Cmp(got) != 0) {
				a := "未设置"
				if ok {
					a = got.String()
				}
				add(x.k+"_limit", x.label, x.want, a, "warning", "线上资源上限与平台期望不一致")
			}
		}
	}
	selector := labels.Everything()
	if dep.Spec.Selector != nil {
		// A legacy Deployment can still have an immutable app-only selector.
		match := dep.Spec.Selector.MatchLabels
		if dep.Spec.Template.Labels[labelTrack] == "stable" {
			match = stableSelector(dep.Spec.Template.Labels["app"])
		}
		selector = labels.Set(match).AsSelector()
	}
	pods, e := d.client.CoreV1().Pods(s.Namespace).List(ctx, metav1.ListOptions{LabelSelector: selector.String()})
	if e != nil {
		return nil, e
	}
	parent := ""
	if service != nil {
		parent = "service/" + service.Name
	}
	ready := dep.Status.ReadyReplicas
	dstatus := "Synced"
	if !s.Manifest.EnableIngress {
		ing, err := d.client.NetworkingV1().Ingresses(s.Namespace).Get(ctx, s.WorkloadName, metav1.GetOptions{})
		if err != nil && !errors.IsNotFound(err) {
			return nil, err
		}
		if err == nil && ing.Labels[labelManagedBy] == labelManagedByValue && ing.Labels["app"] == app {
			add("ingress", "外部访问", "关闭", ing.Name, "critical", "平台已关闭外部访问，集群仍存在受管 Ingress")
			r.Resources = append(r.Resources, ResourceNode{ID: "ingress/" + ing.Name, Kind: "Ingress", Name: ing.Name, Namespace: s.Namespace, Status: "OutOfSync"})
		}
	}
	if len(r.Drifts) > 0 {
		dstatus = "OutOfSync"
	}
	detail := fmt.Sprintf("%d/%d Ready", ready, actualRep)
	r.Resources = append(r.Resources, ResourceNode{ID: "deployment/" + dep.Name, Kind: "Deployment", Name: dep.Name, Namespace: s.Namespace, Status: dstatus, Detail: detail, ParentID: parent})
	for _, p := range pods.Items {
		sum, all := int32(0), true
		for _, cs := range p.Status.ContainerStatuses {
			sum += cs.RestartCount
			if !cs.Ready {
				all = false
			}
		}
		status := "Degraded"
		if all && p.Status.Phase == "Running" {
			status = "Healthy"
		}
		r.Resources = append(r.Resources, ResourceNode{ID: "pod/" + p.Name, Kind: "Pod", Name: p.Name, Namespace: s.Namespace, Status: status, Detail: fmt.Sprintf("%s · %s · %d restarts", p.Status.Phase, p.Spec.NodeName, sum), ParentID: "deployment/" + dep.Name})
	}
	if len(r.Drifts) > 0 {
		r.SyncStatus = "OutOfSync"
		r.Summary = fmt.Sprintf("发现 %d 项配置漂移", len(r.Drifts))
	} else {
		r.Summary = "平台配置与线上集群一致"
	}
	return r, nil
}
func resourceName(s string) corev1.ResourceName {
	if s == "cpu" {
		return corev1.ResourceCPU
	}
	return corev1.ResourceMemory
}
