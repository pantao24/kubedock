package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"

	"strings"
	"testing"
	"time"

	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/ci"
	"github.com/kubedock/kubedock/internal/realtime"
	"github.com/kubedock/kubedock/internal/service"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestRBACRoutes(t *testing.T) {
	t.Setenv("KUBEDOCK_DEMO_AUTH", "true")
	hub := realtime.NewHub()
	svc := service.NewKubeDockService(ci.NewMockRunner(), cd.NewMockDeployer(), hub)
	client := fake.NewSimpleClientset(&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "dev-trade"}}, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "hidden"}})
	svc.AttachK8sDeployer(cd.NewK8sDeployerFromClient(client, time.Minute, true), "v1", 1)
	s := NewServer(svc, hub)
	const admin = "zhangwei"
	const dev = "xiaoming"
	check := func(status int, actor, method, path, body string) string {
		t.Helper()
		w := authRequest(s, method, path, body, actor, nil)
		if w.Code != status {
			t.Fatalf("%s %s as %s got %d want %d: %s", method, path, actor, w.Code, status, w.Body)
		}
		return w.Body.String()
	}
	check(401, "", "GET", "rbac/catalog", "")
	for path, key := range map[string]string{"rbac/catalog": "permissions", "roles": "roles", "clusters/1/permissions": "namespaces", "clusters/1/namespaces": "namespaces"} {
		body := check(200, dev, "GET", path, "")
		if !strings.Contains(body, "\""+key+"\"") || strings.Contains(body, "hidden") {
			t.Fatal(body)
		}
	}
	for _, op := range []struct{ method, path string }{
		{"POST", "clusters"}, {"DELETE", "clusters/1"}, {"POST", "clusters/1/test"}, {"POST", "roles"}, {"PUT", "members/4/role"}, {"GET", "clusters/1/grants"}, {"POST", "clusters/1/grants"}, {"DELETE", "clusters/1/grants/1"},
		{"GET", "clusters/1/workloads?namespace=hidden"}, {"GET", "clusters/1/network?namespace=hidden"}, {"GET", "clusters/1/events?namespace=hidden"},
		{"GET", "clusters/1/resources/configmaps/hidden/test/yaml"}, {"GET", "clusters/1/deployments/hidden/web/yaml"}, {"GET", "clusters/1/pods/hidden/web/yaml"},
		{"GET", "clusters/1/pods/hidden/web/logs"}, {"GET", "clusters/1/pods/hidden/web/logs/stream"}, {"POST", "clusters/1/pods/hidden/web/exec-ticket"},
		{"POST", "clusters/1/deployments/hidden/web/restart"}, {"PUT", "clusters/1/deployments/hidden/web/scale"}, {"DELETE", "clusters/1/pods/hidden/web"},
		{"POST", "clusters/1/namespaces"}, {"PUT", "clusters/1/nodes/worker/cordon"}, {"PUT", "clusters/1/configmaps/hidden/cfg"}, {"PUT", "clusters/1/secrets/dev-trade/sec"}, {"DELETE", "clusters/1/resources/secret/dev-trade/sec"},
	} {
		check(403, dev, op.method, op.path, "{}")
	}
	check(403, dev, "POST", "clusters/1/pvcs", `{"namespace":"dev-trade","name":"data","size":"1Gi"}`)
	check(403, "limin", "POST", "clusters/1/apply", `{"default_namespace":"dev-trade","yaml":"kind: ConfigMap\nmetadata: {name: cfg, namespace: hidden}"}`)
	check(200, dev, "PUT", "clusters/1/configmaps/dev-trade/cfg", `{"data":{"k":"v"}}`)
	check(200, dev, "POST", "clusters/1/pods/dev-trade/web/exec-ticket", "{}")
	check(200, dev, "GET", "clusters/1/pods/dev-trade/web/logs", "")
	if stream := check(200, dev, "GET", "clusters/1/pods/dev-trade/web/logs/stream?follow=false", ""); !strings.Contains(stream, "event: ready") || !strings.Contains(stream, "event: eof") {
		t.Fatal(stream)
	}
	check(201, admin, "POST", "roles", `{"code":"ops","name":"运维","rules":{"cluster:add":"allow","grant:manage":"allow"},"prod_rules":{}}`)
	check(200, admin, "PUT", "roles/ops", `{"name":"集群运维","rules":{"cluster:add":"allow","grant:manage":"allow"},"prod_rules":{}}`)
	check(200, admin, "PUT", "members/4/role", `{"role_code":"ops"}`)
	check(403, dev, "POST", "roles", "{}")
	check(400, admin, "DELETE", "roles/ops", "")
	check(200, dev, "GET", "clusters/1/grants", "")
	check(201, dev, "POST", "clusters", `{"name":"new-cluster","environment":"dev"}`)
	check(403, dev, "POST", "clusters/1/pods/kube-system/web/exec-ticket", "{}")
	created := check(201, admin, "POST", "clusters/1/grants", `{"cluster_id":2,"namespace":"hidden","subject_type":"member","subject_id":"auditor","role_code":"viewer","ttl_hours":1}`)
	var g service.ClusterNamespaceGrant
	if err := json.Unmarshal([]byte(created), &g); err != nil || g.ClusterID != 1 || g.ExpiresAt == nil {
		t.Fatal(created, err)
	}
	if body := check(200, "auditor", "GET", "clusters/1/namespaces", ""); !strings.Contains(body, "hidden") {
		t.Fatal(body)
	}
	check(400, dev, "DELETE", fmt.Sprintf("clusters/2/grants/%d", g.ID), "")
	check(204, dev, "DELETE", fmt.Sprintf("clusters/1/grants/%d", g.ID), "")
	check(403, "auditor", "GET", "clusters/1/workloads?namespace=hidden", "")
	check(200, admin, "PUT", "members/4/role", `{"role_code":"developer"}`)
	check(204, admin, "DELETE", "roles/ops", "")
	check(400, admin, "PUT", "members/1/role", `{"role_code":"viewer"}`)
}

func TestApprovalPoliciesAndChangeRequestRoutes(t *testing.T) {
	t.Setenv("KUBEDOCK_DEMO_AUTH", "true")
	hub := realtime.NewHub()
	svc := service.NewKubeDockService(ci.NewMockRunner(), cd.NewMockDeployer(), hub)
	srv := NewServer(svc, hub)
	check := func(status int, who, method, path, body string) string {
		t.Helper()
		w := authRequest(srv, method, path, body, who, nil)
		if w.Code != status {
			t.Fatalf("%s %s %s: %d %s", who, method, path, w.Code, w.Body)
		}
		return w.Body.String()
	}
	const admin = "zhangwei"
	const dev = "xiaoming"
	check(401, "", "GET", "change-requests", "")
	check(403, dev, "GET", "approval-policies", "")
	check(400, admin, "PUT", "roles/developer", `{"permissions":["app:read"]}`)
	var list struct {
		Policies []service.ApprovalPolicyRule `json:"policies"`
	}
	if err := json.Unmarshal([]byte(check(200, admin, "GET", "approval-policies", "")), &list); err != nil || len(list.Policies) != 4 {
		t.Fatal(err, list)
	}
	p := list.Policies[0]
	p.Code = "prod_scale_p1"
	p.AppTier = "P1"
	b, _ := json.Marshal(p)
	check(201, admin, "POST", "approval-policies", string(b))
	check(400, admin, "POST", "approval-policies", string(b))
	p.Mode = "all"
	b, _ = json.Marshal(p)
	check(200, admin, "PUT", "approval-policies/5", string(b))
	check(204, admin, "DELETE", "approval-policies/5", "")
	if body := check(200, dev, "GET", "clusters/2/permissions", ""); !strings.Contains(body, `"resource:scale":{"decision":"approve"`) {
		t.Fatal(body)
	}
	check(403, "auditor", "POST", "change-requests", `{"kind":"prod_scale","cluster_id":2,"namespace":"prod-trade","resource_kind":"Deployment","resource_name":"order-api-blue","target_replicas":6,"reason":"test"}`)
	check(400, dev, "POST", "change-requests", `{"kind":"prod_scale"}`)
	check(400, admin, "POST", "change-requests/12/decide", `{"decision":"approve"}`)
	check(400, admin, "POST", "change-requests/12/retry", "")
	if !strings.Contains(check(200, dev, "GET", "change-requests?status=pending", ""), `"change_requests":[]`) {
		t.Fatal("unexpected list response")
	}
}

func TestChangeRequestHTTPScale(t *testing.T) {
	t.Setenv("KUBEDOCK_DEMO_AUTH", "true")
	hub := realtime.NewHub()
	svc := service.NewKubeDockService(ci.NewMockRunner(), cd.NewMockDeployer(), hub)
	n := int32(4)
	client := fake.NewSimpleClientset(&appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Namespace: "prod-trade", Name: "order-api", UID: "real-target", ResourceVersion: "41", Labels: map[string]string{"app": "order-api", "kubedock.io/managed-by": "kubedock"}}, Spec: appsv1.DeploymentSpec{Replicas: &n}})
	svc.AttachK8sDeployer(cd.NewK8sDeployerFromClient(client, time.Minute, true), "v1", 1)
	if _, err := svc.UpdateEnvironmentConfig("order-api", "prod", service.UpdateEnvConfigRequest{Cluster: "k8s-dev-cluster", Strategy: cd.StrategyRolling, RequireApprove: true}, "zhangwei"); err != nil {
		t.Fatal(err)
	}
	srv := NewServer(svc, hub)
	req := func(actor, path, body string, want int) string {
		t.Helper()
		resp := authRequest(srv, "POST", path, body, actor, nil)
		if resp.Code != want {
			t.Fatalf("%s got %d %s", path, resp.Code, resp.Body)
		}
		return resp.Body.String()
	}
	created := req("xiaoming", "change-requests", `{"kind":"prod_scale","cluster_id":1,"namespace":"prod-trade","resource_kind":"Deployment","resource_name":"order-api","target_replicas":7,"reason":"大促扩容"}`, 201)
	var c service.ChangeRequest
	if err := json.Unmarshal([]byte(created), &c); err != nil || c.AppCode != "order-api" || c.Status != "pending" {
		t.Fatal(created, err)
	}
	path := fmt.Sprintf("change-requests/%d/decide", c.ID)
	req("xiaoming", path, `{"decision":"approve","actor":"limin"}`, 403)
	svc.SetFreezeWindow("zhangwei", true, "保障")
	if text := req("limin", path, `{"decision":"approve","comment":"同意"}`, 200); !strings.Contains(text, "blocked_freeze") {
		t.Fatal(text)
	}
	svc.SetFreezeWindow("zhangwei", false, "")
	if text := req("xiaoming", fmt.Sprintf("change-requests/%d/retry", c.ID), "", 200); !strings.Contains(text, "succeeded") {
		t.Fatal(text)
	}
	req("limin", path, `{"decision":"approve"}`, 400)
}

func TestStrictModeDemoApprovalIsolation(t *testing.T) {
	t.Setenv("KUBEDOCK_DEMO_AUTH", "false")
	hub := realtime.NewHub()
	svc := service.NewKubeDockService(ci.NewMockRunner(), cd.NewMockDeployer(), hub)
	for _, item := range svc.ListApprovals() {
		if item.ID == "demo:101" {
			t.Fatal("strict mode exposed a demo approval")
		}
	}
	srv := NewServer(svc, hub)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/api/v1/approvals/demo/101/decide", nil)
	r.SetPathValue("id", "101")
	srv.handleDecideDemoApproval(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("got %d: %s", w.Code, w.Body)
	}
}
