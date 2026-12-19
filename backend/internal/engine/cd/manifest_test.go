package cd

import (
	"strings"
	"testing"
)

func TestRenderDeploymentYAMLWithIngressAndSecrets(t *testing.T) {
	yaml := RenderDeploymentYAML(DeploySpec{
		ReleaseID:    42,
		AppCode:      "payment-api",
		Namespace:    "prod-fin",
		WorkloadName: "payment-api",
		Image:        "ghcr.io/acme/payment-api:v2.0.0",
		Strategy:     StrategyBlueGreen,
		Replicas:     3,
		Manifest: ManifestConfig{
			Port:          9000,
			CPURequest:    "500m",
			CPULimit:      "2000m",
			MemoryRequest: "512Mi",
			MemoryLimit:   "2Gi",
			HealthPath:    "/api/health",
			EnableIngress: true,
			IngressHost:   "pay.example.com",
			IngressTLS:    true,
			EnvVars: []EnvVarSpec{
				{Key: "LOG_LEVEL", Value: "info", IsSecret: false},
				{Key: "DB_PASSWORD", Value: "super-secret-never-render", IsSecret: true},
			},
		},
	}, "green")

	for _, want := range []string{
		"kind: ConfigMap",
		"kind: Deployment",
		"name: payment-api-green",
		"kind: Service",
		"name: payment-api-preview",
		"kind: Ingress",
		"host: pay.example.com",
		"secretKeyRef:",
		"name: payment-api-secret",
		"path: /api/health",
		"containerPort: 9000",
	} {
		if !strings.Contains(yaml, want) {
			t.Errorf("expected rendered YAML to contain %q", want)
		}
	}
	if strings.Contains(yaml, "super-secret-never-render") {
		t.Fatal("rendered YAML must NEVER contain plaintext secret values")
	}
}

func TestComputeYAMLDiff(t *testing.T) {
	oldYAML := "replicas: 2\nimage: app:v1\nport: 8080\n"
	newYAML := "replicas: 4\nimage: app:v1\nport: 8080\nhost: app.example.com\n"
	diff := ComputeYAMLDiff(oldYAML, newYAML)
	if diff.Added != 2 || diff.Removed != 1 {
		t.Fatalf("expected added=2 removed=1, got added=%d removed=%d", diff.Added, diff.Removed)
	}
}
