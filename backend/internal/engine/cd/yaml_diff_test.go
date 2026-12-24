package cd

import (
	"strings"
	"testing"
)

func TestComputeSemanticDiffComprehensive(t *testing.T) {
	const oldSecret = "old-super-secret-api-token-999"
	const newSecret = "new-super-secret-api-token-888"

	oldYAML := RenderDeploymentYAML(DeploySpec{
		ReleaseID:    10,
		AppCode:      "order-api",
		Namespace:    "prod-trade",
		WorkloadName: "order-api",
		Image:        "ghcr.io/acme/order-api:v1.4.0",
		Strategy:     StrategyRolling,
		Replicas:     2,
		Manifest: ManifestConfig{
			Port:          8080,
			CPURequest:    "250m",
			CPULimit:      "500m",
			MemoryRequest: "256Mi",
			MemoryLimit:   "512Mi",
			HealthPath:    "/healthz",
			EnableIngress: true,
			IngressHost:   "order-api.qa.local",
			EnvVars: []EnvVarSpec{
				{Key: "APP_ENV", Value: "qa", IsSecret: false},
				{Key: "LOG_LEVEL", Value: "debug", IsSecret: false},
				{Key: "OLD_FLAG", Value: "true", IsSecret: false},
				{Key: "API_TOKEN", Value: oldSecret, IsSecret: false},
				{Key: "DB_DSN", Value: "", IsSecret: true},
			},
		},
	}, "blue")

	newYAML := RenderDeploymentYAML(DeploySpec{
		ReleaseID:    11,
		AppCode:      "order-api",
		Namespace:    "prod-trade",
		WorkloadName: "order-api",
		Image:        "ghcr.io/acme/order-api:v1.5.0",
		Strategy:     StrategyBlueGreen,
		Replicas:     4,
		Manifest: ManifestConfig{
			Port:          8080,
			CPURequest:    "500m",
			CPULimit:      "1000m",
			MemoryRequest: "512Mi",
			MemoryLimit:   "1Gi",
			HealthPath:    "/healthz",
			EnableIngress: true,
			IngressHost:   "order-api.acme.dev",
			IngressTLS:    true,
			EnvVars: []EnvVarSpec{
				{Key: "APP_ENV", Value: "qa", IsSecret: false},
				{Key: "LOG_LEVEL", Value: "info", IsSecret: false},
				{Key: "NEW_FEATURE", Value: "enabled", IsSecret: false},
				{Key: "API_TOKEN", Value: newSecret, IsSecret: false},
				{Key: "DB_DSN", Value: "", IsSecret: true},
				{Key: "STRIPE_SECRET_KEY", Value: "", IsSecret: true},
			},
		},
	}, "green")

	changes := ComputeSemanticDiff(oldYAML, newYAML)
	if len(changes) == 0 {
		t.Fatal("expected semantic changes, got empty slice")
	}

	byFieldKey := make(map[string]SemanticChange, len(changes))
	for _, ch := range changes {
		k := ch.Field
		if ch.Key != "" {
			k += ":" + ch.Key
		}
		byFieldKey[k] = ch

		// Sensitive values must NEVER leak into any field or summary.
		for _, leaked := range []string{oldSecret, newSecret} {
			if strings.Contains(ch.OldValue, leaked) || strings.Contains(ch.NewValue, leaked) || strings.Contains(ch.Summary, leaked) {
				t.Fatalf("sensitive value leaked in change %+v", ch)
			}
		}
	}

	assertChange := func(key, wantOld, wantNew string, wantMasked bool) {
		t.Helper()
		ch, ok := byFieldKey[key]
		if !ok {
			t.Fatalf("missing expected semantic change %q; got %+v", key, changes)
		}
		if ch.OldValue != wantOld || ch.NewValue != wantNew || ch.Masked != wantMasked {
			t.Fatalf("change %q mismatch: got old=%q new=%q masked=%v, want old=%q new=%q masked=%v",
				key, ch.OldValue, ch.NewValue, ch.Masked, wantOld, wantNew, wantMasked)
		}
	}

	assertChange("image", "ghcr.io/acme/order-api:v1.4.0", "ghcr.io/acme/order-api:v1.5.0", false)
	assertChange("replicas", "2", "4", false)
	assertChange("strategy", "rolling", "blue_green", false)
	assertChange("cpu_request", "250m", "500m", false)
	assertChange("cpu_limit", "500m", "1", false)
	assertChange("memory_request", "256Mi", "512Mi", false)
	assertChange("memory_limit", "512Mi", "1Gi", false)
	assertChange("env_changed:LOG_LEVEL", "debug", "info", false)
	assertChange("env_added:NEW_FEATURE", "", "enabled", false)
	assertChange("env_removed:OLD_FLAG", "true", "", false)
	assertChange("env_changed:API_TOKEN", "***", "***", true)
	assertChange("env_added:STRIPE_SECRET_KEY", "", "***", true)
	assertChange("ingress_host", "order-api.qa.local", "order-api.acme.dev", false)

	// Unchanged APP_ENV and DB_DSN should not appear.
	if _, ok := byFieldKey["env_changed:APP_ENV"]; ok {
		t.Fatal("unchanged APP_ENV should not appear in semantic diff")
	}
	if _, ok := byFieldKey["env_changed:DB_DSN"]; ok {
		t.Fatal("unchanged DB_DSN should not appear in semantic diff")
	}
}

func TestComputeSemanticDiffIdenticalAndScaleDown(t *testing.T) {
	baseSpec := DeploySpec{
		ReleaseID:    1,
		AppCode:      "pay-gateway",
		Namespace:    "prod-pay",
		WorkloadName: "pay-gateway",
		Image:        "ghcr.io/acme/pay-gateway:v3.1.9",
		Strategy:     StrategyBlueGreen,
		Replicas:     6,
		Manifest: ManifestConfig{
			Port:          8080,
			CPURequest:    "1000m",
			CPULimit:      "2000m",
			MemoryRequest: "1Gi",
			MemoryLimit:   "2Gi",
			HealthPath:    "/actuator/health",
			EnableIngress: true,
			IngressHost:   "pay.acme.dev",
		},
	}
	liveYAML := RenderDeploymentYAML(baseSpec, "blue")

	// Identical YAML -> non-nil empty slice
	same := ComputeSemanticDiff(liveYAML, liveYAML)
	if same == nil || len(same) != 0 {
		t.Fatalf("expected non-nil empty semantic changes for identical YAML, got %#v", same)
	}

	// Scale down and disable Ingress
	scaledSpec := baseSpec
	scaledSpec.Replicas = 2
	scaledSpec.Manifest.EnableIngress = false
	scaledYAML := RenderDeploymentYAML(scaledSpec, "blue")

	changes := ComputeSemanticDiff(liveYAML, scaledYAML)
	if len(changes) != 2 {
		t.Fatalf("expected 2 changes (replicas & ingress_host), got %+v", changes)
	}
	if changes[0].Field != "replicas" || changes[0].Severity != "warning" {
		t.Fatalf("expected scale-down warning severity, got %+v", changes[0])
	}
	if changes[1].Field != "ingress_host" || changes[1].OldValue != "pay.acme.dev" || changes[1].NewValue != "" {
		t.Fatalf("expected ingress removal change, got %+v", changes[1])
	}
}
