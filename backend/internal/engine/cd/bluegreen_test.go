package cd

import (
	"context"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes/fake"
)

func seedBlueLiveCluster(t *testing.T, ns, app, image string, replicas int32) *fake.Clientset {
	t.Helper()
	return fake.NewSimpleClientset(
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}},
		&appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{
				Name:      app + "-blue",
				Namespace: ns,
				Labels:    map[string]string{"app": app, "color": "blue", labelManagedBy: labelManagedByValue},
			},
			Spec: appsv1.DeploymentSpec{
				Replicas: &replicas,
				Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": app, "color": "blue"}},
				Template: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": app, "color": "blue"}},
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{{Name: app, Image: image}},
					},
				},
			},
		},
		&corev1.Service{
			ObjectMeta: metav1.ObjectMeta{Name: app, Namespace: ns},
			Spec: corev1.ServiceSpec{
				Selector: map[string]string{"app": app, "color": "blue"},
				Ports:    []corev1.ServicePort{{Name: "http", Port: 80, TargetPort: intstr.FromInt32(8080)}},
			},
		},
	)
}

func TestBlueGreenPreviewDoesNotCutoverPrimary(t *testing.T) {
	ctx := context.Background()
	client := seedBlueLiveCluster(t, "prod-trade", "order-api", "ghcr.io/acme/order-api:v1.0.0", 3)
	d := NewK8sDeployerFromClient(client, 5*time.Second, true)

	spec := DeploySpec{
		ReleaseID:     301,
		AppCode:       "order-api",
		Namespace:     "prod-trade",
		WorkloadName:  "order-api",
		Image:         "ghcr.io/acme/order-api:v2.0.0",
		PreviousImage: "ghcr.io/acme/order-api:v1.0.0",
		Strategy:      StrategyBlueGreen,
		ActiveColor:   "blue",
		Replicas:      3,
		Manifest:      DefaultManifestConfig(),
	}

	res, err := d.DeployBlueGreenPreview(ctx, spec, nil)
	if err != nil {
		t.Fatalf("DeployBlueGreenPreview failed: %v", err)
	}
	if res.ActiveColor != "blue" || res.PreviewColor != "green" {
		t.Fatalf("expected active=blue preview=green, got active=%q preview=%q", res.ActiveColor, res.PreviewColor)
	}
	if res.PreviewService != "order-api-preview.prod-trade.svc" {
		t.Fatalf("unexpected preview service: %q", res.PreviewService)
	}

	// Verify standby Deployment (green) created with v2 image.
	greenDep, err := client.AppsV1().Deployments("prod-trade").Get(ctx, "order-api-green", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected order-api-green Deployment: %v", err)
	}
	if greenDep.Spec.Template.Spec.Containers[0].Image != "ghcr.io/acme/order-api:v2.0.0" {
		t.Fatalf("unexpected green image: %s", greenDep.Spec.Template.Spec.Containers[0].Image)
	}
	if *greenDep.Spec.Replicas != 3 {
		t.Fatalf("expected 3 green replicas, got %d", *greenDep.Spec.Replicas)
	}

	// Verify preview Service points to green.
	previewSvc, err := client.CoreV1().Services("prod-trade").Get(ctx, "order-api-preview", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected order-api-preview Service: %v", err)
	}
	if previewSvc.Spec.Selector["color"] != "green" {
		t.Fatalf("expected preview service color=green, got %#v", previewSvc.Spec.Selector)
	}

	// CRITICAL: Primary Service MUST still point to blue!
	primarySvc, err := client.CoreV1().Services("prod-trade").Get(ctx, "order-api", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get primary service failed: %v", err)
	}
	if primarySvc.Spec.Selector["color"] != "blue" {
		t.Fatalf("primary service must NOT switch before cutover; got %#v", primarySvc.Spec.Selector)
	}

	// Verify rendered YAML reflects primary=blue and preview=green.
	if !strings.Contains(res.RenderedYAML, "name: order-api-green") {
		t.Fatalf("expected green deployment in preview YAML")
	}
}

func TestBlueGreenCutoverRollbackAndCleanup(t *testing.T) {
	ctx := context.Background()
	client := seedBlueLiveCluster(t, "prod-trade", "order-api", "ghcr.io/acme/order-api:v1.0.0", 2)
	d := NewK8sDeployerFromClient(client, 5*time.Second, true)

	manifest := DefaultManifestConfig()
	manifest.EnableIngress = true
	manifest.IngressHost = "order-api.acme.dev"
	spec := DeploySpec{
		ReleaseID:     302,
		AppCode:       "order-api",
		Namespace:     "prod-trade",
		WorkloadName:  "order-api",
		Image:         "ghcr.io/acme/order-api:v2.0.0",
		PreviousImage: "ghcr.io/acme/order-api:v1.0.0",
		Strategy:      StrategyBlueGreen,
		ActiveColor:   "blue",
		Replicas:      2,
		Manifest:      manifest,
	}

	if _, err := d.DeployBlueGreenPreview(ctx, spec, nil); err != nil {
		t.Fatalf("preview deploy failed: %v", err)
	}

	// 1. Cutover -> atomic Patch primary Service to green, retain old blue warm at 2 replicas.
	if err := d.CutoverBlueGreen(ctx, spec, "green", nil); err != nil {
		t.Fatalf("CutoverBlueGreen failed: %v", err)
	}
	primarySvc, err := client.CoreV1().Services("prod-trade").Get(ctx, "order-api", metav1.GetOptions{})
	if err != nil || primarySvc.Spec.Selector["color"] != "green" {
		t.Fatalf("expected primary service patched to green, got %+v err=%v", primarySvc, err)
	}
	blueDep, err := client.AppsV1().Deployments("prod-trade").Get(ctx, "order-api-blue", metav1.GetOptions{})
	if err != nil || *blueDep.Spec.Replicas != 2 {
		t.Fatalf("expected old blue deployment retained with 2 replicas, got %v err=%v", blueDep.Spec.Replicas, err)
	}
	ing, err := client.NetworkingV1().Ingresses("prod-trade").Get(ctx, "order-api", metav1.GetOptions{})
	if err != nil || len(ing.Spec.Rules) != 1 || ing.Spec.Rules[0].Host != "order-api.acme.dev" {
		t.Fatalf("expected primary Ingress synced on cutover, got %+v err=%v", ing, err)
	}

	// 2. Rollback during observation period -> atomic Patch primary Service back to blue.
	if err := d.RollbackBlueGreen(ctx, spec, "blue", "green", true, nil); err != nil {
		t.Fatalf("RollbackBlueGreen failed: %v", err)
	}
	primarySvc, err = client.CoreV1().Services("prod-trade").Get(ctx, "order-api", metav1.GetOptions{})
	if err != nil || primarySvc.Spec.Selector["color"] != "blue" {
		t.Fatalf("expected primary service rolled back to blue, got %+v err=%v", primarySvc, err)
	}

	// 3. Re-cutover to green, verify cleanup safety guard blocks scaling down active color (green).
	if err := d.CutoverBlueGreen(ctx, spec, "green", nil); err != nil {
		t.Fatalf("re-cutover failed: %v", err)
	}
	if err := d.CleanupBlueGreen(ctx, spec, "green", nil); err == nil {
		t.Fatal("expected safety guard to refuse scaling down currently active green color")
	}

	// 4. Cleanup old color (blue) -> scales order-api-blue to 0 replicas while green stays at 2.
	if err := d.CleanupBlueGreen(ctx, spec, "blue", nil); err != nil {
		t.Fatalf("CleanupBlueGreen failed: %v", err)
	}
	blueDep, err = client.AppsV1().Deployments("prod-trade").Get(ctx, "order-api-blue", metav1.GetOptions{})
	if err != nil || blueDep.Spec.Replicas == nil || *blueDep.Spec.Replicas != 0 {
		t.Fatalf("expected order-api-blue scaled to 0, got %+v err=%v", blueDep.Spec.Replicas, err)
	}
	greenDep, err := client.AppsV1().Deployments("prod-trade").Get(ctx, "order-api-green", metav1.GetOptions{})
	if err != nil || *greenDep.Spec.Replicas != 2 {
		t.Fatalf("expected order-api-green untouched at 2, got %+v err=%v", greenDep.Spec.Replicas, err)
	}
}

func TestBlueGreenRollbackBeforeCutoverScalesPreviewZero(t *testing.T) {
	ctx := context.Background()
	client := seedBlueLiveCluster(t, "dev-trade", "order-api", "ghcr.io/acme/order-api:v1.0.0", 2)
	d := NewK8sDeployerFromClient(client, 5*time.Second, true)

	spec := DeploySpec{
		ReleaseID:    303,
		AppCode:      "order-api",
		Namespace:    "dev-trade",
		WorkloadName: "order-api",
		Image:        "ghcr.io/acme/order-api:v2.0.0",
		Strategy:     StrategyBlueGreen,
		ActiveColor:  "blue",
		Replicas:     2,
		Manifest:     DefaultManifestConfig(),
	}
	if _, err := d.DeployBlueGreenPreview(ctx, spec, nil); err != nil {
		t.Fatal(err)
	}

	if err := d.RollbackBlueGreen(ctx, spec, "blue", "green", false, nil); err != nil {
		t.Fatalf("rollback before cutover failed: %v", err)
	}
	primarySvc, _ := client.CoreV1().Services("dev-trade").Get(ctx, "order-api", metav1.GetOptions{})
	if primarySvc.Spec.Selector["color"] != "blue" {
		t.Fatalf("primary service should stay on blue, got %#v", primarySvc.Spec.Selector)
	}
	greenDep, _ := client.AppsV1().Deployments("dev-trade").Get(ctx, "order-api-green", metav1.GetOptions{})
	if greenDep.Spec.Replicas == nil || *greenDep.Spec.Replicas != 0 {
		t.Fatalf("expected aborted preview deployment scaled to 0, got %v", greenDep.Spec.Replicas)
	}
}

func TestBlueGreenCutoverFromRollingReplacesSelectorCleanly(t *testing.T) {
	ctx := context.Background()
	client := fake.NewSimpleClientset(
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "staging"}},
		&corev1.Service{
			ObjectMeta: metav1.ObjectMeta{Name: "billing", Namespace: "staging"},
			Spec: corev1.ServiceSpec{
				Selector: map[string]string{"app": "billing", labelTrack: "stable"},
				Ports:    []corev1.ServicePort{{Name: "http", Port: 80, TargetPort: intstr.FromInt32(8080)}},
			},
		},
	)
	d := NewK8sDeployerFromClient(client, 5*time.Second, true)
	spec := DeploySpec{
		ReleaseID:    304,
		AppCode:      "billing",
		Namespace:    "staging",
		WorkloadName: "billing",
		Image:        "ghcr.io/acme/billing:v2.0.0",
		Strategy:     StrategyBlueGreen,
		ActiveColor:  "blue",
		Replicas:     2,
		Manifest:     DefaultManifestConfig(),
	}
	if _, err := d.DeployBlueGreenPreview(ctx, spec, nil); err != nil {
		t.Fatal(err)
	}
	if err := d.CutoverBlueGreen(ctx, spec, "green", nil); err != nil {
		t.Fatal(err)
	}
	svc, err := client.CoreV1().Services("staging").Get(ctx, "billing", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if svc.Spec.Selector["color"] != "green" || svc.Spec.Selector[labelTrack] != "" {
		t.Fatalf("expected clean blue-green selector without stale track label, got %#v", svc.Spec.Selector)
	}
}
