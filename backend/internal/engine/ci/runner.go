package ci

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"
)

type StepSpec struct {
	Commands              []string
	RegistryDockerConfig  []byte   `json:"-"`
	RegistryRedactions    []string `json:"-"`
	RegistryPlainHTTP     bool
	RegistrySkipTLSVerify bool
	KanikoCache           bool
	GitAuth               GitAuth `json:"-"`
	RunID                 int64
	StepKey               string
	StepName              string
	StepType              string
	Image                 string
	Branch                string
	Commit                string
	Repository            string
	Dockerfile            string
	TargetTag             string
	DockerfileContent     string
	UseRealKaniko         bool
	RegistryPushTarget    string
	ContextFiles          map[string]string
}

type LogEntry struct {
	Level   string `json:"level"`
	Message string `json:"message"`
}

type StepRunner interface {
	RunStep(ctx context.Context, spec StepSpec, emitLog func(LogEntry)) error
}

// MockRunner simulates realistic K8s Job + Kaniko CI execution for zero-K8s local development.
type MockRunner struct{}

func NewMockRunner() *MockRunner {
	return &MockRunner{}
}

func (m *MockRunner) RunStep(ctx context.Context, spec StepSpec, emitLog func(LogEntry)) error {
	var lines []LogEntry

	switch spec.StepKey {
	case "clone":
		lines = []LogEntry{
			{Level: "info", Message: fmt.Sprintf("[k8s-job] Scheduling pod kubedock-run-%d-clone in namespace cicd-builds...", spec.RunID)},
			{Level: "info", Message: "[git-init] Using alpine/git:2.47 (rootless)"},
			{Level: "info", Message: fmt.Sprintf("$ git clone --depth=1 --branch %s %s /workspace", spec.Branch, SanitizeRepository(spec.Repository))},
			{Level: "info", Message: fmt.Sprintf("Checked out commit %s cleanly in 0.8s", spec.Commit)},
		}
	case "unit-test":
		lines = []LogEntry{
			{Level: "info", Message: "[k8s-job] Container image: golang:1.23-alpine (parallel branch 1/2)"},
			{Level: "info", Message: "$ go test -race -cover ./internal/..."},
			{Level: "info", Message: "ok  \tgithub.com/acme/order-api/internal/order\t0.412s\tcoverage: 86.4%"},
			{Level: "info", Message: "ok  \tgithub.com/acme/order-api/internal/pay\t0.289s\tcoverage: 91.2%"},
			{Level: "info", Message: "PASS: All 24 unit tests succeeded"},
		}
	case "lint":
		lines = []LogEntry{
			{Level: "info", Message: "[k8s-job] Container image: golangci/golangci-lint:v1.62 (parallel branch 2/2)"},
			{Level: "info", Message: "$ golangci-lint run ./..."},
			{Level: "info", Message: "Checked 42 Go files, 0 issues found"},
		}
	case "kaniko-build":
		lines = []LogEntry{
			{Level: "info", Message: "[k8s-job] Starting rootless Kaniko executor (no Docker daemon / no DinD)"},
			{Level: "info", Message: fmt.Sprintf("[kaniko] Dockerfile=%s, RegistryAuth=OCI-V2 (mounted Secret)", spec.Dockerfile)},
			{Level: "info", Message: "INFO[0001] Taking snapshot of full filesystem..."},
			{Level: "info", Message: "INFO[0002] RUN CGO_ENABLED=0 GOOS=linux go build -o /app/server ./cmd/server"},
			{Level: "info", Message: "INFO[0003] Cache hit on base layer gcr.io/distroless/static-debian12:nonroot"},
			{Level: "info", Message: fmt.Sprintf("INFO[0004] Pushing image %s ...", spec.TargetTag)},
			{Level: "info", Message: fmt.Sprintf("Pushed digest sha256:9f84c2a7e1d0b4431a8f0c7d9e3b2f6a12c8e0f4 (%s)", spec.TargetTag)},
		}
	default:
		lines = []LogEntry{
			{Level: "info", Message: fmt.Sprintf("Running step %s (%s)...", spec.StepName, spec.StepKey)},
			{Level: "info", Message: "Completed successfully."},
		}
	}

	for _, line := range lines {
		select {
		case <-ctx.Done():
			emitLog(LogEntry{Level: "warn", Message: "Step canceled — deleting ephemeral K8s Job..."})
			return ctx.Err()
		case <-time.After(450 * time.Millisecond):
			emitLog(line)
		}
	}
	return nil
}

// SanitizeRepository removes embedded credentials before storing or logging a Git URL.
func SanitizeRepository(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "git@") && !strings.ContainsAny(raw, "?#") {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	if u.Scheme == "ssh" {
		u.User = url.User("git")
	} else {
		u.User = nil
	}
	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""
	return u.String()
}
