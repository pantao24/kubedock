package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/ci"
	"github.com/kubedock/kubedock/internal/realtime"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func installServiceDryRunReactor(client *fake.Clientset) {
	client.PrependReactor("create", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
		if ca, ok := action.(k8stesting.CreateActionImpl); ok && slices.Contains(ca.GetCreateOptions().DryRun, metav1.DryRunAll) {
			return true, ca.GetObject(), nil
		}
		return false, nil, nil
	})
	client.PrependReactor("update", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
		if ua, ok := action.(k8stesting.UpdateActionImpl); ok && slices.Contains(ua.GetUpdateOptions().DryRun, metav1.DryRunAll) {
			return true, ua.GetObject(), nil
		}
		return false, nil, nil
	})
}

func TestDrainClusterNodeRBACFreezeAndAudit(t *testing.T) {
	ctx := context.Background()
	isCtrl := true
	devClient := fake.NewSimpleClientset(
		&corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "node-dev-1"}},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:        "kube-proxy-static",
				Namespace:   "kube-system",
				Annotations: map[string]string{corev1.MirrorPodAnnotationKey: "mirror"},
			},
			Spec:   corev1.PodSpec{NodeName: "node-dev-1"},
			Status: corev1.PodStatus{Phase: corev1.PodRunning},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:            "ds-agent-1",
				Namespace:       "kube-system",
				OwnerReferences: []metav1.OwnerReference{{Kind: "DaemonSet", Name: "ds-agent", Controller: &isCtrl}},
			},
			Spec:   corev1.PodSpec{NodeName: "node-dev-1"},
			Status: corev1.PodStatus{Phase: corev1.PodRunning},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "order-api-0", Namespace: "dev"},
			Spec:       corev1.PodSpec{NodeName: "node-dev-1"},
			Status:     corev1.PodStatus{Phase: corev1.PodRunning},
		},
	)
	var evicted []string
	devClient.PrependReactor("create", "pods", func(action k8stesting.Action) (bool, runtime.Object, error) {
		if action.GetSubresource() != "eviction" {
			return false, nil, nil
		}
		ev := action.(k8stesting.CreateAction).GetObject().(*policyv1.Eviction)
		evicted = append(evicted, ev.Namespace+"/"+ev.Name)
		return true, ev, nil
	})

	prodClient := fake.NewSimpleClientset(
		&corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "node-prod-1"}},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "pay-api-0", Namespace: "prod"},
			Spec:       corev1.PodSpec{NodeName: "node-prod-1"},
			Status:     corev1.PodStatus{Phase: corev1.PodRunning},
		},
	)

	svc := NewKubeDockService(ci.NewMockRunner(), cd.NewMockDeployer(), realtime.NewHub())
	svc.AttachK8sDeployer(cd.NewK8sDeployerFromClient(devClient, time.Minute, true), "v1.32.0", 1)
	svc.mu.Lock()
	svc.clusterDeployers[2] = cd.NewK8sDeployerFromClient(prodClient, time.Minute, true)
	svc.mu.Unlock()

	// 1. Developer and viewer must be blocked by RBAC.
	if _, err := svc.DrainClusterNode(ctx, 1, "node-dev-1", cd.NodeDrainOptions{IgnoreDaemonSets: true}, "xiaoming"); !IsPermissionDeniedErr(err) {
		t.Fatalf("expected permission denied for developer drain, got %v", err)
	}
	if _, err := svc.DrainClusterNode(ctx, 1, "node-dev-1", cd.NodeDrainOptions{IgnoreDaemonSets: true, DryRun: true}, "auditor"); !IsPermissionDeniedErr(err) {
		t.Fatalf("expected permission denied for viewer drain dry-run, got %v", err)
	}

	// 2. Prod freeze blocks real drain on prod cluster (#2), while dry-run remains allowed.
	if _, err := svc.SetFreezeWindow("zhangwei", true, "双十一封网"); err != nil {
		t.Fatalf("SetFreezeWindow failed: %v", err)
	}
	if _, err := svc.DrainClusterNode(ctx, 2, "node-prod-1", cd.NodeDrainOptions{IgnoreDaemonSets: true, DryRun: false}, "zhangwei"); err == nil || !strings.Contains(err.Error(), "封网") {
		t.Fatalf("expected freeze block on prod node drain, got %v", err)
	}
	prodPreview, err := svc.DrainClusterNode(ctx, 2, "node-prod-1", cd.NodeDrainOptions{IgnoreDaemonSets: true, DryRun: true}, "zhangwei")
	if err != nil || !prodPreview.DryRun || len(prodPreview.EvictedPods) != 1 {
		t.Fatalf("expected prod dry-run to succeed during freeze, got res=%+v err=%v", prodPreview, err)
	}

	// 3. Admin dry-run on dev cluster (#1) does not mutate node or evict pods.
	dryRes, err := svc.DrainClusterNode(ctx, 1, "node-dev-1", cd.NodeDrainOptions{IgnoreDaemonSets: true, DryRun: true}, "zhangwei")
	if err != nil || !dryRes.DryRun || dryRes.Cordoned || len(evicted) != 0 {
		t.Fatalf("unexpected dev dry-run: res=%+v evicted=%v err=%v", dryRes, evicted, err)
	}

	// 4. Admin real drain on dev cluster auto-cordons, evicts order-api-0, skips DaemonSet & Mirror pods, and writes audit log.
	realRes, err := svc.DrainClusterNode(ctx, 1, "node-dev-1", cd.NodeDrainOptions{IgnoreDaemonSets: true, DryRun: false}, "zhangwei")
	if err != nil || !realRes.Cordoned || len(realRes.EvictedPods) != 1 || len(realRes.SkippedPods) != 2 {
		t.Fatalf("unexpected real drain result: %+v err=%v", realRes, err)
	}
	if !slices.Equal(evicted, []string{"dev/order-api-0"}) {
		t.Fatalf("expected only dev/order-api-0 evicted, got %v", evicted)
	}

	foundAllowed := false
	foundBlocked := false
	for _, a := range svc.ListAuditLogs() {
		if a.Action == "cluster_node_drain" && a.Status == "allowed" && strings.Contains(a.Detail, "安全驱逐完成") {
			foundAllowed = true
		}
		if a.Action == "cluster_node_drain" && a.Status == "blocked" && strings.Contains(a.Detail, "封网") {
			foundBlocked = true
		}
	}
	if !foundAllowed || !foundBlocked {
		t.Fatalf("expected both allowed and freeze-blocked cluster_node_drain audit logs, foundAllowed=%v foundBlocked=%v", foundAllowed, foundBlocked)
	}
}

func TestDryRunApplyAndUpdateResourceYAMLService(t *testing.T) {
	ctx := context.Background()
	client := fake.NewSimpleClientset(
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "dev"}},
		&corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "app-cfg", Namespace: "dev"}, Data: map[string]string{"A": "1"}},
	)
	installServiceDryRunReactor(client)

	svc := NewKubeDockService(ci.NewMockRunner(), cd.NewMockDeployer(), realtime.NewHub())
	svc.AttachK8sDeployer(cd.NewK8sDeployerFromClient(client, time.Minute, true), "v1.32.0", 1)

	cmYAML := "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: app-cfg\n  namespace: dev\ndata:\n  A: \"2\"\n"

	// Non-admin blocked from dry-run apply.
	if _, err := svc.DryRunApplyClusterYAML(ctx, 1, cmYAML, "dev", "auditor"); !IsPermissionDeniedErr(err) {
		t.Fatalf("expected viewer blocked from dry-run apply, got %v", err)
	}

	// Admin dry-run passes without modifying existing ConfigMap.
	dr, err := svc.DryRunApplyClusterYAML(ctx, 1, cmYAML, "dev", "zhangwei")
	if err != nil || !dr.DryRun || !dr.Valid || len(dr.Resources) != 1 || dr.Resources[0].Action != "updated" {
		t.Fatalf("unexpected dry-run result: %+v err=%v", dr, err)
	}
	cm, _ := client.CoreV1().ConfigMaps("dev").Get(ctx, "app-cfg", metav1.GetOptions{})
	if cm.Data["A"] != "1" {
		t.Fatalf("dry-run modified ConfigMap: %+v", cm.Data)
	}

	// UpdateClusterResourceYAML rejects mismatched path target.
	_, mismatchDR, err := svc.UpdateClusterResourceYAML(ctx, 1, "ConfigMap", "dev", "other-cfg", cmYAML, true, "zhangwei")
	if err != nil || mismatchDR == nil || mismatchDR.Valid || !strings.Contains(mismatchDR.Error, "不一致") {
		t.Fatalf("expected target mismatch in dry-run, got dr=%+v err=%v", mismatchDR, err)
	}

	// UpdateClusterResourceYAML with dryRun=false actually updates ConfigMap.
	applied, _, err := svc.UpdateClusterResourceYAML(ctx, 1, "ConfigMap", "dev", "app-cfg", cmYAML, false, "zhangwei")
	if err != nil || applied == nil || applied.Action != "updated" {
		t.Fatalf("real UpdateClusterResourceYAML failed: applied=%+v err=%v", applied, err)
	}
	cmAfter, _ := client.CoreV1().ConfigMaps("dev").Get(ctx, "app-cfg", metav1.GetOptions{})
	if cmAfter.Data["A"] != "2" {
		t.Fatalf("expected updated ConfigMap data A=2, got %+v", cmAfter.Data)
	}
}

func TestPodLogsAndEventsAdvancedService(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	client := fake.NewSimpleClientset(
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "dev"}},
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "dev-trade"}},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "web-fresh", Namespace: "dev-trade", Labels: map[string]string{"app": "order-api"}},
			Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "nginx"}}},
			Status:     corev1.PodStatus{Phase: corev1.PodRunning, ContainerStatuses: []corev1.ContainerStatus{{Name: "app", RestartCount: 0}}},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "web-crashed", Namespace: "dev-trade", Labels: map[string]string{"app": "order-api"}},
			Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "nginx"}}},
			Status:     corev1.PodStatus{Phase: corev1.PodRunning, ContainerStatuses: []corev1.ContainerStatus{{Name: "app", RestartCount: 1}}},
		},
		&corev1.Event{
			ObjectMeta:     metav1.ObjectMeta{Name: "e1", Namespace: "dev"},
			Type:           corev1.EventTypeWarning,
			Reason:         "FailedScheduling",
			Message:        "Insufficient cpu",
			InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: "web-fresh"},
			LastTimestamp:  metav1.NewTime(now),
		},
		&corev1.Event{
			ObjectMeta:     metav1.ObjectMeta{Name: "e2", Namespace: "dev"},
			Type:           corev1.EventTypeNormal,
			Reason:         "Pulled",
			Message:        "Successfully pulled image",
			InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: "web-crashed"},
			LastTimestamp:  metav1.NewTime(now.Add(-time.Minute)),
		},
	)
	svc := NewKubeDockService(ci.NewMockRunner(), cd.NewMockDeployer(), realtime.NewHub())
	svc.AttachK8sDeployer(cd.NewK8sDeployerFromClient(client, time.Minute, true), "v1.32.0", 1)

	if _, err := svc.GetClusterPodLogsWithOptions(ctx, 1, "dev-trade", "web-fresh", cd.PodLogOptions{Previous: true}, "zhangwei"); !errors.Is(err, cd.ErrNoPreviousContainerLog) {
		t.Fatalf("expected ErrNoPreviousContainerLog, got %v", err)
	}
	logs, err := svc.GetClusterPodLogsWithOptions(ctx, 1, "dev-trade", "web-crashed", cd.PodLogOptions{Container: "app", Previous: true, Download: true}, "zhangwei")
	if err != nil || logs == "" {
		t.Fatalf("expected logs for restarted pod, got logs=%q err=%v", logs, err)
	}
	envLogs, err := svc.GetEnvPodLogsWithOptions(ctx, "order-api", "dev", "web-crashed", cd.PodLogOptions{Container: "app", Previous: true})
	if err != nil || envLogs == "" {
		t.Fatalf("expected env logs for restarted pod, got logs=%q err=%v", envLogs, err)
	}

	evResp, err := svc.QueryClusterEvents(ctx, 1, cd.ClusterEventsQuery{Namespace: "dev", Type: "Warning", ObjectKind: "Pod", Query: "cpu"}, "zhangwei")
	if err != nil || evResp.Total != 1 || evResp.WarningCount != 1 || evResp.NormalCount != 0 {
		t.Fatalf("unexpected events query response: %+v err=%v", evResp, err)
	}
}
