package handler

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/kubedock/kubedock/internal/db"
	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/ci"
	"github.com/kubedock/kubedock/internal/realtime"
	"github.com/kubedock/kubedock/internal/service"
	"golang.org/x/crypto/bcrypt"
)

func TestPhase3Routes(t *testing.T) {
	t.Setenv("KUBEDOCK_DEMO_AUTH", "true")
	hub := realtime.NewHub()
	server := NewServer(service.NewKubeDockService(ci.NewMockRunner(), cd.NewMockDeployer(), hub), hub)
	cases := []struct {
		method, path, body, actor string
		status                    int
		contains                  string
	}{
		{"POST", "pipelines/parse-yaml", `{"yaml":"version: v1\nsteps: [{key: build, name: Build, type: container}]"}`, "zhangwei", 200, `"layers":{"build":0}`},
		{"POST", "pipelines/parse-yaml", `{"yaml":"version: v1\nsteps: [{key: build, type: container, depends_on: [build]}]"}`, "zhangwei", 422, `"errors":["`},
		{"GET", "audit-logs/export?format=csv", "", "zhangwei", 200, "\ufeffid,actor,"},
		{"GET", "audit-logs/export?format=json&actor=no-match", "", "zhangwei", 200, "[]"},
		{"GET", "audit-logs/export?format=bad", "", "zhangwei", 400, "format must"},
		{"GET", "audit-logs/export", "", "xiaoming", 403, "audit read permission"},
	}
	for _, tc := range cases {
		w := authRequest(server, tc.method, tc.path, tc.body, tc.actor, nil)
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.contains) {
			t.Errorf("%s: %d %s", tc.path, w.Code, w.Body)
		}
		if tc.status == 200 && strings.Contains(tc.path, "export") && !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment;") {
			t.Errorf("%s missing attachment", tc.path)
		}
	}
}

func TestPhase3LocalUsersPostgres(t *testing.T) {
	dsn := os.Getenv("KUBEDOCK_P3_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set KUBEDOCK_P3_TEST_POSTGRES_DSN to a disposable PostgreSQL database")
	}
	ctx := context.Background()
	store, err := db.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	t.Setenv("KUBEDOCK_DEMO_AUTH", "false")
	t.Setenv("KUBEDOCK_SECRET_KEY", strings.Repeat("t", 32))
	hash, err := bcrypt.GenerateFromPassword([]byte("legacy-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBEDOCK_PASSWORD_HASHES", fmt.Sprintf(`{"zhangwei":%q,"limin":%q}`, hash, hash))
	hub := realtime.NewHub()
	svc := service.NewKubeDockService(ci.NewMockRunner(), cd.NewMockDeployer(), hub)
	if err := svc.AttachStore(ctx, store, "test"); err != nil {
		t.Fatal(err)
	}
	server := NewServer(svc, hub)
	request := func(status int, method, path, body string, cookie *http.Cookie) *http.Cookie {
		t.Helper()
		w := authRequest(server, method, path, body, "", cookie)
		if w.Code != status || strings.Contains(w.Body.String(), "password_hash") || strings.Contains(w.Body.String(), "$2a$") {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
		if cookies := w.Result().Cookies(); len(cookies) > 0 {
			return cookies[0]
		}
		return nil
	}
	login := func(status int, user, password string) *http.Cookie {
		return request(status, "POST", "auth/login", fmt.Sprintf(`{"username":%q,"password":%q}`, user, password), nil)
	}

	admin := login(200, "zhangwei", "legacy-password")
	viewer := login(200, "limin", "legacy-password")
	request(403, "GET", "users", "", viewer)
	request(400, "POST", "users", `{"username":"short","password":"short"}`, admin)
	request(201, "POST", "users", `{"username":"phase3-admin","role":"platform_admin","password":"local-password"}`, admin)
	request(201, "POST", "users", `{"username":"limin","role":"viewer","password":"local-password"}`, admin)
	request(200, "GET", "users", "", admin)
	login(401, "limin", "legacy-password")
	viewer = login(200, "limin", "local-password")
	request(401, "POST", "auth/change-password", `{"old_password":"incorrect","new_password":"changed-password"}`, viewer)
	request(204, "POST", "auth/change-password", `{"old_password":"local-password","new_password":"changed-password"}`, viewer)
	request(401, "GET", "auth/me", "", viewer)
	login(401, "limin", "local-password")
	viewer = login(200, "limin", "changed-password")
	request(409, "PUT", "users/phase3-admin", `{"disabled":true}`, admin)
	request(409, "PUT", "users/phase3-admin", `{"role":"viewer"}`, admin)
	request(200, "PUT", "users/limin", `{"disabled":true}`, admin)
	request(401, "GET", "auth/me", "", viewer)
	login(403, "limin", "legacy-password")
	login(403, "limin", "changed-password")
	request(200, "PUT", "users/limin", `{"disabled":false,"display_name":"New Name","password":"reset-password"}`, admin)
	login(200, "limin", "reset-password")
	if got := svc.ListAuditLogs(); len(got) < 5 || got[0].Action != "update_local_user" {
		t.Fatalf("missing account audit entries: %#v", got)
	}
}
