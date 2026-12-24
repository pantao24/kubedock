package service

import (
	"context"
	"crypto/rand"
	"errors"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kubedock/kubedock/internal/db"
	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/ci"
	"github.com/kubedock/kubedock/internal/realtime"
	"golang.org/x/crypto/bcrypt"
)

func TestIAMCatalogMatchesAuthority(t *testing.T) {
	authority := map[string]PermissionDefinition{}
	for _, p := range PermissionCatalog() {
		authority[p.Code] = p
	}
	for _, domain := range IAMPermissionCatalog() {
		for _, resource := range domain.Resources {
			for _, a := range resource.Actions {
				p, ok := authority[a.Code]
				if !ok || a.Resource != resource.Resource || a.Code != a.Resource+":"+a.Action ||
					domain.Domain != p.Group || a.Name != p.Label || a.Description != p.Description ||
					a.SupportsApproval != p.SupportsApprove || a.RiskLevel == "" || a.HasExecutor != (a.ExecutorKind != "") {
					t.Fatalf("unexpected catalog action: %+v", a)
				}
				if a.HasExecutor != (a.Code == "resource:scale") {
					t.Fatalf("bad executor metadata: %+v", a)
				}
				delete(authority, a.Code)
			}
		}
	}
	if len(authority) != 0 {
		t.Fatalf("missing permissions: %v", authority)
	}
}

func TestIAMSyncPlanSourceIsolation(t *testing.T) {
	src := IAMIdentitySource{ID: 42, SourceType: "oa_sync", AutoDisableMissing: true}
	own, foreign := "own", "foreign"
	other := int64(7)
	users := []iamSyncUser{
		{IAMUser: IAMUser{ID: 1, Username: "before", SourceType: "oa_sync", ExternalID: &own, Status: "active"}, SourceID: &src.ID},
		{IAMUser: IAMUser{ID: 2, Username: "outside", SourceType: "oa_sync", ExternalID: &foreign, Status: "active"}, SourceID: &other},
	}
	d, err := planIAMSync(src, users, nil)
	if err != nil || len(d.Disabled) != 1 || d.Disabled[0].Before.Username != "before" || d.Disabled[0].After.Status != "disabled" {
		t.Fatalf("diff=%+v err=%v", d, err)
	}
	for _, record := range []IAMSyncRecord{
		{ExternalID: foreign, Username: "attempt"},
		{ExternalID: "new", Username: "outside"},
	} {
		if _, err = planIAMSync(src, users, []IAMSyncRecord{record}); !errors.Is(err, ErrIAMConflict) {
			t.Fatalf("source/username takeover: %v", err)
		}
	}
}

func TestIAMProbeAddressPolicy(t *testing.T) {
	for _, address := range []string{"127.0.0.1", "10.0.0.2", "169.254.169.254", "100.100.100.200",
		"::1", "::ffff:127.0.0.1", "fc00::1", "64:ff9b::a00:1", "2002:0a00:0001::1"} {
		if iamPublicIP(netip.MustParseAddr(address)) {
			t.Fatalf("allowed %s", address)
		}
	}
	if !iamPublicIP(netip.MustParseAddr("8.8.8.8")) {
		t.Fatal("public IPv4 rejected")
	}
	if _, err := fetchIAMHTTP(context.Background(), "http://127.0.0.1:12345", ""); !errors.Is(err, ErrIAMProbe) {
		t.Fatalf("probe error: %v", err)
	}
	if _, err := parseIAMRemoteRecords([]byte(`{"totalResults":10,"Resources":[]}`)); !errors.Is(err, ErrIAMSyncRecords) {
		t.Fatalf("accepted incomplete SCIM page: %v", err)
	}
}

func iamTestPostgres(t *testing.T) (context.Context, *db.PostgresStore) {
	t.Helper()
	dsn := os.Getenv("KUBEDOCK_TEST_DSN")
	if dsn == "" {
		t.Skip("set KUBEDOCK_TEST_DSN for isolated PostgreSQL IAM integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	base, err := db.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(base.Close)
	schema := "iam_test_" + strings.ToLower(rand.Text())
	if _, err = base.IAMQueries().Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := base.IAMQueries().Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	scoped, err := url.Parse(dsn)
	if err != nil || scoped.Scheme == "" {
		t.Fatalf("IAM integration requires a PostgreSQL URL")
	}
	query := scoped.Query()
	query.Set("search_path", schema)
	scoped.RawQuery = query.Encode()
	store, err := db.NewPostgresStore(ctx, scoped.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	return ctx, store
}

func TestIAMPostgresFreshInstallImportsSeed(t *testing.T) {
	ctx, store := iamTestPostgres(t)
	svc := NewKubeDockService(ci.NewMockRunner(), cd.NewMockDeployer(), realtime.NewHub())
	if err := svc.AttachStore(ctx, store, ""); err != nil {
		t.Fatal(err)
	}
	users, err := svc.ListIAMUsers(ctx)
	if err != nil || len(users) != len(svc.members) {
		t.Fatalf("fresh IAM users=%d legacy=%d err=%v", len(users), len(svc.members), err)
	}
}

func TestIAMPostgresMigrationSyncAndBindings(t *testing.T) {
	ctx, store := iamTestPostgres(t)
	t.Setenv("KUBEDOCK_DEMO_AUTH", "true")
	t.Setenv("KUBEDOCK_SECRET_KEY", "test-secret-key-longer-than-thirty-two")
	svc := NewKubeDockService(ci.NewMockRunner(), cd.NewMockDeployer(), realtime.NewHub())
	q := store.IAMQueries()
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("legacy-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = q.Exec(ctx, `CREATE TABLE local_users(username text PRIMARY KEY,password_hash text,role_code text)`); err != nil {
		t.Fatal(err)
	}
	if _, err = q.Exec(ctx, `INSERT INTO local_users VALUES('zhangwei',$1,'platform_admin'),('legacy_login',$1,'viewer')`, string(hash)); err != nil {
		t.Fatal(err)
	}
	svc.clusterGrants = []ClusterNamespaceGrant{{ID: 203, ClusterID: 12, Namespace: "demo", SubjectType: "member", SubjectID: "zhangwei", RoleCode: "developer"}}
	snapshot, err := svc.marshalStateLocked()
	if err != nil {
		t.Fatal(err)
	}
	// Stage an existing snapshot as it would appear before migration 000006.
	if _, err = q.Exec(ctx, "DROP TRIGGER iam_initial_snapshot ON kubedock_state"); err != nil {
		t.Fatal(err)
	}
	if err = store.SaveState(ctx, controlPlaneStateKey, snapshot); err != nil {
		t.Fatal(err)
	}
	if err = svc.AttachStore(ctx, store, ""); err != nil {
		t.Fatal(err)
	}
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	users, err := svc.ListIAMUsers(ctx)
	if err != nil || len(users) != len(svc.members)+1 {
		t.Fatalf("migrated users=%d legacy=%d err=%v", len(users), len(svc.members), err)
	}
	var admin IAMUser
	for _, u := range users {
		if u.Username == "zhangwei" {
			admin = u
		}
	}
	if admin.ID == 0 || admin.DisplayName == "zhangwei" || admin.TeamID == "" {
		t.Fatalf("legacy profiles did not merge: %+v", admin)
	}
	if _, _, ok := svc.Login("zhangwei", "incorrect"); ok {
		t.Fatal("legacy password hash was bypassed")
	}
	if _, token, ok := svc.Login("zhangwei", "legacy-password"); !ok {
		t.Fatal("merged local login failed")
	} else if _, ok := svc.Authenticate(token, ""); !ok {
		t.Fatal("merged local session failed")
	}
	old, err := svc.ListIAMBindings(ctx, IAMBindingFilter{ScopeType: "namespace", ScopeRef: "12/demo"})
	if err != nil || len(old) != 1 || old[0].RoleID != "developer" {
		t.Fatalf("legacy grants: %v %v", old, err)
	}
	if err = svc.DeleteIAMBinding(ctx, old[0].ID); err != nil {
		t.Fatal(err)
	}
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	old, err = svc.ListIAMBindings(ctx, IAMBindingFilter{ScopeType: "namespace", ScopeRef: "12/demo"})
	if err != nil || len(old) != 0 {
		t.Fatalf("deleted grant reimported: %v %v", old, err)
	}

	user, err := svc.SaveIAMUser(ctx, "", "zhangwei", IAMUserInput{Username: "fresh", Password: "test-password-123", TeamID: &admin.TeamID, RoleIDs: []string{"viewer", "viewer"}})
	if err != nil {
		t.Fatal(err)
	}
	_, localToken, localOK := svc.Login("fresh", "test-password-123")
	if !localOK {
		t.Fatal("new local login failed")
	} else if _, ok := svc.Authenticate(localToken, ""); !ok {
		t.Fatal("new local session failed")
	}
	if _, err = svc.CreateIAMBinding(ctx, IAMBinding{SubjectType: "team", SubjectID: user.TeamID, RoleID: "developer", ScopeType: "global"}, "zhangwei"); err != nil {
		t.Fatal(err)
	}
	id := strconv.FormatInt(user.ID, 10)
	future := time.Now().Add(time.Hour)
	expiring, err := svc.CreateIAMBinding(ctx, IAMBinding{SubjectType: "user", SubjectID: id, RoleID: "platform_admin", ScopeType: "global", ExpiresAt: &future}, "zhangwei")
	if err != nil {
		t.Fatal(err)
	}
	actor, ok := svc.Authenticate(localToken, "")
	if !ok || !svc.CanManageIAM(ctx, actor) {
		t.Fatal("explicit global IAM administrator binding was ignored")
	}
	if _, err = q.Exec(ctx, "UPDATE iam_bindings SET expires_at=now()-interval '1 second' WHERE id=$1", expiring.ID); err != nil {
		t.Fatal(err)
	}
	if svc.CanManageIAM(ctx, actor) {
		t.Fatal("expired administrator binding was accepted")
	}
	bindings, err := svc.ListIAMBindings(ctx, IAMBindingFilter{SubjectID: id})
	if err != nil || len(bindings) != 1 || bindings[0].RoleID != "viewer" {
		t.Fatalf("TTL filter: %v %v", bindings, err)
	}
	scopes, err := svc.IAMEffectivePermissions(ctx, user.Username)
	if err != nil || len(scopes) != 1 {
		t.Fatalf("effective scopes=%v err=%v", scopes, err)
	}
	for _, p := range scopes[0].Permissions {
		switch p.Code {
		case "resource:read":
			if p.NonProd != Allow || p.Prod != Allow || len(p.Bindings) != 2 {
				t.Fatalf("merged role sources: %+v", p)
			}
		case "resource:scale":
			if p.NonProd != Allow || p.Prod != Approve || len(p.Bindings) != 1 {
				t.Fatalf("merged role states: %+v", p)
			}
		case "role:define":
			if p.NonProd != Deny || p.Prod != Deny {
				t.Fatalf("expired role applied: %+v", p)
			}
		}
	}

	source, err := svc.SaveIAMSource(ctx, 0, IAMSourceInput{Name: "OA", SourceType: "oa_sync", AutoDisableMissing: true,
		Config: &IAMSourceConfig{URL: "https://example.org/scim/Users", Token: "upstream-secret"}})
	if err != nil || !source.Configured {
		t.Fatalf("source=%+v err=%v", source, err)
	}
	var ciphertext string
	if err = q.QueryRow(ctx, "SELECT config_encrypted FROM iam_identity_sources WHERE id=$1", source.ID).Scan(&ciphertext); err != nil {
		t.Fatal(err)
	}
	cfg, err := svc.openIAMConfig(ciphertext)
	if err != nil || cfg.Token != "upstream-secret" || strings.Contains(ciphertext, cfg.Token) {
		t.Fatalf("credential did not encrypt/decrypt: %v", err)
	}
	records := []IAMSyncRecord{{ExternalID: "one", Username: "external_one"}, {ExternalID: "two", Username: "external_two"}}
	sync := func(dry bool) IAMSyncDiff {
		t.Helper()
		diff, err := svc.SyncIAMSource(ctx, source.ID, IAMSyncInput{DryRun: dry, MockRecords: &records}, "zhangwei")
		if err != nil {
			t.Fatal(err)
		}
		return diff
	}
	if d := sync(true); len(d.Added) != 2 {
		t.Fatalf("preview: %+v", d)
	}
	logs, err := svc.ListIAMSyncLogs(ctx, source.ID)
	if err != nil || len(logs) != 0 {
		t.Fatalf("dry run wrote logs: %v %v", logs, err)
	}
	if d := sync(false); len(d.Added) != 2 {
		t.Fatalf("apply: %+v", d)
	}
	if d := sync(false); len(d.Added)+len(d.Updated)+len(d.Disabled) != 0 {
		t.Fatalf("not idempotent: %+v", d)
	}
	var externalID int64
	if err = q.QueryRow(ctx, "SELECT id FROM iam_users WHERE username='external_two'").Scan(&externalID); err != nil {
		t.Fatal(err)
	}
	// Represent an existing external login cookie issued by a session issuer.
	tokenID := "external-session"
	until := time.Now().Add(time.Hour)
	token := svc.auth.sign(tokenID)
	sessionKey := sessionHash(token)
	if err = store.SaveSession(ctx, sessionKey, -externalID, "external_two", string(RoleViewer), until); err != nil {
		t.Fatal(err)
	}
	svc.auth.sessions[sessionKey] = session{memberID: -externalID, username: "external_two", expires: until}
	if _, ok := svc.Authenticate(token, ""); !ok {
		t.Fatal("external session failed before sync")
	}
	records = []IAMSyncRecord{{ExternalID: "one", Username: "external_one", Email: "updated@example.org"}, {ExternalID: "two", Username: "external_two", Status: "departed"}}
	if d := sync(true); len(d.Updated) != 1 || len(d.Disabled) != 1 || d.Disabled[0].After.Status != "departed" {
		t.Fatalf("departure preview: %+v", d)
	}
	if _, ok := svc.Authenticate(token, ""); !ok {
		t.Fatal("dry run revoked session")
	}
	if d := sync(false); len(d.Updated) != 1 || len(d.Disabled) != 1 {
		t.Fatalf("departure apply: %+v", d)
	}
	if _, ok := svc.Authenticate(token, ""); ok {
		t.Fatal("departed session still authenticates")
	}
	var pending int
	if err = q.QueryRow(ctx, "SELECT count(*) FROM auth_sessions WHERE iam_user_id=$1", externalID).Scan(&pending); err != nil || pending != 0 {
		t.Fatalf("session rows=%d err=%v", pending, err)
	}
	logs, err = svc.ListIAMSyncLogs(ctx, source.ID)
	if err != nil || len(logs) != 3 || logs[0].DisabledCount != 1 || logs[0].UpdatedCount != 1 {
		t.Fatalf("logs=%+v err=%v", logs, err)
	}
	disabled := "disabled"
	if _, err = svc.SaveIAMUser(ctx, user.Username, "zhangwei", IAMUserInput{Status: &disabled}); err != nil {
		t.Fatal(err)
	}
	if _, ok := svc.Authenticate(localToken, ""); ok {
		t.Fatal("disabled local session still authenticates")
	}
	if _, _, ok := svc.Login(user.Username, "test-password-123"); ok {
		t.Fatal("disabled local login accepted")
	}
	if _, err = svc.SaveIAMUser(ctx, "external_one", "zhangwei", IAMUserInput{Email: &records[0].Email}); !errors.Is(err, ErrIAMInvalid) {
		t.Fatalf("external email overwrite: %v", err)
	}
}

func TestLDAPEndpointURLAndSealValidation(t *testing.T) {
	cases := []struct {
		name string
		cfg  IAMSourceConfig
		want string
	}{
		{
			name: "explicit url takes precedence",
			cfg:  IAMSourceConfig{URL: "ldaps://ad.example.com:636", Host: "ignored.local", Port: "389"},
			want: "ldaps://ad.example.com:636",
		},
		{
			name: "derives ldaps default port",
			cfg:  IAMSourceConfig{Host: "ad.example.com", UseTLS: true},
			want: "ldaps://ad.example.com:636",
		},
		{
			name: "derives ldap custom port",
			cfg:  IAMSourceConfig{Host: "ldap.internal", Port: "1389", UseTLS: false},
			want: "ldap://ldap.internal:1389",
		},
		{
			name: "empty config returns empty",
			cfg:  IAMSourceConfig{},
			want: "",
		},
	}
	for _, tc := range cases {
		if got := ldapEndpointURL(tc.cfg); got != tc.want {
			t.Fatalf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}

	t.Setenv("KUBEDOCK_SECRET_KEY", "")
	svc := NewKubeDockService(ci.NewMockRunner(), cd.NewMockDeployer(), realtime.NewHub())
	if _, err := svc.sealIAMConfig(&IAMSourceConfig{Password: "secret"}); !errors.Is(err, ErrIAMInvalid) {
		t.Fatalf("expected ErrIAMInvalid without secret key, got %v", err)
	}
}
