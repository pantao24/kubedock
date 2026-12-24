package service

import (
	"testing"

	"github.com/kubedock/kubedock/internal/engine/ci"
	"github.com/kubedock/kubedock/internal/template"
)

func TestBuildClusterRouting(t *testing.T) {
	s := newTestService()
	fallback := ci.NewMockRunner()
	s.k8sCIRunner = fallback
	if got, err := s.buildRunnerLocked(0); err != nil || got != fallback {
		t.Fatalf("default runner: %v, %v", got, err)
	}
	if _, err := s.buildRunnerLocked(999); err == nil {
		t.Fatal("missing cluster silently fell back")
	}
	cluster, err := s.AddCluster("remote-build", "dev", "", testClusterYAML)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.buildRunnerLocked(cluster.ID)
	if _, ok := got.(*ci.K8sJobRunner); !ok || err != nil {
		t.Fatalf("remote runner: %T, %v", got, err)
	}
	app, err := s.UpdateAppPipelineConfig("order-api", defaultPipelineSteps("fast"), &cluster.ID, "zhangwei")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := template.ParsePipelineYAML(app.PipelineYAML)
	if err != nil || parsed.BuildClusterID != cluster.ID || app.BuildClusterID != cluster.ID {
		t.Fatalf("cluster routing lost in pipeline %#v: %v", parsed, err)
	}
}
