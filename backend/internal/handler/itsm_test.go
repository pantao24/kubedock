package handler

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/ci"
	"github.com/kubedock/kubedock/internal/realtime"
	"github.com/kubedock/kubedock/internal/service"
	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestITSMAliasesDashboardAndMutations(t *testing.T) {
	t.Setenv("KUBEDOCK_DEMO_AUTH", "true")
	hub := realtime.NewHub()
	svc := service.NewKubeDockService(ci.NewMockRunner(), cd.NewMockDeployer(), hub)
	n := int32(4)
	client := fake.NewSimpleClientset(&appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Namespace: "prod-trade", Name: "order-api", UID: "target", ResourceVersion: "42", Labels: map[string]string{"app": "order-api", "kubedock.io/managed-by": "kubedock"}}, Spec: appsv1.DeploymentSpec{Replicas: &n}})
	svc.AttachK8sDeployer(cd.NewK8sDeployerFromClient(client, time.Minute, true), "v1", 1)
	if _, err := svc.UpdateEnvironmentConfig("order-api", "prod", service.UpdateEnvConfigRequest{Cluster: "k8s-dev-cluster", Strategy: cd.StrategyRolling, RequireApprove: true}, "zhangwei"); err != nil {
		t.Fatal(err)
	}
	srv := NewServer(svc, hub)
	check := func(want int, actor, method, path, body string) string {
		t.Helper()
		w := authRequest(srv, method, path, body, actor, nil)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, w.Code, want, w.Body)
		}
		return w.Body.String()
	}
	const admin = "zhangwei"
	check(401, "", "GET", "itsm/tickets", "")
	check(403, "xiaoming", "GET", "itsm/policies", "")
	var policies struct {
		Policies []service.ApprovalPolicyRule `json:"policies"`
	}
	if err := json.Unmarshal([]byte(check(200, admin, "GET", "itsm/policies", "")), &policies); err != nil || len(policies.Policies) == 0 {
		t.Fatal(err)
	}
	p := policies.Policies[0]
	p.Code, p.AppTier = "prod_scale_p1", "P1"
	b, _ := json.Marshal(p)
	var created service.ApprovalPolicyRule
	if err := json.Unmarshal([]byte(check(201, admin, "POST", "itsm/policies", string(b))), &created); err != nil || created.ID == 0 {
		t.Fatal(err, created)
	}
	path := fmt.Sprintf("itsm/policies/%d", created.ID)
	p.Mode = "all"
	b, _ = json.Marshal(p)
	check(200, admin, "PUT", path, string(b))
	if !strings.Contains(check(200, admin, "GET", "approval-policies", ""), p.Code) {
		t.Fatal("legacy policy list missed alias write")
	}
	check(204, admin, "DELETE", path, "")
	check(403, "xiaoming", "PUT", "itsm/freeze", `{"enabled":true,"reason":"test"}`)
	check(200, admin, "PUT", "itsm/freeze", `{"enabled":true,"reason":"test"}`)
	if !strings.Contains(check(200, admin, "GET", "governance/freeze", ""), `"enabled":true`) {
		t.Fatal("legacy freeze missed alias write")
	}
	var c service.ChangeRequest
	body := check(201, "xiaoming", "POST", "change-requests", `{"kind":"prod_scale","cluster_id":1,"namespace":"prod-trade","resource_kind":"Deployment","resource_name":"order-api","target_replicas":7,"reason":"test ITSM"}`)
	if err := json.Unmarshal([]byte(body), &c); err != nil {
		t.Fatal(err)
	}
	ticket := fmt.Sprintf("itsm/tickets/chg:%d", c.ID)
	for _, tc := range []struct{ actor, scope string }{{"limin", "pending_mine"}, {"xiaoming", "created_by_me"}, {admin, "all"}} {
		body := check(200, tc.actor, "GET", "itsm/tickets?scope="+tc.scope+"&q=test%20ITSM", "")
		if !strings.Contains(body, fmt.Sprintf(`"ticket_id":"chg:%d"`, c.ID)) {
			t.Fatal(body)
		}
	}
	check(403, "xiaoming", "POST", ticket+"/decide", `{"decision":"approve"}`)
	var dashboard service.DashboardSummary
	body = check(200, "limin", "GET", "dashboard/summary", "")
	if err := json.Unmarshal([]byte(body), &dashboard); err != nil || dashboard.PendingTicketCount != 1 || len(dashboard.PendingTickets) != 1 || !dashboard.GovernanceAlerts.Freeze.Enabled {
		t.Fatal(body, err)
	}
	if !strings.Contains(check(200, "limin", "POST", ticket+"/decide", `{"decision":"approve"}`), "blocked_freeze") {
		t.Fatal("expected freeze block")
	}
	check(200, admin, "PUT", "governance/freeze", `{"enabled":false}`)
	if !strings.Contains(check(200, admin, "GET", "itsm/freeze", ""), `"enabled":false`) {
		t.Fatal("alias missed legacy freeze write")
	}
	if !strings.Contains(check(200, "xiaoming", "POST", ticket+"/retry", ""), "succeeded") {
		t.Fatal("expected successful retry")
	}
	check(200, admin, "POST", "itsm/tickets/rel:demo:101/decide", `{"decision":"approve"}`)
	if !strings.Contains(check(200, admin, "GET", "itsm/tickets?category=release_approval&status=approved", ""), "rel:demo:101") {
		t.Fatal("release decision missing")
	}
}
