package service

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kubedock/kubedock/internal/db"
	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/ci"
	"github.com/kubedock/kubedock/internal/realtime"
	"github.com/kubedock/kubedock/internal/workflow"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func newWorkflowTestService() *KubeDockService {
	return NewKubeDockService(ci.NewMockRunner(), cd.NewMockDeployer(), realtime.NewHub())
}

func TestITSMWorkflowSeedsAndImmutableVersioning(t *testing.T) {
	ctx := context.Background()
	svc := newWorkflowTestService()

	// Verify built-in seeds: 3 ops scripts, 5 workflow definitions, 4 trigger bindings.
	scripts, err := svc.ListOpsScripts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(scripts) != 3 {
		t.Fatalf("expected 3 built-in scripts, got %d", len(scripts))
	}
	defs, err := svc.ListWorkflowDefinitions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(defs) != 5 {
		t.Fatalf("expected 5 built-in workflow definitions, got %d", len(defs))
	}
	bindings, err := svc.ListTriggerBindings(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(bindings) != 4 {
		t.Fatalf("expected 4 built-in trigger bindings, got %d", len(bindings))
	}

	// Publish custom v1 workflow with 1 approval step -> notify.
	v1Def, err := svc.CreateWorkflowDefinition(ctx, CreateWorkflowDefinitionRequest{
		Code:      "wf-version-demo",
		Name:      "版本隔离测试流 v1",
		Category:  "general",
		RiskLevel: "medium",
		FormSchema: []workflow.FormField{
			{Key: "note", Label: "说明", Type: "text", Required: true},
		},
		Graph: workflow.Graph{
			Nodes: []workflow.Node{
				{Key: "start", Type: workflow.NodeStart, Name: "开始"},
				{Key: "approve_v1", Type: workflow.NodeApproval, Name: "v1 单审", Approval: &workflow.ApprovalConfig{
					Mode: "any", Approvers: []string{"limin"}, ForbidSelfApprove: true,
				}},
				{Key: "notify_v1", Type: workflow.NodeServiceTask, Name: "v1 通知", ServiceTask: &workflow.ServiceTaskConfig{
					Action: workflow.ActionNotify, Params: map[string]any{"title": "v1 done"},
				}},
			},
			Edges: []workflow.Edge{
				{From: "start", To: "approve_v1"},
				{From: "approve_v1", To: "notify_v1"},
			},
		},
	}, "zhangwei")
	if err != nil || v1Def.Version != 1 {
		t.Fatalf("create v1 failed: def=%+v err=%v", v1Def, err)
	}

	// Start in-flight v1 instance.
	instV1, err := svc.StartWorkflowInstance(ctx, StartWorkflowInstanceRequest{
		DefinitionCode: "wf-version-demo",
		Title:          "在途 v1 工单",
		FormData:       map[string]any{"note": "in-flight v1"},
	}, "xiaoming")
	if err != nil {
		t.Fatal(err)
	}
	if instV1.DefinitionVersion != 1 || instV1.Status != wfStatusWaitingApproval {
		t.Fatalf("unexpected v1 instance: version=%d status=%s", instV1.DefinitionVersion, instV1.Status)
	}

	// Publish v2 under the SAME code with TWO sequential approval nodes!
	v2Def, err := svc.CreateWorkflowDefinition(ctx, CreateWorkflowDefinitionRequest{
		Code:      "wf-version-demo",
		Name:      "版本隔离测试流 v2",
		Category:  "general",
		RiskLevel: "high",
		FormSchema: []workflow.FormField{
			{Key: "note", Label: "说明", Type: "text", Required: true},
		},
		Graph: workflow.Graph{
			Nodes: []workflow.Node{
				{Key: "start", Type: workflow.NodeStart, Name: "开始"},
				{Key: "approve_v2_a", Type: workflow.NodeApproval, Name: "v2 一审", Approval: &workflow.ApprovalConfig{Mode: "any", Approvers: []string{"limin"}}},
				{Key: "approve_v2_b", Type: workflow.NodeApproval, Name: "v2 二审", Approval: &workflow.ApprovalConfig{Mode: "any", Approvers: []string{"zhangwei"}}},
				{Key: "notify_v2", Type: workflow.NodeServiceTask, Name: "v2 通知", ServiceTask: &workflow.ServiceTaskConfig{Action: workflow.ActionNotify}},
			},
			Edges: []workflow.Edge{
				{From: "start", To: "approve_v2_a"},
				{From: "approve_v2_a", To: "approve_v2_b"},
				{From: "approve_v2_b", To: "notify_v2"},
			},
		},
	}, "zhangwei")
	if err != nil || v2Def.Version != 2 {
		t.Fatalf("create v2 failed: def=%+v err=%v", v2Def, err)
	}

	versions, err := svc.ListWorkflowDefinitionVersions(ctx, "wf-version-demo")
	if err != nil || len(versions) != 2 || versions[0].Version != 2 || versions[1].Version != 1 {
		t.Fatalf("unexpected versions: %+v err=%v", versions, err)
	}

	// Approving the in-flight v1 instance MUST follow frozen v1 snapshot (1 approval -> succeeded),
	// NOT v2's second approval node!
	finishedV1, err := svc.ApproveWorkflowInstance(ctx, instV1.ID, "limin", "同意 v1")
	if err != nil {
		t.Fatal(err)
	}
	if finishedV1.Status != wfStatusSucceeded || finishedV1.DefinitionVersion != 1 || finishedV1.DefinitionSnapshot.Version != 1 {
		t.Fatalf("in-flight v1 instance was affected by v2: status=%s ver=%d snapVer=%d", finishedV1.Status, finishedV1.DefinitionVersion, finishedV1.DefinitionSnapshot.Version)
	}

	// Starting a brand new instance picks up v2 automatically and pauses at approve_v2_a -> approve_v2_b.
	instV2, err := svc.StartWorkflowInstance(ctx, StartWorkflowInstanceRequest{
		DefinitionCode: "wf-version-demo",
		FormData:       map[string]any{"note": "new v2"},
	}, "xiaoming")
	if err != nil || instV2.DefinitionVersion != 2 || instV2.CurrentNodeKeys[0] != "approve_v2_a" {
		t.Fatalf("unexpected v2 instance: %+v err=%v", instV2, err)
	}
	step2, err := svc.ApproveWorkflowInstance(ctx, instV2.ID, "limin", "v2 一审通过")
	if err != nil || step2.Status != wfStatusWaitingApproval || step2.CurrentNodeKeys[0] != "approve_v2_b" {
		t.Fatalf("expected v2 instance waiting at approve_v2_b, got status=%s keys=%v err=%v", step2.Status, step2.CurrentNodeKeys, err)
	}
}

func TestITSMGatewayRoutingProdVsDevAndScriptFreezeRetry(t *testing.T) {
	ctx := context.Background()
	svc := newWorkflowTestService()

	// 1. Test XOR Gateway routing on wf-ops-script-auto:
	//    form.env == 'dev' -> default branch approve_nonprod (single approval)
	devInst, err := svc.StartWorkflowInstance(ctx, StartWorkflowInstanceRequest{
		DefinitionCode: "wf-ops-script-auto",
		FormData: map[string]any{
			"env":         "dev",
			"script_code": "check-pod-health",
			"namespace":   "dev-trade",
			"app_code":    "order-api",
		},
	}, "xiaoming")
	if err != nil {
		t.Fatal(err)
	}
	if devInst.Status != wfStatusWaitingApproval || len(devInst.CurrentNodeKeys) != 1 || devInst.CurrentNodeKeys[0] != "approve_nonprod" {
		t.Fatalf("expected dev ticket at approve_nonprod, got status=%s keys=%v", devInst.Status, devInst.CurrentNodeKeys)
	}
	devDone, err := svc.ApproveWorkflowInstance(ctx, devInst.ID, "limin", "dev 单审通过")
	if err != nil {
		t.Fatal(err)
	}
	if devDone.Status != wfStatusSucceeded {
		t.Fatalf("expected dev ticket succeeded, got %s (%s)", devDone.Status, devDone.ErrorMessage)
	}

	// 2. Test full E2E: prod dual-approval -> active timed freeze -> resume -> script fail -> single-node retry -> succeeded!
	now := time.Now().UTC()
	fw, err := svc.CreateFreezeWindow(ctx, SaveFreezeWindowRequest{
		Name:         "双十二大促生产封网",
		Reason:       "大促期间禁止生产变更",
		Environments: []string{"prod"},
		StartAt:      now.Add(-30 * time.Minute),
		EndAt:        now.Add(2 * time.Hour),
	}, "zhangwei")
	if err != nil {
		t.Fatal(err)
	}

	// Inject deterministic script runner: 1st attempt fails (exit 2), 2nd retry succeeds (exit 0).
	var attempts atomic.Int32
	svc.SetOpsScriptRunner(func(ctx context.Context, script OpsScript, params map[string]string, secrets []string) (ScriptExecResult, error) {
		n := attempts.Add(1)
		if n == 1 {
			return ScriptExecResult{
				ScriptCode:    script.Code,
				ScriptVersion: script.Version,
				Language:      script.Language,
				Image:         script.Image,
				Mode:          "dry_run_sandbox_mock",
				ExitCode:      2,
				ExternalRef:   "mock-attempt-1",
				LogsText:      "[dry-run/sandbox-mock] transient network timeout\n",
				LastOutput:    "transient network timeout",
			}, nil
		}
		return ScriptExecResult{
			ScriptCode:    script.Code,
			ScriptVersion: script.Version,
			Language:      script.Language,
			Image:         script.Image,
			Mode:          "dry_run_sandbox_mock",
			ExitCode:      0,
			ExternalRef:   "mock-attempt-2",
			LogsText:      "[dry-run/sandbox-mock] all pods healthy\n{\"healthy\":true,\"checked\":4}\n",
			LastOutput:    `{"healthy":true,"checked":4}`,
			OutputJSON:    map[string]any{"healthy": true, "checked": float64(4)},
		}, nil
	})

	prodInst, err := svc.StartWorkflowInstance(ctx, StartWorkflowInstanceRequest{
		DefinitionCode: "wf-ops-script-auto",
		Title:          "生产 Pod 健康巡检",
		FormData: map[string]any{
			"env":         "prod",
			"script_code": "check-pod-health",
			"namespace":   "prod-trade",
			"app_code":    "order-api",
		},
	}, "xiaoming")
	if err != nil {
		t.Fatal(err)
	}
	if prodInst.CurrentNodeKeys[0] != "approve_prod" {
		t.Fatalf("expected prod ticket routed to approve_prod, got %v", prodInst.CurrentNodeKeys)
	}

	// Unauthorized developer cannot approve.
	if _, err := svc.ApproveWorkflowInstance(ctx, prodInst.ID, "xiaoming", "self"); !errors.Is(err, ErrWorkflowForbidden) {
		t.Fatalf("expected self-approval forbidden, got %v", err)
	}

	// Collect assignees for approve_prod (mode=all) and have all approve.
	var prodAssignees []string
	for _, ex := range prodInst.NodeExecutions {
		if ex.NodeKey == "approve_prod" {
			prodAssignees = ex.Assignees
		}
	}
	if len(prodAssignees) < 2 {
		t.Fatalf("expected multiple assignees for prod dual approval, got %v", prodAssignees)
	}
	var afterApprove *WorkflowInstanceDetail
	for i, approver := range prodAssignees {
		afterApprove, err = svc.ApproveWorkflowInstance(ctx, prodInst.ID, approver, fmt.Sprintf("approve #%d", i+1))
		if err != nil {
			t.Fatalf("approve by %s failed: %v", approver, err)
		}
		if i < len(prodAssignees)-1 && afterApprove.Status != wfStatusWaitingApproval {
			t.Fatalf("quorum should still wait before final approver: status=%s", afterApprove.Status)
		}
	}

	// After all approve, must hit timed freeze window -> blocked_by_freeze!
	if afterApprove.Status != wfStatusBlockedFreeze || afterApprove.CurrentNodeKeys[0] != "freeze_check" {
		t.Fatalf("expected blocked_by_freeze at freeze_check, got status=%s keys=%v", afterApprove.Status, afterApprove.CurrentNodeKeys)
	}

	// Resuming while freeze window is still active must fail with ErrWorkflowConflict.
	if _, err := svc.ResumeWorkflowInstance(ctx, prodInst.ID, "zhangwei", "try early"); !errors.Is(err, ErrWorkflowConflict) {
		t.Fatalf("expected conflict when resuming during active freeze, got %v", err)
	}

	// Disable the timed freeze window, then resume -> hits script_task attempt 1 -> fails!
	disabled := false
	if _, err := svc.UpdateFreezeWindow(ctx, fw.ID, SaveFreezeWindowRequest{
		Name:         fw.Name,
		Reason:       fw.Reason,
		Environments: fw.Environments,
		StartAt:      fw.StartAt,
		EndAt:        fw.EndAt,
		Enabled:      &disabled,
	}, "zhangwei"); err != nil {
		t.Fatal(err)
	}

	afterResume, err := svc.ResumeWorkflowInstance(ctx, prodInst.ID, "zhangwei", "封网已解除，恢复执行")
	if err != nil {
		t.Fatal(err)
	}
	if afterResume.Status != wfStatusFailed || afterResume.CurrentNodeKeys[0] != "run_script" {
		t.Fatalf("expected failed at run_script on 1st attempt, got status=%s keys=%v", afterResume.Status, afterResume.CurrentNodeKeys)
	}

	// Single-node retry on run_script -> attempt 2 succeeds -> notify_done -> instance succeeded!
	afterRetry, err := svc.RetryWorkflowInstance(ctx, prodInst.ID, "zhangwei", "网络恢复，单节点重试")
	if err != nil {
		t.Fatal(err)
	}
	if afterRetry.Status != wfStatusSucceeded {
		t.Fatalf("expected succeeded after retry, got status=%s err=%s", afterRetry.Status, afterRetry.ErrorMessage)
	}
	if attempts.Load() != 2 {
		t.Fatalf("expected exactly 2 script attempts, got %d", attempts.Load())
	}

	// Verify both failed and succeeded script executions are preserved in history with logs & exit_code.
	scriptExecs := 0
	foundSuccessLog := false
	for _, ex := range afterRetry.NodeExecutions {
		if ex.NodeKey == "run_script" {
			scriptExecs++
			if ex.Status == wfStatusSucceeded && strings.Contains(ex.LogsText, "all pods healthy") {
				foundSuccessLog = true
			}
		}
	}
	if scriptExecs != 2 || !foundSuccessLog {
		t.Fatalf("expected 2 preserved script execution rows and success log, count=%d foundLog=%v", scriptExecs, foundSuccessLog)
	}
}

func TestITSMTransferCommentWithdrawAndTriggerResolve(t *testing.T) {
	ctx := context.Background()
	svc := newWorkflowTestService()

	// Test Trigger Binding Resolve & Callback Hook
	resolved, err := svc.ResolveTriggerBinding(ctx, "app_release", map[string]any{"env": "prod", "tier": "P0"})
	if err != nil || !resolved.Matched || resolved.Definition.Code != "wf-prod-release" {
		t.Fatalf("unexpected trigger resolve: %+v err=%v", resolved, err)
	}
	notMatched, err := svc.ResolveTriggerBinding(ctx, "app_release", map[string]any{"env": "dev"})
	if err != nil || notMatched.Matched {
		t.Fatalf("expected dev app_release not to match prod binding: %+v err=%v", notMatched, err)
	}

	var releaseHookCalled bool
	svc.RegisterWorkflowActionCallback(workflow.ActionAppRelease, func(ctx context.Context, actCtx WorkflowActionContext) (map[string]any, error) {
		releaseHookCalled = true
		return map[string]any{"release_id": 9988, "app_code": actCtx.Params["app_code"], "external_ref": "rel:9988"}, nil
	})

	// Start via trigger event
	inst, err := svc.StartWorkflowByTrigger(ctx, "app_release", map[string]any{
		"app_code": "order-api",
		"env":      "prod",
		"tier":     "P1",
		"image":    "registry.local/order-api:v2.3.0",
	}, "xiaoming")
	if err != nil {
		t.Fatal(err)
	}
	if inst.TriggerEvent != "app_release" || inst.CurrentNodeKeys[0] != "approve_std" {
		t.Fatalf("unexpected trigger-started instance: event=%s keys=%v", inst.TriggerEvent, inst.CurrentNodeKeys)
	}

	// Comment
	commented, err := svc.CommentWorkflowInstance(ctx, inst.ID, "xiaoming", "请优先审批，含线上修复")
	if err != nil {
		t.Fatal(err)
	}
	foundComment := false
	for _, a := range commented.Activities {
		if a.Action == "comment" && strings.Contains(a.Content, "请优先审批") {
			foundComment = true
		}
	}
	if !foundComment {
		t.Fatal("comment activity not recorded")
	}

	// Transfer from limin to wangfang, then wangfang approves -> triggers app_release callback!
	transferred, err := svc.TransferWorkflowInstance(ctx, inst.ID, "limin", "wangfang", "请王芳代为审批")
	if err != nil {
		t.Fatal(err)
	}
	foundTransfer := false
	for _, a := range transferred.Activities {
		if a.Action == "transferred" {
			foundTransfer = true
		}
	}
	if !foundTransfer {
		t.Fatal("transfer activity not recorded")
	}
	done, err := svc.ApproveWorkflowInstance(ctx, inst.ID, "wangfang", "已核对，同意上线")
	if err != nil {
		t.Fatal(err)
	}
	if done.Status != wfStatusSucceeded || !releaseHookCalled {
		t.Fatalf("expected succeeded and callback invoked: status=%s hook=%v", done.Status, releaseHookCalled)
	}

	// Withdraw test
	inst2, err := svc.StartWorkflowInstance(ctx, StartWorkflowInstanceRequest{
		DefinitionCode: "wf-general-ops",
		FormData:       map[string]any{"title": "临时申请", "description": "稍后取消"},
	}, "xiaoming")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.WithdrawWorkflowInstance(ctx, inst2.ID, "limin", "not mine"); !errors.Is(err, ErrWorkflowForbidden) {
		t.Fatalf("expected non-requester withdraw forbidden, got %v", err)
	}
	withdrawn, err := svc.WithdrawWorkflowInstance(ctx, inst2.ID, "xiaoming", "需求取消")
	if err != nil || withdrawn.Status != wfStatusWithdrawn {
		t.Fatalf("expected withdrawn, got %+v err=%v", withdrawn, err)
	}
}

func TestITSMOpsScriptK8sJobSandboxAndSSRFWebhook(t *testing.T) {
	ctx := context.Background()
	svc := newWorkflowTestService()

	// 1. Test K8s Job non-privileged sandbox with fake.NewSimpleClientset()
	client := fake.NewSimpleClientset()
	client.PrependReactor("create", "jobs", func(action k8stesting.Action) (bool, runtime.Object, error) {
		job := action.(k8stesting.CreateAction).GetObject().(*batchv1.Job)
		job.UID = "job-uid-12345"
		job.Status.Succeeded = 1
		return false, nil, nil
	})
	svc.AttachOpsScriptK8sClient(client, "kubedock-ops-test")

	res, err := svc.executeOpsScript(ctx, OpsScript{
		Code:       "check-pod-health",
		Version:    1,
		Name:       "健康检查",
		Language:   "shell",
		Image:      "alpine:3.21",
		Content:    "echo ok",
		TimeoutSec: 60,
	}, map[string]string{
		"namespace": "prod-trade",
		"api_token": "super-secret-token-xyz",
		"PATH":      "/evil/path", // must be blocked from overriding PATH directly
	}, []string{"super-secret-token-xyz"}, 0, "", 60, "CHG-TEST-0001")
	if err != nil {
		t.Fatal(err)
	}
	if res.Mode != "k8s_job_sandbox" || res.ExitCode != 0 {
		t.Fatalf("unexpected k8s job result: %+v", res)
	}

	jobs, err := client.BatchV1().Jobs("kubedock-ops-test").List(ctx, metav1.ListOptions{})
	if err != nil || len(jobs.Items) != 1 {
		t.Fatalf("expected 1 created K8s Job, got %d err=%v", len(jobs.Items), err)
	}
	job := jobs.Items[0]
	podSpec := job.Spec.Template.Spec
	container := podSpec.Containers[0]
	if podSpec.SecurityContext == nil || podSpec.SecurityContext.RunAsNonRoot == nil || !*podSpec.SecurityContext.RunAsNonRoot {
		t.Fatal("expected RunAsNonRoot=true on ops script Pod")
	}
	if container.SecurityContext == nil || container.SecurityContext.AllowPrivilegeEscalation == nil || *container.SecurityContext.AllowPrivilegeEscalation {
		t.Fatal("expected AllowPrivilegeEscalation=false")
	}
	if container.SecurityContext.ReadOnlyRootFilesystem == nil || !*container.SecurityContext.ReadOnlyRootFilesystem {
		t.Fatal("expected ReadOnlyRootFilesystem=true")
	}
	if len(container.Command) != 2 || container.Command[0] != "sh" || container.Command[1] != "/ops-script/run.sh" {
		t.Fatalf("expected fixed non-interpolated script entrypoint, got %v", container.Command)
	}
	for _, ev := range container.Env {
		if ev.Name == "PATH" {
			t.Fatal("dangerous PATH env var was not blocked")
		}
	}
	if strings.Contains(res.LogsText, "super-secret-token-xyz") || res.SanitizedEnv["OPS_PARAM_API_TOKEN"] != "[REDACTED]" {
		t.Fatalf("secret leaked in script result: env=%+v logs=%s", res.SanitizedEnv, res.LogsText)
	}

	cms, err := client.CoreV1().ConfigMaps("kubedock-ops-test").List(ctx, metav1.ListOptions{})
	if err != nil || len(cms.Items) != 1 || len(cms.Items[0].OwnerReferences) != 1 || cms.Items[0].OwnerReferences[0].Kind != "Job" {
		t.Fatalf("expected script ConfigMap with Job OwnerReference, got %+v err=%v", cms.Items, err)
	}
	// Verify resource limits are set
	cpuLim := container.Resources.Limits[corev1.ResourceCPU]
	memLim := container.Resources.Limits[corev1.ResourceMemory]
	if cpuLim.IsZero() || memLim.IsZero() {
		t.Fatal("expected CPU and Memory limits on ops script container")
	}

	// 2. Test HTTP Webhook SSRF protection + JSON response capture
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ticket_ack": "OK-42", "received_method": r.Method})
	}))
	defer ts.Close()

	// By default SSRF protection denies loopback 127.0.0.1!
	t.Setenv("KUBEDOCK_ALLOW_PRIVATE_WEBHOOKS", "false")
	if _, _, err := svc.execHTTPWebhookAction(ctx, map[string]any{"url": ts.URL}); err == nil {
		t.Fatal("expected SSRF protection to block loopback webhook URL")
	}

	// With private webhooks explicitly allowed, JSON response is captured cleanly.
	t.Setenv("KUBEDOCK_ALLOW_PRIVATE_WEBHOOKS", "true")
	out, _, err := svc.execHTTPWebhookAction(ctx, map[string]any{
		"url":    ts.URL,
		"method": "POST",
		"body":   map[string]any{"hello": "world"},
	})
	if err != nil {
		t.Fatalf("expected allowed webhook to succeed: %v", err)
	}
	parsed, ok := out["json"].(map[string]any)
	if !ok || parsed["ticket_ack"] != "OK-42" {
		t.Fatalf("expected parsed JSON response, got %+v", out)
	}
}

func TestITSMWorkflowPostgresIntegrationEndToEnd(t *testing.T) {
	dsn := os.Getenv("KUBEDOCK_TEST_POSTGRES_DSN")
	if dsn == "" {
		dsn = os.Getenv("KUBEDOCK_TEST_DSN")
	}
	if dsn == "" {
		dsn = "postgres://kubedock:kubedock_dev_password@localhost:5432/kubedock?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	base, err := db.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Skipf("local PostgreSQL unavailable (%v); skipping PG16 integration test", err)
	}
	defer base.Close()

	schema := "itsm_wf_test_" + strings.ToLower(rand.Text())
	if _, err := base.IAMQueries().Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = base.IAMQueries().Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
	}()

	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()

	t.Setenv("KUBEDOCK_DEMO_AUTH", "true")
	t.Setenv("KUBEDOCK_SECRET_KEY", "test-itsm-workflow-secret-key-32-bytes")

	store, err := db.NewPostgresStore(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	svc := newWorkflowTestService()
	if err := svc.AttachStore(ctx, store, ""); err != nil {
		t.Fatal(err)
	}

	// E2E #1: Temporary IAM Permission Workflow -> Real PostgreSQL iam_bindings TTL issuance!
	tempInst, err := svc.StartWorkflowByTrigger(ctx, "iam_temp_access", map[string]any{
		"target_username": "xiaoming",
		"role_id":         string(RoleAppOwner),
		"scope_type":      "project",
		"scope_ref":       "trade-center",
		"ttl_hours":       2,
		"reason":          "PG16 集成测试临时提权",
	}, "xiaoming")
	if err != nil {
		t.Fatal(err)
	}
	if tempInst.Status != wfStatusWaitingApproval {
		t.Fatalf("expected waiting_approval, got %s", tempInst.Status)
	}

	// Approve as platform_admin zhangwei -> triggers real CreateIAMBinding!
	granted, err := svc.ApproveWorkflowInstance(ctx, tempInst.ID, "zhangwei", "审批通过，签发 2 小时临时权限")
	if err != nil {
		t.Fatal(err)
	}
	if granted.Status != wfStatusSucceeded {
		t.Fatalf("expected succeeded after IAM binding, got status=%s err=%s", granted.Status, granted.ErrorMessage)
	}

	var grantOut map[string]any
	for _, ex := range granted.NodeExecutions {
		if ex.NodeKey == "grant_iam" {
			grantOut = ex.Output
		}
	}
	if grantOut["mode"] != "iam_postgres" {
		t.Fatalf("expected real iam_postgres binding, got %+v", grantOut)
	}
	bindingIDFloat, ok := grantOut["binding_id"].(float64)
	if !ok || bindingIDFloat <= 0 {
		t.Fatalf("expected positive real binding_id, got %+v", grantOut)
	}

	// Verify real iam_bindings row exists in PostgreSQL with TTL!
	bindings, err := svc.ListIAMBindings(ctx, IAMBindingFilter{RoleID: string(RoleAppOwner), ScopeType: "project", ScopeRef: "trade-center"})
	if err != nil {
		t.Fatal(err)
	}
	foundBinding := false
	for _, b := range bindings {
		if b.ID == int64(bindingIDFloat) && b.ExpiresAt != nil && b.ExpiresAt.After(time.Now()) {
			foundBinding = true
			break
		}
	}
	if !foundBinding {
		t.Fatalf("real TTL IAM binding #%v not found in PostgreSQL iam_bindings: %+v", bindingIDFloat, bindings)
	}

	// E2E #2: Script + Timed Freeze + Resume + Retry + Restart Persistence in PG16!
	now := time.Now().UTC()
	fw, err := svc.CreateFreezeWindow(ctx, SaveFreezeWindowRequest{
		Name:         "PG 定时封网测试",
		Reason:       "发布窗口冻结",
		Environments: []string{"prod"},
		StartAt:      now.Add(-10 * time.Minute),
		EndAt:        now.Add(1 * time.Hour),
	}, "zhangwei")
	if err != nil {
		t.Fatal(err)
	}

	// Create custom script v1 & v2 to verify PG version increment
	sc1, err := svc.CreateOpsScript(ctx, CreateOpsScriptRequest{
		Code: "pg-audit-check", Name: "PG巡检", Language: "python", Content: "print('v1')",
	}, "zhangwei")
	if err != nil || sc1.Version != 1 {
		t.Fatalf("create script v1 failed: %+v %v", sc1, err)
	}
	sc2, err := svc.CreateOpsScript(ctx, CreateOpsScriptRequest{
		Code: "pg-audit-check", Name: "PG巡检v2", Language: "python", Content: "print('v2')",
	}, "zhangwei")
	if err != nil || sc2.Version != 2 {
		t.Fatalf("create script v2 failed: %+v %v", sc2, err)
	}

	// Start ops script workflow in prod -> approve -> blocked by PG timed freeze
	scriptInst, err := svc.StartWorkflowInstance(ctx, StartWorkflowInstanceRequest{
		DefinitionCode: "wf-ops-script-auto",
		Title:          "PG 生产运维脚本流",
		PlannedStartAt: &now,
		FormData: map[string]any{
			"env":           "prod",
			"script_code":   "pg-audit-check",
			"namespace":     "prod-trade",
			"simulate_fail": "true",
		},
	}, "xiaoming")
	if err != nil {
		t.Fatal(err)
	}
	for _, ex := range scriptInst.NodeExecutions {
		if ex.NodeKey == "approve_prod" {
			for _, approver := range ex.Assignees {
				scriptInst, err = svc.ApproveWorkflowInstance(ctx, scriptInst.ID, approver, "ok")
				if err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	if scriptInst.Status != wfStatusBlockedFreeze {
		t.Fatalf("expected blocked_by_freeze in PG, got %s", scriptInst.Status)
	}

	// Simulate service restart on a fresh KubeDockService attached to the SAME PostgreSQL schema!
	store2, err := db.NewPostgresStore(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer store2.Close()
	restarted := newWorkflowTestService()
	if err := restarted.AttachStore(ctx, store2, ""); err != nil {
		t.Fatal(err)
	}

	// Verify frozen instance, script versions, and freeze window survived restart!
	reloaded, err := restarted.GetWorkflowInstanceDetail(ctx, scriptInst.ID)
	if err != nil || reloaded.Status != wfStatusBlockedFreeze || reloaded.TicketNo != scriptInst.TicketNo {
		t.Fatalf("instance did not survive PG restart: %+v err=%v", reloaded, err)
	}
	reloadedScripts, err := restarted.ListOpsScriptVersions(ctx, "pg-audit-check")
	if err != nil || len(reloadedScripts) != 2 {
		t.Fatalf("script versions did not survive PG restart: %+v err=%v", reloadedScripts, err)
	}

	// Delete freeze window -> resume -> hits simulated fail -> clear simulate_fail via runner -> retry succeeds!
	if err := restarted.DeleteFreezeWindow(ctx, fw.ID, "zhangwei"); err != nil {
		t.Fatal(err)
	}
	failedAfterResume, err := restarted.ResumeWorkflowInstance(ctx, scriptInst.ID, "zhangwei", "已解封")
	if err != nil || failedAfterResume.Status != wfStatusFailed {
		t.Fatalf("expected failed script after resume (simulate_fail=true): status=%s err=%v", failedAfterResume.Status, err)
	}
	restarted.SetOpsScriptRunner(func(ctx context.Context, script OpsScript, params map[string]string, secrets []string) (ScriptExecResult, error) {
		return ScriptExecResult{
			ScriptCode: script.Code, ScriptVersion: script.Version, Language: script.Language,
			Mode: "dry_run_sandbox_mock", ExitCode: 0, ExternalRef: "pg-retry-ok",
			LogsText: "[dry-run/sandbox-mock] retry succeeded\n", LastOutput: "retry succeeded",
		}, nil
	})
	retried, err := restarted.RetryWorkflowInstance(ctx, scriptInst.ID, "zhangwei", "重试成功")
	if err != nil || retried.Status != wfStatusSucceeded {
		t.Fatalf("expected succeeded after PG retry: status=%s err=%v", retried.Status, err)
	}

	// Verify Change Calendar aggregation contains our planned workflow ticket!
	cal, err := restarted.GetChangeCalendar(ctx, now.Add(-1*time.Hour), now.Add(24*time.Hour))
	if err != nil || cal.Summary.PlannedWorkflowCount < 1 {
		t.Fatalf("expected planned workflow in calendar: %+v err=%v", cal.Summary, err)
	}
}
