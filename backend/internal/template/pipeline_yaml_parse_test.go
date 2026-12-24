package template

import (
	"reflect"
	"strings"
	"testing"

	"github.com/kubedock/kubedock/internal/engine/dag"
)

func TestParsePipelineRoundTrip(t *testing.T) {
	steps := []dag.StepDef{
		{Key: "build", Name: "Build", Type: dag.StepTypeContainer, Config: map[string]string{"image": "alpine:3", "commands": "echo ok"}},
		{Key: "deploy", Name: "Deploy", Type: dag.StepTypeK8sDeploy, DependsOn: []string{"build"}},
	}
	parsed, err := ParsePipelineYAML(RenderPipelineYAML("example", steps))
	if err != nil || !reflect.DeepEqual(parsed.Steps, steps) || parsed.App != "example" || parsed.Layers["deploy"] != 1 {
		t.Fatalf("parse returned %#v, %v", parsed, err)
	}
	steps[0].DependsOn = []string{"deploy"}
	if _, err := ParsePipelineYAML(RenderPipelineYAML("example", steps)); err == nil || !strings.Contains(strings.ToLower(err.Error()), "cycle") {
		t.Fatalf("expected cycle error, got %v", err)
	}
}

func TestParseExpandedPipeline(t *testing.T) {
	parsed, err := ParsePipelineYAML(`version: v1
name: test
build_cluster_id: 9
triggers: [push]
steps:
  - key: build
    name: Build
    type: container
    image: alpine
    commands: [echo hello]
    environment: {MODE: dev}
    dockerfile: ./Dockerfile
    context: ./src
`)
	if err != nil {
		t.Fatal(err)
	}
	step := parsed.Steps[0]
	if parsed.Name != "test" || parsed.Triggers == nil || parsed.BuildClusterID != 9 || step.Config["image"] != "alpine" || step.Config["context"] != "./src" || !strings.Contains(step.Config["commands"], "echo hello") || !strings.Contains(step.Config["environment"], "MODE") || step.Config["dockerfile"] != "./Dockerfile" {
		t.Fatalf("unexpected parsed pipeline: %#v", parsed)
	}
}
