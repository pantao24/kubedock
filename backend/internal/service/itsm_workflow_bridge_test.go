package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kubedock/kubedock/internal/db"
	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/workflow"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/fake"
)

func TestAppReleaseTriggerBindingPromoteE2EClosedLoop(t *testing.T) {
	ctx := context.Background()
	s, client, env := setupBlueGreenEnv(t, "prod")

	// 1. Create a custom 2-stage approval workflow definition and bind it to app_release for order-api/prod.
	customDef, err := s.CreateWorkflowDefinition(ctx, CreateWorkflowDefinitionRequest{
		Code:       "wf-custom-order-prod",
		Name:       "订单核心服务二级发布审批流",
		Category:   "release_approval",
		RiskLevel:  "high",
		SLAMinutes: 480,
		FormSchema: []workflow.FormField{
			{Key: "app_code", Label: "目标应用", Type: "app_select", Required: true},
			{Key: "env", Label: "目标环境", Type: "env_select", Required: true},
			{Key: "tier", Label: "服务等级", Type: "text", Required: true},
			{Key: "image", Label: "发布镜像", Type: "text", Required: true},
			{Key: "reason", Label: "变更说明", Type: "textarea", Required: false},
		},
		Graph: workflow.Graph{
			Nodes: []workflow.Node{
				{Key: "start", Type: workflow.NodeStart, Name: "发起生产晋级"},
				{Key: "approve_l1", Type: workflow.NodeApproval, Name: "一级 Owner 审批", Approval: &workflow.ApprovalConfig{
					Mode: "any", Approvers: []string{"limin"}, ForbidSelfApprove: true, TimeoutHours: 8,
				}},
				{Key: "approve_l2", Type: workflow.NodeApproval, Name: "二级 SRE 终审", Approval: &workflow.ApprovalConfig{
					Mode: "any", Approvers: []string{"zhangwei"}, ForbidSelfApprove: true, TimeoutHours: 8,
				}},
				{Key: "freeze_gate", Type: workflow.NodeFreezeGate, Name: "生产封网校验", FreezeGate: &workflow.FreezeGateConfig{
					EnvironmentExpr: "{{form.env}}", AllowEmergencyRollback: true,
				}},
				{Key: "exec_release", Type: workflow.NodeServiceTask, Name: "自动回调发布", ServiceTask: &workflow.ServiceTaskConfig{
					Action: workflow.ActionAppRelease,
					Params: map[string]any{
						"app_code": "{{form.app_code}}",
						"env":      "{{form.env}}",
						"image":    "{{form.image}}",
					},
				}},
				{Key: "notify_done", Type: workflow.NodeServiceTask, Name: "结果通知", ServiceTask: &workflow.ServiceTaskConfig{
					Action: workflow.ActionNotify,
					Params: map[string]any{
						"title":   "自定义发布审批流已完成：{{form.app_code}}",
						"summary": "镜像 {{form.image}} 已通过两级审批并自动回调落地发布",
					},
				}},
			},
			Edges: []workflow.Edge{
				{From: "start", To: "approve_l1"},
				{From: "approve_l1", To: "approve_l2"},
				{From: "approve_l2", To: "freeze_gate"},
				{From: "freeze_gate", To: "exec_release"},
				{From: "exec_release", To: "notify_done"},
			},
		},
	}, "zhangwei")
	if err != nil {
		t.Fatalf("create custom workflow definition failed: %v", err)
	}

	binding, err := s.CreateTriggerBinding(ctx, SaveTriggerBindingRequest{
		TriggerEvent:    "app_release",
		Name:            "order-api 生产发布绑定自定义二级流",
		Priority:        5, // Higher priority than built-in priority 10
		MatchConditions: map[string]any{"app_code": "order-api", "env": "prod"},
		DefinitionCode:  customDef.Code,
	}, "zhangwei")
	if err != nil || binding.ID <= 0 {
		t.Fatalf("create trigger binding failed: %+v err=%v", binding, err)
	}

	// 2. Register an immutable artifact and trigger PromoteArtifact to prod as xiaoming.
	const digest = "sha256:9999888877776666555544443333222211110000aaaabbbbccccddddeeeeffff"
	s.mu.Lock()
	artID := s.nextArtID
	s.nextArtID++
	s.artifacts = append(s.artifacts, Artifact{
		ID:            artID,
		AppCode:       "order-api",
		RunID:         301,
		Tag:           "v3.1.0",
		FullImage:     "ghcr.io/acme/order-api:v3.1.0",
		Digest:        digest,
		Branch:        "release/3.1",
		Commit:        "fedcba9",
		ExecutionMode: "k8s_kaniko",
		CreatedAt:     time.Now(),
	})
	s.mu.Unlock()

	res, err := s.PromoteArtifact(ctx, "order-api", artID, PromoteArtifactRequest{
		TargetEnv: "prod",
		Reason:    "核心交易大版本晋级生产",
	}, "xiaoming")
	if err != nil {
		t.Fatalf("PromoteArtifact prod failed: %v", err)
	}
	if res.Mode != "waiting_approval" || res.Run == nil || res.WorkflowInstanceID <= 0 || !strings.HasPrefix(res.WorkflowTicketNo, "CHG-") {
		t.Fatalf("expected auto-created CHG workflow instance on promote, got %+v", res)
	}

	detail, err := s.GetWorkflowInstanceDetail(ctx, res.WorkflowInstanceID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.DefinitionCode != customDef.Code || detail.Status != wfStatusWaitingApproval || len(detail.CurrentNodeKeys) != 1 || detail.CurrentNodeKeys[0] != "approve_l1" {
		t.Fatalf("unexpected workflow instance state: code=%s status=%s keys=%v", detail.DefinitionCode, detail.Status, detail.CurrentNodeKeys)
	}

	// 3. Verify Dashboard summary surfaces this CHG ticket for limin with WorkflowInstanceID & no duplicate legacy rel ticket!
	limin, ok := s.Authenticate("", "limin")
	if !ok {
		t.Fatal("missing limin user")
	}
	dash, err := s.Dashboard(ctx, limin)
	if err != nil {
		t.Fatal(err)
	}
	foundWFOnDash := false
	for _, pt := range dash.PendingTickets {
		if pt.WorkflowInstanceID == res.WorkflowInstanceID && pt.TicketID == res.WorkflowTicketNo {
			foundWFOnDash = true
		}
		if strings.HasPrefix(pt.TicketID, "rel:") && strings.Contains(pt.TicketID, "approve-prod") {
			t.Fatalf("duplicate legacy rel ticket leaked alongside workflow ticket on dashboard: %+v", dash.PendingTickets)
		}
	}
	if !foundWFOnDash || dash.PendingTicketCount < 1 {
		t.Fatalf("expected workflow ticket %s on limin dashboard: %+v", res.WorkflowTicketNo, dash.PendingTickets)
	}

	// 4. Approve L1 (limin) -> advances to L2 (zhangwei).
	afterL1, err := s.ApproveWorkflowInstance(ctx, res.WorkflowInstanceID, "limin", "应用负责人核对通过")
	if err != nil {
		t.Fatalf("L1 approve failed: %v", err)
	}
	if afterL1.Status != wfStatusWaitingApproval || afterL1.CurrentNodeKeys[0] != "approve_l2" {
		t.Fatalf("expected waiting at approve_l2, got status=%s keys=%v", afterL1.Status, afterL1.CurrentNodeKeys)
	}

	// 5. Approve L2 (zhangwei) -> passes freeze_gate -> executes live app_release callback -> lands Blue-Green preview!
	afterL2, err := s.ApproveWorkflowInstance(ctx, res.WorkflowInstanceID, "zhangwei", "SRE 终审放行")
	if err != nil {
		t.Fatalf("L2 approve failed: %v", err)
	}
	if afterL2.Status != wfStatusSucceeded {
		t.Fatalf("expected workflow succeeded after L2 approve, got status=%s err=%s", afterL2.Status, afterL2.ErrorMessage)
	}

	// Verify live_hook output on exec_release node.
	var execOut map[string]any
	for _, ex := range afterL2.NodeExecutions {
		if ex.NodeKey == "exec_release" {
			execOut = ex.Output
		}
	}
	if execOut["callback_mode"] != "live_hook" || execOut["status"] != "released" {
		t.Fatalf("expected live_hook released output on exec_release, got %+v", execOut)
	}
	if int64Value(execOut["release_id"]) <= 0 {
		t.Fatalf("expected positive release_id in exec_release output, got %+v", execOut)
	}

	// Verify linked PipelineRun finished as succeeded and K8s green preview deployed with exact immutable digest!
	finalRun := waitForRun(t, s, res.Run.ID, "succeeded")
	if finalRun.Status != "succeeded" {
		t.Fatalf("expected linked promotion run succeeded, got %+v", finalRun)
	}
	wantImg := "ghcr.io/acme/order-api@" + digest
	greenDep, err := client.AppsV1().Deployments(env.Namespace).Get(ctx, "order-api-green", metav1.GetOptions{})
	if err != nil || greenDep.Spec.Template.Spec.Containers[0].Image != wantImg {
		t.Fatalf("expected K8s green preview Deployment image %q, got %+v err=%v", wantImg, greenDep, err)
	}
	primarySvc, _ := client.CoreV1().Services(env.Namespace).Get(ctx, "order-api", metav1.GetOptions{})
	if primarySvc.Spec.Selector["color"] != "blue" {
		t.Fatalf("primary service must stay blue until explicit cutover, got %#v", primarySvc.Spec.Selector)
	}
}

func TestAppReleaseWorkflowRejectAndWithdrawAbortsPipeline(t *testing.T) {
	ctx := context.Background()
	s, client, env := setupBlueGreenEnv(t, "prod")

	const digest = "sha256:1234123412341234123412341234123412341234123412341234123412341234"
	s.mu.Lock()
	artID := s.nextArtID
	s.nextArtID++
	s.artifacts = append(s.artifacts, Artifact{
		ID:            artID,
		AppCode:       "order-api",
		RunID:         401,
		Tag:           "v3.2.0-rc1",
		FullImage:     "ghcr.io/acme/order-api:v3.2.0-rc1",
		Digest:        digest,
		Branch:        "main",
		Commit:        "aaa1111",
		ExecutionMode: "k8s_kaniko",
		CreatedAt:     time.Now(),
	})
	s.mu.Unlock()

	// Case A: Reject workflow instance -> aborts linked promotion run safely!
	res1, err := s.PromoteArtifact(ctx, "order-api", artID, PromoteArtifactRequest{TargetEnv: "prod", Reason: "待驳回测试"}, "xiaoming")
	if err != nil || res1.WorkflowInstanceID <= 0 || res1.Run == nil {
		t.Fatalf("promote #1 failed: %+v err=%v", res1, err)
	}
	rejected, err := s.RejectWorkflowInstance(ctx, res1.WorkflowInstanceID, "zhangwei", "压测指标未达标")
	if err != nil || rejected.Status != wfStatusRejected {
		t.Fatalf("reject workflow failed: %+v err=%v", rejected, err)
	}
	run1 := waitForRun(t, s, res1.Run.ID, "rejected")
	if run1.Status != "rejected" {
		t.Fatalf("expected run1 rejected after workflow rejection, got %s", run1.Status)
	}

	// Case B: Withdraw workflow instance -> aborts linked promotion run safely!
	res2, err := s.PromoteArtifact(ctx, "order-api", artID, PromoteArtifactRequest{TargetEnv: "prod", Reason: "待撤回测试"}, "xiaoming")
	if err != nil || res2.WorkflowInstanceID <= 0 || res2.Run == nil {
		t.Fatalf("promote #2 failed: %+v err=%v", res2, err)
	}
	withdrawn, err := s.WithdrawWorkflowInstance(ctx, res2.WorkflowInstanceID, "xiaoming", "发现配置遗漏自行撤回")
	if err != nil || withdrawn.Status != wfStatusWithdrawn {
		t.Fatalf("withdraw workflow failed: %+v err=%v", withdrawn, err)
	}
	run2 := waitForRun(t, s, res2.Run.ID, "rejected")
	if run2.Status != "rejected" {
		t.Fatalf("expected run2 rejected after workflow withdrawal, got %s", run2.Status)
	}

	// Verify green preview Deployment was NEVER created.
	if _, err := client.AppsV1().Deployments(env.Namespace).Get(ctx, "order-api-green", metav1.GetOptions{}); err == nil {
		t.Fatal("green preview deployment should NOT have been created when workflow was rejected/withdrawn")
	}
}

func TestPipelineTriggerRunAutoBindsAppReleaseWorkflow(t *testing.T) {
	ctx := context.Background()
	s := newTestService()

	runID := startProductionRun(t, s, true)

	// Wait briefly for the auto-triggered workflow instance to be persisted.
	var wfInst *WorkflowInstance
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		instances, listErr := s.ListWorkflowInstances(ctx, db.WorkflowInstanceFilter{Limit: 50})
		if listErr == nil {
			for i := range instances {
				if instances[i].TriggerEvent != "app_release" {
					continue
				}
				if trig, ok := instances[i].Variables["trigger"].(map[string]any); ok && int64Value(trig["run_id"]) == runID {
					cp := instances[i]
					wfInst = &cp
					break
				}
			}
		}
		if wfInst != nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if wfInst == nil {
		t.Fatalf("expected pipeline run #%d to auto-create an app_release workflow instance", runID)
	}

	// Approve all assignees on the active approval node of wf-prod-release (P0 dual-approval).
	detail, err := s.GetWorkflowInstanceDetail(ctx, wfInst.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, ex := range detail.NodeExecutions {
		if ex.Status == wfStatusWaitingApproval {
			for _, approver := range ex.Assignees {
				detail, err = s.ApproveWorkflowInstance(ctx, wfInst.ID, approver, "同意流水线生产发布")
				if err != nil {
					t.Fatalf("approve %s failed: %v", approver, err)
				}
			}
		}
	}
	if detail.Status != wfStatusSucceeded {
		t.Fatalf("expected workflow succeeded, got status=%s err=%s", detail.Status, detail.ErrorMessage)
	}

	finalRun := waitForRun(t, s, runID, "succeeded")
	if finalRun.Status != "succeeded" {
		t.Fatalf("expected pipeline run #%d succeeded after workflow approval, got %s", runID, finalRun.Status)
	}
}

func TestK8sChangeWorkflowRealExecutorClosedLoop(t *testing.T) {
	ctx := context.Background()
	s := newTestService()

	replicas := int32(2)
	client := fake.NewSimpleClientset(
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "prod-trade"}},
		&appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{
				Name:            "order-api",
				Namespace:       "prod-trade",
				UID:             types.UID("dep-uid-1001"),
				ResourceVersion: "10",
				Labels:          map[string]string{"app": "order-api", "kubedock.io/managed-by": "kubedock"},
			},
			Spec: appsv1.DeploymentSpec{
				Replicas: &replicas,
				Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "order-api"}},
				Template: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "order-api"}},
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{{Name: "order-api", Image: "ghcr.io/acme/order-api:v1.4.0"}},
					},
				},
			},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "order-api-pod-1",
				Namespace: "prod-trade",
				UID:       types.UID("pod-uid-2001"),
			},
			Spec: corev1.PodSpec{
				Containers: []corev1.Container{{Name: "order-api", Image: "ghcr.io/acme/order-api:v1.4.0"}},
			},
		},
		&corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{
				Name:            "order-cfg",
				Namespace:       "prod-trade",
				UID:             types.UID("cm-uid-3001"),
				ResourceVersion: "5",
			},
			Data: map[string]string{"OLD_KEY": "1"},
		},
	)
	d := cd.NewK8sDeployerFromClient(client, 2*time.Second, true)
	s.AttachK8sDeployer(d, "fake-1.30", 1)

	// Find local cluster ID.
	var clusterID int64 = 1
	for _, c := range s.ListClusters() {
		if c.Name == localCluster {
			clusterID = c.ID
			break
		}
	}

	// 1. Trigger k8s_prod_scale -> approve -> executes real ScaleIfUnchanged to 5 replicas!
	scaleInst, err := s.StartWorkflowByTrigger(ctx, "k8s_prod_scale", map[string]any{
		"env":             "prod",
		"cluster_id":      clusterID,
		"namespace":       "prod-trade",
		"resource_name":   "order-api",
		"change_kind":     "prod_scale",
		"target_replicas": 5,
		"reason":          "大促峰值扩容到 5 副本",
	}, "xiaoming")
	if err != nil {
		t.Fatalf("start k8s_prod_scale failed: %v", err)
	}
	scaleDone, err := s.ApproveWorkflowInstance(ctx, scaleInst.ID, "zhangwei", "批准扩容")
	if err != nil || scaleDone.Status != wfStatusSucceeded {
		t.Fatalf("approve k8s_prod_scale failed: status=%v err=%v", scaleDone, err)
	}
	depAfter, err := client.AppsV1().Deployments("prod-trade").Get(ctx, "order-api", metav1.GetOptions{})
	if err != nil || depAfter.Spec.Replicas == nil || *depAfter.Spec.Replicas != 5 {
		t.Fatalf("expected live K8s Deployment scaled to 5, got %+v err=%v", depAfter, err)
	}

	// 2. Trigger k8s_prod_exec -> approve -> grants 30m succeeded ChangeRequest for Pod Exec!
	execInst, err := s.StartWorkflowByTrigger(ctx, "k8s_prod_exec", map[string]any{
		"env":           "prod",
		"cluster_id":    clusterID,
		"namespace":     "prod-trade",
		"resource_name": "order-api-pod-1",
		"container":     "order-api",
		"change_kind":   "prod_exec",
		"reason":        "线上排查 JVM 线程栈",
	}, "xiaoming")
	if err != nil {
		t.Fatalf("start k8s_prod_exec failed: %v", err)
	}
	execDone, err := s.ApproveWorkflowInstance(ctx, execInst.ID, "zhangwei", "批准限时 Exec")
	if err != nil || execDone.Status != wfStatusSucceeded {
		t.Fatalf("approve k8s_prod_exec failed: %+v err=%v", execDone, err)
	}
	changes, err := s.ListChangeRequests(ctx, "succeeded", "zhangwei")
	if err != nil {
		t.Fatal(err)
	}
	foundExecWindow := false
	for _, ch := range changes {
		if ch.Kind == "prod_exec" && ch.ResourceName == "order-api-pod-1" && ch.ExecUntil.After(time.Now()) {
			foundExecWindow = true
			break
		}
	}
	if !foundExecWindow {
		t.Fatalf("expected active succeeded prod_exec ChangeRequest after workflow approval, got %+v", changes)
	}

	// 3. ConfigMap write via wf-k8s-prod-change -> executes real ApplyApprovedWrite!
	cmInst, err := s.StartWorkflowInstance(ctx, StartWorkflowInstanceRequest{
		DefinitionCode: "wf-k8s-prod-change",
		Title:          "更新生产 ConfigMap 开关",
		FormData: map[string]any{
			"env":           "prod",
			"cluster_id":    clusterID,
			"namespace":     "prod-trade",
			"resource_name": "order-cfg",
			"change_kind":   "prod_configmap_write",
			"reason":        "开启降级开关",
		},
		TriggerContext: map[string]any{
			"data": map[string]string{"OLD_KEY": "1", "CIRCUIT_BREAKER": "enabled"},
		},
	}, "xiaoming")
	if err != nil {
		t.Fatalf("start configmap workflow failed: %v", err)
	}
	cmDone, err := s.ApproveWorkflowInstance(ctx, cmInst.ID, "zhangwei", "批准配置变更")
	if err != nil || cmDone.Status != wfStatusSucceeded {
		t.Fatalf("approve configmap workflow failed: %+v err=%v", cmDone, err)
	}
	cmAfter, err := client.CoreV1().ConfigMaps("prod-trade").Get(ctx, "order-cfg", metav1.GetOptions{})
	if err != nil || cmAfter.Data["CIRCUIT_BREAKER"] != "enabled" {
		t.Fatalf("expected live ConfigMap updated, got %+v err=%v", cmAfter, err)
	}
}

func TestDashboardSummaryTimedFreezeAndPendingWorkflowInstances(t *testing.T) {
	ctx := context.Background()
	s := newTestService()
	admin, ok := s.Authenticate("", "zhangwei")
	if !ok {
		t.Fatal("missing admin user")
	}

	// Baseline: global freeze is disabled, no active timed freeze windows.
	dash0, err := s.Dashboard(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	if dash0.GovernanceAlerts.Freeze.Enabled {
		t.Fatalf("expected freeze disabled initially, got %+v", dash0.GovernanceAlerts.Freeze)
	}

	// Create an active timed freeze window covering prod right now!
	now := time.Now().UTC()
	fw, err := s.CreateFreezeWindow(ctx, SaveFreezeWindowRequest{
		Name:         "年末核心封网窗口",
		Reason:       "年末财务结账禁止生产变更",
		Environments: []string{"prod"},
		StartAt:      now.Add(-15 * time.Minute),
		EndAt:        now.Add(2 * time.Hour),
	}, "zhangwei")
	if err != nil {
		t.Fatal(err)
	}

	// Start a general workflow ticket waiting for approval.
	inst, err := s.StartWorkflowInstance(ctx, StartWorkflowInstanceRequest{
		DefinitionCode: "wf-general-ops",
		Title:          "开通生产只读监控面板",
		FormData: map[string]any{
			"title":       "开通生产只读监控面板",
			"env":         "prod",
			"urgency":     "high",
			"description": "排查订单延迟需要只读监控视角",
		},
	}, "xiaoming")
	if err != nil {
		t.Fatal(err)
	}

	dash1, err := s.Dashboard(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	if !dash1.GovernanceAlerts.Freeze.Enabled || !strings.Contains(dash1.GovernanceAlerts.Freeze.Reason, "年末核心封网窗口") {
		t.Fatalf("expected active timed freeze reflected in dashboard governance_alerts.freeze, got %+v", dash1.GovernanceAlerts.Freeze)
	}
	foundInst := false
	for _, pt := range dash1.PendingTickets {
		if pt.WorkflowInstanceID == inst.ID && pt.TicketID == inst.TicketNo {
			foundInst = true
			break
		}
	}
	if !foundInst || dash1.PendingTicketCount <= dash0.PendingTicketCount {
		t.Fatalf("expected workflow instance #%d (%s) in dashboard pending_tickets; before=%d after=%d list=%+v",
			inst.ID, inst.TicketNo, dash0.PendingTicketCount, dash1.PendingTicketCount, dash1.PendingTickets)
	}

	// Delete the timed freeze window -> dashboard freeze alert turns off automatically!
	if err := s.DeleteFreezeWindow(ctx, fw.ID, "zhangwei"); err != nil {
		t.Fatal(err)
	}
	dash2, err := s.Dashboard(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	if dash2.GovernanceAlerts.Freeze.Enabled {
		t.Fatalf("expected freeze disabled after deleting timed window, got %+v", dash2.GovernanceAlerts.Freeze)
	}
}
