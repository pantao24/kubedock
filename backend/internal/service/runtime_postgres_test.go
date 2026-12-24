package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/kubedock/kubedock/internal/db"
	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/dag"
	"k8s.io/client-go/kubernetes/fake"
)

func TestPostgresRuntimeRestart(t *testing.T) {
	dsn := os.Getenv("KUBEDOCK_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set KUBEDOCK_TEST_POSTGRES_DSN to exercise PostgreSQL")
	}
	t.Setenv("KUBEDOCK_DEMO_AUTH", "true")
	t.Setenv("KUBEDOCK_SECRET_KEY", "test-only-runtime-key-at-least-32-bytes")
	ctx := t.Context()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal("connect test database")
	}
	defer conn.Close(ctx)
	schema := fmt.Sprintf("kubedock_runtime_test_%d", time.Now().UnixNano())
	if _, err = conn.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer conn.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal("invalid test DSN")
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	open := func() *db.PostgresStore {
		store, err := db.NewPostgresStore(ctx, u.String())
		if err != nil {
			t.Fatal(err)
		}
		return store
	}
	store := open()
	defer store.Close()
	s := newTestService()
	if err = s.AttachStore(ctx, store, ""); err != nil {
		t.Fatal(err)
	}
	const token = "unmasked-private-test-token"
	credential, err := s.AddGitCredential("test", "github", "https://github.com", "octocat", token)
	if err != nil {
		t.Fatal(err)
	}
	_, cookie, ok := s.Login("zhangwei", "")
	if !ok {
		t.Fatal("login failed")
	}
	var storedHash string
	if err = conn.QueryRow(ctx, "SELECT token_hash FROM "+schema+".auth_sessions").Scan(&storedHash); err != nil || storedHash != sessionHash(cookie) || storedHash == cookie {
		t.Fatal("session hash missing", err)
	}
	if _, err = s.UpdateAppPipeline("order-api", []dag.StepDef{{Key: "test", Name: "Test", Type: dag.StepTypeContainer}}); err != nil {
		t.Fatal(err)
	}
	completed, err := s.TriggerRun("order-api", "main", "", "zhangwei")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for completed.Status == "running" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		completed, err = s.GetRun(completed.ID)
		if err != nil {
			t.Fatal(err)
		}
	}
	if completed.Status != "succeeded" {
		t.Fatalf("unexpected execution status %q", completed.Status)
	}
	now := time.Now()
	run := &PipelineRun{ID: 501, AppCode: "order-api", Status: "running", CreatedAt: now, Steps: []dag.StepState{{Key: "build", Status: dag.StatusRunning}}}
	if err = saveRun(ctx, store, run); err != nil {
		t.Fatal(err)
	}
	for seq := 1; seq <= 2; seq++ {
		if err = store.AppendStepLog(ctx, db.RuntimeLog{RunID: run.ID, StepKey: "build", Seq: seq, Level: "info", Message: "build log", CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	client := fake.NewSimpleClientset()
	deployer := cd.NewK8sDeployerFromClient(client, time.Second, true)
	s.AttachK8sDeployer(deployer, "fake", 1)
	canary, err := s.DeployLiveToK8s(ctx, "order-api", "dev", "shop:v2", "zhangwei", cd.StrategyCanary)
	if err != nil || canary.Release.CanaryState != canaryWaiting {
		t.Fatalf("expected paused canary: %+v %v", canary, err)
	}
	raw, found, err := store.LoadState(ctx, controlPlaneStateKey)
	if err != nil || !found || bytes.Contains(raw, []byte(token)) || !bytes.Contains(raw, []byte("encrypted_secrets")) {
		t.Fatal("expected encrypted snapshot", err)
	}
	store.Close()
	restartedStore := open()
	defer restartedStore.Close()
	restarted := newTestService()
	if err = restarted.AttachStore(ctx, restartedStore, ""); err != nil {
		t.Fatal(err)
	}
	history, err := restarted.GetRun(completed.ID)
	if err != nil || history.Status != "succeeded" || history.Steps[0].Status != dag.StatusSucceeded {
		t.Fatal("completed execution did not survive restart", err)
	}
	actualLogs, err := restarted.GetStepLogs(completed.ID, "test")
	if err != nil || len(actualLogs) == 0 {
		t.Fatal("pipeline log append did not survive restart", err)
	}
	recovered, err := restarted.GetRun(run.ID)
	if err != nil || recovered.Status != "failed" || recovered.Error != "控制面重启中断" ||
		recovered.FinishedAt == nil || recovered.Steps[0].Status != dag.StatusFailed || restarted.nextRunID <= run.ID {
		t.Fatalf("incorrectly reconciled run: %+v, %v", recovered, err)
	}
	var step dag.StepState
	var stepJSON []byte
	if err = conn.QueryRow(ctx, "SELECT payload FROM "+schema+".pipeline_steps WHERE run_id=$1 AND step_key='build'", run.ID).Scan(&stepJSON); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(stepJSON, &step); err != nil || step.Status != dag.StatusFailed {
		t.Fatal("step reconciliation was not persisted", err)
	}
	logs, err := restarted.GetStepLogs(run.ID, "build")
	if err != nil || len(logs) != 2 || logs[1].Seq != 2 || logs[0].Message != "build log" {
		t.Fatal("incomplete step logs", err)
	}
	if _, ok = restarted.Authenticate(cookie, ""); !ok {
		t.Fatal("session did not survive restart")
	}
	restarted.Logout(cookie)
	if _, ok = restarted.Authenticate(cookie, ""); ok {
		t.Fatal("session survived logout")
	}
	apiJSON, err := json.Marshal(restarted.ListGitCredentials())
	if err != nil || bytes.Contains(apiJSON, []byte(token)) || !bytes.Contains(apiJSON, []byte("token_masked")) {
		t.Fatal("credential response is not masked", err)
	}
	auth, err := restarted.gitAuthLocked(credential.ID, "https://github.com/project/private.git")
	if err != nil || auth.Token != token {
		t.Fatal("private credential did not survive restart", err)
	}
	if _, err = restarted.gitAuthLocked(credential.ID, "https://other.example/project/private.git"); err == nil {
		t.Fatal("allowed credential reuse on another host")
	}
	staleStore := open()
	defer staleStore.Close()
	if _, _, err = staleStore.LoadState(ctx, controlPlaneStateKey); err != nil {
		t.Fatal(err)
	}
	var before, after int64
	query := "SELECT version FROM " + schema + ".kubedock_state WHERE key=$1"
	if err = conn.QueryRow(ctx, query, controlPlaneStateKey).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if err = restarted.DeleteGitCredential(credential.ID); err != nil {
		t.Fatal(err)
	}
	if err = conn.QueryRow(ctx, query, controlPlaneStateKey).Scan(&after); err != nil || after != before+1 {
		t.Fatal("snapshot version did not increment", err)
	}
	if err = staleStore.SaveState(ctx, controlPlaneStateKey, raw); !errors.Is(err, db.ErrStateConflict) {
		t.Fatal("stale write was not rejected", err)
	}
	lastStore := open()
	defer lastStore.Close()
	last := newTestService()
	if err = last.AttachStore(ctx, lastStore, ""); err != nil {
		t.Fatal(err)
	}
	if _, ok = last.Authenticate(cookie, ""); ok {
		t.Fatal("logout did not survive restart")
	}
	if _, err = last.gitAuthLocked(credential.ID, "https://github.com/project/private.git"); err == nil {
		t.Fatal("deleted credential returned after restart")
	}
	last.AttachK8sDeployer(deployer, "fake", 1)
	restoredCanary, err := last.GetRelease(canary.Release.ID)
	if err != nil || restoredCanary.CanaryState != canaryWaiting || restoredCanary.CanaryWeight != 10 {
		t.Fatalf("canary observation did not survive restart: %+v %v", restoredCanary, err)
	}
	final, err := last.ControlCanary(canary.Release.ID, "zhangwei", false, CanaryControl{Full: true})
	if err != nil || final.CanaryState != "succeeded" || final.CanaryWeight != 100 {
		t.Fatalf("could not promote restored canary: %+v %v", final, err)
	}
	finalStore := open()
	defer finalStore.Close()
	finalService := newTestService()
	if err = finalService.AttachStore(ctx, finalStore, ""); err != nil {
		t.Fatal(err)
	}
	env := findEnv(finalService.apps["order-api"], "dev")
	if env.CurrentImage != "shop:v2" || env.CurrentReleaseID != final.ID {
		t.Fatalf("stable release did not survive restart: %+v", env)
	}

}
