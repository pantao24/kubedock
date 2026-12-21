package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/ci"
	"github.com/kubedock/kubedock/internal/realtime"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestClusterConsoleServiceAndRBAC(t *testing.T) {
	ctx := context.Background()
	hub := realtime.NewHub()
	svc := NewKubeDockService(ci.NewMockRunner(), cd.NewMockDeployer(), hub)

	replicas := int32(2)
	fakeClient := fake.NewSimpleClientset(
		&corev1.Node{
			ObjectMeta: metav1.ObjectMeta{Name: "orbstack"},
			Status: corev1.NodeStatus{
				Conditions: []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}},
				Capacity: corev1.ResourceList{
					corev1.ResourceCPU:    resource.MustParse("8"),
					corev1.ResourceMemory: resource.MustParse("16Gi"),
				},
				Allocatable: corev1.ResourceList{
					corev1.ResourceCPU:    resource.MustParse("8"),
					corev1.ResourceMemory: resource.MustParse("16Gi"),
				},
			},
		},
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "dev"}},
		&appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{Name: "order-api", Namespace: "dev"},
			Spec: appsv1.DeploymentSpec{
				Replicas: &replicas,
				Template: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "nginx:alpine"}}},
				},
			},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "order-api-1", Namespace: "dev"},
			Spec:       corev1.PodSpec{NodeName: "orbstack", Containers: []corev1.Container{{Name: "app", Image: "nginx:alpine"}}},
			Status:     corev1.PodStatus{Phase: corev1.PodRunning},
		},
	)
	svc.AttachK8sDeployer(cd.NewK8sDeployerFromClient(fakeClient, time.Minute, true), "v1.36.5+orb1", 1)

	// 1. Live overview for connected cluster #1
	detail, err := svc.GetClusterOverview(ctx, 1)
	if err != nil {
		t.Fatalf("GetClusterOverview(1) failed: %v", err)
	}
	if !detail.Live || detail.Overview == nil || detail.Overview.NodeCount != 1 || len(detail.BoundEnvs) == 0 {
		t.Fatalf("unexpected detail for cluster 1: %+v", detail)
	}

	// 2. Unconfigured cluster #2 returns live=false honestly (no fake nodes)
	detail2, err := svc.GetClusterOverview(ctx, 2)
	if err != nil {
		t.Fatalf("GetClusterOverview(2) failed: %v", err)
	}
	if detail2.Live || detail2.Overview != nil || detail2.Error == "" {
		t.Fatalf("expected unconfigured cluster 2 to report live=false, got: %+v", detail2)
	}

	// 3. Non-admin mutations must be rejected and audited
	if _, err := svc.SetClusterNodeCordoned(ctx, 1, "orbstack", true, "xiaoming"); !IsPermissionDeniedErr(err) {
		t.Fatalf("expected permission denied for developer cordon, got: %v", err)
	}
	if _, err := svc.CreateClusterNamespace(ctx, 1, "perf", "limin"); !IsPermissionDeniedErr(err) {
		t.Fatalf("expected permission denied for app_owner create namespace, got: %v", err)
	}
	if _, err := svc.ScaleClusterDeployment(ctx, 1, "dev", "order-api", 5, "limin"); !IsPermissionDeniedErr(err) {
		t.Fatalf("expected permission denied for non-admin scale, got: %v", err)
	}
	if err := svc.RestartClusterDeployment(ctx, 1, "dev", "order-api", "xiaoming"); !IsPermissionDeniedErr(err) {
		t.Fatalf("expected permission denied for non-admin restart, got: %v", err)
	}
	if err := svc.DeleteClusterPod(ctx, 1, "dev", "order-api-1", "limin"); !IsPermissionDeniedErr(err) {
		t.Fatalf("expected permission denied for non-admin delete pod, got: %v", err)
	}

	// 4. Platform admin mutations succeed and record audit entries
	node, err := svc.SetClusterNodeCordoned(ctx, 1, "orbstack", true, "zhangwei")
	if err != nil || !node.Unschedulable {
		t.Fatalf("admin cordon failed: node=%+v err=%v", node, err)
	}
	ns, err := svc.CreateClusterNamespace(ctx, 1, "perf", "zhangwei")
	if err != nil || ns.Name != "perf" {
		t.Fatalf("admin create namespace failed: ns=%+v err=%v", ns, err)
	}
	dep, err := svc.ScaleClusterDeployment(ctx, 1, "dev", "order-api", 3, "zhangwei")
	if err != nil || dep.DesiredReplicas != 3 {
		t.Fatalf("admin scale failed: dep=%+v err=%v", dep, err)
	}
	if err := svc.RestartClusterDeployment(ctx, 1, "dev", "order-api", "zhangwei"); err != nil {
		t.Fatalf("admin restart failed: %v", err)
	}
	if err := svc.DeleteClusterPod(ctx, 1, "dev", "order-api-1", "zhangwei"); err != nil {
		t.Fatalf("admin delete pod failed: %v", err)
	}

	audits := svc.ListAuditLogs()
	foundAdminScale := false
	for _, a := range audits {
		if a.Action == "cluster_scale_deployment" && a.Status == "allowed" && strings.Contains(a.Detail, "3") {
			foundAdminScale = true
			break
		}
	}
	if !foundAdminScale {
		t.Fatalf("expected allowed cluster_scale_deployment audit log, got: %+v", audits)
	}
}
