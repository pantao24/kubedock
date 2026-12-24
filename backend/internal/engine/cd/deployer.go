package cd

import (
	"context"
	"fmt"
	"strings"
	"time"
)

type Strategy string

const (
	StrategyRolling   Strategy = "rolling"
	StrategyBlueGreen Strategy = "blue_green"
	StrategyCanary    Strategy = "canary"
)

type EnvVarSpec struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	IsSecret bool   `json:"is_secret"`
}

// ManifestConfig represents the structured K8s deployment form configuration for an environment.
type ManifestConfig struct {
	Port          int32        `json:"port"`
	CPURequest    string       `json:"cpu_request"`
	CPULimit      string       `json:"cpu_limit"`
	MemoryRequest string       `json:"memory_request"`
	MemoryLimit   string       `json:"memory_limit"`
	HealthPath    string       `json:"health_path"`
	EnvVars       []EnvVarSpec `json:"env_vars"`
	EnableIngress bool         `json:"enable_ingress"`
	IngressHost   string       `json:"ingress_host"`
	IngressTLS    bool         `json:"ingress_tls"`
	CanaryWeight  int          `json:"canary_weight"`
}

func DefaultManifestConfig() ManifestConfig {
	return ManifestConfig{
		Port:          8080,
		CPURequest:    "250m",
		CPULimit:      "1000m",
		MemoryRequest: "256Mi",
		MemoryLimit:   "512Mi",
		HealthPath:    "/healthz",
		CanaryWeight:  10,
	}
}

type DeploySpec struct {
	CanaryTrafficMode  string
	KeepCanaryPool     bool
	RolloutTimeout     time.Duration
	RegistryPullSecret *RegistryPullSecret `json:"-"`
	ReleaseID          int64
	AppCode            string
	Environment        string
	ClusterName        string
	Namespace          string
	WorkloadName       string
	Image              string
	PreviousImage      string
	Strategy           Strategy
	ActiveColor        string // for blue_green: blue or green
	Replicas           int32
	IsRollback         bool
	Manifest           ManifestConfig
}

type LogEntry struct {
	Level   string `json:"level"`
	Message string `json:"message"`
}

type DeployResult struct {
	NewActiveColor string
	RenderedYAML   string
}

type DiffLine struct {
	Type    string `json:"type"` // "context", "add", "remove"
	OldLine int    `json:"old_line,omitempty"`
	NewLine int    `json:"new_line,omitempty"`
	Text    string `json:"text"`
}

type YAMLDiffSummary struct {
	Added   int        `json:"added"`
	Removed int        `json:"removed"`
	Lines   []DiffLine `json:"lines"`
}

type Deployer interface {
	Deploy(ctx context.Context, spec DeploySpec, emitLog func(LogEntry)) (*DeployResult, error)
}

func normalizeManifest(m ManifestConfig) ManifestConfig {
	def := DefaultManifestConfig()
	if m.Port <= 0 {
		m.Port = def.Port
	}
	if strings.TrimSpace(m.CPURequest) == "" {
		m.CPURequest = def.CPURequest
	}
	if strings.TrimSpace(m.CPULimit) == "" {
		m.CPULimit = def.CPULimit
	}
	if strings.TrimSpace(m.MemoryRequest) == "" {
		m.MemoryRequest = def.MemoryRequest
	}
	if strings.TrimSpace(m.MemoryLimit) == "" {
		m.MemoryLimit = def.MemoryLimit
	}
	if strings.TrimSpace(m.HealthPath) == "" {
		m.HealthPath = def.HealthPath
	}
	if m.CanaryWeight <= 0 || m.CanaryWeight >= 100 {
		m.CanaryWeight = def.CanaryWeight
	}
	return m
}

// RenderDeploymentYAML renders K8s Deployment, Service, and optional Ingress/ConfigMap manifests
// from structured form config (never embedding plaintext secret values).
func RenderDeploymentYAML(spec DeploySpec, targetColor string) string {
	m := normalizeManifest(spec.Manifest)
	name := spec.WorkloadName
	if name == "" {
		name = spec.AppCode
	}
	namespace := spec.Namespace
	if namespace == "" {
		namespace = "default"
	}
	routingLabel := "kubedock.io/track: stable"
	deployName := name
	secretName := name
	if spec.Strategy == StrategyCanary && !spec.IsRollback {
		name += "-canary"
		deployName = name
		routingLabel = "kubedock.io/track: canary"
	}
	if spec.Strategy == StrategyBlueGreen && targetColor != "" {
		deployName = fmt.Sprintf("%s-%s", name, targetColor)
		routingLabel = "color: " + targetColor
	}
	replicas := spec.Replicas
	if replicas < 0 {
		replicas = 2
	}

	var plainEnvs []EnvVarSpec
	var secretEnvs []EnvVarSpec
	for _, ev := range m.EnvVars {
		k := strings.TrimSpace(ev.Key)
		if k == "" {
			continue
		}
		if ev.IsSecret {
			secretEnvs = append(secretEnvs, EnvVarSpec{Key: k, IsSecret: true})
		} else {
			plainEnvs = append(plainEnvs, EnvVarSpec{Key: k, Value: ev.Value})
		}
	}

	var b strings.Builder

	// Optional ConfigMap for non-secret environment variables
	if len(plainEnvs) > 0 {
		fmt.Fprintf(&b, `apiVersion: v1
kind: ConfigMap
metadata:
  name: %s-config
  namespace: %s
data:
`, name, namespace)
		for _, ev := range plainEnvs {
			fmt.Fprintf(&b, "  %s: %q\n", ev.Key, ev.Value)
		}
		b.WriteString("---\n")
	}

	// Deployment
	fmt.Fprintf(&b, `apiVersion: apps/v1
kind: Deployment
metadata:
  name: %s
  namespace: %s
  annotations:
    kubedock.io/release-id: "%d"
    kubedock.io/strategy: "%s"
spec:
  replicas: %d
`, deployName, namespace, spec.ReleaseID, spec.Strategy, replicas)

	if spec.Strategy == StrategyRolling {
		b.WriteString(`  strategy:
    type: RollingUpdate
    rollingUpdate:
      maxSurge: 25%
      maxUnavailable: 0
`)
	}

	pullSecrets := ""
	if spec.RegistryPullSecret != nil {
		pullSecrets = fmt.Sprintf("      imagePullSecrets:\n        - name: %s\n", spec.RegistryPullSecret.Name)
	}
	fmt.Fprintf(&b, `  selector:
    matchLabels:
      app: %s
      %s
  template:
    metadata:
      labels:
        app: %s
        %s
    spec:
%s      containers:
        - name: %s
          image: %s
          ports:
            - containerPort: %d
`, spec.AppCode, routingLabel, spec.AppCode, routingLabel, pullSecrets, spec.AppCode, spec.Image, m.Port)

	if len(plainEnvs) > 0 || len(secretEnvs) > 0 {
		b.WriteString("          env:\n")
		for _, ev := range plainEnvs {
			fmt.Fprintf(&b, `            - name: %s
              valueFrom:
                configMapKeyRef:
                  name: %s-config
                  key: %s
`, ev.Key, name, ev.Key)
		}
		for _, ev := range secretEnvs {
			fmt.Fprintf(&b, `            - name: %s
              valueFrom:
                secretKeyRef:
                  name: %s-secret
                  key: %s
`, ev.Key, secretName, ev.Key)
		}
	}

	fmt.Fprintf(&b, `          readinessProbe:
            httpGet:
              path: %s
              port: %d
            initialDelaySeconds: 5
            periodSeconds: 10
          livenessProbe:
            httpGet:
              path: %s
              port: %d
            initialDelaySeconds: 15
            periodSeconds: 20
          resources:
            requests:
              cpu: %q
              memory: %q
            limits:
              cpu: %q
              memory: %q
`, m.HealthPath, m.Port, m.HealthPath, m.Port, m.CPURequest, m.MemoryRequest, m.CPULimit, m.MemoryLimit)

	// Primary Service
	fmt.Fprintf(&b, `---
apiVersion: v1
kind: Service
metadata:
  name: %s
  namespace: %s
spec:
  selector:
    app: %s
    %s
  ports:
    - name: http
      port: 80
      targetPort: %d
`, name, namespace, spec.AppCode, routingLabel, m.Port)

	// Blue-Green preview Service
	if spec.Strategy == StrategyBlueGreen && targetColor != "" {
		previewColor := "green"
		if targetColor == "green" {
			previewColor = "blue"
		}
		fmt.Fprintf(&b, `---
apiVersion: v1
kind: Service
metadata:
  name: %s-preview
  namespace: %s
spec:
  selector:
    app: %s
    color: %s
  ports:
    - name: http
      port: 80
      targetPort: %d
`, name, namespace, spec.AppCode, previewColor, m.Port)
	}

	// Optional Ingress
	if m.EnableIngress && strings.TrimSpace(m.IngressHost) != "" && (spec.Strategy != StrategyCanary || spec.CanaryTrafficMode != "replica_ratio") {
		host := strings.TrimSpace(m.IngressHost)
		fmt.Fprintf(&b, `---
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: %s
  namespace: %s
`, name, namespace)
		if spec.Strategy == StrategyCanary && !spec.IsRollback {
			fmt.Fprintf(&b, `  annotations:
    nginx.ingress.kubernetes.io/canary: "true"
    nginx.ingress.kubernetes.io/canary-weight: "%d"
`, m.CanaryWeight)
		}
		b.WriteString("spec:\n  ingressClassName: nginx\n")
		if m.IngressTLS {
			fmt.Fprintf(&b, `  tls:
    - hosts:
        - %s
      secretName: %s-tls
`, host, name)
		}
		fmt.Fprintf(&b, `  rules:
    - host: %s
      http:
        paths:
          - path: /
            pathType: Prefix
            backend:
              service:
                name: %s
                port:
                  number: 80
`, host, name)
	}

	return b.String()
}

// ComputeYAMLDiff computes a clean line-by-line LCS diff between live YAML and preview YAML.
func ComputeYAMLDiff(oldYAML, newYAML string) YAMLDiffSummary {
	oldLines := splitLines(oldYAML)
	newLines := splitLines(newYAML)

	n := len(oldLines)
	m := len(newLines)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if oldLines[i] == newLines[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}

	var out []DiffLine
	added, removed := 0, 0
	i, j := 0, 0
	for i < n && j < m {
		if oldLines[i] == newLines[j] {
			out = append(out, DiffLine{Type: "context", OldLine: i + 1, NewLine: j + 1, Text: oldLines[i]})
			i++
			j++
		} else if dp[i+1][j] >= dp[i][j+1] {
			out = append(out, DiffLine{Type: "remove", OldLine: i + 1, Text: oldLines[i]})
			removed++
			i++
		} else {
			out = append(out, DiffLine{Type: "add", NewLine: j + 1, Text: newLines[j]})
			added++
			j++
		}
	}
	for i < n {
		out = append(out, DiffLine{Type: "remove", OldLine: i + 1, Text: oldLines[i]})
		removed++
		i++
	}
	for j < m {
		out = append(out, DiffLine{Type: "add", NewLine: j + 1, Text: newLines[j]})
		added++
		j++
	}
	return YAMLDiffSummary{Added: added, Removed: removed, Lines: out}
}

func splitLines(s string) []string {
	trimmed := strings.TrimRight(s, "\n")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "\n")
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

	manifest := normalizeManifest(spec.Manifest)
	var lines []LogEntry
	actionLabel := "Deploying"
	if spec.IsRollback {
		actionLabel = "Rolling back"
	}

	strategy := spec.Strategy
	if spec.IsRollback && strategy == StrategyCanary {
		strategy = StrategyRolling
	}
	switch strategy {
	case StrategyBlueGreen:
		lines = []LogEntry{
			{Level: "info", Message: fmt.Sprintf("[k8s-cd] %s %s/%s via Blue-Green (cluster=%s, port=%d)", actionLabel, spec.Namespace, spec.WorkloadName, spec.ClusterName, manifest.Port)},
			{Level: "info", Message: fmt.Sprintf("[blue-green] Active traffic: color=%s -> Preparing standby Deployment %s-%s with %s", spec.ActiveColor, spec.WorkloadName, nextColor, spec.Image)},
			{Level: "info", Message: fmt.Sprintf("[k8s-watch] Waiting for %s-%s pods: 1/%d Ready...", spec.WorkloadName, nextColor, spec.Replicas)},
			{Level: "info", Message: fmt.Sprintf("[k8s-watch] Standby %s-%s healthy (%d/%d Ready, %s 200 OK)", spec.WorkloadName, nextColor, spec.Replicas, spec.Replicas, manifest.HealthPath)},
			{Level: "info", Message: fmt.Sprintf("[blue-green] Patching Service/%s selector -> color=%s (zero-downtime instant switch)", spec.WorkloadName, nextColor)},
			{Level: "info", Message: fmt.Sprintf("[k8s-cd] Live traffic now on color=%s. Standby color=%s retained for instant rollback.", nextColor, spec.ActiveColor)},
		}
	case StrategyCanary:
		lines = []LogEntry{
			{Level: "info", Message: fmt.Sprintf("[k8s-cd] %s %s/%s via Canary (cluster=%s, initial weight=%d%%)", actionLabel, spec.Namespace, spec.WorkloadName, spec.ClusterName, manifest.CanaryWeight)},
			{Level: "info", Message: fmt.Sprintf("[canary] Creating %s-canary with %s", spec.WorkloadName, spec.Image)},
			{Level: "info", Message: fmt.Sprintf("[canary] 流量模式=%s，目标权重=%d%%", CanaryMode(manifest), manifest.CanaryWeight)},
			{Level: "info", Message: "[canary] 金丝雀实例已就绪，等待手动推进。"},
		}
	default:
		lines = []LogEntry{
			{Level: "info", Message: fmt.Sprintf("[k8s-cd] %s %s/%s via Rolling Update (cluster=%s, port=%d)", actionLabel, spec.Namespace, spec.WorkloadName, spec.ClusterName, manifest.Port)},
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
