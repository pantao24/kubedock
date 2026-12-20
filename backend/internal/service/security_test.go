package service

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/dag"
	"github.com/kubedock/kubedock/internal/provider/gitwebhook"
)

func TestProjectBoundaries(t *testing.T) {
	s := newTestService()
	for _, actor := range []string{"", "unknown", "auditor", "xiaoming", "chenhao"} {
		if _, err := s.UpdateAppOwnership(actor, "order-api", "", nil, "陈浩", ""); err == nil {
			t.Fatalf("%q changed owners", actor)
		}
		if _, err := s.RotateAppWebhookSecret("order-api", actor); err == nil {
			t.Fatalf("%q rotated key", actor)
		}
		if actor != "xiaoming" {
			if _, err := s.UpdateEnvironmentConfig("order-api", "dev", UpdateEnvConfigRequest{}, actor); err == nil {
				t.Fatalf("%q updated dev", actor)
			}
		}
	}
	if _, err := s.HandoverMemberApps("limin", "陈浩", "李敏"); err == nil {
		t.Fatal("cross-team handover")
	}
	if _, err := s.UpdateEnvironmentConfig("order-api", "prod", UpdateEnvConfigRequest{RequireApprove: true}, "xiaoming"); err == nil {
		t.Fatal("developer prod")
	}
	for _, req := range []UpdateEnvConfigRequest{{Namespace: "other"}, {RequireApprove: true}, {Cluster: "prod"}} {
		if _, err := s.UpdateEnvironmentConfig("order-api", "dev", req, "limin"); err == nil {
			t.Fatal("changed protected field")
		}
	}
	if _, err := s.UpdateEnvironmentConfig("order-api", "dev", UpdateEnvConfigRequest{Replicas: 3}, "xiaoming"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RotateAppWebhookSecret("order-api", "limin"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetMemberStatus("zhangwei", 2, "departed"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TriggerRun("order-api", "main", cd.StrategyRolling, "limin"); err == nil {
		t.Fatal("departed user triggered pipeline")
	}
	if _, err := s.UpdateAppOwnership("chenhao", "order-api", "team-pay", nil, "陈浩", ""); err == nil {
		t.Fatal("outsider claimed orphan")
	}
	if _, err := s.UpdateTeam("zhangwei", "team-trade", "trade", "Trade", "陈浩", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateAppOwnership("chenhao", "order-api", "team-trade", nil, "陈浩", ""); err != nil {
		t.Fatal(err)
	}
}

func TestSecretSnapshotAndSanitization(t *testing.T) {
	t.Setenv("KUBEDOCK_SECRET_KEY", strings.Repeat("k", 32))
	s := newTestService()
	vars := cd.ManifestConfig{EnvVars: []cd.EnvVarSpec{{Key: " TOKEN ", Value: "env-sensitive", IsSecret: true}, {Key: "PUBLIC", Value: "keep"}}}
	env, err := s.CreateEnvironment("order-api", CreateEnvRequest{Code: "verify", Name: "Verify", Manifest: vars}, "zhangwei")
	if err != nil || env.Manifest.EnvVars[0].Value != "" || env.Manifest.EnvVars[1].Value != "keep" {
		t.Fatal(err, env)
	}
	env, err = s.UpdateEnvironmentConfig("order-api", "verify", UpdateEnvConfigRequest{Manifest: vars}, "zhangwei")
	if err != nil || env.Manifest.EnvVars[0].Value != "" {
		t.Fatal(err, env)
	}
	webhook, err := s.RotateAppWebhookSecret("order-api", "limin")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := s.AddRegistry("private", "generic", "registry.example", "team", "dev", "registry-sensitive")
	if err != nil {
		t.Fatal(err)
	}
	ch, err := s.AddNotification("test", "slack", "https://example.test/hook/notify-sensitive", nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := s.marshalStateLocked()
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"env-sensitive", webhook, "registry-sensitive", "notify-sensitive"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatal("plaintext secret in snapshot")
		}
	}
	second := newTestService()
	if err := second.AttachStore(t.Context(), &snapshotStore{raw: raw}, ""); err != nil {
		t.Fatal(err)
	}
	if second.webhookSecrets["order-api"] != webhook || second.registrySecrets[reg.ID] != "registry-sensitive" || second.notifySecrets[ch.ID] != "https://example.test/hook/notify-sensitive" {
		t.Fatal("lost secrets")
	}
	t.Setenv("KUBEDOCK_SECRET_KEY", strings.Repeat("z", 32))
	if err := newTestService().AttachStore(t.Context(), &snapshotStore{raw: raw}, ""); err == nil {
		t.Fatal("wrong key accepted")
	}
}

func TestMigratePlaintextWebhookSecret(t *testing.T) {
	s := newTestService()
	old, _ := json.Marshal(persistedSnapshot{Apps: s.apps, WebhookSecrets: map[string]string{"order-api": "legacy-sensitive"}})
	st := &snapshotStore{raw: old, writes: make(chan []byte, 1), resume: make(chan struct{})}
	close(st.resume)
	if err := s.AttachStore(t.Context(), st, ""); err != nil {
		t.Fatal(err)
	}
	if len(st.writes) != 1 || bytes.Contains(<-st.writes, []byte("legacy-sensitive")) || s.webhookSecrets["order-api"] != "legacy-sensitive" {
		t.Fatal("migration failed")
	}
}

func TestConcurrentWebhookReplayAndMonotonicIDs(t *testing.T) {
	s := newTestService()
	if _, err := s.UpdateAppPipeline("order-api", []dag.StepDef{{Key: "gate", Type: dag.StepTypeApproval}}); err != nil {
		t.Fatal(err)
	}
	secret, err := s.RotateAppWebhookSecret("order-api", "zhangwei")
	if err != nil {
		t.Fatal(err)
	}
	push := func(id, branch, repo, commit string) WebhookDelivery {
		body, _ := json.Marshal(map[string]any{"ref": "refs/heads/" + branch, "after": commit, "repository": map[string]string{"html_url": repo}})
		h := http.Header{}
		h.Set("X-GitHub-Event", "push")
		h.Set("X-GitHub-Delivery", id)
		h.Set(gitwebhook.SignPayload("github", secret, body))
		d, _, _ := s.HandleGitWebhook("github", "order-api", h, body, "mock")
		return d
	}
	const repo = "https://github.com/acme/order-api"
	if push("one", "../bad", repo, "1").Status != "rejected" || push("one", "main", repo+"-other", "1").Status != "rejected" {
		t.Fatal("bad push accepted")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { push("one", "main", repo, "1") })
	}
	wg.Wait()
	runs := s.ListRuns("order-api")
	if len(runs) != 1 {
		t.Fatal("concurrent replay", len(runs))
	}
	defer s.CancelRun(runs[0].ID)
	if push("one", "main", repo, "2").Status != "ignored" || push("two", "main", repo, "1").Status != "ignored" {
		t.Fatal("replayed push")
	}
	var last int64
	for range 105 {
		d := push("", "main", repo, "1")
		if d.ID <= last || d.Status != "ignored" {
			t.Fatal(d.ID, last, d.Status)
		}
		last = d.ID
	}
	s.mu.Lock()
	raw, err := s.marshalStateLocked()
	s.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	next := newTestService()
	if err = next.AttachStore(t.Context(), &snapshotStore{raw: raw}, ""); err != nil {
		t.Fatal(err)
	}
	if next.nextDeliveryID != last+1 || len(next.deliveryKeys) != 1 || len(next.webhookDeliveries) != 100 {
		t.Fatal("lost replay history")
	}
	for _, tc := range []struct{ user, mode string }{{"auditor", "mock"}, {"chenhao", "mock"}, {"limin", "k8s_kaniko"}} {
		if _, _, err = s.SimulateAppWebhook("order-api", "github", "main", "test", tc.mode, tc.user); err == nil {
			t.Fatal(tc)
		}
	}
}

func TestOffboardingWhileWaitingPreventsDeploy(t *testing.T) {
	s := newTestService()
	id := startProductionRun(t, s, true)
	if _, err := s.SetMemberStatus("zhangwei", 4, "departed"); err != nil {
		t.Fatal(err)
	}
	for _, actor := range []string{"chenhao", "zhangwei"} {
		if err := s.ApproveStep(id, "gate", true, "ok", actor); err != nil {
			t.Fatal(err)
		}
	}
	run := waitForRun(t, s, id, "failed")
	if !strings.Contains(run.Steps[1].Error, "发起人") || len(s.ListReleases("pay-gateway")) != 0 {
		t.Fatal(run.Steps)
	}
}
