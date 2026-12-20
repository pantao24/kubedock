package cd

import (
	"context"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	netv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
	"testing"
)

func driftFixtures(image, host string, rep int32) []interface{} {
	_ = image
	_ = host
	_ = rep
	return nil
}
func TestInspectDriftAndTreeSyncedQuantities(t *testing.T) {
	rep := int32(2)
	client := fake.NewSimpleClientset(&appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "api", Namespace: "ns"}, Spec: appsv1.DeploymentSpec{Replicas: &rep, Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "api", labelTrack: "stable"}}, Template: corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "api", labelTrack: "stable"}}, Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "api", Image: "img:v1", Resources: corev1.ResourceRequirements{Limits: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("1"), corev1.ResourceMemory: resource.MustParse("1Gi")}}}}}}}, Status: appsv1.DeploymentStatus{ReadyReplicas: 2}}, &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: "api", Namespace: "ns"}, Spec: corev1.ServiceSpec{Selector: stableSelector("api"), ClusterIP: "10.0.0.1", Ports: []corev1.ServicePort{{Port: 80}}}}, &netv1.Ingress{ObjectMeta: metav1.ObjectMeta{Name: "api", Namespace: "ns"}, Spec: netv1.IngressSpec{Rules: []netv1.IngressRule{{Host: "api.test"}}}}, &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "api-pod", Namespace: "ns", Labels: map[string]string{"app": "api", labelTrack: "stable"}}, Status: corev1.PodStatus{Phase: corev1.PodRunning, ContainerStatuses: []corev1.ContainerStatus{{Ready: true}}}})
	d := NewK8sDeployerFromClient(client, 0, true)
	r, e := d.InspectDriftAndTree(context.Background(), DeploySpec{Namespace: "ns", WorkloadName: "api", Image: "img:v1", Replicas: 2, Strategy: StrategyRolling, Manifest: ManifestConfig{CPULimit: "1000m", MemoryLimit: "1024Mi", EnableIngress: true, IngressHost: "api.test"}})
	if e != nil || r.SyncStatus != "Synced" || len(r.Drifts) != 0 || len(r.Resources) != 4 {
		t.Fatalf("report=%+v err=%v", r, e)
	}
}
func TestInspectDriftChangedAndMissing(t *testing.T) {
	rep := int32(1)
	client := fake.NewSimpleClientset(&appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "api", Namespace: "ns"}, Spec: appsv1.DeploymentSpec{Replicas: &rep, Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "api"}}, Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Image: "old", Resources: corev1.ResourceRequirements{Limits: corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("1Gi")}}}}}}}}, &netv1.Ingress{ObjectMeta: metav1.ObjectMeta{Name: "api", Namespace: "ns"}, Spec: netv1.IngressSpec{Rules: []netv1.IngressRule{{Host: "old.test"}}}})
	d := NewK8sDeployerFromClient(client, 0, true)
	r, e := d.InspectDriftAndTree(context.Background(), DeploySpec{Namespace: "ns", WorkloadName: "api", Image: "new", Replicas: 2, Manifest: ManifestConfig{MemoryLimit: "2Gi", EnableIngress: true, IngressHost: "new.test"}})
	if e != nil || r.SyncStatus != "OutOfSync" || len(r.Drifts) != 5 {
		t.Fatalf("report=%+v err=%v", r, e)
	}
	missing, _ := NewK8sDeployerFromClient(fake.NewSimpleClientset(), 0, true).InspectDriftAndTree(context.Background(), DeploySpec{Namespace: "ns", WorkloadName: "none"})
	if missing.SyncStatus != "Missing" {
		t.Fatalf("missing=%+v", missing)
	}
}
func TestInspectBlueGreenActiveDeployment(t *testing.T) {
	rep := int32(1)
	dep := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "api-green", Namespace: "ns"}, Spec: appsv1.DeploymentSpec{Replicas: &rep, Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "api"}}, Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Image: "img"}}}}}}
	r, e := NewK8sDeployerFromClient(fake.NewSimpleClientset(dep, &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: "api", Namespace: "ns"}, Spec: corev1.ServiceSpec{Selector: map[string]string{"app": "api", "color": "green"}, Ports: []corev1.ServicePort{{Port: 80}}}}), 0, true).InspectDriftAndTree(context.Background(), DeploySpec{Namespace: "ns", WorkloadName: "api", Image: "img", Replicas: 1, Strategy: StrategyBlueGreen, ActiveColor: "green"})
	if e != nil || r.SyncStatus != "Synced" || r.WorkloadName != "api-green" {
		t.Fatalf("report=%+v err=%v", r, e)
	}
}

func TestCaptureLiveEnvState(t *testing.T) {
	rep := int32(3)
	dep := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "api-green", Namespace: "ns"}, Spec: appsv1.DeploymentSpec{Replicas: &rep, Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "api"}}, Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Image: "live:v2", Resources: corev1.ResourceRequirements{Limits: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("750m"), corev1.ResourceMemory: resource.MustParse("768Mi")}}, Ports: []corev1.ContainerPort{{ContainerPort: 9090}}}}}}}}
	ing := &netv1.Ingress{ObjectMeta: metav1.ObjectMeta{Name: "api", Namespace: "ns"}, Spec: netv1.IngressSpec{Rules: []netv1.IngressRule{{Host: "live.example"}}}}
	d := NewK8sDeployerFromClient(fake.NewSimpleClientset(dep, ing), 0, true)
	got, e := d.CaptureLiveEnvState(context.Background(), DeploySpec{Namespace: "ns", WorkloadName: "api", Strategy: StrategyBlueGreen, ActiveColor: "green"})
	if e != nil || got.WorkloadName != "api-green" || got.Replicas != 3 || got.Image != "live:v2" || got.CPULimit != "750m" || got.MemoryLimit != "768Mi" || got.ContainerPort != 9090 || !got.EnableIngress || got.IngressHost != "live.example" {
		t.Fatalf("state=%+v err=%v", got, e)
	}
	if _, e = NewK8sDeployerFromClient(fake.NewSimpleClientset(), 0, true).CaptureLiveEnvState(context.Background(), DeploySpec{Namespace: "ns", WorkloadName: "missing"}); e == nil {
		t.Fatal("expected missing Deployment error")
	}
}

func TestTrafficAndDanglingIngressDrift(t *testing.T) {
	meta := metav1.ObjectMeta{Name: "api", Namespace: "ns"}
	svc := &corev1.Service{ObjectMeta: meta, Spec: corev1.ServiceSpec{Selector: map[string]string{"app": "api", "color": "blue"}, Ports: []corev1.ServicePort{{Port: 8081}}}}
	ing := &netv1.Ingress{ObjectMeta: meta}
	ing.Labels = map[string]string{"app": "api", labelManagedBy: labelManagedByValue}
	dep := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "api-green", Namespace: "ns"}}
	client := fake.NewSimpleClientset(svc, ing, dep)
	d := NewK8sDeployerFromClient(client, 0, true)
	spec := DeploySpec{Namespace: "ns", WorkloadName: "api", Strategy: StrategyBlueGreen, ActiveColor: "green", Manifest: ManifestConfig{Port: 8080}}
	report, err := d.InspectDriftAndTree(t.Context(), spec)
	if err != nil || report.SyncStatus != "OutOfSync" {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	fields := map[string]bool{}
	for _, item := range report.Drifts {
		fields[item.Field] = true
	}
	for _, key := range []string{"service_selector", "service_port", "service_target_port", "ingress"} {
		if !fields[key] {
			t.Errorf("missing %s", key)
		}
	}
	ing.Labels = nil
	if _, err = client.NetworkingV1().Ingresses("ns").Update(t.Context(), ing, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	report, err = d.InspectDriftAndTree(t.Context(), spec)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range report.Drifts {
		if item.Field == "ingress" {
			t.Fatal("claimed an unrelated ingress")
		}
	}
}
