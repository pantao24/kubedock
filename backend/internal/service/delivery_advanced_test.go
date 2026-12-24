package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/kubedock/kubedock/internal/db"
	"github.com/kubedock/kubedock/internal/engine/cd"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes/fake"
)

func setupBlueGreenEnv(t *testing.T, envCode string) (*KubeDockService, *fake.Clientset, *EnvState) {
	t.Helper()
	s := newTestService()
	env := findEnv(s.apps["order-api"], envCode)
	if env == nil {
		t.Fatalf("env %s not found", envCode)
	}
	env.Cluster = localCluster
	env.Strategy = cd.StrategyBlueGreen
	env.ActiveColor = "blue"
	env.CurrentImage = "ghcr.io/acme/order-api:v1.0.0"
	env.Replicas = 2

	replicas := int32(2)
	client := fake.NewSimpleClientset(
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: env.Namespace}},
		&appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "order-api-blue",
				Namespace: env.Namespace,
				Labels:    map[string]string{"app": "order-api", "color": "blue", "kubedock.io/managed-by": "kubedock"},
			},
			Spec: appsv1.DeploymentSpec{
				Replicas: &replicas,
				Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "order-api", "color": "blue"}},
				Template: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "order-api", "color": "blue"}},
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{{Name: "order-api", Image: "ghcr.io/acme/order-api:v1.0.0"}},
					},
				},
			},
		},
		&corev1.Service{
			ObjectMeta: metav1.ObjectMeta{Name: "order-api", Namespace: env.Namespace},
			Spec: corev1.ServiceSpec{
				Selector: map[string]string{"app": "order-api", "color": "blue"},
				Ports:    []corev1.ServicePort{{Name: "http", Port: 80, TargetPort: intstr.FromInt32(8080)}},
			},
		},
	)
	d := cd.NewK8sDeployerFromClient(client, 2*time.Second, true)
	s.AttachK8sDeployer(d, "fake-1.30", 1)
	return s, client, env
}

func TestBlueGreenFullLifecycleAndGuardrails(t *testing.T) {
	ctx := context.Background()
	s, client, env := setupBlueGreenEnv(t, "dev")

	// 1. Deploy via Blue-Green -> MUST stop at waiting_cutover with primary Service untouched!
	started, err := s.DeployLiveToK8s(ctx, "order-api", "dev", "ghcr.io/acme/order-api:v2.0.0", "zhangwei", cd.StrategyBlueGreen)
	if err != nil {
		t.Fatalf("Blue-Green deploy failed: %v", err)
	}
	rel := started.Release
	if rel.BlueGreenState != BlueGreenWaitingCutover || rel.Status != BlueGreenWaitingCutover {
		t.Fatalf("expected waiting_cutover, got state=%q status=%q", rel.BlueGreenState, rel.Status)
	}
	if rel.ActiveColor != "blue" || rel.PreviewColor != "green" {
		t.Fatalf("expected active=blue preview=green, got active=%q preview=%q", rel.ActiveColor, rel.PreviewColor)
	}
	if rel.PreviewService != "order-api-preview.dev-trade.svc" || rel.PreviewImage != "ghcr.io/acme/order-api:v2.0.0" || rel.StableImage != "ghcr.io/acme/order-api:v1.0.0" {
		t.Fatalf("unexpected bluegreen release fields: %+v", rel)
	}
	if env.CurrentImage != "ghcr.io/acme/order-api:v1.0.0" {
		t.Fatalf("env.CurrentImage should not change before cutover; got %q", env.CurrentImage)
	}

	// Primary Service MUST still point to blue; preview Service MUST point to green.
	primarySvc, err := client.CoreV1().Services(env.Namespace).Get(ctx, "order-api", metav1.GetOptions{})
	if err != nil || primarySvc.Spec.Selector["color"] != "blue" {
		t.Fatalf("primary service must remain blue before cutover: %+v err=%v", primarySvc, err)
	}
	previewSvc, err := client.CoreV1().Services(env.Namespace).Get(ctx, "order-api-preview", metav1.GetOptions{})
	if err != nil || previewSvc.Spec.Selector["color"] != "green" {
		t.Fatalf("preview service must point to green: %+v err=%v", previewSvc, err)
	}

	// Concurrency lock: another deploy to order-api:dev must be rejected while waiting_cutover!
	if _, err := s.DeployLiveToK8s(ctx, "order-api", "dev", "ghcr.io/acme/order-api:v3.0.0", "zhangwei", cd.StrategyRolling); err == nil {
		t.Fatal("expected concurrent deploy to be blocked during active blue-green release")
	}

	// RBAC: viewer (auditor) must be blocked from cutover / rollback / cleanup!
	for _, op := range []string{"cutover", "rollback", "cleanup"} {
		if _, err := s.ControlBlueGreen(ctx, rel.ID, "auditor", op, BlueGreenControl{}); !errors.Is(err, ErrBlueGreenPermission) {
			t.Fatalf("expected ErrBlueGreenPermission for auditor %s, got %v", op, err)
		}
	}

	// Cleanup before cutover must return ErrBlueGreenConflict.
	if _, err := s.ControlBlueGreen(ctx, rel.ID, "zhangwei", "cleanup", BlueGreenControl{}); !errors.Is(err, ErrBlueGreenConflict) {
		t.Fatalf("expected ErrBlueGreenConflict for cleanup before cutover, got %v", err)
	}

	// 2. Cutover -> atomic Patch primary Service to green, update env CurrentImage/CurrentReleaseID, keep blue warm.
	cutoverRec, err := s.ControlBlueGreen(ctx, rel.ID, "zhangwei", "cutover", BlueGreenControl{Reason: "预览验货通过"})
	if err != nil {
		t.Fatalf("cutover failed: %v", err)
	}
	if cutoverRec.BlueGreenState != BlueGreenCutoverDone || cutoverRec.ActiveColor != "green" {
		t.Fatalf("unexpected cutover state: %+v", cutoverRec)
	}
	if env.CurrentImage != "ghcr.io/acme/order-api:v2.0.0" || env.CurrentReleaseID != rel.ID || env.ActiveColor != "green" {
		t.Fatalf("env state not updated after cutover: %+v", env)
	}
	primarySvc, _ = client.CoreV1().Services(env.Namespace).Get(ctx, "order-api", metav1.GetOptions{})
	if primarySvc.Spec.Selector["color"] != "green" {
		t.Fatalf("primary service selector should be green after cutover, got %#v", primarySvc.Spec.Selector)
	}
	blueDep, _ := client.AppsV1().Deployments(env.Namespace).Get(ctx, "order-api-blue", metav1.GetOptions{})
	if blueDep.Spec.Replicas == nil || *blueDep.Spec.Replicas != 2 {
		t.Fatalf("old blue deployment must remain warm at 2 replicas during observation, got %v", blueDep.Spec.Replicas)
	}

	// 3. Cleanup -> scale old blue Deployment to 0, mark cleaned_up, release lock!
	cleanRec, err := s.ControlBlueGreen(ctx, rel.ID, "zhangwei", "cleanup", BlueGreenControl{Reason: "线上稳定"})
	if err != nil {
		t.Fatalf("cleanup failed: %v", err)
	}
	if cleanRec.BlueGreenState != BlueGreenCleanedUp || cleanRec.Status != BlueGreenCleanedUp {
		t.Fatalf("expected cleaned_up state, got %+v", cleanRec)
	}
	blueDep, _ = client.AppsV1().Deployments(env.Namespace).Get(ctx, "order-api-blue", metav1.GetOptions{})
	if blueDep.Spec.Replicas == nil || *blueDep.Spec.Replicas != 0 {
		t.Fatalf("expected old blue deployment scaled to 0 after cleanup, got %v", blueDep.Spec.Replicas)
	}

	// Verify ReleaseDetail exposes all persisted Blue-Green fields.
	detail, err := s.GetRelease(rel.ID)
	if err != nil || detail.BlueGreenState != BlueGreenCleanedUp || detail.PreviewImage != "ghcr.io/acme/order-api:v2.0.0" || detail.StableImage != "ghcr.io/acme/order-api:v1.0.0" {
		t.Fatalf("unexpected ReleaseDetail: %+v err=%v", detail, err)
	}
}

func TestBlueGreenProdFreezeBlocksCutoverAllowsRollback(t *testing.T) {
	ctx := context.Background()
	s, client, env := setupBlueGreenEnv(t, "prod")

	// Start Blue-Green preview directly on prod.
	s.mu.Lock()
	relID := s.nextRelID
	s.nextRelID++
	unlock := s.claimLocked(s.envKeysLocked("order-api:prod"))
	spec := cd.DeploySpec{
		ReleaseID:     relID,
		AppCode:       "order-api",
		WorkloadName:  "order-api",
		Environment:   "prod",
		ClusterName:   env.Cluster,
		Namespace:     env.Namespace,
		Image:         "ghcr.io/acme/order-api:v2.1.0",
		PreviousImage: env.CurrentImage,
		Strategy:      cd.StrategyBlueGreen,
		ActiveColor:   "blue",
		Replicas:      env.Replicas,
		Manifest:      env.Manifest,
	}
	deployer := s.k8sDeployer
	s.mu.Unlock()

	if err := s.startBlueGreen(ctx, deployer, spec, "k8s_live", nil, 0, "", "deploy", unlock, nil); err != nil {
		t.Fatalf("startBlueGreen prod failed: %v", err)
	}

	// Enable global production freeze -> cutover MUST be blocked!
	if _, err := s.SetFreezeWindow("zhangwei", true, "大促封网"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ControlBlueGreen(ctx, relID, "zhangwei", "cutover", BlueGreenControl{}); !errors.Is(err, ErrBlueGreenConflict) || !strings.Contains(err.Error(), "封网") {
		t.Fatalf("expected freeze conflict on cutover, got %v", err)
	}

	// Disable freeze -> cutover succeeds!
	if _, err := s.SetFreezeWindow("zhangwei", false, "解除"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ControlBlueGreen(ctx, relID, "limin", "cutover", BlueGreenControl{}); err != nil {
		t.Fatalf("app_owner cutover failed: %v", err)
	}

	// Re-enable global production freeze during observation window!
	if _, err := s.SetFreezeWindow("zhangwei", true, "观察期封网"); err != nil {
		t.Fatal(err)
	}
	// Cleanup is blocked during freeze.
	if _, err := s.ControlBlueGreen(ctx, relID, "zhangwei", "cleanup", BlueGreenControl{}); !errors.Is(err, ErrBlueGreenConflict) {
		t.Fatalf("expected cleanup blocked during freeze, got %v", err)
	}
	// Emergency rollback MUST SUCCEED even during production freeze!
	rb, err := s.ControlBlueGreen(ctx, relID, "limin", "rollback", BlueGreenControl{Reason: "指标异常立即止血"})
	if err != nil {
		t.Fatalf("emergency blue-green rollback must be allowed during freeze: %v", err)
	}
	if rb.BlueGreenState != BlueGreenRolledBack || rb.ActiveColor != "blue" {
		t.Fatalf("unexpected rollback state: %+v", rb)
	}
	primarySvc, _ := client.CoreV1().Services(env.Namespace).Get(ctx, "order-api", metav1.GetOptions{})
	if primarySvc.Spec.Selector["color"] != "blue" {
		t.Fatalf("primary service must be patched back to blue, got %#v", primarySvc.Spec.Selector)
	}
	if env.CurrentImage != "ghcr.io/acme/order-api:v1.0.0" || env.ActiveColor != "blue" {
		t.Fatalf("env should restore to stable image/blue after rollback, got %+v", env)
	}
	// Verify audit trail captured freeze-bypassed rollback.
	logs := s.ListAuditLogs()
	if len(logs) == 0 || logs[0].Action != "bluegreen_rollback" || logs[0].Status != "allowed" {
		t.Fatalf("missing allowed rollback audit log: %+v", logs[0])
	}
}

func TestArtifactPromoteNonProdDirectAndImmutableDigest(t *testing.T) {
	ctx := context.Background()
	s := newTestService()
	client := fake.NewSimpleClientset()
	s.AttachK8sDeployer(cd.NewK8sDeployerFromClient(client, 2*time.Second, true), "fake-1.30", 1)

	// Enable QA (rolling, no approval) and Staging (blue_green, no approval) on order-api.
	qaEnv, err := s.EnableAppEnvironment("order-api", "qa", "zhangwei")
	if err != nil {
		t.Fatalf("enable qa failed: %v", err)
	}
	if qaEnv.RequireApprove {
		t.Fatalf("expected qa not to require approval")
	}
	stagingEnv, err := s.CreateEnvironment("order-api", CreateEnvRequest{
		Code:           "staging",
		Name:           "预发环境",
		Cluster:        localCluster,
		Namespace:      "staging-trade",
		Strategy:       cd.StrategyBlueGreen,
		Replicas:       2,
		RequireApprove: false,
		Manifest:       cd.DefaultManifestConfig(),
	}, "zhangwei")
	if err != nil {
		t.Fatalf("create staging failed: %v", err)
	}

	const digest = "sha256:1111222233334444555566667777888899990000aaaabbbbccccddddeeeeffff"
	s.mu.Lock()
	artID := s.nextArtID
	s.nextArtID++
	s.artifacts = append(s.artifacts, Artifact{
		ID:            artID,
		AppCode:       "order-api",
		RunID:         99,
		Tag:           "v2.2.0",
		FullImage:     "ghcr.io/acme/order-api:v2.2.0",
		Digest:        digest,
		Branch:        "main",
		Commit:        "abcdef1",
		ExecutionMode: "k8s_kaniko",
		CreatedAt:     time.Now(),
	})
	s.mu.Unlock()

	wantImmutable := "ghcr.io/acme/order-api@" + digest

	// 1. Promote to QA (Rolling, non-prod direct deploy).
	resQA, err := s.PromoteArtifact(ctx, "order-api", artID, PromoteArtifactRequest{
		TargetEnv: "qa",
		Reason:    "提测 QA 回归",
	}, "limin")
	if err != nil {
		t.Fatalf("promote to qa failed: %v", err)
	}
	if resQA.Mode != "released" || resQA.ImmutableRef != wantImmutable || resQA.ImageDigest != digest || resQA.Release == nil {
		t.Fatalf("unexpected QA promote result: %+v", resQA)
	}
	if resQA.Release.Action != "promote" || resQA.Release.ArtifactID != artID || resQA.Release.ImageDigest != digest || resQA.Release.Image != wantImmutable {
		t.Fatalf("unexpected QA release record: %+v", resQA.Release)
	}
	depQA, err := client.AppsV1().Deployments(qaEnv.Namespace).Get(ctx, "order-api", metav1.GetOptions{})
	if err != nil || depQA.Spec.Template.Spec.Containers[0].Image != wantImmutable {
		t.Fatalf("QA deployment must inherit exact immutable digest %q; got %+v err=%v", wantImmutable, depQA, err)
	}

	// 2. Promote SAME immutable artifact to Staging (Blue-Green -> waiting_cutover!).
	resStaging, err := s.PromoteArtifact(ctx, "order-api", artID, PromoteArtifactRequest{
		TargetEnv: "staging",
		Reason:    "QA 通过晋级预发",
	}, "limin")
	if err != nil {
		t.Fatalf("promote to staging failed: %v", err)
	}
	if resStaging.Mode != "released" || resStaging.Release == nil || resStaging.Release.BlueGreenState != BlueGreenWaitingCutover {
		t.Fatalf("expected staging blue-green waiting_cutover, got %+v", resStaging)
	}
	depStaging, err := client.AppsV1().Deployments(stagingEnv.Namespace).Get(ctx, "order-api-green", metav1.GetOptions{})
	if err != nil || depStaging.Spec.Template.Spec.Containers[0].Image != wantImmutable {
		t.Fatalf("staging preview deployment must inherit exact immutable digest %q; got %+v err=%v", wantImmutable, depStaging, err)
	}
}

func TestArtifactPromoteProdGuardrailsAndApprovalFlow(t *testing.T) {
	ctx := context.Background()
	s, client, env := setupBlueGreenEnv(t, "prod")

	const digest = "sha256:abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"
	s.mu.Lock()
	artID := s.nextArtID
	s.nextArtID++
	s.artifacts = append(s.artifacts, Artifact{
		ID:            artID,
		AppCode:       "order-api",
		RunID:         108,
		Tag:           "v2.5.0",
		FullImage:     "ghcr.io/acme/order-api:v2.5.0",
		Digest:        digest,
		Branch:        "release/2.5",
		Commit:        "1234567",
		ExecutionMode: "k8s_kaniko",
		CreatedAt:     time.Now(),
	})
	s.mu.Unlock()

	// 1. Viewer blocked by RBAC.
	if _, err := s.PromoteArtifact(ctx, "order-api", artID, PromoteArtifactRequest{TargetEnv: "prod"}, "auditor"); !errors.Is(err, ErrPromotePermission) {
		t.Fatalf("expected ErrPromotePermission for auditor, got %v", err)
	}

	// 2. Production freeze blocks prod promotion.
	if _, err := s.SetFreezeWindow("zhangwei", true, "生产封网"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PromoteArtifact(ctx, "order-api", artID, PromoteArtifactRequest{TargetEnv: "prod"}, "limin"); !errors.Is(err, ErrPromoteBlocked) || !strings.Contains(err.Error(), "封网") {
		t.Fatalf("expected freeze block on prod promote, got %v", err)
	}
	_, _ = s.SetFreezeWindow("zhangwei", false, "解除封网")

	// 3. Orphan service blocks prod promotion.
	s.mu.Lock()
	origOwner := s.apps["order-api"].PrimaryOwner
	s.apps["order-api"].PrimaryOwner = "nonexistent-departed"
	s.mu.Unlock()
	if _, err := s.PromoteArtifact(ctx, "order-api", artID, PromoteArtifactRequest{TargetEnv: "prod"}, "zhangwei"); !errors.Is(err, ErrPromoteBlocked) || !strings.Contains(err.Error(), "孤儿") {
		t.Fatalf("expected orphan block on prod promote, got %v", err)
	}
	s.mu.Lock()
	s.apps["order-api"].PrimaryOwner = origOwner
	s.mu.Unlock()

	// 4. Normal prod promotion triggers controlled approval workflow (zero build steps!).
	res, err := s.PromoteArtifact(ctx, "order-api", artID, PromoteArtifactRequest{
		TargetEnv: "prod",
		Reason:    "预发验证通过，申请发生产",
	}, "limin")
	if err != nil {
		t.Fatalf("prod promote failed: %v", err)
	}
	if res.Mode != "waiting_approval" || res.Approval == nil || res.Run == nil {
		t.Fatalf("expected waiting_approval result with approval & run, got %+v", res)
	}
	if len(res.Run.Steps) != 2 || res.Run.Steps[0].Key != "approve-prod" || res.Run.Steps[1].Key != "deploy-prod" {
		t.Fatalf("expected zero-build 2-step promotion run, got %+v", res.Run.Steps)
	}

	// Verify approval ticket is visible in ListApprovals().
	foundTicket := false
	for _, a := range s.ListApprovals() {
		if a.ID == res.Approval.ID && a.Status == "pending" {
			foundTicket = true
			break
		}
	}
	if !foundTicket {
		t.Fatalf("expected promotion approval ticket %q in ListApprovals", res.Approval.ID)
	}

	// Self-approval by initiator limin MUST be blocked by forbid_self_approve!
	if err := s.ApproveStep(res.Run.ID, "approve-prod", true, "self", "limin"); err == nil {
		t.Fatal("expected self-approval to be blocked")
	}

	// Approval by zhangwei executes immutable deployment -> enters Blue-Green waiting_cutover!
	if err := s.ApproveStep(res.Run.ID, "approve-prod", true, "核对摘要通过", "zhangwei"); err != nil {
		t.Fatalf("approve promotion failed: %v", err)
	}
	finalRun := waitForRun(t, s, res.Run.ID, "succeeded")
	if finalRun.Status != "succeeded" {
		t.Fatalf("expected promotion run succeeded, got %+v", finalRun)
	}

	// Verify green preview Deployment uses exact immutable digest and primary Service is still blue!
	wantImg := "ghcr.io/acme/order-api@" + digest
	greenDep, err := client.AppsV1().Deployments(env.Namespace).Get(ctx, "order-api-green", metav1.GetOptions{})
	if err != nil || greenDep.Spec.Template.Spec.Containers[0].Image != wantImg {
		t.Fatalf("prod preview deployment must use exact immutable digest %q, got %+v err=%v", wantImg, greenDep, err)
	}
	primarySvc, _ := client.CoreV1().Services(env.Namespace).Get(ctx, "order-api", metav1.GetOptions{})
	if primarySvc.Spec.Selector["color"] != "blue" {
		t.Fatalf("prod primary service must stay on blue waiting for explicit cutover, got %#v", primarySvc.Spec.Selector)
	}
}

func TestPreviewEnvironmentYAMLIncludesSemanticChanges(t *testing.T) {
	s := newTestService()
	preview, err := s.PreviewEnvironmentYAML("order-api", "prod", UpdateEnvConfigRequest{
		Image:    "ghcr.io/acme/order-api:v1.5.0",
		Strategy: cd.StrategyCanary,
		Replicas: 6,
		Manifest: cd.ManifestConfig{
			Port:          8080,
			CPURequest:    "1000m",
			CPULimit:      "2000m",
			MemoryRequest: "1Gi",
			MemoryLimit:   "2Gi",
			HealthPath:    "/healthz",
			EnableIngress: true,
			IngressHost:   "order-v2.acme.dev",
			IngressTLS:    true,
			CanaryWeight:  10,
			EnvVars: []cd.EnvVarSpec{
				{Key: "APP_ENV", Value: "production"},
				{Key: "LOG_LEVEL", Value: "warn"},
				{Key: "DB_DSN", IsSecret: true},
				{Key: "PAYMENT_TOKEN", Value: "plain-sensitive-token-xyz"},
			},
		},
	})
	if err != nil {
		t.Fatalf("PreviewEnvironmentYAML failed: %v", err)
	}
	if preview.RenderedYAML == "" || preview.LiveYAML == "" || preview.Diff.Added == 0 {
		t.Fatalf("expected backward-compatible diff fields populated")
	}
	if len(preview.SemanticChanges) == 0 {
		t.Fatalf("expected non-empty semantic_changes")
	}
	foundFields := map[string]cd.SemanticChange{}
	for _, ch := range preview.SemanticChanges {
		k := ch.Field
		if ch.Key != "" {
			k += ":" + ch.Key
		}
		foundFields[k] = ch
		if strings.Contains(ch.NewValue, "plain-sensitive-token-xyz") || strings.Contains(ch.Summary, "plain-sensitive-token-xyz") {
			t.Fatalf("sensitive token leaked in semantic diff: %+v", ch)
		}
	}
	for _, want := range []string{"image", "replicas", "strategy", "cpu_request", "memory_limit", "ingress_host", "env_changed:LOG_LEVEL", "env_added:PAYMENT_TOKEN"} {
		if _, ok := foundFields[want]; !ok {
			t.Fatalf("missing semantic change %q in %+v", want, preview.SemanticChanges)
		}
	}
	if !foundFields["env_added:PAYMENT_TOKEN"].Masked || foundFields["env_added:PAYMENT_TOKEN"].NewValue != "***" {
		t.Fatalf("expected PAYMENT_TOKEN masked, got %+v", foundFields["env_added:PAYMENT_TOKEN"])
	}
}

func TestDeliveryAdvancedPostgresPersistence(t *testing.T) {
	dsn := os.Getenv("KUBEDOCK_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set KUBEDOCK_TEST_POSTGRES_DSN to exercise PostgreSQL 16 persistence")
	}
	t.Setenv("KUBEDOCK_DEMO_AUTH", "true")
	t.Setenv("KUBEDOCK_SECRET_KEY", "test-only-delivery-2a-key-at-least-32-bytes")

	ctx := t.Context()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect postgres: %v", err)
	}
	defer conn.Close(ctx)

	schema := fmt.Sprintf("kubedock_delivery2a_test_%d", time.Now().UnixNano())
	if _, err := conn.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer conn.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")

	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()

	openStore := func() *db.PostgresStore {
		st, err := db.NewPostgresStore(ctx, u.String())
		if err != nil {
			t.Fatal(err)
		}
		return st
	}

	// Boot 1: Attach PG16 + fake K8s, start Blue-Green preview -> stops at waiting_cutover.
	store1 := openStore()
	defer store1.Close()
	s1, client, env := setupBlueGreenEnv(t, "dev")
	if err := s1.AttachStore(ctx, store1, "masked"); err != nil {
		t.Fatal(err)
	}
	// Ensure dev env is blue_green on localCluster after AttachStore.
	env = findEnv(s1.apps["order-api"], "dev")
	env.Cluster = localCluster
	env.Strategy = cd.StrategyBlueGreen
	env.ActiveColor = "blue"
	env.CurrentImage = "ghcr.io/acme/order-api:v1.0.0"

	res, err := s1.DeployLiveToK8s(ctx, "order-api", "dev", "ghcr.io/acme/order-api:v2.0.0", "zhangwei", cd.StrategyBlueGreen)
	if err != nil || res.Release.BlueGreenState != BlueGreenWaitingCutover {
		t.Fatalf("expected waiting_cutover, got %+v err=%v", res, err)
	}
	relID := res.Release.ID
	store1.Close()

	// Boot 2: Restart service from PG16 snapshot -> verify Blue-Green waiting_cutover survived!
	store2 := openStore()
	defer store2.Close()
	s2 := newTestService()
	if err := s2.AttachStore(ctx, store2, "masked"); err != nil {
		t.Fatal(err)
	}
	s2.AttachK8sDeployer(cd.NewK8sDeployerFromClient(client, 2*time.Second, true), "fake-1.30", 1)

	restored, err := s2.GetRelease(relID)
	if err != nil || restored.BlueGreenState != BlueGreenWaitingCutover || restored.PreviewColor != "green" || restored.PreviewService != "order-api-preview.dev-trade.svc" {
		t.Fatalf("blue-green waiting_cutover did not survive PG16 restart: %+v err=%v", restored, err)
	}

	// Cutover & cleanup after restart!
	if _, err := s2.ControlBlueGreen(ctx, relID, "zhangwei", "cutover", BlueGreenControl{Reason: "重启后切流"}); err != nil {
		t.Fatalf("cutover after restart failed: %v", err)
	}
	if _, err := s2.ControlBlueGreen(ctx, relID, "zhangwei", "cleanup", BlueGreenControl{Reason: "重启后清理"}); err != nil {
		t.Fatalf("cleanup after restart failed: %v", err)
	}
	store2.Close()

	// Boot 3: Verify cleaned_up and updated env current_release_id survived PG16 restart!
	store3 := openStore()
	defer store3.Close()
	s3 := newTestService()
	if err := s3.AttachStore(ctx, store3, "masked"); err != nil {
		t.Fatal(err)
	}
	finalRel, err := s3.GetRelease(relID)
	if err != nil || finalRel.BlueGreenState != BlueGreenCleanedUp || finalRel.ActiveColor != "green" {
		t.Fatalf("final blue-green state did not survive restart: %+v err=%v", finalRel, err)
	}
	finalEnv := findEnv(s3.apps["order-api"], "dev")
	if finalEnv.CurrentImage != "ghcr.io/acme/order-api:v2.0.0" || finalEnv.CurrentReleaseID != relID || finalEnv.ActiveColor != "green" {
		t.Fatalf("final env state did not survive restart: %+v", finalEnv)
	}
}
