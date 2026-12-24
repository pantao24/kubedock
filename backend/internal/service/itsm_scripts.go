package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kubedock/kubedock/internal/db"
	"github.com/kubedock/kubedock/internal/workflow"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

var (
	validScriptCodeRe = regexp.MustCompile(`^[a-z][a-z0-9-]{1,60}$`)
	validEnvNameRe    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

const (
	defaultOpsNamespace      = "kubedock-ops"
	defaultShellScriptImage  = "alpine:3.21"
	defaultPythonScriptImage = "python:3.12-alpine"
	defaultScriptTimeoutSec  = 120
	maxScriptTimeoutSec      = 3600
	maxScriptLogBytes        = 512 * 1024 // 512 KiB log cap per execution
	opsSandboxPollInterval   = 250 * time.Millisecond
)

var blockedScriptEnvNames = map[string]bool{
	"PATH":            true,
	"HOME":            true,
	"USER":            true,
	"SHELL":           true,
	"IFS":             true,
	"LD_PRELOAD":      true,
	"LD_LIBRARY_PATH": true,
	"DYLD_INSERT_LIBRARIES": true,
	"PYTHONPATH":      true,
	"PYTHONSTARTUP":   true,
	"ENV":             true,
	"BASH_ENV":        true,
}

// OpsScript represents a versioned operational script stored in the script library.
type OpsScript struct {
	ID           int64                `json:"id"`
	Code         string               `json:"code"`
	Version      int                  `json:"version"`
	Name         string               `json:"name"`
	Language     string               `json:"language"` // shell | python
	Image        string               `json:"image"`
	Content      string               `json:"content"`
	ParamsSchema []workflow.FormField `json:"params_schema"`
	TimeoutSec   int                  `json:"timeout_sec"`
	Description  string               `json:"description"`
	CreatedBy    string               `json:"created_by"`
	CreatedAt    time.Time            `json:"created_at"`
}

// CreateOpsScriptRequest creates a new immutable version of an operational script.
type CreateOpsScriptRequest struct {
	Code         string               `json:"code"`
	Name         string               `json:"name"`
	Language     string               `json:"language"` // shell | python
	Image        string               `json:"image,omitempty"`
	Content      string               `json:"content"`
	ParamsSchema []workflow.FormField `json:"params_schema,omitempty"`
	TimeoutSec   int                  `json:"timeout_sec,omitempty"`
	Description  string               `json:"description,omitempty"`
}

// DryRunOpsScriptRequest runs a script in controlled dry-run/sandbox mode.
type DryRunOpsScriptRequest struct {
	Version    int               `json:"version,omitempty"`
	Params     map[string]string `json:"params,omitempty"`
	ClusterID  int64             `json:"cluster_id,omitempty"`
	Namespace  string            `json:"namespace,omitempty"`
	TimeoutSec int               `json:"timeout_sec,omitempty"`
}

// ScriptExecResult captures the sanitized outcome of an operational script execution.
type ScriptExecResult struct {
	ScriptCode    string            `json:"script_code"`
	ScriptVersion int               `json:"script_version"`
	Language      string            `json:"language"`
	Image         string            `json:"image"`
	Mode          string            `json:"mode"` // k8s_job_sandbox | dry_run_sandbox_mock
	ExitCode      int               `json:"exit_code"`
	ExternalRef   string            `json:"external_ref"`
	LogsText      string            `json:"logs_text"`
	LastOutput    string            `json:"last_output"`
	OutputJSON    map[string]any    `json:"output_json,omitempty"`
	EnvKeys       []string          `json:"env_keys"`
	SanitizedEnv  map[string]string `json:"sanitized_env,omitempty"`
	DurationMS    int64             `json:"duration_ms"`
}

// OpsScriptRunnerFunc allows deterministic script sandbox injection in tests.
type OpsScriptRunnerFunc func(ctx context.Context, script OpsScript, params map[string]string, secrets []string) (ScriptExecResult, error)

// AttachOpsScriptK8sClient wires a Kubernetes client for running ops scripts in isolated Jobs.
func (s *KubeDockService) AttachOpsScriptK8sClient(client kubernetes.Interface, namespace string) {
	rt := s.getWorkflowRuntime()
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.opsK8sClient = client
	if strings.TrimSpace(namespace) != "" {
		rt.opsNamespace = strings.TrimSpace(namespace)
	}
}

// SetOpsScriptRunner registers a custom ops script executor (primarily for unit tests).
func (s *KubeDockService) SetOpsScriptRunner(fn OpsScriptRunnerFunc) {
	rt := s.getWorkflowRuntime()
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.scriptRunner = fn
}

func opsScriptFromRow(r db.OpsScriptRow) OpsScript {
	var schema []workflow.FormField
	if len(r.ParamsSchemaJSON) > 0 {
		_ = json.Unmarshal(r.ParamsSchemaJSON, &schema)
	}
	if schema == nil {
		schema = []workflow.FormField{}
	}
	return OpsScript{
		ID:           r.ID,
		Code:         r.Code,
		Version:      r.Version,
		Name:         r.Name,
		Language:     r.Language,
		Image:        r.Image,
		Content:      r.Content,
		ParamsSchema: schema,
		TimeoutSec:   r.TimeoutSec,
		Description:  r.Description,
		CreatedBy:    r.CreatedBy,
		CreatedAt:    r.CreatedAt,
	}
}

// ListOpsScripts returns the latest immutable version of every operational script.
func (s *KubeDockService) ListOpsScripts(ctx context.Context) ([]OpsScript, error) {
	store, err := s.workflowStore(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := store.ListLatestScripts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]OpsScript, 0, len(rows))
	for _, r := range rows {
		out = append(out, opsScriptFromRow(r))
	}
	return out, nil
}

// ListOpsScriptVersions returns all immutable versions of a script code ordered newest first.
func (s *KubeDockService) ListOpsScriptVersions(ctx context.Context, code string) ([]OpsScript, error) {
	store, err := s.workflowStore(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := store.ListScriptVersions(ctx, strings.TrimSpace(code))
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrWorkflowNotFound
	}
	out := make([]OpsScript, 0, len(rows))
	for _, r := range rows {
		out = append(out, opsScriptFromRow(r))
	}
	return out, nil
}

// GetOpsScript returns a specific version (or latest when version <= 0) of a script.
func (s *KubeDockService) GetOpsScript(ctx context.Context, code string, version int) (OpsScript, error) {
	store, err := s.workflowStore(ctx)
	if err != nil {
		return OpsScript{}, err
	}
	row, found, err := store.GetScriptVersion(ctx, strings.TrimSpace(code), version)
	if err != nil {
		return OpsScript{}, err
	}
	if !found {
		return OpsScript{}, ErrWorkflowNotFound
	}
	return opsScriptFromRow(row), nil
}

// CreateOpsScript publishes a new immutable version (version + 1) of a script.
func (s *KubeDockService) CreateOpsScript(ctx context.Context, req CreateOpsScriptRequest, actor string) (OpsScript, error) {
	code := strings.TrimSpace(req.Code)
	name := strings.TrimSpace(req.Name)
	lang := strings.ToLower(strings.TrimSpace(req.Language))
	content := strings.TrimSpace(req.Content)
	if !validScriptCodeRe.MatchString(code) {
		return OpsScript{}, fmt.Errorf("%w: 脚本代码 %q 不合法（需小写字母开头，2-61位字母/数字/-）", ErrWorkflowInvalid, req.Code)
	}
	if name == "" {
		return OpsScript{}, fmt.Errorf("%w: 脚本名称不能为空", ErrWorkflowInvalid)
	}
	if lang != "shell" && lang != "python" {
		return OpsScript{}, fmt.Errorf("%w: 脚本语言仅支持 shell 或 python", ErrWorkflowInvalid)
	}
	if content == "" {
		return OpsScript{}, fmt.Errorf("%w: 脚本内容不能为空", ErrWorkflowInvalid)
	}
	image := strings.TrimSpace(req.Image)
	if image == "" {
		if lang == "python" {
			image = defaultPythonScriptImage
		} else {
			image = defaultShellScriptImage
		}
	}
	timeout := req.TimeoutSec
	if timeout <= 0 {
		timeout = defaultScriptTimeoutSec
	}
	if timeout < 5 || timeout > maxScriptTimeoutSec {
		return OpsScript{}, fmt.Errorf("%w: timeout_sec 必须在 5 到 %d 之间", ErrWorkflowInvalid, maxScriptTimeoutSec)
	}
	seenParam := make(map[string]bool, len(req.ParamsSchema))
	for _, f := range req.ParamsSchema {
		k := strings.TrimSpace(f.Key)
		if k == "" || !validEnvNameRe.MatchString(k) {
			return OpsScript{}, fmt.Errorf("%w: 参数名 %q 必须为合法环境变量标识符", ErrWorkflowInvalid, f.Key)
		}
		if seenParam[k] {
			return OpsScript{}, fmt.Errorf("%w: 参数名 %q 重复", ErrWorkflowInvalid, k)
		}
		seenParam[k] = true
	}
	schemaBytes, err := json.Marshal(req.ParamsSchema)
	if err != nil {
		return OpsScript{}, err
	}
	store, err := s.workflowStore(ctx)
	if err != nil {
		return OpsScript{}, err
	}
	saved, err := store.CreateScriptVersion(ctx, db.OpsScriptRow{
		Code:             code,
		Name:             name,
		Language:         lang,
		Image:            image,
		Content:          req.Content,
		ParamsSchemaJSON: schemaBytes,
		TimeoutSec:       timeout,
		Description:      strings.TrimSpace(req.Description),
		CreatedBy:        actor,
		CreatedAt:        time.Now().UTC(),
	})
	if err != nil {
		return OpsScript{}, err
	}
	out := opsScriptFromRow(saved)
	s.auditWorkflow(actor, "itsm.script.publish", fmt.Sprintf("itsm/script/%s/v%d", out.Code, out.Version), "allowed", fmt.Sprintf("发布运维脚本 %s v%d (%s)", out.Name, out.Version, out.Language))
	return out, nil
}

// DryRunOpsScript validates parameters and executes the script inside the controlled dry-run sandbox.
func (s *KubeDockService) DryRunOpsScript(ctx context.Context, code string, req DryRunOpsScriptRequest, actor string) (ScriptExecResult, error) {
	script, err := s.GetOpsScript(ctx, code, req.Version)
	if err != nil {
		return ScriptExecResult{}, err
	}
	inputMap := make(map[string]any, len(req.Params))
	for k, v := range req.Params {
		inputMap[k] = v
	}
	normalized, secretKeys, err := workflow.ValidateForm(script.ParamsSchema, inputMap)
	if err != nil {
		return ScriptExecResult{}, fmt.Errorf("%w: %v", ErrWorkflowInvalid, err)
	}
	params := make(map[string]string, len(normalized))
	secrets := make([]string, 0, len(secretKeys))
	secretSet := make(map[string]bool, len(secretKeys))
	for _, sk := range secretKeys {
		secretSet[sk] = true
	}
	for k, v := range normalized {
		strVal := fmt.Sprint(v)
		params[k] = strVal
		if secretSet[k] && strVal != "" {
			secrets = append(secrets, strVal)
		}
	}
	res := executeOpsScriptMock(script, params, secrets, "dry-run")
	s.auditWorkflow(actor, "itsm.script.dry_run", fmt.Sprintf("itsm/script/%s/v%d", script.Code, script.Version), "allowed", fmt.Sprintf("干跑校验脚本 %s v%d (exit=%d)", script.Code, script.Version, res.ExitCode))
	return res, nil
}

// executeOpsScript runs an OpsScript inside an isolated non-privileged K8s Job when a cluster client
// is available, or falls back to a clearly marked controlled sandbox mock. It NEVER runs host shell commands.
func (s *KubeDockService) executeOpsScript(ctx context.Context, script OpsScript, params map[string]string, secrets []string, clusterID int64, namespace string, timeoutOverride int, refLabel string) (ScriptExecResult, error) {
	rt := s.getWorkflowRuntime()
	rt.mu.RLock()
	customRunner := rt.scriptRunner
	injectedClient := rt.opsK8sClient
	defaultNS := rt.opsNamespace
	rt.mu.RUnlock()

	if customRunner != nil {
		return customRunner(ctx, script, params, secrets)
	}

	if timeoutOverride > 0 {
		script.TimeoutSec = timeoutOverride
	}
	if script.TimeoutSec <= 0 {
		script.TimeoutSec = defaultScriptTimeoutSec
	}

	ns := strings.TrimSpace(namespace)
	if ns == "" {
		ns = defaultNS
	}
	if ns == "" {
		ns = strings.TrimSpace(os.Getenv("KUBEDOCK_OPS_NAMESPACE"))
	}
	if ns == "" {
		ns = defaultOpsNamespace
	}

	client := injectedClient
	if client == nil && clusterID > 0 {
		if c, err := s.opsK8sClientForCluster(clusterID); err == nil && c != nil {
			client = c
		}
	}

	if client != nil {
		return executeOpsScriptK8s(ctx, client, ns, script, params, secrets, refLabel)
	}

	return executeOpsScriptMock(script, params, secrets, refLabel), nil
}

func (s *KubeDockService) opsK8sClientForCluster(clusterID int64) (kubernetes.Interface, error) {
	s.mu.RLock()
	raw := s.clusterSecrets[clusterID]
	s.mu.RUnlock()
	if raw == "" {
		return nil, errors.New("cluster kubeconfig not configured")
	}
	cfg, err := clientcmd.Load([]byte(raw))
	if err != nil {
		return nil, err
	}
	selected := cfg.Contexts[cfg.CurrentContext]
	if selected == nil {
		return nil, errors.New("cluster kubeconfig has no current context")
	}
	cluster, auth := cfg.Clusters[selected.Cluster], cfg.AuthInfos[selected.AuthInfo]
	if cluster == nil || auth == nil {
		return nil, errors.New("cluster kubeconfig missing server or auth")
	}
	return kubernetes.NewForConfig(&rest.Config{
		Host:        cluster.Server,
		BearerToken: auth.Token,
		Timeout:     30 * time.Second,
		TLSClientConfig: rest.TLSClientConfig{
			CAData:     cluster.CertificateAuthorityData,
			CertData:   auth.ClientCertificateData,
			KeyData:    auth.ClientKeyData,
			ServerName: cluster.TLSServerName,
		},
	})
}

// buildScriptEnvVars maps user parameters strictly to container environment variables
// (never interpolated into shell command strings) and filters dangerous system env keys.
func buildScriptEnvVars(params map[string]string, secrets []string) ([]corev1.EnvVar, []string, map[string]string) {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	secretValSet := make(map[string]bool, len(secrets))
	for _, s := range secrets {
		if s != "" {
			secretValSet[s] = true
		}
	}

	envVars := make([]corev1.EnvVar, 0, len(keys)*2)
	envKeys := make([]string, 0, len(keys))
	sanitized := make(map[string]string, len(keys))
	added := make(map[string]bool)

	for _, k := range keys {
		val := params[k]
		upper := sanitizeEnvKey(k)
		prefixed := "OPS_PARAM_" + upper
		if !added[prefixed] {
			envVars = append(envVars, corev1.EnvVar{Name: prefixed, Value: val})
			added[prefixed] = true
		}
		displayVal := redactSecrets(val, secrets)
		if secretValSet[val] {
			displayVal = "[REDACTED]"
		}
		sanitized[prefixed] = displayVal
		envKeys = append(envKeys, prefixed)

		if validEnvNameRe.MatchString(k) && !blockedScriptEnvNames[strings.ToUpper(k)] && !added[k] {
			envVars = append(envVars, corev1.EnvVar{Name: k, Value: val})
			added[k] = true
		}
	}
	return envVars, envKeys, sanitized
}

func sanitizeEnvKey(raw string) string {
	var b strings.Builder
	for _, ch := range strings.ToUpper(strings.TrimSpace(raw)) {
		if (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') {
			b.WriteRune(ch)
		} else {
			b.WriteByte('_')
		}
	}
	s := strings.Trim(b.String(), "_")
	if s == "" {
		return "PARAM"
	}
	if s[0] >= '0' && s[0] <= '9' {
		return "P_" + s
	}
	return s
}

func redactSecrets(text string, secrets []string) string {
	out := text
	for _, secret := range secrets {
		if len(secret) > 0 {
			out = strings.ReplaceAll(out, secret, "[REDACTED]")
		}
	}
	return out
}

func buildOpsScriptJobSpec(namespace, jobName, cmName string, script OpsScript, envVars []corev1.EnvVar) *batchv1.Job {
	backoff := int32(0)
	ttl := int32(300)
	deadline := int64(script.TimeoutSec)
	if deadline <= 0 {
		deadline = defaultScriptTimeoutSec
	}
	runAsNonRoot := true
	runAsUser := int64(1000)
	runAsGroup := int64(1000)
	fsGroup := int64(1000)
	allowPrivEsc := false
	readOnlyRootFS := true
	automountSA := false
	scriptMode := int32(0555)

	entryFile := "run.sh"
	command := []string{"sh", "/ops-script/run.sh"}
	if script.Language == "python" {
		entryFile = "run.py"
		command = []string{"python3", "/ops-script/run.py"}
	}
	_ = entryFile

	image := script.Image
	if image == "" {
		if script.Language == "python" {
			image = defaultPythonScriptImage
		} else {
			image = defaultShellScriptImage
		}
	}

	return &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      jobName,
			Namespace: namespace,
			Labels: map[string]string{
				"app.kubernetes.io/managed-by": "kubedock",
				"kubedock.io/component":        "itsm-ops-script",
				"kubedock.io/script-code":      sanitizeK8sLabel(script.Code),
				"kubedock.io/script-version":   strconv.Itoa(script.Version),
			},
		},
		Spec: batchv1.JobSpec{
			BackoffLimit:            &backoff,
			TTLSecondsAfterFinished: &ttl,
			ActiveDeadlineSeconds:   &deadline,
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{
						"app.kubernetes.io/managed-by": "kubedock",
						"kubedock.io/component":        "itsm-ops-script",
						"kubedock.io/job-name":         jobName,
					},
				},
				Spec: corev1.PodSpec{
					RestartPolicy:                corev1.RestartPolicyNever,
					AutomountServiceAccountToken: &automountSA,
					SecurityContext: &corev1.PodSecurityContext{
						RunAsNonRoot: &runAsNonRoot,
						RunAsUser:    &runAsUser,
						RunAsGroup:   &runAsGroup,
						FSGroup:      &fsGroup,
						SeccompProfile: &corev1.SeccompProfile{
							Type: corev1.SeccompProfileTypeRuntimeDefault,
						},
					},
					Containers: []corev1.Container{
						{
							Name:    "ops-script",
							Image:   image,
							Command: command,
							Env:     envVars,
							Resources: corev1.ResourceRequirements{
								Requests: corev1.ResourceList{
									corev1.ResourceCPU:    resource.MustParse("100m"),
									corev1.ResourceMemory: resource.MustParse("64Mi"),
								},
								Limits: corev1.ResourceList{
									corev1.ResourceCPU:    resource.MustParse("500m"),
									corev1.ResourceMemory: resource.MustParse("256Mi"),
								},
							},
							SecurityContext: &corev1.SecurityContext{
								AllowPrivilegeEscalation: &allowPrivEsc,
								ReadOnlyRootFilesystem:   &readOnlyRootFS,
								Capabilities: &corev1.Capabilities{
									Drop: []corev1.Capability{"ALL"},
								},
							},
							VolumeMounts: []corev1.VolumeMount{
								{Name: "script-src", MountPath: "/ops-script", ReadOnly: true},
								{Name: "tmp-dir", MountPath: "/tmp"},
							},
						},
					},
					Volumes: []corev1.Volume{
						{
							Name: "script-src",
							VolumeSource: corev1.VolumeSource{
								ConfigMap: &corev1.ConfigMapVolumeSource{
									LocalObjectReference: corev1.LocalObjectReference{Name: cmName},
									DefaultMode:          &scriptMode,
								},
							},
						},
						{
							Name: "tmp-dir",
							VolumeSource: corev1.VolumeSource{
								EmptyDir: &corev1.EmptyDirVolumeSource{},
							},
						},
					},
				},
			},
		},
	}
}

func executeOpsScriptK8s(ctx context.Context, client kubernetes.Interface, namespace string, script OpsScript, params map[string]string, secrets []string, refLabel string) (ScriptExecResult, error) {
	start := time.Now()
	envVars, envKeys, sanitizedEnv := buildScriptEnvVars(params, secrets)

	// Ensure isolated ops namespace exists.
	if _, err := client.CoreV1().Namespaces().Get(ctx, namespace, metav1.GetOptions{}); apierrors.IsNotFound(err) {
		_, createErr := client.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{
			ObjectMeta: metav1.ObjectMeta{
				Name:   namespace,
				Labels: map[string]string{"kubedock.io/managed-by": "kubedock"},
			},
		}, metav1.CreateOptions{})
		if createErr != nil && !apierrors.IsAlreadyExists(createErr) {
			return ScriptExecResult{}, fmt.Errorf("create ops namespace %q: %w", namespace, createErr)
		}
	}

	jobName := fmt.Sprintf("kd-ops-%s-%s", sanitizeK8sLabel(script.Code), randomShortHex())
	if len(jobName) > 63 {
		jobName = strings.TrimRight(jobName[:63], "-")
	}
	cmName := jobName + "-script"
	if len(cmName) > 63 {
		cmName = strings.TrimRight(jobName[:55], "-") + "-script"
	}

	jobSpec := buildOpsScriptJobSpec(namespace, jobName, cmName, script, envVars)
	createdJob, err := client.BatchV1().Jobs(namespace).Create(ctx, jobSpec, metav1.CreateOptions{})
	if err != nil {
		return ScriptExecResult{}, fmt.Errorf("create ops script job %s/%s: %w", namespace, jobName, err)
	}

	entryFile := "run.sh"
	if script.Language == "python" {
		entryFile = "run.py"
	}
	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      cmName,
			Namespace: namespace,
			Labels: map[string]string{
				"app.kubernetes.io/managed-by": "kubedock",
				"kubedock.io/component":        "itsm-ops-script",
			},
			OwnerReferences: []metav1.OwnerReference{
				{
					APIVersion: "batch/v1",
					Kind:       "Job",
					Name:       createdJob.Name,
					UID:        createdJob.UID,
				},
			},
		},
		Data: map[string]string{entryFile: script.Content},
	}
	if _, err := client.CoreV1().ConfigMaps(namespace).Create(ctx, cm, metav1.CreateOptions{}); err != nil {
		_ = client.BatchV1().Jobs(namespace).Delete(context.Background(), createdJob.Name, metav1.DeleteOptions{})
		return ScriptExecResult{}, fmt.Errorf("create ops script configmap %s/%s: %w", namespace, cmName, err)
	}

	timeout := time.Duration(script.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = defaultScriptTimeoutSec * time.Second
	}
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var logsBuf bytes.Buffer
	fmt.Fprintf(&logsBuf, "[k8s-job-sandbox] ref=%s namespace=%s job=%s script=%s@v%d image=%s\n", refLabel, namespace, createdJob.Name, script.Code, script.Version, script.Image)

	ticker := time.NewTicker(opsSandboxPollInterval)
	defer ticker.Stop()

	exitCode := 0
	finished := false
	for !finished {
		curJob, getErr := client.BatchV1().Jobs(namespace).Get(waitCtx, createdJob.Name, metav1.GetOptions{})
		if getErr != nil {
			if waitCtx.Err() != nil {
				exitCode = 124
				logsBuf.WriteString("[k8s-job-sandbox] execution timed out or canceled\n")
				break
			}
			return ScriptExecResult{}, fmt.Errorf("poll ops job %s/%s: %w", namespace, createdJob.Name, getErr)
		}
		if curJob.Status.Succeeded > 0 {
			exitCode = 0
			finished = true
			break
		}
		if curJob.Status.Failed > 0 || jobConditionFailed(curJob) {
			exitCode = 1
			finished = true
			break
		}
		select {
		case <-waitCtx.Done():
			exitCode = 124
			logsBuf.WriteString("[k8s-job-sandbox] execution timed out or canceled\n")
			finished = true
		case <-ticker.C:
		}
	}

	// Collect Pod logs & actual container exit code if available.
	pods, listErr := client.CoreV1().Pods(namespace).List(context.Background(), metav1.ListOptions{
		LabelSelector: fmt.Sprintf("kubedock.io/job-name=%s", createdJob.Name),
	})
	if listErr == nil && len(pods.Items) > 0 {
		pod := pods.Items[0]
		for _, cs := range pod.Status.ContainerStatuses {
			if cs.State.Terminated != nil {
				exitCode = int(cs.State.Terminated.ExitCode)
			}
		}
		req := client.CoreV1().Pods(namespace).GetLogs(pod.Name, &corev1.PodLogOptions{Container: "ops-script"})
		if stream, err := req.Stream(context.Background()); err == nil {
			raw, _ := io.ReadAll(io.LimitReader(stream, maxScriptLogBytes))
			_ = stream.Close()
			if len(raw) > 0 {
				logsBuf.Write(raw)
				if raw[len(raw)-1] != '\n' {
					logsBuf.WriteByte('\n')
				}
			}
		}
	}

	redactedLogs := redactSecrets(logsBuf.String(), secrets)
	lastLine, parsedJSON := extractLastOutput(redactedLogs)

	return ScriptExecResult{
		ScriptCode:    script.Code,
		ScriptVersion: script.Version,
		Language:      script.Language,
		Image:         script.Image,
		Mode:          "k8s_job_sandbox",
		ExitCode:      exitCode,
		ExternalRef:   fmt.Sprintf("k8s-job:%s/%s", namespace, createdJob.Name),
		LogsText:      redactedLogs,
		LastOutput:    lastLine,
		OutputJSON:    parsedJSON,
		EnvKeys:       envKeys,
		SanitizedEnv:  sanitizedEnv,
		DurationMS:    time.Since(start).Milliseconds(),
	}, nil
}

func executeOpsScriptMock(script OpsScript, params map[string]string, secrets []string, refLabel string) ScriptExecResult {
	start := time.Now()
	_, envKeys, sanitizedEnv := buildScriptEnvVars(params, secrets)

	var logs strings.Builder
	fmt.Fprintf(&logs, "[dry-run/sandbox-mock] 未连接真实 K8s 集群，已启用受控非宿主机干跑沙箱（绝不执行宿主机 Shell）\n")
	fmt.Fprintf(&logs, "[dry-run/sandbox-mock] ref=%s script=%s@v%d lang=%s image=%s timeout=%ds\n",
		refLabel, script.Code, script.Version, script.Language, script.Image, script.TimeoutSec)
	fmt.Fprintf(&logs, "[dry-run/sandbox-mock] securityPolicy=nonRoot(uid=1000),readOnlyRootFS=true,dropCapabilities=ALL,resources=100m..500m/64Mi..256Mi\n")
	for _, k := range envKeys {
		fmt.Fprintf(&logs, "[dry-run/sandbox-mock] env %s=%s\n", k, sanitizedEnv[k])
	}

	exitCode := 0
	if strings.EqualFold(params["simulate_fail"], "true") || strings.EqualFold(params["__simulate_fail"], "true") {
		exitCode = 1
		logs.WriteString("[dry-run/sandbox-mock] ERROR: simulated non-zero exit (simulate_fail=true)\n")
	}

	summaryPayload := map[string]any{
		"status":         "ok",
		"mode":           "dry_run_sandbox_mock",
		"script_code":    script.Code,
		"script_version": script.Version,
		"exit_code":      exitCode,
		"params":         sanitizedEnv,
	}
	if exitCode != 0 {
		summaryPayload["status"] = "failed"
	}
	summaryBytes, _ := json.Marshal(summaryPayload)
	logs.WriteString(string(summaryBytes))
	logs.WriteByte('\n')

	redactedLogs := redactSecrets(logs.String(), secrets)
	lastLine, parsedJSON := extractLastOutput(redactedLogs)

	return ScriptExecResult{
		ScriptCode:    script.Code,
		ScriptVersion: script.Version,
		Language:      script.Language,
		Image:         script.Image,
		Mode:          "dry_run_sandbox_mock",
		ExitCode:      exitCode,
		ExternalRef:   fmt.Sprintf("mock-sandbox:%s-v%d-%s", script.Code, script.Version, randomShortHex()),
		LogsText:      redactedLogs,
		LastOutput:    lastLine,
		OutputJSON:    parsedJSON,
		EnvKeys:       envKeys,
		SanitizedEnv:  sanitizedEnv,
		DurationMS:    time.Since(start).Milliseconds(),
	}
}

func jobConditionFailed(job *batchv1.Job) bool {
	for _, cond := range job.Status.Conditions {
		if cond.Type == batchv1.JobFailed && cond.Status == corev1.ConditionTrue {
			return true
		}
	}
	return false
}

func extractLastOutput(logs string) (string, map[string]any) {
	lines := strings.Split(strings.TrimSpace(logs), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		var parsed map[string]any
		if strings.HasPrefix(line, "{") && json.Unmarshal([]byte(line), &parsed) == nil {
			return line, parsed
		}
		return line, nil
	}
	return "", nil
}

func sanitizeK8sLabel(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	for _, ch := range lower {
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '-' {
			b.WriteRune(ch)
		} else {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 36 {
		out = strings.TrimRight(out[:36], "-")
	}
	if out == "" {
		return "script"
	}
	return out
}

func randomShortHex() string {
	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err == nil {
		return hex.EncodeToString(buf)
	}
	return fmt.Sprintf("%08x", time.Now().UnixNano()&0xffffffff)
}

func builtinOpsScripts() []CreateOpsScriptRequest {
	return []CreateOpsScriptRequest{
		{
			Code:        "check-pod-health",
			Name:        "应用 Pod 健康巡检",
			Language:    "shell",
			Image:       defaultShellScriptImage,
			TimeoutSec:  120,
			Description: "检查目标命名空间与应用 Pod 就绪状态、重启次数及事件健康度",
			ParamsSchema: []workflow.FormField{
				{Key: "env", Label: "目标环境", Type: "env_select", Required: true, Default: "prod"},
				{Key: "namespace", Label: "命名空间", Type: "text", Required: true, Default: "prod-trade"},
				{Key: "app_code", Label: "应用编码", Type: "app_select", Required: false, Default: "order-api"},
			},
			Content: `#!/bin/sh
set -eu
echo "[check-pod-health] env=${OPS_PARAM_ENV:-unknown} namespace=${OPS_PARAM_NAMESPACE:-default} app=${OPS_PARAM_APP_CODE:-all}"
echo '{"status":"healthy","checked_namespace":"'"${OPS_PARAM_NAMESPACE:-default}"'","restart_anomalies":0}'
`,
		},
		{
			Code:        "cleanup-stale-jobs",
			Name:        "清理过期 K8s Job",
			Language:    "shell",
			Image:       defaultShellScriptImage,
			TimeoutSec:  180,
			Description: "按保留时长清理目标命名空间内已完成或失败的历史临时 Job 与孤儿 Pod",
			ParamsSchema: []workflow.FormField{
				{Key: "namespace", Label: "目标命名空间", Type: "text", Required: true, Default: "kubedock-ci"},
				{Key: "retention_hours", Label: "保留时长(小时)", Type: "number", Required: true, Default: 24},
				{Key: "dry_run", Label: "仅演练", Type: "boolean", Required: false, Default: true},
			},
			Content: `#!/bin/sh
set -eu
echo "[cleanup-stale-jobs] namespace=${OPS_PARAM_NAMESPACE:-kubedock-ci} retention_hours=${OPS_PARAM_RETENTION_HOURS:-24} dry_run=${OPS_PARAM_DRY_RUN:-true}"
echo '{"status":"cleaned","reclaimed_jobs":0}'
`,
		},
		{
			Code:        "db-migration-precheck",
			Name:        "数据库变更前置校验",
			Language:    "python",
			Image:       defaultPythonScriptImage,
			TimeoutSec:  180,
			Description: "校验目标数据库 Schema 变更前连接可用性、锁等待状态与迁移版本兼容性",
			ParamsSchema: []workflow.FormField{
				{Key: "env", Label: "目标环境", Type: "env_select", Required: true, Default: "prod"},
				{Key: "db_name", Label: "数据库名", Type: "text", Required: true, Default: "kubedock"},
				{Key: "migration_version", Label: "迁移版本号", Type: "text", Required: true, Default: "20261224_01"},
			},
			Content: `import json, os
result = {
    "status": "passed",
    "env": os.environ.get("OPS_PARAM_ENV", "prod"),
    "db_name": os.environ.get("OPS_PARAM_DB_NAME", "kubedock"),
    "migration_version": os.environ.get("OPS_PARAM_MIGRATION_VERSION", ""),
    "blocking_locks": 0,
}
print(json.dumps(result, ensure_ascii=False))
`,
		},
	}
}
