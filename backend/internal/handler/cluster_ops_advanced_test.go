package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/ci"
	"github.com/kubedock/kubedock/internal/realtime"
	"github.com/kubedock/kubedock/internal/service"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func setupAdvancedClusterHandler(t *testing.T) (*Server, *service.KubeDockService, *fake.Clientset) {
	t.Helper()
	now := time.Now()
	isCtrl := true
	client := fake.NewSimpleClientset(
		&corev1.Node{
			ObjectMeta: metav1.ObjectMeta{Name: "node-1"},
			Spec: corev1.NodeSpec{
				Taints: []corev1.Taint{{Key: "dedicated", Value: "gpu", Effect: corev1.TaintEffectNoSchedule}},
			},
			Status: corev1.NodeStatus{
				Conditions: []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue, Reason: "KubeletReady"}},
			},
		},
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "dev"}},
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "dev-trade"}},
		&corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Name: "app-cfg", Namespace: "dev"},
			Data:       map[string]string{"ENV": "dev"},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:        "static-apiserver",
				Namespace:   "kube-system",
				Annotations: map[string]string{corev1.MirrorPodAnnotationKey: "hash"},
			},
			Spec:   corev1.PodSpec{NodeName: "node-1"},
			Status: corev1.PodStatus{Phase: corev1.PodRunning},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:            "ds-pod",
				Namespace:       "kube-system",
				OwnerReferences: []metav1.OwnerReference{{Kind: "DaemonSet", Name: "fluentd", Controller: &isCtrl}},
			},
			Spec:   corev1.PodSpec{NodeName: "node-1"},
			Status: corev1.PodStatus{Phase: corev1.PodRunning},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "order-api-fresh",
				Namespace: "dev-trade",
				Labels:    map[string]string{"app": "order-api"},
			},
			Spec: corev1.PodSpec{
				NodeName:   "node-1",
				Containers: []corev1.Container{{Name: "app", Image: "nginx:alpine"}},
			},
			Status: corev1.PodStatus{
				Phase:             corev1.PodRunning,
				ContainerStatuses: []corev1.ContainerStatus{{Name: "app", Ready: true, RestartCount: 0}},
			},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "order-api-crashed",
				Namespace: "dev-trade",
				Labels:    map[string]string{"app": "order-api"},
			},
			Spec: corev1.PodSpec{
				NodeName:   "node-1",
				Containers: []corev1.Container{{Name: "app", Image: "nginx:alpine"}},
			},
			Status: corev1.PodStatus{
				Phase: corev1.PodRunning,
				ContainerStatuses: []corev1.ContainerStatus{{
					Name:         "app",
					Ready:        true,
					RestartCount: 3,
					LastTerminationState: corev1.ContainerState{
						Terminated: &corev1.ContainerStateTerminated{Reason: "OOMKilled", ExitCode: 137},
					},
				}},
			},
		},
		&corev1.Event{
			ObjectMeta:     metav1.ObjectMeta{Name: "ev-warn", Namespace: "dev"},
			Type:           corev1.EventTypeWarning,
			Reason:         "FailedScheduling",
			Message:        "0/1 nodes are available: 1 Insufficient cpu",
			InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: "order-api-fresh"},
			LastTimestamp:  metav1.NewTime(now),
		},
		&corev1.Event{
			ObjectMeta:     metav1.ObjectMeta{Name: "ev-norm", Namespace: "dev"},
			Type:           corev1.EventTypeNormal,
			Reason:         "Started",
			Message:        "Started container app",
			InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: "order-api-crashed"},
			LastTimestamp:  metav1.NewTime(now.Add(-time.Minute)),
		},
	)

	client.PrependReactor("create", "pods", func(action k8stesting.Action) (bool, runtime.Object, error) {
		if action.GetSubresource() != "eviction" {
			return false, nil, nil
		}
		return true, action.(k8stesting.CreateAction).GetObject().(*policyv1.Eviction), nil
	})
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

	hub := realtime.NewHub()
	svc := service.NewKubeDockService(ci.NewMockRunner(), cd.NewMockDeployer(), hub)
	svc.AttachK8sDeployer(cd.NewK8sDeployerFromClient(client, time.Minute, true), "v1.32.0", 1)
	srv := NewServer(svc, hub)
	return srv, svc, client
}

func TestClusterNodeDrainHTTP(t *testing.T) {
	srv, _, client := setupAdvancedClusterHandler(t)

	// Developer rejected with 403.
	w := authRequest(srv, http.MethodPost, "clusters/1/nodes/node-1/drain", `{"ignore_daemonsets":true}`, "xiaoming", nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for developer drain, got %d %s", w.Code, w.Body.String())
	}

	// Admin dry-run returns preview without cordoning.
	w = authRequest(srv, http.MethodPost, "clusters/1/nodes/node-1/drain", `{"ignore_daemonsets":true,"dry_run":true}`, "zhangwei", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for drain dry-run, got %d %s", w.Code, w.Body.String())
	}
	var dryRes cd.NodeDrainResult
	if err := json.Unmarshal(w.Body.Bytes(), &dryRes); err != nil {
		t.Fatal(err)
	}
	if !dryRes.DryRun || dryRes.Cordoned || len(dryRes.EvictedPods) != 2 || len(dryRes.SkippedPods) != 2 {
		t.Fatalf("unexpected dry-run response: %+v", dryRes)
	}

	// Admin real drain cordons and evicts.
	w = authRequest(srv, http.MethodPost, "clusters/1/nodes/node-1/drain", `{"ignore_daemonsets":true,"grace_period_seconds":20,"dry_run":false}`, "zhangwei", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for real drain, got %d %s", w.Code, w.Body.String())
	}
	var realRes cd.NodeDrainResult
	if err := json.Unmarshal(w.Body.Bytes(), &realRes); err != nil {
		t.Fatal(err)
	}
	if realRes.DryRun || !realRes.Cordoned || len(realRes.EvictedPods) != 2 || len(realRes.SkippedPods) != 2 || len(realRes.Errors) != 0 {
		t.Fatalf("unexpected real drain response: %+v", realRes)
	}
	node, _ := client.CoreV1().Nodes().Get(t.Context(), "node-1", metav1.GetOptions{})
	if !node.Spec.Unschedulable {
		t.Fatal("expected node to be cordoned")
	}
}

func TestPodLogsPreviousAndDownloadHTTP(t *testing.T) {
	srv, _, _ := setupAdvancedClusterHandler(t)

	// No previous container -> friendly Chinese 404 (not 500) on logs, logs/stream, and env logs.
	for _, path := range []string{
		"clusters/1/pods/dev-trade/order-api-fresh/logs?previous=true&container=app",
		"clusters/1/pods/dev-trade/order-api-fresh/logs/stream?previous=true&container=app",
		"apps/order-api/environments/dev/pods/order-api-fresh/logs?previous=true&container=app",
	} {
		w := authRequest(srv, http.MethodGet, path, "", "zhangwei", nil)
		if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "尚未发生崩溃重启") {
			t.Fatalf("path %s: expected friendly 404, got %d %s", path, w.Code, w.Body.String())
		}
	}

	// Restarted container with previous=true succeeds.
	w := authRequest(srv, http.MethodGet, "clusters/1/pods/dev-trade/order-api-crashed/logs?previous=true&container=app&timestamps=true&since_seconds=60", "", "zhangwei", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"previous":true`) {
		t.Fatalf("expected 200 previous logs, got %d %s", w.Code, w.Body.String())
	}

	// Download mode returns text/plain with Content-Disposition attachment filename="<pod>-<container>.log".
	w = authRequest(srv, http.MethodGet, "clusters/1/pods/dev-trade/order-api-crashed/logs?container=app&download=true", "", "zhangwei", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 download, got %d %s", w.Code, w.Body.String())
	}
	if cdHdr := w.Header().Get("Content-Disposition"); cdHdr != `attachment; filename="order-api-crashed-app.log"` {
		t.Fatalf("unexpected Content-Disposition: %q", cdHdr)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("unexpected Content-Type: %q", ct)
	}

	// App env pod logs forwards previous & container.
	w = authRequest(srv, http.MethodGet, "apps/order-api/environments/dev/pods/order-api-crashed/logs?previous=true&container=app", "", "zhangwei", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"previous":true`) || !strings.Contains(w.Body.String(), `"container":"app"`) {
		t.Fatalf("expected 200 env previous logs, got %d %s", w.Code, w.Body.String())
	}

	// SSE stream with since_seconds works.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/clusters/1/pods/dev-trade/order-api-crashed/logs/stream?previous=true&container=app&timestamps=true&since_seconds=120", nil)
	req.Header.Set("X-KubeDock-User", "zhangwei")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "event: ready") {
		t.Fatalf("expected 200 SSE stream, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestYAMLServerSideDryRunAndEventsHTTP(t *testing.T) {
	srv, _, client := setupAdvancedClusterHandler(t)

	// 1. POST /apply?dry_run=true validates without writing to cluster.
	body := `{"yaml":"apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: dry-only\n  namespace: dev\ndata:\n  K: V\n","default_namespace":"dev"}`
	w := authRequest(srv, http.MethodPost, "clusters/1/apply?dry_run=true", body, "zhangwei", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 apply dry-run, got %d %s", w.Code, w.Body.String())
	}
	var dr cd.DryRunApplyResult
	if err := json.Unmarshal(w.Body.Bytes(), &dr); err != nil {
		t.Fatal(err)
	}
	if !dr.DryRun || !dr.Valid || len(dr.Resources) != 1 || dr.Resources[0].Action != "created" {
		t.Fatalf("unexpected dry-run body: %+v", dr)
	}
	if _, err := client.CoreV1().ConfigMaps("dev").Get(t.Context(), "dry-only", metav1.GetOptions{}); err == nil {
		t.Fatal("dry-run apply must not create object")
	}

	// 2. PUT /resources/ConfigMap/dev/app-cfg/yaml with dry_run=true in body validates without modifying.
	putBody := `{"yaml":"apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: app-cfg\n  namespace: dev\ndata:\n  ENV: staging\n","dry_run":true}`
	w = authRequest(srv, http.MethodPut, "clusters/1/resources/ConfigMap/dev/app-cfg/yaml", putBody, "zhangwei", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"dry_run":true`) || !strings.Contains(w.Body.String(), `"valid":true`) {
		t.Fatalf("expected 200 PUT yaml dry-run, got %d %s", w.Code, w.Body.String())
	}
	cm, _ := client.CoreV1().ConfigMaps("dev").Get(t.Context(), "app-cfg", metav1.GetOptions{})
	if cm.Data["ENV"] != "dev" {
		t.Fatalf("dry-run PUT yaml mutated ConfigMap: %+v", cm.Data)
	}

	// 3. Events endpoint supports type, namespace, kind, q and returns summary counts.
	w = authRequest(srv, http.MethodGet, "clusters/1/events?namespace=dev&type=Warning&kind=Pod&q=cpu", "", "zhangwei", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 events query, got %d %s", w.Code, w.Body.String())
	}
	var evResp cd.ClusterEventsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &evResp); err != nil {
		t.Fatal(err)
	}
	if evResp.Total != 1 || evResp.WarningCount != 1 || evResp.NormalCount != 0 || len(evResp.Events) != 1 || evResp.Events[0].Reason != "FailedScheduling" {
		t.Fatalf("unexpected filtered events response: %+v", evResp)
	}

	// Unfiltered events in dev returns both Warning and Normal counts.
	w = authRequest(srv, http.MethodGet, "clusters/1/events?namespace=dev", "", "zhangwei", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 events, got %d %s", w.Code, w.Body.String())
	}
	var allResp cd.ClusterEventsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &allResp); err != nil {
		t.Fatal(err)
	}
	if allResp.Total != 2 || allResp.WarningCount != 1 || allResp.NormalCount != 1 {
		t.Fatalf("unexpected all events counts: %+v", allResp)
	}
}
