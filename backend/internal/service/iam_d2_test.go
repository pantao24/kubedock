package service

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/kubedock/kubedock/internal/db"
)

func d2Postgres(t *testing.T) (*KubeDockService, *db.PostgresStore) {
	t.Helper()
	dsn := os.Getenv("KUBEDOCK_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set KUBEDOCK_TEST_POSTGRES_DSN")
	}
	t.Setenv("KUBEDOCK_SECRET_KEY", "d2-test-encryption-key-with-32-bytes")
	ctx := t.Context()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("d2_service_%d", time.Now().UnixNano())
	if _, err = conn.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		_ = conn.Close(context.Background())
	})
	u, _ := url.Parse(dsn)
	query := u.Query()
	query.Set("search_path", schema)
	u.RawQuery = query.Encode()
	store, err := db.NewPostgresStore(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	s := newTestService()
	if err = s.AttachStore(ctx, store, ""); err != nil {
		t.Fatal(err)
	}
	return s, store
}

func TestD2LDAPBindAndScheduledOffboarding(t *testing.T) {
	s, store := d2Postgres(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_ = conn.SetDeadline(time.Now().Add(time.Second))
			var packet [512]byte
			n, _ := conn.Read(packet[:])
			result := byte(49)
			if strings.Contains(string(packet[:n]), "uid=alice,ou=users") && strings.HasSuffix(string(packet[:n]), "correct") {
				result = 0
			}
			_, _ = conn.Write([]byte{0x30, 0x0c, 2, 1, 1, 0x61, 7, 0x0a, 1, result, 4, 0, 4, 0})
			_ = conn.Close()
		}
	}()
	s.auth.providers.ldapDial = (&net.Dialer{}).DialContext
	src, err := s.SaveIAMSource(t.Context(), 0, IAMSourceInput{Name: "directory", SourceType: "ldap", SyncCron: "@every 1m", AutoDisableMissing: true, Config: &IAMSourceConfig{
		URL: "ldap://" + listener.Addr().String(), UserDNTemplate: "uid=%s,ou=users",
	}})
	if err != nil {
		t.Fatal(err)
	}
	// Direct LDAP credentials are required even when demo auth is enabled.
	if _, _, err = s.LoginContext(t.Context(), "alice", "wrong"); err == nil {
		t.Fatal("wrong password accepted")
	}
	actor, cookie, err := s.LoginContext(t.Context(), "alice", "correct")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Authenticate(cookie, ""); !ok {
		t.Fatal("LDAP session not accepted")
	}
	api, plain, err := s.CreateIAMToken(t.Context(), actor, true, IAMToken{Name: "build"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := s.ResolveSession(t.Context(), "", "", plain); !ok {
		t.Fatal("PAT not accepted")
	}
	var runs int
	s.runScheduledIAMSync(t.Context(), time.Now().Add(2*time.Minute), func(ctx context.Context, due IAMIdentitySource) error {
		runs++
		if due.ID != src.ID {
			t.Fatalf("unexpected source %d", due.ID)
		}
		records := []IAMSyncRecord{}
		_, err := s.SyncIAMSource(ctx, due.ID, IAMSyncInput{MockRecords: &records, scheduled: &due}, "system:iam-sync")
		if err != nil {
			t.Fatal(err)
		}
		return err
	})
	if runs != 1 {
		t.Fatalf("expected one scheduled run, got %d", runs)
	}
	if _, ok := s.Authenticate(cookie, ""); ok {
		t.Fatal("offboarded session still active")
	}
	if _, _, ok := s.ResolveSession(t.Context(), "", "", plain); ok {
		t.Fatal("offboarded PAT still active")
	}
	var revoked bool
	if err = store.IAMQueries().QueryRow(t.Context(), `SELECT revoked_at IS NOT NULL FROM iam_api_tokens WHERE id=$1`, api.ID).Scan(&revoked); err != nil || !revoked {
		t.Fatal("PAT was not revoked", err)
	}
}

func TestD2OIDCCodeFlow(t *testing.T) {
	s, _ := d2Postgres(t)
	var issuer, challenge string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(oidcMetadata{Issuer: issuer, Authorization: issuer + "/authorize", Token: issuer + "/token", UserInfo: issuer + "/userinfo"})
		case "/token":
			sum := sha256.Sum256([]byte(r.FormValue("code_verifier")))
			if r.Method != "POST" || r.FormValue("code") != "one-use" || r.FormValue("client_secret") != "client-secret" || base64.RawURLEncoding.EncodeToString(sum[:]) != challenge {
				http.Error(w, "bad exchange", 400)
				return
			}
			claims, _ := json.Marshal(map[string]any{"iss": issuer, "sub": "staff-42", "aud": "kubedock", "iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix()})
			_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "oauth-access", "token_type": "Bearer", "id_token": "e30." + base64.RawURLEncoding.EncodeToString(claims) + ".signature"})
		case "/userinfo":
			if r.Header.Get("Authorization") != "Bearer oauth-access" {
				http.Error(w, "wrong token", 401)
				return
			}
			_, _ = fmt.Fprint(w, `{"sub":"staff-42","name":"OIDC User","email":"oidc@example.test"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	issuer = server.URL
	s.auth.providers.transport = server.Client().Transport
	src, err := s.SaveIAMSource(t.Context(), 0, IAMSourceInput{Name: "SSO", SourceType: "oidc", Config: &IAMSourceConfig{
		IssuerURL: issuer, ClientID: "kubedock", ClientSecret: "client-secret", RedirectURI: "https://kubedock.example.test/api/v1/auth/oidc/1/callback",
	}})
	if err != nil {
		t.Fatal(err)
	}
	location, binding, err := s.BeginOIDC(t.Context(), src.ID)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(location)
	challenge = u.Query().Get("code_challenge")
	state := u.Query().Get("state")
	if challenge == "" || state == "" || u.Query().Get("code_challenge_method") != "S256" {
		t.Fatal("missing PKCE or state")
	}
	if _, _, err = s.CompleteOIDC(t.Context(), src.ID, state, "wrong", "one-use"); err == nil {
		t.Fatal("state was not browser-bound")
	}
	actor, cookie, err := s.CompleteOIDC(t.Context(), src.ID, state, binding, "one-use")
	if err != nil {
		t.Fatal(err)
	}
	if m, ok := s.Authenticate(cookie, ""); !ok || m.Username != actor.Username || m.DisplayName != "OIDC User" {
		t.Fatal("JIT session not usable")
	}
	if _, _, err = s.CompleteOIDC(t.Context(), src.ID, state, binding, "one-use"); err == nil {
		t.Fatal("state replay succeeded")
	}
}
