package db

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

const defaultTestDSN = "postgres://kubedock:kubedock_dev_password@localhost:5432/kubedock?sslmode=disable"

func TestEmbeddedMigrations(t *testing.T) {
	t.Parallel()

	raw, err := migrationsFS.ReadFile(governanceStateMigrationPath)
	if err != nil {
		t.Fatalf("failed to read embedded migration %s: %v", governanceStateMigrationPath, err)
	}
	sqlText := strings.TrimSpace(string(raw))
	if sqlText == "" {
		t.Fatalf("embedded migration %s is empty", governanceStateMigrationPath)
	}

	requiredSnippets := []string{
		"CREATE TABLE IF NOT EXISTS kubedock_state",
		"key        TEXT PRIMARY KEY",
		"payload    JSONB NOT NULL",
		"CREATE TABLE IF NOT EXISTS audit_logs",
		"CREATE INDEX IF NOT EXISTS idx_audit_logs_created_at_desc",
		"CREATE TABLE IF NOT EXISTS release_snapshots",
		"CREATE INDEX IF NOT EXISTS idx_release_snapshots_app_code_created_at_desc",
	}
	for _, snippet := range requiredSnippets {
		if !strings.Contains(sqlText, snippet) {
			t.Errorf("migration %s missing expected snippet %q", governanceStateMigrationPath, snippet)
		}
	}

	entries, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		t.Fatalf("failed to read embedded migrations dir: %v", err)
	}
	if len(entries) < 2 {
		t.Fatalf("expected at least 2 embedded migration files, got %d", len(entries))
	}
}

func TestSanitizeDSN(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		in        string
		forbidden string
		wantPart  string
	}{
		{
			name: "query password", in: "postgres://user@db/one?password=first%20secret&password=secondsecret&sslmode=require", forbidden: "secret", wantPart: "password=REDACTED",
		},
		{name: "quoted password", in: `host=db password='secret with spaces' user=alice`, forbidden: "spaces", wantPart: "password=REDACTED user=alice"},
		{name: "escaped quotes", in: `password = 'foo\' bar quux' dbname=db`, forbidden: "quux", wantPart: "password=REDACTED"},
		{name: "double quotes", in: `password="foo bar"`, forbidden: "bar", wantPart: "password=REDACTED"},
		{name: "url format redacts password",
			in:        "postgres://kubedock:super_secret_pw@localhost:5432/kubedock?sslmode=disable",
			forbidden: "super_secret_pw",
			wantPart:  "REDACTED",
		},
		{
			name:      "kv format redacts password",
			in:        "host=localhost port=5432 user=kubedock password=super_secret_pw dbname=kubedock",
			forbidden: "super_secret_pw",
			wantPart:  "password=REDACTED",
		},
		{
			name:      "url without password preserved",
			in:        "postgres://kubedock@localhost:5432/kubedock?sslmode=disable",
			forbidden: "REDACTED",
			wantPart:  "localhost:5432/kubedock",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := SanitizeDSN(tc.in)
			if tc.forbidden != "" && strings.Contains(got, tc.forbidden) {
				t.Errorf("SanitizeDSN(%q) leaked %q: got %q", tc.in, tc.forbidden, got)
			}
			if !strings.Contains(got, tc.wantPart) {
				t.Errorf("SanitizeDSN(%q) = %q, expected to contain %q", tc.in, got, tc.wantPart)
			}
		})
	}
}

func TestPostgresStoreIntegration(t *testing.T) {
	dsn := os.Getenv("KUBEDOCK_TEST_DSN")
	if strings.TrimSpace(dsn) == "" {
		dsn = defaultTestDSN
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	store, err := NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Skip("postgres not available")
	}
	defer store.Close()

	if err := store.Ping(ctx); err != nil {
		t.Fatalf("Ping failed: %v", err)
	}

	// Verify Migrate is idempotent when executed multiple times.
	if err := store.Migrate(ctx); err != nil {
		t.Fatalf("first Migrate failed: %v", err)
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatalf("second Migrate (idempotency check) failed: %v", err)
	}

	// 1. SaveState / LoadState round-trip
	testKey := fmt.Sprintf("test_state_%d", time.Now().UnixNano())
	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cleanCancel()
		_, _ = store.pool.Exec(cleanCtx, `DELETE FROM kubedock_state WHERE key = $1`, testKey)
	})

	if _, found, err := store.LoadState(ctx, testKey); err != nil {
		t.Fatalf("LoadState (missing) returned error: %v", err)
	} else if found {
		t.Fatalf("expected missing key %q not to be found", testKey)
	}

	type sampleState struct {
		Version int      `json:"version"`
		Apps    []string `json:"apps"`
	}
	initialBytes, err := json.Marshal(sampleState{Version: 1, Apps: []string{"order-service", "pay-gateway"}})
	if err != nil {
		t.Fatalf("marshal initial state: %v", err)
	}
	if err := store.SaveState(ctx, testKey, initialBytes); err != nil {
		t.Fatalf("SaveState initial failed: %v", err)
	}

	loaded, found, err := store.LoadState(ctx, testKey)
	if err != nil {
		t.Fatalf("LoadState initial failed: %v", err)
	}
	if !found {
		t.Fatalf("expected key %q to be found", testKey)
	}
	var gotState sampleState
	if err := json.Unmarshal(loaded, &gotState); err != nil {
		t.Fatalf("unmarshal loaded state: %v", err)
	}
	if gotState.Version != 1 || len(gotState.Apps) != 2 {
		t.Fatalf("unexpected loaded state: %+v", gotState)
	}

	// Update existing state key atomically.
	updatedBytes, err := json.Marshal(sampleState{Version: 2, Apps: []string{"order-service", "pay-gateway", "mall-web"}})
	if err != nil {
		t.Fatalf("marshal updated state: %v", err)
	}
	if err := store.SaveState(ctx, testKey, updatedBytes); err != nil {
		t.Fatalf("SaveState update failed: %v", err)
	}
	loaded, found, err = store.LoadState(ctx, testKey)
	if err != nil || !found {
		t.Fatalf("LoadState update failed: found=%v err=%v", found, err)
	}
	if err := json.Unmarshal(loaded, &gotState); err != nil {
		t.Fatalf("unmarshal updated state: %v", err)
	}
	if gotState.Version != 2 || len(gotState.Apps) != 3 {
		t.Fatalf("unexpected updated state: %+v", gotState)
	}

	// 2. AppendAuditLog / ListAuditLogs
	uniqueResource := fmt.Sprintf("app:test-%d", time.Now().UnixNano())
	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cleanCancel()
		_, _ = store.pool.Exec(cleanCtx, `DELETE FROM audit_logs WHERE resource = $1`, uniqueResource)
	})

	t1 := time.Now().UTC().Add(-2 * time.Second).Truncate(time.Microsecond)
	t2 := time.Now().UTC().Add(-1 * time.Second).Truncate(time.Microsecond)
	if err := store.AppendAuditLog(ctx, AuditLogRow{
		Actor:     "alice",
		Role:      "app_owner",
		Action:    "release.create",
		Resource:  uniqueResource,
		Status:    "allowed",
		Detail:    "first release triggered",
		CreatedAt: t1,
	}); err != nil {
		t.Fatalf("AppendAuditLog 1 failed: %v", err)
	}
	if err := store.AppendAuditLog(ctx, AuditLogRow{
		Actor:     "bob",
		Role:      "platform_admin",
		Action:    "release.rollback",
		Resource:  uniqueResource,
		Status:    "allowed",
		Detail:    "rollback completed",
		CreatedAt: t2,
	}); err != nil {
		t.Fatalf("AppendAuditLog 2 failed: %v", err)
	}

	logs, err := store.ListAuditLogs(ctx, 50)
	if err != nil {
		t.Fatalf("ListAuditLogs failed: %v", err)
	}
	var matched []AuditLogRow
	for _, l := range logs {
		if l.Resource == uniqueResource {
			matched = append(matched, l)
		}
	}
	if len(matched) != 2 {
		t.Fatalf("expected 2 audit logs for %q, got %d", uniqueResource, len(matched))
	}
	if matched[0].Actor != "bob" || matched[1].Actor != "alice" {
		t.Fatalf("expected newest-first order (bob then alice), got %q then %q", matched[0].Actor, matched[1].Actor)
	}

	// 3. UpsertReleaseSnapshot (insert + update)
	snapshotID := time.Now().UnixNano()
	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cleanCancel()
		_, _ = store.pool.Exec(cleanCtx, `DELETE FROM release_snapshots WHERE id = $1`, snapshotID)
	})

	snap := ReleaseSnapshotRow{
		ID:            snapshotID,
		AppCode:       "order-service",
		Environment:   "prod",
		Strategy:      "blue_green",
		Action:        "deploy",
		Image:         "registry.example.com/order-service:v1.2.3",
		PreviousImage: "registry.example.com/order-service:v1.2.2",
		ActiveColor:   "blue",
		Status:        "running",
		RenderedYAML:  "apiVersion: apps/v1\nkind: Deployment\n",
		CreatedAt:     time.Now().UTC().Truncate(time.Microsecond),
	}
	if err := store.UpsertReleaseSnapshot(ctx, snap); err != nil {
		t.Fatalf("UpsertReleaseSnapshot insert failed: %v", err)
	}

	snap.Status = "succeeded"
	snap.ActiveColor = "green"
	if err := store.UpsertReleaseSnapshot(ctx, snap); err != nil {
		t.Fatalf("UpsertReleaseSnapshot update failed: %v", err)
	}

	var gotStatus, gotColor string
	err = store.pool.QueryRow(ctx, `SELECT status, active_color FROM release_snapshots WHERE id = $1`, snapshotID).
		Scan(&gotStatus, &gotColor)
	if err != nil {
		t.Fatalf("verify release_snapshots row failed: %v", err)
	}
	if gotStatus != "succeeded" || gotColor != "green" {
		t.Fatalf("unexpected release_snapshots row: status=%q active_color=%q", gotStatus, gotColor)
	}
}

func TestPostgresChangeRequestTransactions(t *testing.T) {
	dsn := os.Getenv("KUBEDOCK_TEST_DSN")
	if dsn == "" {
		dsn = defaultTestDSN
	}
	ctx, stop := context.WithTimeout(t.Context(), 8*time.Second)
	defer stop()
	store, err := NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Skip("postgres not available")
	}
	defer store.Close()
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	id, err := store.CreateChange(ctx, []byte(`{"status":"pending"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer store.pool.Exec(ctx, "DELETE FROM change_requests WHERE id=$1", id)
	vote := func(status string) error {
		return store.MutateChange(ctx, id, 1, []byte(`{"decision":"approve"}`), func(raw []byte) (string, []byte, error) {
			return status, []byte(fmt.Sprintf(`{"status":%q}`, status)), nil
		})
	}
	if err = vote("executing"); err != nil {
		t.Fatal(err)
	}
	if err = vote("rejected"); err == nil {
		t.Fatal("duplicate vote committed")
	}
	rows, err := store.ListChanges(ctx, "executing")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range rows {
		if row.ID == id && strings.Contains(string(row.Data), "executing") {
			found = true
		}
	}
	if !found {
		t.Fatal("duplicate changed state")
	}
	keys := []string{fmt.Sprintf("change-test:%d", id)}
	unlock, err := store.TryWriteLocks(keys)
	if err != nil {
		t.Fatal(err)
	}
	if release, e := store.TryWriteLocks(keys); e == nil {
		release()
		unlock()
		t.Fatal("concurrent write lock")
	}
	unlock()
	release, e := store.TryWriteLocks(keys)
	if e != nil {
		t.Fatal(e)
	}
	release()
}
