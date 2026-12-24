package ci

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

const (
	defaultCINamespace      = "kubedock-ci"
	defaultRunnerImage      = "alpine:3.21"
	defaultPollInterval     = 500 * time.Millisecond
	defaultJobTTLSeconds    = int32(300)
	defaultJobBackoffLimit  = int32(0)
	maxDNSLabelLength       = 63
	maxLogLineBytes         = 1 << 20 // 1 MiB scanner ceiling per line
	namespaceManagedByLabel = "kubedock.io/managed-by"
	jobManagedByLabel       = "app.kubernetes.io/managed-by"
	managedByValue          = "kubedock"
	labelRunID              = "kubedock.io/run-id"
	labelStepKey            = "kubedock.io/step-key"
)

// Compile-time check that K8sJobRunner satisfies StepRunner.
var _ StepRunner = (*K8sJobRunner)(nil)

// K8sJobRunner executes CI pipeline steps as ephemeral Kubernetes Jobs and streams
// live container stdout logs back to the caller.
type K8sJobRunner struct {
	client        kubernetes.Interface
	namespace     string
	pollInterval  time.Duration
	skipLogStream bool
}

// NewK8sJobRunnerFromClient constructs a K8sJobRunner using an existing kubernetes.Interface.
// Ideal for dependency injection and fake-client unit testing.
func NewK8sJobRunnerFromClient(client kubernetes.Interface, namespace string, pollInterval time.Duration, skipLogStream bool) *K8sJobRunner {
	ns := strings.TrimSpace(namespace)
	if ns == "" {
		ns = defaultCINamespace
	}
	if pollInterval <= 0 {
		pollInterval = defaultPollInterval
	}
	return &K8sJobRunner{
		client:        client,
		namespace:     ns,
		pollInterval:  pollInterval,
		skipLogStream: skipLogStream,
	}
}

// NewK8sJobRunnerFromKubeconfig loads Kubernetes client config from an explicit kubeconfig path,
// KUBECONFIG env, ~/.kube/config, or in-cluster config without logging any credentials.
func NewK8sJobRunnerFromKubeconfig(kubeconfigPath, namespace string) (*K8sJobRunner, error) {
	cfg, err := loadKubeRestConfig(kubeconfigPath)
	if err != nil {
		return nil, err
	}
	client, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("create kubernetes client: %w", err)
	}
	if _, err := client.Discovery().ServerVersion(); err != nil {
		return nil, fmt.Errorf("verify kubernetes cluster connectivity: %w", err)
	}
	return NewK8sJobRunnerFromClient(client, namespace, defaultPollInterval, false), nil
}

func loadKubeRestConfig(kubeconfigPath string) (*rest.Config, error) {
	path := strings.TrimSpace(kubeconfigPath)
	if path != "" {
		resolved, err := expandHomePath(path)
		if err != nil {
			return nil, fmt.Errorf("resolve kubeconfig path: %w", err)
		}
		cfg, err := clientcmd.BuildConfigFromFlags("", resolved)
		if err != nil {
			return nil, fmt.Errorf("load kubeconfig: %w", err)
		}
		return cfg, nil
	}

	if envKubeconfig := strings.TrimSpace(os.Getenv("KUBECONFIG")); envKubeconfig != "" {
		rules := clientcmd.NewDefaultClientConfigLoadingRules()
		cfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, &clientcmd.ConfigOverrides{}).ClientConfig()
		if err == nil {
			return cfg, nil
		}
	}

	if home, err := os.UserHomeDir(); err == nil && home != "" {
		defaultPath := filepath.Join(home, ".kube", "config")
		if _, statErr := os.Stat(defaultPath); statErr == nil {
			cfg, err := clientcmd.BuildConfigFromFlags("", defaultPath)
			if err != nil {
				return nil, fmt.Errorf("load default kubeconfig: %w", err)
			}
			return cfg, nil
		}
	}

	cfg, err := rest.InClusterConfig()
	if err != nil {
		return nil, fmt.Errorf("load kubeconfig or in-cluster config: %w", err)
	}
	return cfg, nil
}

func expandHomePath(p string) (string, error) {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if p == "~" {
			return home, nil
		}
		return filepath.Join(home, p[2:]), nil
	}
	return p, nil
}

// Namespace returns the Kubernetes namespace where CI Jobs are created.
func (r *K8sJobRunner) Namespace() string {
	return r.namespace
}

// EnsureNamespace ensures the configured CI namespace exists, creating it if missing.
func (r *K8sJobRunner) EnsureNamespace(ctx context.Context) error {
	if r.client == nil {
		return fmt.Errorf("kubernetes client is not initialized")
	}
	ns := strings.TrimSpace(r.namespace)
	if ns == "" {
		ns = defaultCINamespace
	}

	_, err := r.client.CoreV1().Namespaces().Get(ctx, ns, metav1.GetOptions{})
	if err == nil {
		return nil
	}
	if !apierrors.IsNotFound(err) {
		return fmt.Errorf("get namespace %q: %w", ns, err)
	}

	_, err = r.client.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name: ns,
			Labels: map[string]string{
				namespaceManagedByLabel: managedByValue,
			},
		},
	}, metav1.CreateOptions{})
	if err != nil && !apierrors.IsAlreadyExists(err) {
		return fmt.Errorf("create namespace %q: %w", ns, err)
	}
	return nil
}

// BuildKanikoArgs builds CLI flags for a rootless Kaniko executor container.
func BuildKanikoArgs(spec StepSpec) []string {
	dockerfile := "Dockerfile"
	if fields := strings.Fields(strings.TrimSpace(spec.Dockerfile)); len(fields) > 0 {
		dockerfile = fields[0]
	}

	buildContext := "dir:///workspace"
	repo := SanitizeRepository(spec.Repository)
	branch := strings.TrimSpace(spec.Branch)
	if !spec.UseRealKaniko {
		switch {
		case strings.HasPrefix(repo, "git://"):
			buildContext = repo
			if branch != "" && !strings.Contains(buildContext, "#") {
				buildContext = fmt.Sprintf("%s#refs/heads/%s", buildContext, branch)
			}
		case strings.HasPrefix(repo, "https://"):
			buildContext = "git://" + strings.TrimPrefix(repo, "https://")
			if branch != "" && !strings.Contains(buildContext, "#") {
				buildContext = fmt.Sprintf("%s#refs/heads/%s", buildContext, branch)
			}
		case strings.HasPrefix(repo, "http://"):
			buildContext = "git://" + strings.TrimPrefix(repo, "http://")
			if branch != "" && !strings.Contains(buildContext, "#") {
				buildContext = fmt.Sprintf("%s#refs/heads/%s", buildContext, branch)
			}
		}
	}
	if spec.UseRealKaniko {
		buildContext = "dir:///workspace"
		if strings.TrimSpace(spec.DockerfileContent) != "" {
			dockerfile = "/workspace/Dockerfile"
		}
	}

	args := []string{
		"--dockerfile=" + dockerfile,
		"--context=" + buildContext,
	}

	target := strings.TrimSpace(spec.TargetTag)
	if strings.TrimSpace(spec.RegistryPushTarget) != "" {
		target = strings.TrimSpace(spec.RegistryPushTarget)
	}
	if target != "" {
		args = append(args, "--destination="+target)
		if isLocalRegistry(target) {
			args = append(args, "--insecure", "--skip-tls-verify")
		}
	} else {
		args = append(args, "--no-push")
	}

	return args
}

func isLocalRegistry(imageRef string) bool {
	lower := strings.ToLower(strings.TrimSpace(imageRef))
	localPrefixes := []string{
		"localhost:",
		"localhost/",
		"127.0.0.1:",
		"127.0.0.1/",
		"host.internal:",
		"host.internal/",
		"host.docker.internal:",
		"host.docker.internal/",
	}
	for _, prefix := range localPrefixes {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

// BuildJobSpec builds an ephemeral Kubernetes batch/v1 Job for the given CI step.
func (r *K8sJobRunner) BuildJobSpec(spec StepSpec) *batchv1.Job {
	ns := strings.TrimSpace(r.namespace)
	if ns == "" {
		ns = defaultCINamespace
	}

	sanitizedStepKey := sanitizeDNSLabel(spec.StepKey, maxDNSLabelLength)
	jobName := buildJobName(spec.RunID, sanitizedStepKey)
	runIDStr := strconv.FormatInt(spec.RunID, 10)

	labels := map[string]string{
		jobManagedByLabel: managedByValue,
		labelRunID:        runIDStr,
		labelStepKey:      sanitizedStepKey,
	}

	image := strings.TrimSpace(spec.Image)
	if image == "" {
		image = defaultRunnerImage
	}

	container := corev1.Container{
		Name:            "step",
		Image:           image,
		ImagePullPolicy: corev1.PullIfNotPresent,
		Env:             buildStepEnvVars(spec),
	}

	if spec.StepType == "kaniko_build" && strings.Contains(strings.ToLower(image), "kaniko") {
		container.Args = BuildKanikoArgs(spec)
		if spec.UseRealKaniko {
			container.VolumeMounts = []corev1.VolumeMount{{Name: "workspace", MountPath: "/workspace"}}
		}
	} else {
		container.Command = []string{"sh", "-c"}
		container.Args = []string{buildStepShellScript(spec)}
	}

	backoffLimit := defaultJobBackoffLimit
	ttlSeconds := defaultJobTTLSeconds

	var initContainers []corev1.Container
	var volumes []corev1.Volume
	if spec.UseRealKaniko {
		initContainers, volumes = prepareContext(spec, jobName)
	}
	container.Resources = stepResources()
	deadline := jobDeadlineSeconds()
	automount := false
	return &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      jobName,
			Namespace: ns,
			Labels:    labels,
		},
		Spec: batchv1.JobSpec{ActiveDeadlineSeconds: &deadline,
			BackoffLimit:            &backoffLimit,
			TTLSecondsAfterFinished: &ttlSeconds,
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: labels,
				},
				Spec: corev1.PodSpec{AutomountServiceAccountToken: &automount,
					RestartPolicy:  corev1.RestartPolicyNever,
					InitContainers: initContainers,
					Containers:     []corev1.Container{container},
					Volumes:        volumes,
				},
			},
		},
	}
}

func buildStepEnvVars(spec StepSpec) []corev1.EnvVar {
	envs := []corev1.EnvVar{
		{Name: "KUBEDOCK_RUN_ID", Value: strconv.FormatInt(spec.RunID, 10)},
		{Name: "KUBEDOCK_STEP_KEY", Value: spec.StepKey},
		{Name: "KUBEDOCK_STEP_NAME", Value: spec.StepName},
		{Name: "KUBEDOCK_STEP_TYPE", Value: spec.StepType},
		{Name: "KUBEDOCK_BRANCH", Value: spec.Branch},
		{Name: "KUBEDOCK_COMMIT", Value: spec.Commit},
		{Name: "KUBEDOCK_REPOSITORY", Value: SanitizeRepository(spec.Repository)},
		{Name: "KUBEDOCK_DOCKERFILE", Value: spec.Dockerfile},
		{Name: "KUBEDOCK_TARGET_TAG", Value: spec.TargetTag},
	}
	if spec.StepType == "kaniko_build" {
		envs = append(envs, corev1.EnvVar{
			Name:  "KUBEDOCK_KANIKO_ARGS",
			Value: strings.Join(BuildKanikoArgs(spec), " "),
		})
	}
	return envs
}

func buildStepShellScript(spec StepSpec) string {
	var b strings.Builder
	b.WriteString("set -eu\n")
	b.WriteString("echo \"[pod] Hostname: $(hostname)\"\n")
	b.WriteString("echo \"[pod] Kernel: $(uname -a)\"\n")
	b.WriteString("echo \"[pod] Timestamp: $(date -u +%Y-%m-%dT%H:%M:%SZ)\"\n")
	b.WriteString("mkdir -p /workspace && cd /workspace\n")
	b.WriteString("echo \"[workspace] Verified working directory: $(pwd)\"\n")
	b.WriteString("echo \"[step] Executing step=${KUBEDOCK_STEP_KEY} name=${KUBEDOCK_STEP_NAME:-$KUBEDOCK_STEP_KEY} type=${KUBEDOCK_STEP_TYPE:-container} run_id=${KUBEDOCK_RUN_ID}\"\n")

	switch {
	case spec.StepKey == "clone":
		b.WriteString("echo \"[clone] Repository: ${KUBEDOCK_REPOSITORY:-n/a} branch=${KUBEDOCK_BRANCH:-main} commit=${KUBEDOCK_COMMIT:-HEAD}\"\n")
		b.WriteString("printf 'run=%s\\nbranch=%s\\ncommit=%s\\n' \"$KUBEDOCK_RUN_ID\" \"${KUBEDOCK_BRANCH:-main}\" \"${KUBEDOCK_COMMIT:-HEAD}\" > /workspace/.kubedock-checkout\n")
		b.WriteString("ls -la /workspace\n")
		b.WriteString("echo \"[clone] Workspace checkout metadata verified.\"\n")
	case spec.StepKey == "unit-test":
		b.WriteString("echo \"[unit-test] Running isolated pod verification checks...\"\n")
		b.WriteString("echo \"[unit-test] Branch=${KUBEDOCK_BRANCH:-main} Commit=${KUBEDOCK_COMMIT:-HEAD}\"\n")
		b.WriteString("echo \"[unit-test] Pod verification only. Repository tests were not executed.\"\n")
	case spec.StepKey == "lint":
		b.WriteString("echo \"[lint] Checking the isolated pod environment...\"\n")
		b.WriteString("echo \"[lint] No repository linter configured.\"\n")
	case spec.StepType == "kaniko_build" || spec.StepKey == "kaniko-build":
		b.WriteString("echo \"[kaniko] Dockerfile=${KUBEDOCK_DOCKERFILE:-Dockerfile} Target=${KUBEDOCK_TARGET_TAG:-n/a}\"\n")
		b.WriteString("echo \"[kaniko] Prepared executor flags: ${KUBEDOCK_KANIKO_ARGS:-}\"\n")
		b.WriteString("echo \"[kaniko] Existing image selected. No build or push performed.\"\n")
	default:
		b.WriteString("echo \"[step] Running custom step workload in K8s Job pod...\"\n")
	}

	b.WriteString("echo \"[step] Step ${KUBEDOCK_STEP_KEY} completed successfully (exit 0).\"\n")
	return b.String()
}

func buildJobName(runID int64, sanitizedStepKey string) string {
	suffix := shortRandomSuffix()
	prefix := fmt.Sprintf("kubedock-run-%d-", runID)
	tail := "-" + suffix

	maxKeyLen := maxDNSLabelLength - len(prefix) - len(tail)
	if maxKeyLen <= 0 {
		// Extreme fallback when runID is unexpectedly huge.
		combined := sanitizeDNSLabel(fmt.Sprintf("kubedock-run-%d-%s", runID, suffix), maxDNSLabelLength)
		return combined
	}

	keyPart := sanitizedStepKey
	if len(keyPart) > maxKeyLen {
		keyPart = strings.TrimRight(keyPart[:maxKeyLen], "-")
	}
	if keyPart == "" {
		keyPart = "s"
	}

	return prefix + keyPart + tail
}

func shortRandomSuffix() string {
	var buf [3]byte
	if _, err := rand.Read(buf[:]); err == nil {
		return hex.EncodeToString(buf[:])
	}
	return fmt.Sprintf("%06x", time.Now().UnixNano()&0xffffff)
}

func sanitizeDNSLabel(raw string, maxLen int) string {
	if maxLen <= 0 {
		maxLen = maxDNSLabelLength
	}
	lower := strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	b.Grow(len(lower))
	lastDash := false
	for _, ch := range lower {
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') {
			b.WriteRune(ch)
			lastDash = false
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	cleaned := strings.Trim(b.String(), "-")
	if len(cleaned) > maxLen {
		cleaned = strings.TrimRight(cleaned[:maxLen], "-")
	}
	if cleaned == "" {
		return "step"
	}
	return cleaned
}

// RunStep creates an ephemeral K8s Job for the CI step, streams container logs in real time,
// handles context cancellation with active Job cleanup, and waits for terminal completion.
func (r *K8sJobRunner) RunStep(ctx context.Context, spec StepSpec, emitLog func(LogEntry)) (runErr error) {
	if emitLog == nil {
		emitLog = func(LogEntry) {}
	}
	if !spec.GitAuth.Empty() {
		emit := emitLog
		emitLog = func(entry LogEntry) { entry.Message = spec.GitAuth.Redact(entry.Message); emit(entry) }
		defer func() {
			if runErr != nil && spec.GitAuth.Redact(runErr.Error()) != runErr.Error() {
				runErr = errors.New(spec.GitAuth.Redact(runErr.Error()))
			}
		}()
	}
	if r.client == nil {
		return fmt.Errorf("kubernetes client is not initialized")
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	if spec.UseRealKaniko {
		if err := validateContext(spec); err != nil {
			return err
		}
		if spec.GitAuth.Empty() && IsDemoRepository(spec.Repository) {
			emitLog(LogEntry{Level: "info", Message: "[demo-context] 示例仓库使用内置 nginx Dockerfile，不检出 Git 源码"})
		} else {
			emitLog(LogEntry{Level: "info", Message: fmt.Sprintf("[git-context] %s branch=%s commit=%s", SanitizeRepository(spec.Repository), spec.Branch, spec.Commit)})
		}
	}
	if err := r.EnsureNamespace(ctx); err != nil {
		emitLog(LogEntry{Level: "error", Message: fmt.Sprintf("[k8s-job] Failed to ensure namespace %s: %v", r.namespace, err)})
		return err
	}

	jobSpec := r.BuildJobSpec(spec)
	createdJob, err := r.client.BatchV1().Jobs(r.namespace).Create(ctx, jobSpec, metav1.CreateOptions{})
	if err != nil {
		emitLog(LogEntry{Level: "error", Message: fmt.Sprintf("[k8s-job] Failed to create Job %s/%s: %v", r.namespace, jobSpec.Name, err)})
		return fmt.Errorf("create job %s/%s: %w", r.namespace, jobSpec.Name, err)
	}

	if spec.UseRealKaniko && !spec.GitAuth.Empty() {
		secret := &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Name: createdJob.Name + "-git", Namespace: r.namespace,
				OwnerReferences: []metav1.OwnerReference{{APIVersion: "batch/v1", Kind: "Job", Name: createdJob.Name, UID: createdJob.UID}}},
			Data: spec.GitAuth.secretData(),
		}
		if _, err := r.client.CoreV1().Secrets(r.namespace).Create(ctx, secret, metav1.CreateOptions{}); err != nil {
			r.deleteJobOnCancel(createdJob.Name, emitLog)
			return fmt.Errorf("创建 Git 检出 Secret 失败: %w", err)
		}
	}
	contextName := jobSpec.Name + "-context"
	if spec.UseRealKaniko && spec.DockerfileContent != "" {
		files := map[string]string{"Dockerfile": spec.DockerfileContent}
		for k, v := range spec.ContextFiles {
			files[strings.TrimLeft(k, "/")] = v
		}
		cm := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: contextName, Namespace: r.namespace, Labels: map[string]string{jobManagedByLabel: managedByValue, labelRunID: strconv.FormatInt(spec.RunID, 10)}}, Data: files}
		cm.OwnerReferences = []metav1.OwnerReference{{APIVersion: "batch/v1", Kind: "Job", Name: createdJob.Name, UID: createdJob.UID}}
		created, err := r.client.CoreV1().ConfigMaps(r.namespace).Create(ctx, cm, metav1.CreateOptions{})
		if err != nil {
			r.deleteJobOnCancel(createdJob.Name, emitLog)
			return fmt.Errorf("create build context configmap: %w", err)
		}
		defer func() {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = r.client.CoreV1().ConfigMaps(r.namespace).Delete(cleanupCtx, contextName, metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &created.UID}})
		}()
	}
	jobName := createdJob.Name
	image := ""
	if len(createdJob.Spec.Template.Spec.Containers) > 0 {
		image = createdJob.Spec.Template.Spec.Containers[0].Image
	}
	emitLog(LogEntry{
		Level:   "info",
		Message: fmt.Sprintf("[k8s-job] Created Job %s/%s (image=%s)", r.namespace, jobName, image),
	})

	ticker := time.NewTicker(r.pollInterval)
	defer ticker.Stop()

	streamCtx, stopStream := context.WithCancel(ctx)
	defer stopStream()
	var logs <-chan LogEntry
	logsStreamed := false
	lastPendingWarn := ""

	for {
		if err := ctx.Err(); err != nil {
			r.deleteJobOnCancel(jobName, emitLog)
			return err
		}

		curJob, err := r.client.BatchV1().Jobs(r.namespace).Get(ctx, jobName, metav1.GetOptions{})
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				r.deleteJobOnCancel(jobName, emitLog)
				return ctxErr
			}
			emitLog(LogEntry{Level: "error", Message: fmt.Sprintf("[k8s-job] Failed to inspect Job %s/%s: %v", r.namespace, jobName, err)})
			return fmt.Errorf("get job %s/%s: %w", r.namespace, jobName, err)
		}

		if !r.skipLogStream && !logsStreamed {
			pod, podErr := r.findJobPod(ctx, jobName)
			if podErr == nil && pod != nil {
				switch pod.Status.Phase {
				case corev1.PodPending:
					if reason := podWaitingReason(pod); reason != "" && reason != lastPendingWarn {
						lastPendingWarn = reason
						emitLog(LogEntry{
							Level:   "warn",
							Message: fmt.Sprintf("[k8s-job] Pod %s/%s pending (%s)", r.namespace, pod.Name, reason),
						})
					}
				case corev1.PodRunning, corev1.PodSucceeded, corev1.PodFailed:
					emitLog(LogEntry{
						Level:   "info",
						Message: fmt.Sprintf("[k8s-job] Pod %s/%s entered %s — streaming container logs", r.namespace, pod.Name, pod.Status.Phase),
					})
					logs = r.logChannel(streamCtx, pod.Name)
					logsStreamed = true
				}
			}
		}

		if curJob.Status.Succeeded > 0 {
			drainLogs(ctx, logs, emitLog)
			emitLog(LogEntry{
				Level:   "info",
				Message: fmt.Sprintf("[k8s-job] Job %s/%s succeeded", r.namespace, jobName),
			})
			return nil
		}

		if isJobFailed(curJob) {
			drainLogs(ctx, logs, emitLog)
			failErr := r.describeJobFailure(ctx, jobName, curJob)
			emitLog(LogEntry{
				Level:   "error",
				Message: fmt.Sprintf("[k8s-job] %v", failErr),
			})
			return failErr
		}

	waitForPoll:
		for {
			select {
			case <-ctx.Done():
				r.deleteJobOnCancel(jobName, emitLog)
				return ctx.Err()
			case <-ticker.C:
				break waitForPoll
			case line, ok := <-logs:
				if !ok {
					logs = nil
					continue
				}
				emitLog(line)
			}
		}
	}
}

func (r *K8sJobRunner) deleteJobOnCancel(jobName string, emitLog func(LogEntry)) {
	cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	propagation := metav1.DeletePropagationBackground
	err := r.client.BatchV1().Jobs(r.namespace).Delete(cleanupCtx, jobName, metav1.DeleteOptions{
		PropagationPolicy: &propagation,
	})
	if err != nil && !apierrors.IsNotFound(err) {
		emitLog(LogEntry{
			Level:   "warn",
			Message: fmt.Sprintf("[k8s-job] Step canceled — failed to delete Job %s/%s: %v", r.namespace, jobName, err),
		})
		return
	}
	emitLog(LogEntry{
		Level:   "warn",
		Message: fmt.Sprintf("[k8s-job] Step canceled — deleted active Job %s/%s", r.namespace, jobName),
	})
}

func (r *K8sJobRunner) findJobPod(ctx context.Context, jobName string) (*corev1.Pod, error) {
	pods, err := r.client.CoreV1().Pods(r.namespace).List(ctx, metav1.ListOptions{
		LabelSelector: fmt.Sprintf("job-name=%s", jobName),
	})
	if err != nil {
		return nil, err
	}
	if len(pods.Items) == 0 {
		return nil, nil
	}
	// Prefer the most recently created pod if multiple exist.
	latest := &pods.Items[0]
	for i := 1; i < len(pods.Items); i++ {
		if pods.Items[i].CreationTimestamp.After(latest.CreationTimestamp.Time) {
			latest = &pods.Items[i]
		}
	}
	return latest, nil
}

func (r *K8sJobRunner) streamPodLogs(ctx context.Context, podName string, emitLog func(LogEntry)) error {
	req := r.client.CoreV1().Pods(r.namespace).GetLogs(podName, &corev1.PodLogOptions{
		Follow: true, Container: "step",
	})
	stream, err := req.Stream(ctx)
	if err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { _ = stream.Close() })
	defer func() {
		if stop() {
			_ = stream.Close()
		}
	}()

	scanner := bufio.NewScanner(stream)
	scanner.Buffer(make([]byte, 0, 64*1024), maxLogLineBytes)
	for scanner.Scan() {
		emitLog(LogEntry{
			Level:   "info",
			Message: scanner.Text(),
		})
	}
	return scanner.Err()
}

// The poller owns the callback; a stalled log connection cannot stall Job status.
func (r *K8sJobRunner) logChannel(ctx context.Context, pod string) <-chan LogEntry {
	ch := make(chan LogEntry, 64)
	go func() {
		defer close(ch)
		send := func(line LogEntry) {
			select {
			case ch <- line:
			case <-ctx.Done():
			}
		}
		if err := r.streamPodLogs(ctx, pod, send); err != nil && ctx.Err() == nil {
			send(LogEntry{Level: "warn", Message: fmt.Sprintf("[k8s-job] log stream %s: %v", pod, err)})
		}
	}()
	return ch
}

func drainLogs(ctx context.Context, logs <-chan LogEntry, emit func(LogEntry)) {
	if logs == nil {
		return
	}
	grace := time.NewTimer(250 * time.Millisecond)
	defer grace.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-grace.C:
			return
		case line, ok := <-logs:
			if !ok {
				return
			}
			emit(line)
		}
	}
}

func isJobFailed(job *batchv1.Job) bool {
	if job == nil {
		return false
	}
	if job.Status.Failed > 0 {
		return true
	}
	for _, cond := range job.Status.Conditions {
		if cond.Type == batchv1.JobFailed && cond.Status == corev1.ConditionTrue {
			return true
		}
	}
	return false
}

func podWaitingReason(pod *corev1.Pod) string {
	for _, cs := range append(pod.Status.InitContainerStatuses, pod.Status.ContainerStatuses...) {
		if cs.State.Waiting != nil && cs.State.Waiting.Reason != "" {
			if cs.State.Waiting.Message != "" {
				return fmt.Sprintf("%s: %s", cs.State.Waiting.Reason, cs.State.Waiting.Message)
			}
			return cs.State.Waiting.Reason
		}
	}
	return ""
}

func (r *K8sJobRunner) describeJobFailure(ctx context.Context, jobName string, job *batchv1.Job) error {
	if pod, err := r.findJobPod(ctx, jobName); err == nil && pod != nil {
		for _, cs := range append(pod.Status.InitContainerStatuses, pod.Status.ContainerStatuses...) {
			if term := cs.State.Terminated; term != nil && term.ExitCode != 0 {
				if cs.Name == "git-checkout" {
					return fmt.Errorf("Git 检出失败（退出码 %d），请检查仓库地址、凭据及分支或提交", term.ExitCode)
				}
				reason := term.Reason
				if reason == "" {
					reason = "Error"
				}
				if term.Message != "" {
					return fmt.Errorf("job %s/%s failed (exit_code=%d, reason=%s): %s", r.namespace, jobName, term.ExitCode, reason, term.Message)
				}
				return fmt.Errorf("job %s/%s failed (exit_code=%d, reason=%s)", r.namespace, jobName, term.ExitCode, reason)
			}
			if term := cs.LastTerminationState.Terminated; term != nil {
				reason := term.Reason
				if reason == "" {
					reason = "Error"
				}
				return fmt.Errorf("job %s/%s failed (exit_code=%d, reason=%s)", r.namespace, jobName, term.ExitCode, reason)
			}
			if wait := cs.State.Waiting; wait != nil && wait.Reason != "" {
				if wait.Message != "" {
					return fmt.Errorf("job %s/%s failed (reason=%s): %s", r.namespace, jobName, wait.Reason, wait.Message)
				}
				return fmt.Errorf("job %s/%s failed (reason=%s)", r.namespace, jobName, wait.Reason)
			}
		}
	}

	for _, cond := range job.Status.Conditions {
		if cond.Type == batchv1.JobFailed && cond.Status == corev1.ConditionTrue {
			if cond.Message != "" {
				return fmt.Errorf("job %s/%s failed (reason=%s): %s", r.namespace, jobName, cond.Reason, cond.Message)
			}
			if cond.Reason != "" {
				return fmt.Errorf("job %s/%s failed (reason=%s)", r.namespace, jobName, cond.Reason)
			}
		}
	}

	return fmt.Errorf("job %s/%s failed (failed=%d)", r.namespace, jobName, job.Status.Failed)
}
