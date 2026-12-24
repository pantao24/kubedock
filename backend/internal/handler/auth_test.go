package handler

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/ci"
	"github.com/kubedock/kubedock/internal/engine/dag"
	"github.com/kubedock/kubedock/internal/realtime"
	"github.com/kubedock/kubedock/internal/service"
	"golang.org/x/crypto/bcrypt"
)

func authRequest(s *Server, method, path, body, actor string, cookie *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(body))
	req.Header.Set("X-KubeDock-User", actor)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	return w
}

func TestStrictSessionsAndProjectAccess(t *testing.T) {
	t.Setenv("KUBEDOCK_DEMO_AUTH", "false")
	t.Setenv("KUBEDOCK_COOKIE_SECURE", "true")
	t.Setenv("KUBEDOCK_SECRET_KEY", strings.Repeat("s", 32))
	hash, err := bcrypt.GenerateFromPassword([]byte("test-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBEDOCK_PASSWORD_HASHES", fmt.Sprintf(`{"limin":%q,"zhangwei":%q}`, hash, hash))
	hub := realtime.NewHub()
	svc := service.NewKubeDockService(ci.NewMockRunner(), cd.NewMockDeployer(), hub)
	if err := svc.ValidateSecurityConfig(); err != nil {
		t.Fatal(err)
	}
	s := NewServer(svc, hub)
	check := func(status int, method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		w := authRequest(s, method, path, body, "zhangwei", cookie)
		if w.Code != status {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, w.Code, status, w.Body)
		}
		return w
	}
	if me := check(401, "GET", "auth/me", "", nil); !strings.Contains(me.Body.String(), `"demo_auth_enabled":false`) {
		t.Fatal(me.Body)
	}
	check(401, "GET", "apps", "", nil)
	check(401, "PUT", "governance/freeze", `{"enabled":true}`, nil)
	check(401, "POST", "auth/login", `{"username":"limin","password":"wrong"}`, nil)
	const credentials = `{"username":"limin","password":"test-password"}`
	login := check(200, "POST", "auth/login", credentials, nil)
	c := login.Result().Cookies()[0]
	if c.Name != "kubedock_session" || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || !strings.Contains(login.Body.String(), `"demo_auth_enabled":false`) {
		t.Fatal("unsafe session response")
	}
	bad := *c
	bad.Value += "x"
	check(401, "GET", "auth/me", "", &bad)
	if !strings.Contains(check(200, "GET", "auth/me", "", c).Body.String(), `"username":"limin"`) {
		t.Fatal("header overrode cookie")
	}
	if strings.Contains(check(200, "GET", "apps", "", c).Body.String(), "pay-gateway") {
		t.Fatal("cross-project list")
	}
	check(403, "GET", "apps/pay-gateway", "", c)
	check(403, "PUT", "governance/freeze", `{"enabled":true}`, c)
	check(403, "POST", "clusters", "{}", c)
	check(200, "GET", "clusters/1/permissions", "", c)
	check(200, "GET", "clusters/1/overview", "", c)
	check(403, "GET", "clusters/1/workloads?namespace=hidden", "", c)
	check(403, "GET", "clusters/1/grants", "", c)
	check(403, "POST", "approvals/demo/101/decide", `{"actor":"zhangwei","approved":true}`, c)
	// The owner initiated this run. Neither a spoofed admin header nor a
	// body actor may turn self-approval into another user's approval.
	if _, err := svc.UpdateAppPipeline("order-api", []dag.StepDef{{Key: "gate", Type: dag.StepTypeApproval}}); err != nil {
		t.Fatal(err)
	}
	run, err := svc.TriggerRun("order-api", "main", cd.StrategyRolling, "limin")
	if err != nil {
		t.Fatal(err)
	}
	defer svc.CancelRun(run.ID)
	deadline := time.Now().Add(2 * time.Second)
	for run.Status != "waiting_approval" {
		if time.Now().After(deadline) {
			t.Fatal("approval did not open")
		}
		time.Sleep(time.Millisecond)
		run, err = svc.GetRun(run.ID)
		if err != nil {
			t.Fatal(err)
		}
	}
	denied := check(403, "POST", fmt.Sprintf("runs/%d/steps/gate/approve", run.ID), `{"actor":"zhangwei","approved":true}`, c)
	if !strings.Contains(denied.Body.String(), "自审") {
		t.Fatal(denied.Body)
	}
	check(200, "POST", "apps/order-api/webhooks/rotate-secret", "", c)
	if check(204, "POST", "auth/logout", "", c).Result().Cookies()[0].MaxAge >= 0 {
		t.Fatal("logout did not expire cookie")
	}
	check(401, "GET", "auth/me", "", c)
	for _, status := range []string{"departed", "transferred", "deleted"} {
		c = check(200, "POST", "auth/login", credentials, nil).Result().Cookies()[0]
		if status == "deleted" {
			err = svc.DeleteMember("zhangwei", 2)
		} else {
			_, err = svc.SetMemberStatus("zhangwei", 2, status)
		}
		if err != nil {
			t.Fatal(err)
		}
		check(401, "GET", "auth/me", "", c)
		check(401, "POST", "auth/login", credentials, nil)
		if status != "deleted" {
			if _, err := svc.SetMemberStatus("zhangwei", 2, "active"); err != nil {
				t.Fatal(err)
			}
			check(401, "GET", "auth/me", "", c)
		}
	}
}
func TestDemoAuthAndCORS(t *testing.T) {
	t.Setenv("KUBEDOCK_DEMO_AUTH", "true")
	t.Setenv("KUBEDOCK_ALLOWED_ORIGINS", "https://ui.test")
	hub := realtime.NewHub()
	svc := service.NewKubeDockService(ci.NewMockRunner(), cd.NewMockDeployer(), hub)
	s := NewServer(svc, hub)
	if w := authRequest(s, "GET", "auth/me", "", "", nil); w.Code != 401 || !strings.Contains(w.Body.String(), `"demo_auth_enabled":true`) {
		t.Fatal(w.Code, w.Body)
	}
	if w := authRequest(s, "POST", "auth/login", `{"username":"limin"}`, "", nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"demo_auth_enabled":true`) {
		t.Fatal(w.Body)
	}
	if _, err := svc.SetMemberStatus("zhangwei", 2, "departed"); err != nil {
		t.Fatal(err)
	}
	for _, actor := range []string{"", "unknown", "limin"} {
		if w := authRequest(s, "POST", "apps/order-api/runs", "{}", actor, nil); w.Code != 401 {
			t.Fatal(actor, w.Code)
		}
	}
	for _, origin := range []string{"https://ui.test", "https://ui.test.invalid", "null"} {
		req := httptest.NewRequest("OPTIONS", "/api/v1/apps", nil)
		req.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		if origin == "https://ui.test" {
			if w.Code != 204 || w.Header().Get("Access-Control-Allow-Origin") != origin || w.Header().Get("Access-Control-Allow-Credentials") != "true" {
				t.Fatal(w.Header())
			}
		} else if w.Code != 403 || w.Header().Get("Access-Control-Allow-Credentials") != "" {
			t.Fatal(w.Code, w.Header())
		}
	}
}
