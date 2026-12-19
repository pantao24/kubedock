package cd

import (
	"context"
	"fmt"
	"time"
)

type Strategy string

const (
	StrategyRolling   Strategy = "rolling"
	StrategyBlueGreen Strategy = "blue_green"
	StrategyCanary    Strategy = "canary"
)

type DeploySpec struct {
	ReleaseID     int64
	AppCode       string
	Environment   string
	ClusterName   string
	Namespace     string
	WorkloadName  string
	Image         string
	PreviousImage string
	Strategy      Strategy
	ActiveColor   string // for blue_green: blue or green
	Replicas      int32
	IsRollback    bool
}

type LogEntry struct {
	Level   string `json:"level"`
	Message string `json:"message"`
}

type DeployResult struct {
	NewActiveColor string
	RenderedYAML   string
}

type Deployer interface {
	Deploy(ctx context.Context, spec DeploySpec, emitLog func(LogEntry)) (*DeployResult, error)
}

// RenderDeploymentYAML renders a clean K8s Deployment manifest preview from structured form config.
func RenderDeploymentYAML(spec DeploySpec, targetColor string) string {
	name := spec.WorkloadName
	colorLabel := ""
	if spec.Strategy == StrategyBlueGreen && targetColor != "" {
		name = fmt.Sprintf("%s-%s", spec.WorkloadName, targetColor)
		colorLabel = fmt.Sprintf("\n        color: %s", targetColor)
	}
	replicas := spec.Replicas
	if replicas <= 0 {
		replicas = 2
	}
	return fmt.Sprintf(`apiVersion: apps/v1
kind: Deployment
metadata:
  name: %s
  namespace: %s
  annotations:
    kubedock.io/release-id: "%d"
    kubedock.io/strategy: "%s"
spec:
  replicas: %d
  selector:
    matchLabels:
      app: %s%s
  template:
    metadata:
      labels:
        app: %s%s
    spec:
      containers:
        - name: %s
          image: %s
          ports:
            - containerPort: 8080
          readinessProbe:
            httpGet:
              path: /healthz
              port: 8080
          resources:
            requests:
              cpu: 250m
              memory: 256Mi
            limits:
              cpu: "1"
              memory: 512Mi
`, name, spec.Namespace, spec.ReleaseID, spec.Strategy, replicas, spec.AppCode, colorLabel, spec.AppCode, colorLabel, spec.AppCode, spec.Image)
}

// MockDeployer simulates Rolling, Blue-Green, and Canary K8s deployments with realistic event output.
type MockDeployer struct{}

func NewMockDeployer() *MockDeployer {
	return &MockDeployer{}
}

func (m *MockDeployer) Deploy(ctx context.Context, spec DeploySpec, emitLog func(LogEntry)) (*DeployResult, error) {
	nextColor := spec.ActiveColor
	if nextColor == "" {
		nextColor = "blue"
	}
	if spec.Strategy == StrategyBlueGreen {
		if nextColor == "blue" {
			nextColor = "green"
		} else {
			nextColor = "blue"
		}
	}

	var lines []LogEntry
	actionLabel := "Deploying"
	if spec.IsRollback {
		actionLabel = "Rolling back"
	}

	switch spec.Strategy {
	case StrategyBlueGreen:
		lines = []LogEntry{
			{Level: "info", Message: fmt.Sprintf("[k8s-cd] %s %s/%s via Blue-Green (cluster=%s)", actionLabel, spec.Namespace, spec.WorkloadName, spec.ClusterName)},
			{Level: "info", Message: fmt.Sprintf("[blue-green] Active traffic: color=%s -> Preparing standby Deployment %s-%s with %s", spec.ActiveColor, spec.WorkloadName, nextColor, spec.Image)},
			{Level: "info", Message: fmt.Sprintf("[k8s-watch] Waiting for %s-%s pods: 1/%d Ready...", spec.WorkloadName, nextColor, spec.Replicas)},
			{Level: "info", Message: fmt.Sprintf("[k8s-watch] Standby %s-%s healthy (%d/%d Ready, /healthz 200 OK)", spec.WorkloadName, nextColor, spec.Replicas, spec.Replicas)},
			{Level: "info", Message: fmt.Sprintf("[blue-green] Patching Service/%s selector -> color=%s (zero-downtime instant switch)", spec.WorkloadName, nextColor)},
			{Level: "info", Message: fmt.Sprintf("[k8s-cd] Live traffic now on color=%s. Standby color=%s retained for instant rollback.", nextColor, spec.ActiveColor)},
		}
	case StrategyCanary:
		lines = []LogEntry{
			{Level: "info", Message: fmt.Sprintf("[k8s-cd] %s %s/%s via Canary (cluster=%s)", actionLabel, spec.Namespace, spec.WorkloadName, spec.ClusterName)},
			{Level: "info", Message: fmt.Sprintf("[canary] Creating %s-canary (1 replica) with %s", spec.WorkloadName, spec.Image)},
			{Level: "info", Message: "[canary] Setting Ingress annotation nginx.ingress.kubernetes.io/canary-weight=10%"},
			{Level: "info", Message: "[k8s-watch] Canary pod Ready (0 restarts, error rate 0.00%). Promoting 10% -> 50% -> 100%..."},
			{Level: "info", Message: fmt.Sprintf("[canary] Updating primary Deployment/%s to %s and cleaning up canary resources", spec.WorkloadName, spec.Image)},
			{Level: "info", Message: "[k8s-cd] Canary promotion complete — 100% traffic on new release."},
		}
	default:
		lines = []LogEntry{
			{Level: "info", Message: fmt.Sprintf("[k8s-cd] %s %s/%s via Rolling Update (cluster=%s)", actionLabel, spec.Namespace, spec.WorkloadName, spec.ClusterName)},
			{Level: "info", Message: fmt.Sprintf("[k8s-cd] Updating container image: %s -> %s", spec.PreviousImage, spec.Image)},
			{Level: "info", Message: fmt.Sprintf("[k8s-watch] Deployment/%s progressing: 1/%d updated pods Ready...", spec.WorkloadName, spec.Replicas)},
			{Level: "info", Message: fmt.Sprintf("[k8s-watch] Deployment/%s available: %d/%d Ready (0 CrashLoopBackOff, 0 OOMKilled)", spec.WorkloadName, spec.Replicas, spec.Replicas)},
			{Level: "info", Message: "[k8s-cd] Rolling update succeeded."},
		}
	}

	for _, line := range lines {
		select {
		case <-ctx.Done():
			emitLog(LogEntry{Level: "warn", Message: "[k8s-cd] Deployment interrupted by cancel signal"})
			return nil, ctx.Err()
		case <-time.After(420 * time.Millisecond):
			emitLog(line)
		}
	}

	return &DeployResult{
		NewActiveColor: nextColor,
		RenderedYAML:   RenderDeploymentYAML(spec, nextColor),
	}, nil
}
