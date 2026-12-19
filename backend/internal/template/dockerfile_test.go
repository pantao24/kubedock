package template

import (
	"strings"
	"testing"
)

func TestRenderAllDockerfileStacks(t *testing.T) {
	stacks := ListStacks()
	if len(stacks) != 6 {
		t.Fatalf("expected 6 stacks, got %d", len(stacks))
	}

	for _, meta := range stacks {
		rendered, err := RenderDockerfile(meta.Defaults)
		if err != nil {
			t.Fatalf("stack %s failed to render: %v", meta.ID, err)
		}
		if !strings.Contains(rendered.Content, "FROM ") {
			t.Errorf("stack %s missing FROM instruction", meta.ID)
		}
		if !strings.Contains(rendered.Content, "EXPOSE ") {
			t.Errorf("stack %s missing EXPOSE instruction", meta.ID)
		}
		if len(rendered.Highlights) == 0 {
			t.Errorf("stack %s should include best-practice highlights", meta.ID)
		}
	}
}

func TestRenderDockerfileCustomOverrides(t *testing.T) {
	rendered, err := RenderDockerfile(DockerfileConfig{
		Stack:          StackGo,
		RuntimeVersion: "1.25",
		Port:           9090,
		BuildCommand:   "go build -o /out/server ./cmd/api",
		StartCommand:   "/app/server --port=9090",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, want := range []string{"golang:1.25-alpine", "EXPOSE 9090", "go build -o /out/server ./cmd/api"} {
		if !strings.Contains(rendered.Content, want) {
			t.Errorf("expected rendered Dockerfile to contain %q", want)
		}
	}
}

func TestRenderDockerfileUnsupportedStack(t *testing.T) {
	_, err := RenderDockerfile(DockerfileConfig{Stack: "cobol"})
	if err == nil {
		t.Fatal("expected error for unsupported stack")
	}
}
