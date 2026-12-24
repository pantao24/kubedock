package service_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/ci"
	"github.com/kubedock/kubedock/internal/handler"
	"github.com/kubedock/kubedock/internal/realtime"
	"github.com/kubedock/kubedock/internal/service"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestSwimlaneExtendAndGC(t *testing.T) {
	t.Setenv("KUBEDOCK_DEMO_AUTH", "true")
	ctx := context.Background()
	hub := realtime.NewHub()
	svc := service.NewKubeDockService(ci.NewMockRunner(), cd.NewMockDeployer(), hub)
	client := fake.NewSimpleClientset()
	svc.AttachK8sDeployer(cd.NewK8sDeployerFromClient(client, time.Second, true), "v1", 1)
	expired, err := svc.CreateSwimlane("zhangwei", "gc", "过期泳道", "", "dev", 1)
	if err != nil {
		t.Fatal(err)
	}
	current, err := svc.CreateSwimlane("zhangwei", "keep", "续期泳道", "", "dev", 1)
	if err != nil {
		t.Fatal(err)
	}
	deployed, err := svc.DeployToSwimlane(ctx, expired.Code, "order-api", "test", "order-api:test", "zhangwei", true)
	if err != nil {
		t.Fatal(err)
	}
	resources := deployed.Services[0]
	if resources.RoutingMode != "ingress_header" {
		t.Fatalf("routing: %+v", resources)
	}
	srv := handler.NewServer(svc, hub)
	extend := func(actor, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/swimlanes/"+current.Code+"/extend", strings.NewReader(body))
		req.Header.Set("X-KubeDock-User", actor)
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("extend: %d, want %d: %s", w.Code, status, w.Body)
		}
		return w
	}
	extend("xiaoming", `{"extend_days":7}`, 403)
	w := extend("zhangwei", `{"extend_days":7}`, 200)
	var updated service.Swimlane
	if err := json.NewDecoder(w.Body).Decode(&updated); err != nil {
		t.Fatal(err)
	}
	if !updated.ExpiresAt.Equal(current.ExpiresAt.Add(7 * 24 * time.Hour)) {
		t.Fatal(updated.ExpiresAt)
	}
	extend("zhangwei", `{"extend_days":23}`, 400)
	if err := svc.ReapExpiredSwimlanes(ctx, expired.ExpiresAt); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, lane := range svc.ListSwimlanes("", "dev") {
		if lane.Code == expired.Code {
			t.Fatal("expired lane remains")
		}
		if lane.Code == current.Code {
			found = lane.ExpiresAt.Equal(updated.ExpiresAt)
		}
	}
	if !found {
		t.Fatal("renewed lane missing or changed")
	}
	if _, err := client.NetworkingV1().Ingresses(resources.Namespace).Get(ctx, resources.IngressName, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Errorf("Ingress remains: %v", err)
	}
	if _, err := client.CoreV1().Services(resources.Namespace).Get(ctx, resources.WorkloadName, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Errorf("Service remains: %v", err)
	}
	if _, err := client.AppsV1().Deployments(resources.Namespace).Get(ctx, resources.WorkloadName, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Errorf("Deployment remains: %v", err)
	}
	for _, audit := range svc.ListAuditLogs() {
		if audit.Action == "swimlane_ttl_gc" && audit.Resource == "swimlane/"+expired.Code && audit.Status == "allowed" {
			return
		}
	}
	t.Fatal("missing GC audit")
}
