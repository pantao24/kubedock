package handler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/kubedock/kubedock/internal/db"
	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/ci"
	"github.com/kubedock/kubedock/internal/realtime"
	"github.com/kubedock/kubedock/internal/service"
)

func TestD2BearerHTTPPostgres(t *testing.T) {
	dsn := os.Getenv("KUBEDOCK_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set KUBEDOCK_TEST_POSTGRES_DSN")
	}
	t.Setenv("KUBEDOCK_DEMO_AUTH", "true")
	t.Setenv("KUBEDOCK_SECRET_KEY", strings.Repeat("t", 32))
	ctx := t.Context()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	schema := fmt.Sprintf("d2_handler_%d", time.Now().UnixNano())
	if _, err = conn.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer conn.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
	u, _ := url.Parse(dsn)
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	store, err := db.NewPostgresStore(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	hub := realtime.NewHub()
	svc := service.NewKubeDockService(ci.NewMockRunner(), cd.NewMockDeployer(), hub)
	if err = svc.AttachStore(ctx, store, ""); err != nil {
		t.Fatal(err)
	}
	query := store.IAMQueries()
	if _, err = query.Exec(ctx, `INSERT INTO iam_users(username) VALUES('limin') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	server := NewServer(svc, hub)
	req := func(t *testing.T, method, path, body, actor, bearer string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(body))
		if actor != "" {
			r.Header.Set("X-KubeDock-User", actor)
		}
		if bearer != "" {
			r.Header.Set("Authorization", "Bearer "+bearer)
		}
		w := httptest.NewRecorder()
		server.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: want %d, got %d %s", method, path, status, w.Code, w.Body)
		}
		return w
	}
	t.Run("project binding grants only its app", func(t *testing.T) {
		req(t, "GET", "apps/web-portal", "", "limin", "", 403)
		if _, err := query.Exec(ctx, `INSERT INTO iam_bindings(subject_type,subject_id,role_id,scope_type,scope_ref,expires_at)
			SELECT 'user',id::text,'viewer','project','growth-web',now()+interval '1 hour' FROM iam_users WHERE username='limin'`); err != nil {
			t.Fatal(err)
		}
		req(t, "GET", "apps/web-portal", "", "limin", "", 200)
		req(t, "GET", "apps/pay-gateway", "", "limin", "", 403)
		if _, err := query.Exec(ctx, `UPDATE iam_bindings SET expires_at=now()-interval '1 second' WHERE scope_ref='growth-web' AND legacy_key IS NULL`); err != nil {
			t.Fatal(err)
		}
		req(t, "GET", "apps/web-portal", "", "limin", "", 403)
	})
	newToken := func(path, input, actor string) (service.IAMToken, string) {
		t.Helper()
		w := req(t, "POST", path, input, actor, "", 201)
		var out struct {
			service.IAMToken
			Plain string `json:"plain_token"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || !strings.HasPrefix(out.Plain, out.TokenPrefix) || out.Plain == out.TokenPrefix {
			t.Fatal("missing one-time token", err)
		}
		digest := sha256.Sum256([]byte(out.Plain))
		var hash string
		if err := query.QueryRow(ctx, `SELECT token_hash FROM iam_api_tokens WHERE id=$1`, out.ID).Scan(&hash); err != nil || hash != hex.EncodeToString(digest[:]) {
			t.Fatal("incorrect token digest", err)
		}
		w = req(t, "GET", path, "", actor, "", 200)
		if strings.Contains(w.Body.String(), out.Plain) || strings.Contains(w.Body.String(), hash) || !strings.Contains(w.Body.String(), out.TokenPrefix) {
			t.Fatal("token list exposed credential or omitted prefix")
		}
		return out.IAMToken, out.Plain
	}
	pat, plain := newToken("auth/my-tokens", `{"name":"personal","scopes_json":["GET /api/v1/system/status"]}`, "limin")
	req(t, "GET", "system/status", "", "", plain, 200)
	apiRequest := httptest.NewRequest("GET", "/api/v1/system/status", nil)
	apiRequest.Header.Set("Authorization", "Bearer "+plain)
	apiRequest.Header.Set("Origin", "https://unlisted.example")
	apiResponse := httptest.NewRecorder()
	server.ServeHTTP(apiResponse, apiRequest)
	if apiResponse.Code != 200 || apiResponse.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("pure Bearer request failed without a browser origin grant")
	}
	req(t, "GET", "auth/me", "", "", plain, 403)
	req(t, "GET", "system/status", "", "zhangwei", "kd_pat_invalid", 401)
	req(t, "POST", fmt.Sprintf("auth/my-tokens/%d/revoke", pat.ID), "", "limin", "", 204)
	req(t, "GET", "system/status", "", "", plain, 401)
	expires, expiring := newToken("auth/my-tokens", `{"name":"expiry"}`, "limin")
	if _, err = query.Exec(ctx, `UPDATE iam_api_tokens SET expires_at=now()-interval '1 second' WHERE id=$1`, expires.ID); err != nil {
		t.Fatal(err)
	}
	req(t, "GET", "system/status", "", "", expiring, 401)
	_, disabled := newToken("auth/my-tokens", `{"name":"disable user"}`, "limin")
	if _, err = query.Exec(ctx, `UPDATE iam_users SET status='disabled' WHERE username='limin'`); err != nil {
		t.Fatal(err)
	}
	req(t, "GET", "system/status", "", "", disabled, 401)
	w := req(t, "POST", "iam/service-accounts", `{"name":"ci","role_id":"viewer","scope_type":"global"}`, "zhangwei", "", 201)
	var account service.IAMServiceAccount
	if err = json.Unmarshal(w.Body.Bytes(), &account); err != nil {
		t.Fatal(err)
	}
	token, machine := newToken("iam/tokens", fmt.Sprintf(`{"name":"build","token_type":"service_account","owner_id":%d}`, account.ID), "zhangwei")
	req(t, "GET", "system/status", "", "", machine, 200)
	req(t, "PUT", fmt.Sprintf("iam/service-accounts/%d", account.ID), `{"name":"ci","role_id":"viewer","scope_type":"global","status":"disabled"}`, "zhangwei", "", 200)
	req(t, "GET", "system/status", "", "", machine, 401)
	var revoked, audited bool
	if err = query.QueryRow(ctx, `SELECT revoked_at IS NOT NULL, EXISTS(SELECT 1 FROM audit_logs WHERE action='iam.token.use' AND detail=token_prefix) FROM iam_api_tokens WHERE id=$1`, token.ID).Scan(&revoked, &audited); err != nil || !revoked || !audited {
		t.Fatal("missing revocation or token-prefixed audit", err)
	}
	req(t, "DELETE", fmt.Sprintf("iam/service-accounts/%d", account.ID), "", "zhangwei", "", 204)
	for _, kind := range []string{"ldap", "oidc"} {
		if _, err = svc.SaveIAMSource(ctx, 0, service.IAMSourceInput{Name: kind, SourceType: kind, Config: &service.IAMSourceConfig{URL: "https://example.test"}}); err != nil {
			t.Fatal(err)
		}
	}
	w = req(t, "GET", "auth/providers", "", "", "", 200)
	var providers service.LoginProviders
	if err = json.Unmarshal(w.Body.Bytes(), &providers); err != nil || !providers.LDAPEnabled || !providers.LocalEnabled || !providers.DemoEnabled || len(providers.OIDC) != 1 {
		t.Fatal("provider discovery missing enabled sources", err, w.Body)
	}
}
