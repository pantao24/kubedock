package service

import (
	"context"
	"net/http"
	"testing"

	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/ci"
	"github.com/kubedock/kubedock/internal/engine/dag"
	"github.com/kubedock/kubedock/internal/realtime"
	"github.com/kubedock/kubedock/internal/template"
)

func TestWebhookService(t *testing.T) {
	svc := newTestService()
	info, err := svc.GetAppWebhookInfo("order-api")
	if err != nil || info.SecretMasked == "" {
		t.Fatalf("webhook info: %+v %v", info, err)
	}
	for _, p := range []string{"github", "gitlab", "gitea"} {
		d, _, e := svc.SimulateAppWebhook("order-api", p, "main", "test push", "mock", "zhangwei")
		if e != nil || d.Status != "triggered" || !d.SignatureValid {
			t.Fatalf("%s simulation: %+v %v", p, d, e)
		}
	}
	old := svc.webhookSecrets["order-api"]
	fresh, err := svc.RotateAppWebhookSecret("order-api", "zhangwei")
	if err != nil || fresh == old {
		t.Fatal("secret did not rotate")
	}
	body := []byte(`{"ref":"refs/heads/main","after":"abc"}`)
	h := http.Header{}
	h.Set("X-GitHub-Event", "push")
	h.Set("X-Hub-Signature-256", "sha256=bad")
	d, _, _ := svc.HandleGitWebhook("github", "order-api", h, body, "mock")
	if d.Status != "rejected" || d.SignatureValid {
		t.Fatalf("invalid signature accepted: %+v", d)
	}
	info, err = svc.GetAppWebhookInfo("order-api")
	if err != nil || len(info.Deliveries) < 4 {
		t.Fatalf("history missing: %+v %v", info, err)
	}
}

func TestDriftServiceAndSyncGuardrails(t *testing.T) {
	svc := newTestService()
	report, err := svc.GetEnvDriftReport(context.Background(), "order-api", "dev")
	if err != nil || report.SyncStatus != "Synced" || report.LiveK8s || len(report.Resources) < 3 {
		t.Fatalf("mock drift report: %+v %v", report, err)
	}
	if _, err = svc.SyncEnvToDesired(context.Background(), "order-api", "dev", "auditor"); err == nil {
		t.Fatal("viewer sync should be denied")
	}
	if _, err = svc.SyncEnvToDesired(context.Background(), "order-api", "prod", "xiaoming"); err == nil {
		t.Fatal("developer prod sync should be denied")
	}
	if _, err = svc.SetFreezeWindow("zhangwei", true, "test freeze"); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.SyncEnvToDesired(context.Background(), "order-api", "prod", "zhangwei"); err == nil {
		t.Fatal("freeze should deny prod sync")
	}
	_, _ = svc.SetFreezeWindow("zhangwei", false, "")
	res, err := svc.SyncEnvToDesired(context.Background(), "order-api", "dev", "zhangwei")
	if err != nil || res.Report == nil || res.LiveMode {
		t.Fatalf("mock sync: %+v %v", res, err)
	}
	svc.mu.RLock()
	defer svc.mu.RUnlock()
	found := false
	for _, a := range svc.auditLogs {
		if a.Action == "sync_drift" && a.Status == "allowed" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("allowed sync audit record missing")
	}
}

func TestAdoptLiveToEnvRBACAndMockAudit(t *testing.T) {
	svc := newTestService()
	if _, e := svc.AdoptLiveToEnv(context.Background(), "order-api", "dev", "auditor"); e == nil {
		t.Fatal("viewer adoption should be blocked")
	}
	if _, e := svc.AdoptLiveToEnv(context.Background(), "order-api", "prod", "xiaoming"); e == nil {
		t.Fatal("developer prod adoption should be blocked")
	}
	res, e := svc.AdoptLiveToEnv(context.Background(), "order-api", "dev", "zhangwei")
	if e != nil || res.Report == nil || res.Report.SyncStatus != "Synced" || res.LiveMode {
		t.Fatalf("mock adopt: %+v %v", res, e)
	}
	svc.mu.RLock()
	defer svc.mu.RUnlock()
	found := false
	for _, a := range svc.auditLogs {
		if a.Action == "adopt_live_drift" && a.Status == "allowed" {
			found = true
		}
	}
	if !found {
		t.Fatal("adopt audit record missing")
	}
}

func newTestService() *KubeDockService {
	return NewKubeDockService(ci.NewMockRunner(), cd.NewMockDeployer(), realtime.NewHub())
}

func TestCreateAppAndYAMLPreviewDiff(t *testing.T) {
	svc := newTestService()

	app, err := svc.CreateApp(CreateAppRequest{
		Code:            "user-center",
		Name:            "用户中心服务",
		RepoURL:         "https://github.com/acme/user-center.git",
		DefaultBranch:   "main",
		ImageRepository: "ghcr.io/acme/user-center",
		RegistryType:    "ghcr (OCI V2)",
		Dockerfile: template.DockerfileConfig{
			Mode:           "template",
			Stack:          template.StackNode,
			RuntimeVersion: "22",
			Port:           3000,
		},
		PipelinePreset: "standard",
		DevStrategy:    cd.StrategyRolling,
		ProdStrategy:   cd.StrategyCanary,
		DevReplicas:    2,
		ProdReplicas:   4,
		ContainerPort:  3000,
		HealthPath:     "/health",
		CPURequest:     "500m",
		CPULimit:       "2000m",
		MemoryRequest:  "512Mi",
		MemoryLimit:    "2Gi",
		EnableIngress:  true,
		IngressHost:    "users.acme.dev",
		IngressTLS:     true,
	}, "zhangwei")
	if err != nil {
		t.Fatalf("CreateApp failed: %v", err)
	}
	if app.Code != "user-center" || len(app.Environments) != 2 {
		t.Fatalf("unexpected created app: %+v", app)
	}
	if app.Environments[0].Replicas != 2 || app.Environments[1].Replicas != 4 {
		t.Fatalf("expected dev=2 prod=4 replicas, got %d / %d", app.Environments[0].Replicas, app.Environments[1].Replicas)
	}
	if app.Environments[1].Manifest.CPULimit != "2000m" || app.Environments[1].Manifest.MemoryLimit != "2Gi" {
		t.Fatalf("unexpected prod manifest limits: %+v", app.Environments[1].Manifest)
	}

	preview, err := svc.PreviewEnvironmentYAML("user-center", "prod", UpdateEnvConfigRequest{
		Namespace: "prod-default",
		Strategy:  cd.StrategyCanary,
		Replicas:  5,
		Manifest: cd.ManifestConfig{
			Port:          3000,
			CPURequest:    "500m",
			CPULimit:      "1000m",
			MemoryRequest: "512Mi",
			MemoryLimit:   "1Gi",
			HealthPath:    "/health",
			EnableIngress: true,
			IngressHost:   "users.acme.dev",
			CanaryWeight:  20,
		},
	})
	if err != nil {
		t.Fatalf("PreviewEnvironmentYAML failed: %v", err)
	}
	if preview.Diff.Added == 0 {
		t.Fatalf("expected non-zero diff additions when changing replicas and adding ingress")
	}
}

func TestValidateAndUpdatePipelineCycleDetection(t *testing.T) {
	svc := newTestService()

	res := svc.ValidatePipeline("order-api", []dag.StepDef{
		{Key: "a", Name: "A", Type: dag.StepTypeContainer, DependsOn: []string{"b"}},
		{Key: "b", Name: "B", Type: dag.StepTypeContainer, DependsOn: []string{"a"}},
	})
	if res.Valid {
		t.Fatal("expected cycle to be rejected")
	}

	validSteps := []dag.StepDef{
		{Key: "clone", Name: "Clone", Type: dag.StepTypeContainer},
		{Key: "test", Name: "Test", Type: dag.StepTypeContainer, DependsOn: []string{"clone"}},
		{Key: "build", Name: "Build", Type: dag.StepTypeKanikoBuild, DependsOn: []string{"test"}},
	}
	updated, err := svc.UpdateAppPipeline("order-api", validSteps)
	if err != nil {
		t.Fatalf("UpdateAppPipeline failed: %v", err)
	}
	if len(updated.PipelineSteps) != 3 {
		t.Fatalf("expected 3 pipeline steps, got %d", len(updated.PipelineSteps))
	}
}

func TestGovernanceGuardrailsRBACFreezeAndSelfApprove(t *testing.T) {
	svc := newTestService()

	// Viewer cannot trigger runs
	if _, err := svc.TriggerRun("order-api", "main", cd.StrategyBlueGreen, "合规观察员"); err == nil {
		t.Fatal("expected viewer to be blocked from triggering runs")
	}

	// Developer cannot approve prod ticket
	if _, err := svc.DecideDemoApproval("demo:101", "小明", true, "LGTM"); err == nil {
		t.Fatal("expected developer to be blocked from approving prod")
	}

	// Non-owner AppOwner (李敏) cannot approve payment-core's pay-gateway
	if _, err := svc.DecideDemoApproval("demo:101", "李敏", true, "LGTM"); err == nil {
		t.Fatal("expected cross-team app owner to be blocked")
	}

	// Enable global freeze -> even Platform Admin 张伟 is blocked from approving prod
	if _, err := svc.SetFreezeWindow("张伟", true, "双11封网"); err != nil {
		t.Fatalf("SetFreezeWindow failed: %v", err)
	}
	if _, err := svc.DecideDemoApproval("demo:101", "张伟", true, "try during freeze"); err == nil {
		t.Fatal("expected prod approval to be blocked during global freeze")
	}

	// Disable freeze -> 张伟 completes 2/2 co-sign on demo:101
	if _, err := svc.SetFreezeWindow("张伟", false, "解除封网"); err != nil {
		t.Fatalf("disable freeze failed: %v", err)
	}
	item, err := svc.DecideDemoApproval("demo:101", "张伟", true, "复核通过")
	if err != nil {
		t.Fatalf("expected 张伟 approval to succeed: %v", err)
	}
	if item.Status != "approved" {
		t.Fatalf("expected approved status after 2/2 co-sign, got %s", item.Status)
	}
}

func TestCreateAndDeleteCustomEnvironment(t *testing.T) {
	svc := newTestService()

	env, err := svc.CreateEnvironment("order-api", CreateEnvRequest{
		Code:           "staging",
		Name:           "预发环境",
		Cluster:        "k8s-dev-cluster",
		Namespace:      "staging-trade",
		Strategy:       cd.StrategyBlueGreen,
		Replicas:       2,
		RequireApprove: true,
		Manifest: cd.ManifestConfig{
			Port:          8080,
			CPURequest:    "500m",
			CPULimit:      "1000m",
			MemoryRequest: "512Mi",
			MemoryLimit:   "1Gi",
		},
	}, "zhangwei")
	if err != nil {
		t.Fatalf("CreateEnvironment failed: %v", err)
	}
	if env.Code != "staging" || env.Namespace != "staging-trade" {
		t.Fatalf("unexpected env: %+v", env)
	}

	// Prod cannot be deleted
	if err := svc.DeleteEnvironment("order-api", "prod", "zhangwei"); err == nil {
		t.Fatal("expected prod deletion to be blocked")
	}
	// Custom staging can be deleted by admin
	if err := svc.DeleteEnvironment("order-api", "staging", "zhangwei"); err != nil {
		t.Fatalf("DeleteEnvironment staging failed: %v", err)
	}
}

func TestSREEnvironmentCatalogAndSwimlanes(t *testing.T) {
	svc := newTestService()

	// Developer opts in order-api to SRE-defined "qa" environment -> inherits cluster & namespace automatically
	qaEnv, err := svc.EnableAppEnvironment("order-api", "qa", "xiaoming")
	if err != nil {
		t.Fatalf("EnableAppEnvironment qa failed: %v", err)
	}
	if qaEnv.Cluster != "k8s-dev-cluster" || qaEnv.Namespace != "qa" {
		t.Fatalf("expected inherited cluster=k8s-dev-cluster ns=qa, got %s / %s", qaEnv.Cluster, qaEnv.Namespace)
	}

	// Swimlane on prod must be rejected by SRE policy
	if _, err := svc.CreateSwimlane("xiaoming", "lane-bad", "尝试生产泳道", "", "prod", 7); err == nil {
		t.Fatal("expected swimlane creation on prod to be rejected")
	}

	// Swimlane on dev succeeds and accepts incremental service deployment
	lane, err := svc.CreateSwimlane("xiaoming", "promo", "双12大促", "促销改造", "dev", 7)
	if err != nil {
		t.Fatalf("CreateSwimlane dev failed: %v", err)
	}
	if lane.Code != "lane-promo" || lane.HeaderValue != "lane-promo" {
		t.Fatalf("unexpected lane: %+v", lane)
	}
}

func TestOrgTeamsMergeOffboardingAndOrphanGuardrail(t *testing.T) {
	svc := newTestService()

	// 1. Rename team -> app automatically shows new team name & department
	if _, err := svc.UpdateTeam("zhangwei", "team-trade", "大交易研发部", "交易平台核心组", "李敏", ""); err != nil {
		t.Fatalf("UpdateTeam failed: %v", err)
	}
	orderApp, err := svc.GetApp("order-api")
	if err != nil {
		t.Fatalf("GetApp failed: %v", err)
	}
	if orderApp.PrimaryTeamName != "交易平台核心组" || orderApp.Department != "大交易研发部" {
		t.Fatalf("expected renamed team on app, got %s / %s", orderApp.Department, orderApp.PrimaryTeamName)
	}

	// 2. Merge team-growth into team-trade -> web-portal moves losslessly
	migratedApps, migratedMembers, err := svc.MergeTeams("zhangwei", "team-growth", "team-trade")
	if err != nil {
		t.Fatalf("MergeTeams failed: %v", err)
	}
	if migratedApps < 1 || migratedMembers < 1 {
		t.Fatalf("expected >=1 migrated app and member, got apps=%d members=%d", migratedApps, migratedMembers)
	}
	portalApp, err := svc.GetApp("web-portal")
	if err != nil {
		t.Fatalf("GetApp web-portal failed: %v", err)
	}
	if portalApp.PrimaryTeamID != "team-trade" || portalApp.PrimaryTeamName != "交易平台核心组" {
		t.Fatalf("expected web-portal merged into team-trade, got %s (%s)", portalApp.PrimaryTeamID, portalApp.PrimaryTeamName)
	}

	// 3. Mark 陈浩 (ID=3, primary owner of pay-gateway) as departed -> pay-gateway flagged as orphan & prod approval blocked
	if _, err := svc.SetMemberStatus("zhangwei", 3, "departed"); err != nil {
		t.Fatalf("SetMemberStatus departed failed: %v", err)
	}
	orphans := svc.ListOrphanServices()
	if len(orphans) != 1 || orphans[0].AppCode != "pay-gateway" {
		t.Fatalf("expected pay-gateway in orphan list, got %+v", orphans)
	}
	// Prod approval on demo:101 (pay-gateway) MUST be blocked while orphan
	if _, err := svc.DecideDemoApproval("demo:101", "zhangwei", true, "try approve orphan"); err == nil {
		t.Fatal("expected prod approval on orphan service pay-gateway to be blocked")
	}

	// 4. One-click batch handover 陈浩 -> 李敏 clears orphan state and restores Prod approval
	transferred, err := svc.HandoverMemberApps("zhangwei", "陈浩", "李敏")
	if err != nil {
		t.Fatalf("HandoverMemberApps failed: %v", err)
	}
	if transferred != 1 {
		t.Fatalf("expected 1 app handed over, got %d", transferred)
	}
	if len(svc.ListOrphanServices()) != 0 {
		t.Fatalf("expected 0 orphans after handover, got %+v", svc.ListOrphanServices())
	}
	// Prod approval now succeeds!
	item, err := svc.DecideDemoApproval("demo:101", "zhangwei", true, "交接完成后放行")
	if err != nil {
		t.Fatalf("expected prod approval to succeed after handover: %v", err)
	}
	if item.Status != "approved" {
		t.Fatalf("expected approved status, got %s", item.Status)
	}
}

func TestSplitTeamWithTransitionCollabAndDetachedOwnerReassign(t *testing.T) {
	svc := newTestService()

	// Split team-trade (members: 李敏 ID=2, 小明 ID=4; primary app: order-api owned by 李敏)
	// Move order-api & 小明 into new team-fulfillment, leaving 李敏 in team-trade (renamed 订单交易组).
	res, err := svc.SplitTeam("zhangwei", SplitTeamRequest{
		SourceTeamID:           "team-trade",
		RenameSourceName:       "订单交易组",
		NewTeamID:              "fulfillment",
		NewDepartment:          "电商研发部",
		NewTeamName:            "履约库存组",
		NewTeamLead:            "小明",
		NewTeamDescription:     "从交易核心组拆分出的履约与库存专项组",
		MoveAppCodes:           []string{"order-api"},
		MoveMemberIDs:          []int64{4}, // 小明
		KeepSourceAsCollab:     true,
		ReassignDetachedToLead: true,
	})
	if err != nil {
		t.Fatalf("SplitTeam failed: %v", err)
	}
	if res.NewTeam.ID != "team-fulfillment" || res.SourceTeam.Name != "订单交易组" {
		t.Fatalf("unexpected split teams: %+v", res)
	}
	if res.MovedApps != 1 || res.MovedMembers != 1 || res.ReassignedApps != 1 {
		t.Fatalf("expected movedApps=1 movedMembers=1 reassignedApps=1, got %+v", res)
	}

	app, err := svc.GetApp("order-api")
	if err != nil {
		t.Fatalf("GetApp order-api failed: %v", err)
	}
	if app.PrimaryTeamID != "team-fulfillment" || app.PrimaryTeamName != "履约库存组" {
		t.Fatalf("expected order-api moved to team-fulfillment, got %s (%s)", app.PrimaryTeamID, app.PrimaryTeamName)
	}
	if app.PrimaryOwner != "小明" || app.BackupOwner != "李敏" {
		t.Fatalf("expected primary=小明 backup=李敏 after detached owner reassign, got %s / %s", app.PrimaryOwner, app.BackupOwner)
	}
	hasSourceCollab := false
	for _, cid := range app.CollabTeamIDs {
		if cid == "team-trade" {
			hasSourceCollab = true
			break
		}
	}
	if !hasSourceCollab {
		t.Fatalf("expected source team-trade retained as transitional collab team, got %v", app.CollabTeamIDs)
	}
}

func TestCreateAppPerEnvironmentResourceConfigs(t *testing.T) {
	svc := newTestService()

	app, err := svc.CreateApp(CreateAppRequest{
		Code:        "inventory-svc",
		Name:        "库存服务",
		ProjectCode: "trade-center",
		EnabledEnvs: []string{"dev", "qa", "prod"},
		ContainerPort: 8080,
		HealthPath:  "/healthz",
		EnvConfigs: map[string]EnvResourceSpec{
			"dev": {
				Replicas:      1,
				Strategy:      cd.StrategyRolling,
				CPURequest:    "250m",
				CPULimit:      "500m",
				MemoryRequest: "256Mi",
				MemoryLimit:   "512Mi",
				EnableIngress: false,
			},
			"qa": {
				Replicas:      1,
				Strategy:      cd.StrategyRolling,
				CPURequest:    "250m",
				CPULimit:      "500m",
				MemoryRequest: "256Mi",
				MemoryLimit:   "512Mi",
				EnableIngress: true,
				IngressHost:   "inventory.qa.local",
				IngressTLS:    false,
			},
			"prod": {
				Replicas:      3,
				Strategy:      cd.StrategyCanary,
				CPURequest:    "1000m",
				CPULimit:      "2000m",
				MemoryRequest: "1Gi",
				MemoryLimit:   "2Gi",
				EnableIngress: true,
				IngressHost:   "inventory.acme.dev",
				IngressTLS:    true,
			},
		},
	}, "zhangwei")
	if err != nil {
		t.Fatalf("CreateApp with EnvConfigs failed: %v", err)
	}
	if len(app.Environments) != 3 {
		t.Fatalf("expected 3 environments, got %d", len(app.Environments))
	}
	devEnv := findEnv(app, "dev")
	prodEnv := findEnv(app, "prod")
	if devEnv.Replicas != 1 || devEnv.Manifest.CPULimit != "500m" || devEnv.Manifest.MemoryLimit != "512Mi" || devEnv.Manifest.EnableIngress {
		t.Fatalf("unexpected dev config: %+v", devEnv)
	}
	if prodEnv.Replicas != 3 || prodEnv.Strategy != cd.StrategyCanary || prodEnv.Manifest.CPULimit != "2000m" || prodEnv.Manifest.MemoryLimit != "2Gi" || !prodEnv.Manifest.IngressTLS {
		t.Fatalf("unexpected prod config: %+v", prodEnv)
	}

	// Exceeding SRE dev max replicas (4) should be rejected
	if _, err := svc.CreateApp(CreateAppRequest{
		Code:        "too-big-dev",
		Name:        "超限测试",
		ProjectCode: "trade-center",
		EnabledEnvs: []string{"dev"},
		EnvConfigs: map[string]EnvResourceSpec{
			"dev": {Replicas: 9, CPURequest: "250m", CPULimit: "500m", MemoryRequest: "256Mi", MemoryLimit: "512Mi"},
		},
	}, "zhangwei"); err == nil {
		t.Fatal("expected dev replicas exceeding SRE max_replicas=4 to fail")
	}
}
