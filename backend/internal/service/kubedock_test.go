package service

import (
	"testing"

	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/ci"
	"github.com/kubedock/kubedock/internal/engine/dag"
	"github.com/kubedock/kubedock/internal/realtime"
	"github.com/kubedock/kubedock/internal/template"
)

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
	})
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
