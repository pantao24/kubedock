package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/ci"
	"github.com/kubedock/kubedock/internal/realtime"
	"github.com/kubedock/kubedock/internal/service"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes/fake"
)

func TestDeliveryAdvancedHTTPRoutes(t *testing.T) {
	t.Setenv("KUBEDOCK_DEMO_AUTH", "true")
	hub := realtime.NewHub()
	svc := service.NewKubeDockService(ci.NewMockRunner(), cd.NewMockDeployer(), hub)

	replicas := int32(2)
	client := fake.NewSimpleClientset(
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "dev-trade"}},
		&appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "order-api-blue",
				Namespace: "dev-trade",
				Labels:    map[string]string{"app": "order-api", "color": "blue", "kubedock.io/managed-by": "kubedock"},
			},
			Spec: appsv1.DeploymentSpec{
				Replicas: &replicas,
				Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "order-api", "color": "blue"}},
				Template: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "order-api", "color": "blue"}},
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{{Name: "order-api", Image: "ghcr.io/acme/order-api:v1.0.0"}},
					},
				},
			},
		},
		&corev1.Service{
			ObjectMeta: metav1.ObjectMeta{Name: "order-api", Namespace: "dev-trade"},
			Spec: corev1.ServiceSpec{
				Selector: map[string]string{"app": "order-api", "color": "blue"},
				Ports:    []corev1.ServicePort{{Name: "http", Port: 80, TargetPort: intstr.FromInt32(8080)}},
			},
		},
	)
	svc.AttachK8sDeployer(cd.NewK8sDeployerFromClient(client, 2*time.Second, true), "fake-1.30", 1)
	srv := NewServer(svc, hub)

	doReq := func(method, path, user string, body any) *httptest.ResponseRecorder {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("Content-Type", "application/json")
		if user != "" {
			req.Header.Set("X-KubeDock-User", user)
		}
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		return rec
	}

	// 1. Deploy live Blue-Green to dev -> stops at waiting_cutover.
	depRes := doReq(http.MethodPost, "/api/v1/apps/order-api/environments/dev/deploy-live", "zhangwei", map[string]any{
		"image":    "ghcr.io/acme/order-api:v2.0.0",
		"strategy": "blue_green",
	})
	if depRes.Code != http.StatusCreated {
		t.Fatalf("deploy-live status=%d body=%s", depRes.Code, depRes.Body.String())
	}
	var deployed service.LiveDeployResult
	if err := json.Unmarshal(depRes.Body.Bytes(), &deployed); err != nil {
		t.Fatal(err)
	}
	if deployed.Release.BlueGreenState != service.BlueGreenWaitingCutover {
		t.Fatalf("expected waiting_cutover, got %+v", deployed.Release)
	}
	relID := deployed.Release.ID

	// 2. Viewer receives 403 on cutover.
	forb := doReq(http.MethodPost, fmt.Sprintf("/api/v1/releases/%d/bluegreen/cutover", relID), "auditor", map[string]any{})
	if forb.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer cutover, got %d body=%s", forb.Code, forb.Body.String())
	}

	// 3. Cleanup before cutover receives 409 Conflict.
	conf := doReq(http.MethodPost, fmt.Sprintf("/api/v1/releases/%d/bluegreen/cleanup", relID), "zhangwei", map[string]any{})
	if conf.Code != http.StatusConflict {
		t.Fatalf("expected 409 for premature cleanup, got %d body=%s", conf.Code, conf.Body.String())
	}

	// 4. Cutover succeeds (200) -> cutover_done.
	cut := doReq(http.MethodPost, fmt.Sprintf("/api/v1/releases/%d/bluegreen/cutover", relID), "zhangwei", map[string]any{"reason": "验货OK"})
	if cut.Code != http.StatusOK {
		t.Fatalf("expected 200 on cutover, got %d body=%s", cut.Code, cut.Body.String())
	}
	var cutRec service.ReleaseRecord
	_ = json.Unmarshal(cut.Body.Bytes(), &cutRec)
	if cutRec.BlueGreenState != service.BlueGreenCutoverDone || cutRec.ActiveColor != "green" {
		t.Fatalf("unexpected cutover response: %+v", cutRec)
	}

	// 5. Cleanup succeeds (200) -> cleaned_up.
	cln := doReq(http.MethodPost, fmt.Sprintf("/api/v1/releases/%d/bluegreen/cleanup", relID), "zhangwei", nil)
	if cln.Code != http.StatusOK {
		t.Fatalf("expected 200 on cleanup, got %d body=%s", cln.Code, cln.Body.String())
	}
	var clnRec service.ReleaseRecord
	_ = json.Unmarshal(cln.Body.Bytes(), &clnRec)
	if clnRec.BlueGreenState != service.BlueGreenCleanedUp {
		t.Fatalf("unexpected cleanup response: %+v", clnRec)
	}

	// 6. Preview YAML returns backward-compatible diff + semantic_changes[].
	prev := doReq(http.MethodPost, "/api/v1/apps/order-api/environments/prod/preview-yaml", "zhangwei", map[string]any{
		"image":    "ghcr.io/acme/order-api:v1.9.0",
		"replicas": 6,
		"strategy": "canary",
	})
	if prev.Code != http.StatusOK {
		t.Fatalf("preview-yaml status=%d body=%s", prev.Code, prev.Body.String())
	}
	var prevBody struct {
		RenderedYAML    string              `json:"rendered_yaml"`
		LiveYAML        string              `json:"live_yaml"`
		Diff            cd.YAMLDiffSummary  `json:"diff"`
		SemanticChanges []cd.SemanticChange `json:"semantic_changes"`
	}
	if err := json.Unmarshal(prev.Body.Bytes(), &prevBody); err != nil {
		t.Fatal(err)
	}
	if prevBody.RenderedYAML == "" || len(prevBody.SemanticChanges) < 3 {
		t.Fatalf("expected semantic_changes populated, got %+v", prevBody.SemanticChanges)
	}

	// 7. Promote artifact to prod (mock mode without live prod cluster) -> 202 Accepted waiting_approval.
	// Use a fresh mock-only service so demo artifact #1 can promote cleanly through approval.
	mockSvc := service.NewKubeDockService(ci.NewMockRunner(), cd.NewMockDeployer(), hub)
	mockSrv := NewServer(mockSvc, hub)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/order-api/artifacts/1/promote", bytes.NewBufferString(`{"target_env":"prod","reason":"晋级生产"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-KubeDock-User", "limin")
	rec := httptest.NewRecorder()
	mockSrv.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 waiting_approval on prod promote, got %d body=%s", rec.Code, rec.Body.String())
	}
	var prom service.PromoteArtifactResult
	if err := json.Unmarshal(rec.Body.Bytes(), &prom); err != nil {
		t.Fatal(err)
	}
	if prom.Mode != "waiting_approval" || prom.Approval == nil || prom.ImageDigest == "" {
		t.Fatalf("unexpected promote response: %+v", prom)
	}
}
