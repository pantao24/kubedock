package cd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

const (
	labelManagedBy      = "kubedock.io/managed-by"
	labelManagedByValue = "kubedock"
	labelTrack          = "kubedock.io/track"
	maxPodLogBytes      = 2 << 20 // 2 MiB safety cap for pod log reads
)

// Compile-time check that K8sDeployer satisfies Deployer.
var _ Deployer = (*K8sDeployer)(nil)

// PodSummary represents a live Pod's status enriched with plain-Chinese diagnostics.
type PodSummary struct {
	CPUUsageMillis   int64     `json:"cpu_usage_millis"`
	MemoryUsageBytes int64     `json:"memory_usage_bytes"`
	Name             string    `json:"name"`
	Phase            string    `json:"phase"`
	Ready            bool      `json:"ready"`
	Restarts         int32     `json:"restarts"`
	Image            string    `json:"image"`
	NodeName         string    `json:"node_name"`
	Reason           string    `json:"reason"`
	Diagnosis        string    `json:"diagnosis"`
	Suggestion       string    `json:"suggestion"`
	CreatedAt        time.Time `json:"created_at"`
}

// WorkloadStatus aggregates live Deployment, Service, and Pod state for an application.
type WorkloadStatus struct {
	Namespace         string       `json:"namespace"`
	WorkloadName      string       `json:"workload_name"`
	DesiredReplicas   int32        `json:"desired_replicas"`
	ReadyReplicas     int32        `json:"ready_replicas"`
	AvailableReplicas int32        `json:"available_replicas"`
	CurrentImage      string       `json:"current_image"`
	ActiveColor       string       `json:"active_color"`
	Pods              []PodSummary `json:"pods"`
	Healthy           bool         `json:"healthy"`
	Summary           string       `json:"summary"`
}

// TranslatePodProblem converts Kubernetes Pod/container states into beginner-friendly
// Chinese explanations and actionable remediation advice.
func TranslatePodProblem(phase, waitingReason, waitingMsg, terminatedReason string, exitCode int32) (diagnosis string, suggestion string) {
	phase = strings.TrimSpace(phase)
	waitingReason = strings.TrimSpace(waitingReason)
	waitingMsg = strings.TrimSpace(waitingMsg)
	terminatedReason = strings.TrimSpace(terminatedReason)

	// Prioritize OOMKilled even when the container has entered CrashLoopBackOff,
	// because memory exhaustion is the underlying root cause.
	if terminatedReason == "OOMKilled" || waitingReason == "OOMKilled" || exitCode == 137 {
		return "容器因内存超限被系统强制终止（OOMKilled，退出码 137）",
			"建议在发布配置中调高内存上限（Memory Limit），或排查应用是否存在内存泄漏、JVM 堆参数超过容器限额等问题。"
	}

	switch waitingReason {
	case "ImagePullBackOff", "ErrImagePull":
		return fmt.Sprintf("拉取容器镜像失败（%s），集群无法下载目标镜像", waitingReason),
			"请检查镜像地址与 Tag 是否存在、私有镜像仓库凭证（imagePullSecrets）是否已配置，以及集群节点网络能否访问镜像仓库。"
	case "InvalidImageName":
		return "容器镜像名称格式不合法（InvalidImageName），Kubernetes 无法解析该镜像地址",
			"请检查镜像地址是否包含非法字符、大写字母或多余空格，确认格式为 <registry>/<repository>:<tag>。"
	case "CrashLoopBackOff":
		if exitCode != 0 {
			return fmt.Sprintf("容器启动后反复崩溃重启（CrashLoopBackOff，退出码 %d）", exitCode),
				"请查看 Pod 实时日志定位启动报错，重点排查环境变量缺失、数据库连接失败、端口冲突或健康检查路径错误。"
		}
		return "容器启动后反复崩溃重启（CrashLoopBackOff）",
			"请查看 Pod 实时日志定位启动报错，重点排查环境变量缺失、数据库连接失败、端口冲突或健康检查路径错误。"
	case "CreateContainerConfigError":
		return "容器配置加载失败（CreateContainerConfigError），缺少引用的 ConfigMap 或 Secret",
			"请检查环境变量中引用的 ConfigMap（<应用>-config）或 Secret（<应用>-secret）是否已在目标命名空间中创建且键名一致。"
	case "CreateContainerError":
		return "创建容器失败（CreateContainerError），容器运行时无法初始化该容器",
			"请检查镜像入口命令（entrypoint/command）、挂载卷路径权限以及容器安全上下文（securityContext）配置。"
	case "RunContainerError":
		return "容器进程无法启动（RunContainerError），启动命令执行失败",
			"请确认镜像内的启动命令或可执行文件路径存在、具备可执行权限，且镜像架构（amd64/arm64）与集群节点匹配。"
	case "ContainerCreating", "PodInitializing":
		return fmt.Sprintf("容器正在创建或初始化中（%s）", waitingReason),
			"请稍候片刻；若长时间停滞，请检查存储卷（PVC）挂载、镜像体积过大或节点网络插件状态。"
	case "Unschedulable":
		return "Pod 无法调度到任何节点（Unschedulable），集群暂无满足资源或策略条件的节点",
			"请检查集群节点剩余 CPU/内存是否满足 Requests 配置，或检查节点污点（Taint）、亲和性及 PVC 绑定状态。"
	}

	if phase == "Pending" || strings.Contains(strings.ToLower(waitingMsg), "unschedulable") {
		return "Pod 处于等待调度状态（Pending），尚未分配到运行节点",
			"请检查集群节点剩余 CPU/内存资源是否充足、节点状态是否 Ready，以及是否存在未满足的调度约束或 PVC 绑定问题。"
	}

	if terminatedReason == "Completed" || phase == "Succeeded" {
		return "容器已正常执行完毕并退出（Completed）",
			"若该工作负载为常驻 Web/API 服务，请确认启动命令为前台阻塞运行，避免进程启动后立即退出。"
	}

	if phase == "Failed" || (terminatedReason != "" && exitCode != 0) {
		reason := terminatedReason
		if reason == "" {
			reason = "Error"
		}
		return fmt.Sprintf("容器异常退出（%s，退出码 %d）", reason, exitCode),
			"请查看 Pod 日志排查程序异常堆栈，核对启动参数、依赖服务可达性与健康检查配置。"
	}

	if phase == "Running" && waitingReason == "" && terminatedReason == "" {
		return "运行正常", "Pod 状态健康，无需处理。"
	}

	if waitingReason != "" {
		return fmt.Sprintf("容器处于等待状态（%s）", waitingReason),
			"请查看 Pod 详情与事件日志（kubectl describe pod）确认具体阻塞原因。"
	}

	return fmt.Sprintf("Pod 状态异常（Phase: %s）", phase),
		"请检查 Pod 事件与容器日志以定位具体原因。"
}

// K8sDeployer deploys and inspects real Kubernetes workloads via client-go.
type K8sDeployer struct {
	client          kubernetes.Interface
	restConfig      *rest.Config
	waitTimeout     time.Duration
	pollInterval    time.Duration
	skipRolloutWait bool
}

// NewK8sDeployerFromClient builds a K8sDeployer from an existing kubernetes.Interface
// (ideal for dependency injection and fake-client unit testing).
func NewK8sDeployerFromClient(client kubernetes.Interface, waitTimeout time.Duration, skipRolloutWait bool) *K8sDeployer {
	if waitTimeout <= 0 {
		waitTimeout = 3 * time.Minute
	}
	return &K8sDeployer{
		client:          client,
		waitTimeout:     waitTimeout,
		pollInterval:    2 * time.Second,
		skipRolloutWait: skipRolloutWait,
	}
}

// NewK8sDeployerFromKubeconfig loads Kubernetes client config from an explicit kubeconfig path,
// KUBECONFIG env / ~/.kube/config, or in-cluster config, verifies cluster reachability, and returns a K8sDeployer.
func NewK8sDeployerFromKubeconfig(kubeconfigPath string) (*K8sDeployer, error) {
	cfg, err := loadRestConfig(kubeconfigPath)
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
	d := NewK8sDeployerFromClient(client, 3*time.Minute, false)
	d.restConfig = rest.CopyConfig(cfg)
	return d, nil
}

// TestClusterConnection verifies connectivity to the target Kubernetes cluster and returns
// its server version and node count.
func TestClusterConnection(ctx context.Context, kubeconfigPath string) (serverVersion string, nodeCount int, err error) {
	cfg, err := loadRestConfig(kubeconfigPath)
	if err != nil {
		return "", 0, err
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 10 * time.Second
	}
	client, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return "", 0, fmt.Errorf("create kubernetes client: %w", err)
	}
	ver, err := client.Discovery().ServerVersion()
	if err != nil {
		return "", 0, fmt.Errorf("query cluster version: %w", err)
	}
	nodes, err := client.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		// Node inventory is optional. A namespaced deployer need not list nodes.
		return ver.GitVersion, 0, nil
	}
	return ver.GitVersion, len(nodes.Items), nil
}

func loadRestConfig(kubeconfigPath string) (*rest.Config, error) {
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

// EnsureNamespace ensures the target Kubernetes Namespace exists, creating it if missing.
func (d *K8sDeployer) EnsureNamespace(ctx context.Context, namespace string) error {
	ns := strings.TrimSpace(namespace)
	if ns == "" {
		ns = "default"
	}
	_, err := d.client.CoreV1().Namespaces().Get(ctx, ns, metav1.GetOptions{})
	if err == nil {
		return nil
	}
	if !apierrors.IsNotFound(err) {
		return fmt.Errorf("get namespace %q: %w", ns, err)
	}
	_, err = d.client.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name: ns,
			Labels: map[string]string{
				labelManagedBy: labelManagedByValue,
			},
		},
	}, metav1.CreateOptions{})
	if err != nil && !apierrors.IsAlreadyExists(err) {
		return fmt.Errorf("create namespace %q: %w", ns, err)
	}
	return nil
}

// Deploy applies real Kubernetes resources for Rolling, Blue-Green, or Canary release strategies.
func (d *K8sDeployer) Deploy(ctx context.Context, spec DeploySpec, emitLog func(LogEntry)) (*DeployResult, error) {
	if emitLog == nil {
		emitLog = func(LogEntry) {}
	}
	if spec.RolloutTimeout > 0 {
		configured := *d
		configured.waitTimeout = spec.RolloutTimeout
		d = &configured
	}
	if d.client == nil {
		return nil, fmt.Errorf("kubernetes client is not initialized")
	}

	manifest := normalizeManifest(spec.Manifest)
	spec.Manifest = manifest

	name := strings.TrimSpace(spec.WorkloadName)
	if name == "" {
		name = strings.TrimSpace(spec.AppCode)
	}
	appLabel := strings.TrimSpace(spec.AppCode)
	if appLabel == "" {
		appLabel = name
	}
	namespace := strings.TrimSpace(spec.Namespace)
	if namespace == "" {
		namespace = "default"
	}
	replicas := spec.Replicas
	if replicas < 0 {
		replicas = 2
	}
	spec.WorkloadName = name
	spec.AppCode = appLabel
	spec.Namespace = namespace
	spec.Replicas = replicas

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

	actionLabel := "部署"
	if spec.IsRollback {
		actionLabel = "回滚"
	}

	emitLog(LogEntry{
		Level:   "info",
		Message: fmt.Sprintf("[k8s-cd] 开始%s %s/%s（策略=%s，镜像=%s，副本数=%d）", actionLabel, namespace, name, spec.Strategy, spec.Image, replicas),
	})

	if err := d.EnsureNamespace(ctx, namespace); err != nil {
		emitLog(LogEntry{Level: "error", Message: fmt.Sprintf("[k8s-cd] 命名空间 %s 准备失败: %v", namespace, err)})
		return nil, err
	}
	if spec.RegistryPullSecret != nil {
		if err := d.syncRegistrySecret(ctx, namespace, spec.RegistryPullSecret); err != nil {
			return nil, err
		}
	}

	plainEnvs, secretEnvs := splitEnvVars(manifest.EnvVars)
	configName := name
	if spec.Strategy == StrategyCanary && !spec.IsRollback {
		configName += "-canary"
	}
	if len(plainEnvs) > 0 {
		if err := d.applyConfigMap(ctx, namespace, configName, appLabel, plainEnvs); err != nil {
			emitLog(LogEntry{Level: "error", Message: fmt.Sprintf("[k8s-cd] 更新 ConfigMap/%s-config 失败: %v", name, err)})
			return nil, err
		}
		emitLog(LogEntry{
			Level:   "info",
			Message: fmt.Sprintf("[k8s-cd] 已同步 ConfigMap/%s-config（%d 个普通环境变量；%d 个密文变量仅通过 secretKeyRef 引用）", name, len(plainEnvs), len(secretEnvs)),
		})
	} else if len(secretEnvs) > 0 {
		emitLog(LogEntry{
			Level:   "info",
			Message: fmt.Sprintf("[k8s-cd] 已绑定 %d 个密文环境变量（通过 Secret/%s-secret 引用，不写入明文）", len(secretEnvs), name),
		})
	}

	strategy := spec.Strategy
	if spec.IsRollback && strategy == StrategyCanary {
		strategy = StrategyRolling
	}
	switch strategy {
	case StrategyBlueGreen:
		if err := d.deployBlueGreen(ctx, spec, name, appLabel, namespace, nextColor, plainEnvs, secretEnvs, emitLog); err != nil {
			return nil, err
		}
	case StrategyCanary:
		if err := d.deployCanary(ctx, spec, name, appLabel, namespace, plainEnvs, secretEnvs, emitLog); err != nil {
			return nil, err
		}
	default:
		if err := d.deployRolling(ctx, spec, name, appLabel, namespace, plainEnvs, secretEnvs, emitLog); err != nil {
			return nil, err
		}
	}

	if strategy != StrategyCanary && !manifest.EnableIngress {
		if err := deleteManaged(ctx, d.client.NetworkingV1().Ingresses(namespace), name, appLabel); err != nil {
			return nil, fmt.Errorf("清理已禁用的 Ingress: %w", err)
		}
	}
	return &DeployResult{
		NewActiveColor: nextColor,
		RenderedYAML:   RenderDeploymentYAML(spec, nextColor),
	}, nil
}

func (d *K8sDeployer) deployRolling(
	ctx context.Context,
	spec DeploySpec,
	name, appLabel, namespace string,
	plainEnvs, secretEnvs []EnvVarSpec,
	emitLog func(LogEntry),
) error {
	dep := buildDeploymentObject(spec, name, name, appLabel, namespace, "", false, spec.Replicas, plainEnvs, secretEnvs)
	if spec.KeepCanaryPool {
		dep.Spec.Template.Labels[canaryPoolLabel] = canaryPool(spec)
	}
	created, err := d.applyDeployment(ctx, dep)
	if err != nil {
		emitLog(LogEntry{Level: "error", Message: fmt.Sprintf("[k8s-cd] 应用 Deployment/%s 失败: %v", name, err)})
		return err
	}
	verb := "更新"
	if created {
		verb = "创建"
	}
	emitLog(LogEntry{Level: "info", Message: fmt.Sprintf("[k8s-cd] 已%s Deployment/%s（RollingUpdate maxSurge=25%%, maxUnavailable=0）", verb, name)})

	// Wait for stable-labelled pods before narrowing a legacy app-only Service.
	if err := d.waitForDeploymentReady(ctx, namespace, name, emitLog); err != nil {
		return err
	}
	svcSelector := stableSelector(appLabel)
	if err := d.applyService(ctx, namespace, name, appLabel, svcSelector, spec.Manifest.Port); err != nil {
		emitLog(LogEntry{Level: "error", Message: fmt.Sprintf("[k8s-cd] 同步 Service/%s 失败: %v", name, err)})
		return err
	}
	emitLog(LogEntry{Level: "info", Message: fmt.Sprintf("[k8s-cd] 已同步主 Service/%s（80 -> %d）", name, spec.Manifest.Port)})

	if spec.Manifest.EnableIngress && strings.TrimSpace(spec.Manifest.IngressHost) != "" {
		if err := d.applyIngress(ctx, namespace, name, name, appLabel, spec.Manifest, false); err != nil {
			emitLog(LogEntry{Level: "error", Message: fmt.Sprintf("[k8s-cd] 同步 Ingress/%s 失败: %v", name, err)})
			return err
		}
		emitLog(LogEntry{Level: "info", Message: fmt.Sprintf("[k8s-cd] 已同步 Ingress/%s（Host: %s）", name, strings.TrimSpace(spec.Manifest.IngressHost))})
	}

	emitLog(LogEntry{Level: "info", Message: fmt.Sprintf("[k8s-cd] 滚动发布完成：Deployment/%s 全部副本健康就绪。", name)})
	return nil
}

func (d *K8sDeployer) deployBlueGreen(
	ctx context.Context,
	spec DeploySpec,
	name, appLabel, namespace, nextColor string,
	plainEnvs, secretEnvs []EnvVarSpec,
	emitLog func(LogEntry),
) error {
	prevColor := spec.ActiveColor
	if prevColor == "" {
		if nextColor == "green" {
			prevColor = "blue"
		} else {
			prevColor = "green"
		}
	}

	standbyName := fmt.Sprintf("%s-%s", name, nextColor)
	emitLog(LogEntry{
		Level:   "info",
		Message: fmt.Sprintf("[blue-green] 当前活跃色=%s -> 准备部署备用版本 Deployment/%s（color=%s）", prevColor, standbyName, nextColor),
	})

	standbyDep := buildDeploymentObject(spec, name, standbyName, appLabel, namespace, nextColor, false, spec.Replicas, plainEnvs, secretEnvs)
	if _, err := d.applyDeployment(ctx, standbyDep); err != nil {
		emitLog(LogEntry{Level: "error", Message: fmt.Sprintf("[blue-green] 部署备用 Deployment/%s 失败: %v", standbyName, err)})
		return err
	}

	if err := d.waitForDeploymentReady(ctx, namespace, standbyName, emitLog); err != nil {
		return err
	}
	emitLog(LogEntry{Level: "info", Message: fmt.Sprintf("[blue-green] 备用版本 Deployment/%s 健康检查通过。", standbyName)})

	previewSvcName := fmt.Sprintf("%s-preview", name)
	previewSelector := map[string]string{
		"app":   appLabel,
		"color": nextColor,
	}
	if err := d.applyService(ctx, namespace, previewSvcName, appLabel, previewSelector, spec.Manifest.Port); err != nil {
		emitLog(LogEntry{Level: "error", Message: fmt.Sprintf("[blue-green] 同步预览 Service/%s 失败: %v", previewSvcName, err)})
		return err
	}
	emitLog(LogEntry{Level: "info", Message: fmt.Sprintf("[blue-green] 已同步预览 Service/%s -> color=%s", previewSvcName, nextColor)})

	// Replace selector and port in the same resource-version checked update.
	if err := d.switchPrimaryServiceColor(ctx, namespace, name, appLabel, nextColor, spec.Manifest.Port); err != nil {
		emitLog(LogEntry{Level: "error", Message: fmt.Sprintf("[blue-green] 切换主 Service/%s 流量至 color=%s 失败: %v", name, nextColor, err)})
		return err
	}
	emitLog(LogEntry{Level: "info", Message: fmt.Sprintf("[blue-green] 已原子切换主 Service/%s 流量选择器 -> color=%s（零停机切换）", name, nextColor)})

	if spec.Manifest.EnableIngress && strings.TrimSpace(spec.Manifest.IngressHost) != "" {
		if err := d.applyIngress(ctx, namespace, name, name, appLabel, spec.Manifest, false); err != nil {
			emitLog(LogEntry{Level: "error", Message: fmt.Sprintf("[blue-green] 同步主 Ingress/%s 失败: %v", name, err)})
			return err
		}
	}

	emitLog(LogEntry{
		Level:   "info",
		Message: fmt.Sprintf("[k8s-cd] 蓝绿发布完成：线上流量已切至 color=%s，旧版本 %s-%s 保留以支持秒级回滚。", nextColor, name, prevColor),
	})
	return nil
}

func stableSelector(app string) map[string]string {
	return map[string]string{"app": app, labelTrack: "stable"}
}

// Keep the existing backend available while migrating pre-track deployments.
// Deployment selectors are immutable, so only update the pod template.
func (d *K8sDeployer) prepareStableService(ctx context.Context, namespace, name, app string, emitLog func(LogEntry)) error {
	services := d.client.CoreV1().Services(namespace)
	svc, err := services.Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if svc.Spec.Selector["color"] != "" || svc.Spec.Selector[labelTrack] == "stable" {
		return nil
	}
	deployments := d.client.AppsV1().Deployments(namespace)
	dep, err := deployments.Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return err
	}
	if dep.Spec.Template.Labels[labelTrack] != "stable" {
		if dep.Spec.Template.Labels == nil {
			dep.Spec.Template.Labels = map[string]string{}
		}
		dep.Spec.Template.Labels[labelTrack] = "stable"
		if _, err = deployments.Update(ctx, dep, metav1.UpdateOptions{}); err != nil {
			return err
		}
	}
	if err = d.waitForDeploymentReady(ctx, namespace, name, emitLog); err != nil {
		return err
	}
	svc.Spec.Selector = stableSelector(app)
	_, err = services.Update(ctx, svc, metav1.UpdateOptions{})
	return err
}

func (d *K8sDeployer) deployCanary(
	ctx context.Context,
	spec DeploySpec,
	name, appLabel, namespace string,
	plainEnvs, secretEnvs []EnvVarSpec,
	emitLog func(LogEntry),
) error {
	canaryName := fmt.Sprintf("%s-canary", name)

	if err := d.prepareStableService(ctx, namespace, name, appLabel, emitLog); err != nil {
		return fmt.Errorf("prepare stable service: %w", err)
	}

	replicas, err := d.canaryReplicas(ctx, spec, spec.Manifest.CanaryWeight)
	if err != nil {
		return err
	}
	emitLog(LogEntry{Level: "info", Message: fmt.Sprintf("[canary] 应用 Deployment/%s（%d 副本，目标权重=%d%%，镜像=%s）", canaryName, replicas, spec.Manifest.CanaryWeight, spec.Image)})
	canaryDep := buildDeploymentObject(spec, canaryName, canaryName, appLabel, namespace, "", true, replicas, plainEnvs, secretEnvs)
	// Secret references keep using the environment's existing secret.
	for i := range canaryDep.Spec.Template.Spec.Containers {
		for j := range canaryDep.Spec.Template.Spec.Containers[i].Env {
			ev := &canaryDep.Spec.Template.Spec.Containers[i].Env[j]
			if ev.ValueFrom != nil && ev.ValueFrom.SecretKeyRef != nil {
				ev.ValueFrom.SecretKeyRef.Name = name + "-secret"
			}
		}
	}
	canaryDep.Spec.Template.Labels[canaryPoolLabel] = canaryPool(spec)
	if _, err := d.applyDeployment(ctx, canaryDep); err != nil {
		return err
	}
	canarySelector := map[string]string{
		"app":      appLabel,
		labelTrack: "canary",
	}
	if err := d.applyService(ctx, namespace, canaryName, appLabel, canarySelector, spec.Manifest.Port); err != nil {
		emitLog(LogEntry{Level: "error", Message: fmt.Sprintf("[canary] 同步金丝雀 Service/%s 失败: %v", canaryName, err)})
		return err
	}

	mode := spec.canaryMode()
	if mode == "ingress_weight" {
		// Leave the stable Ingress intact when it already exists.
		if _, err := d.client.NetworkingV1().Ingresses(namespace).Get(ctx, name, metav1.GetOptions{}); apierrors.IsNotFound(err) {
			if _, serviceErr := d.client.CoreV1().Services(namespace).Get(ctx, name, metav1.GetOptions{}); serviceErr == nil {
				if err := d.applyIngress(ctx, namespace, name, name, appLabel, spec.Manifest, false); err != nil {
					return err
				}
			} else if !apierrors.IsNotFound(serviceErr) {
				return serviceErr
			}
		} else if err != nil {
			return err
		}
		staging := spec.Manifest
		staging.CanaryWeight = 0
		if err := d.applyIngress(ctx, namespace, canaryName, canaryName, appLabel, staging, true); err != nil {
			return err
		}
	}
	if err := d.waitForDeploymentReady(ctx, namespace, canaryName, emitLog); err != nil {
		return err
	}
	if err := d.ActivateCanary(ctx, spec, emitLog); err != nil {
		return err
	}

	emitLog(LogEntry{Level: "info", Message: "[canary] 金丝雀实例已就绪，等待手动推进。"})
	return nil
}

// DeleteWorkload removes the resources of a dedicated swimlane workload.
// Missing resources are already clean, so a partial deletion can be retried.
func (d *K8sDeployer) DeleteWorkload(ctx context.Context, namespace, name string) error {
	if namespace == "" || name == "" {
		return fmt.Errorf("namespace and workload name are required")
	}
	return errors.Join(
		d.deleteWorkloadResources(ctx, namespace, name, name),
		deleteManaged(ctx, d.client.CoreV1().ConfigMaps(namespace), name+"-config", name),
	)
}

func (d *K8sDeployer) deleteWorkloadResources(ctx context.Context, namespace, name, app string) error {
	return errors.Join(
		deleteManaged(ctx, d.client.NetworkingV1().Ingresses(namespace), name, app),
		deleteManaged(ctx, d.client.CoreV1().Services(namespace), name, app),
		deleteManaged(ctx, d.client.AppsV1().Deployments(namespace), name, app),
	)
}

type deletableResource[T metav1.Object] interface {
	Get(context.Context, string, metav1.GetOptions) (T, error)
	Delete(context.Context, string, metav1.DeleteOptions) error
}

// Optional resources may share a name with an unrelated object. Check ownership
// and use a UID precondition so a replacement cannot be deleted by a late retry.
func deleteManaged[T metav1.Object](ctx context.Context, client deletableResource[T], name, app string) error {
	obj, err := client.Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	labels := obj.GetLabels()
	if labels[labelManagedBy] != labelManagedByValue || labels["app"] != app {
		return nil
	}
	uid := obj.GetUID()
	err = client.Delete(ctx, name, metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid}})
	if apierrors.IsNotFound(err) {
		return nil
	}
	return err
}

func splitEnvVars(envVars []EnvVarSpec) (plainEnvs []EnvVarSpec, secretEnvs []EnvVarSpec) {
	for _, ev := range envVars {
		k := strings.TrimSpace(ev.Key)
		if k == "" {
			continue
		}
		if ev.IsSecret {
			// Intentionally drop plaintext Value so it is never propagated.
			secretEnvs = append(secretEnvs, EnvVarSpec{Key: k, IsSecret: true})
		} else {
			plainEnvs = append(plainEnvs, EnvVarSpec{Key: k, Value: ev.Value})
		}
	}
	return plainEnvs, secretEnvs
}

func parseQuantityOrDefault(raw, fallback string) resource.Quantity {
	if q, err := resource.ParseQuantity(strings.TrimSpace(raw)); err == nil {
		return q
	}
	return resource.MustParse(fallback)
}

func buildDeploymentObject(
	spec DeploySpec,
	baseName, deployName, appLabel, namespace, color string,
	isCanary bool,
	replicas int32,
	plainEnvs, secretEnvs []EnvVarSpec,
) *appsv1.Deployment {
	m := normalizeManifest(spec.Manifest)
	def := DefaultManifestConfig()

	selectorLabels := map[string]string{
		"app": appLabel,
	}
	podLabels := map[string]string{
		"app":          appLabel,
		labelManagedBy: labelManagedByValue,
	}
	metaLabels := map[string]string{
		"app":          appLabel,
		labelManagedBy: labelManagedByValue,
	}

	if color != "" {
		selectorLabels["color"] = color
		podLabels["color"] = color
		metaLabels["color"] = color
	}
	if isCanary {
		selectorLabels[labelTrack] = "canary"
		podLabels[labelTrack] = "canary"
		metaLabels[labelTrack] = "canary"
	} else if color == "" {
		selectorLabels[labelTrack] = "stable"
		podLabels[labelTrack] = "stable"
		metaLabels[labelTrack] = "stable"
	}

	var envList []corev1.EnvVar
	for _, ev := range plainEnvs {
		envList = append(envList, corev1.EnvVar{
			Name: ev.Key,
			ValueFrom: &corev1.EnvVarSource{
				ConfigMapKeyRef: &corev1.ConfigMapKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{
						Name: fmt.Sprintf("%s-config", baseName),
					},
					Key: ev.Key,
				},
			},
		})
	}
	for _, ev := range secretEnvs {
		envList = append(envList, corev1.EnvVar{
			Name: ev.Key,
			ValueFrom: &corev1.EnvVarSource{
				SecretKeyRef: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{
						Name: fmt.Sprintf("%s-secret", baseName),
					},
					Key: ev.Key,
				},
			},
		})
	}

	maxSurge := intstr.FromString("25%")
	maxUnavailable := intstr.FromInt32(0)

	probe := &corev1.Probe{
		ProbeHandler: corev1.ProbeHandler{
			HTTPGet: &corev1.HTTPGetAction{
				Path: m.HealthPath,
				Port: intstr.FromInt32(m.Port),
			},
		},
		InitialDelaySeconds: 5,
		PeriodSeconds:       10,
	}
	liveness := &corev1.Probe{
		ProbeHandler: corev1.ProbeHandler{
			HTTPGet: &corev1.HTTPGetAction{
				Path: m.HealthPath,
				Port: intstr.FromInt32(m.Port),
			},
		},
		InitialDelaySeconds: 15,
		PeriodSeconds:       20,
	}

	releaseIDStr := strconv.FormatInt(spec.ReleaseID, 10)

	var pullSecrets []corev1.LocalObjectReference
	if spec.RegistryPullSecret != nil {
		pullSecrets = []corev1.LocalObjectReference{{Name: spec.RegistryPullSecret.Name}}
	}
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      deployName,
			Namespace: namespace,
			Labels:    metaLabels,
			Annotations: map[string]string{
				"kubedock.io/release-id": releaseIDStr,
				"kubedock.io/strategy":   string(spec.Strategy),
			},
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Strategy: appsv1.DeploymentStrategy{
				Type: appsv1.RollingUpdateDeploymentStrategyType,
				RollingUpdate: &appsv1.RollingUpdateDeployment{
					MaxSurge:       &maxSurge,
					MaxUnavailable: &maxUnavailable,
				},
			},
			Selector: &metav1.LabelSelector{
				MatchLabels: selectorLabels,
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: podLabels,
					Annotations: map[string]string{
						"kubedock.io/release-id": releaseIDStr,
					},
				},
				Spec: corev1.PodSpec{
					ImagePullSecrets: pullSecrets,
					Containers: []corev1.Container{
						{
							Name:  appLabel,
							Image: spec.Image,
							Ports: []corev1.ContainerPort{
								{
									Name:          "http",
									ContainerPort: m.Port,
									Protocol:      corev1.ProtocolTCP,
								},
							},
							Env:            envList,
							ReadinessProbe: probe,
							LivenessProbe:  liveness,
							Resources: corev1.ResourceRequirements{
								Requests: corev1.ResourceList{
									corev1.ResourceCPU:    parseQuantityOrDefault(m.CPURequest, def.CPURequest),
									corev1.ResourceMemory: parseQuantityOrDefault(m.MemoryRequest, def.MemoryRequest),
								},
								Limits: corev1.ResourceList{
									corev1.ResourceCPU:    parseQuantityOrDefault(m.CPULimit, def.CPULimit),
									corev1.ResourceMemory: parseQuantityOrDefault(m.MemoryLimit, def.MemoryLimit),
								},
							},
						},
					},
				},
			},
		},
	}
}

func (d *K8sDeployer) applyConfigMap(ctx context.Context, namespace, baseName, appLabel string, plainEnvs []EnvVarSpec) error {
	cmName := fmt.Sprintf("%s-config", baseName)
	data := make(map[string]string, len(plainEnvs))
	for _, ev := range plainEnvs {
		data[ev.Key] = ev.Value
	}
	desired := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      cmName,
			Namespace: namespace,
			Labels: map[string]string{
				"app":          appLabel,
				labelManagedBy: labelManagedByValue,
			},
		},
		Data: data,
	}

	existing, err := d.client.CoreV1().ConfigMaps(namespace).Get(ctx, cmName, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		_, err = d.client.CoreV1().ConfigMaps(namespace).Create(ctx, desired, metav1.CreateOptions{})
		return err
	}
	if err != nil {
		return err
	}
	updated := existing.DeepCopy()
	updated.Labels = desired.Labels
	updated.Data = desired.Data
	_, err = d.client.CoreV1().ConfigMaps(namespace).Update(ctx, updated, metav1.UpdateOptions{})
	return err
}

func (d *K8sDeployer) applyDeployment(ctx context.Context, desired *appsv1.Deployment) (created bool, err error) {
	existing, err := d.client.AppsV1().Deployments(desired.Namespace).Get(ctx, desired.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		_, err = d.client.AppsV1().Deployments(desired.Namespace).Create(ctx, desired, metav1.CreateOptions{})
		return true, err
	}
	if err != nil {
		return false, err
	}

	updated := existing.DeepCopy()
	updated.Labels = desired.Labels
	if updated.Annotations == nil {
		updated.Annotations = map[string]string{}
	}
	for k, v := range desired.Annotations {
		updated.Annotations[k] = v
	}
	updated.Spec.Replicas = desired.Spec.Replicas
	updated.Spec.Strategy = desired.Spec.Strategy
	updated.Spec.Template = desired.Spec.Template
	updated.Spec.Template.Spec.ImagePullSecrets = mergePullSecrets(existing.Spec.Template.Spec.ImagePullSecrets, desired.Spec.Template.Spec.ImagePullSecrets)
	if updated.Spec.Selector == nil {
		updated.Spec.Selector = desired.Spec.Selector
	}
	_, err = d.client.AppsV1().Deployments(desired.Namespace).Update(ctx, updated, metav1.UpdateOptions{})
	return false, err
}

func (d *K8sDeployer) applyService(ctx context.Context, namespace, svcName, appLabel string, selector map[string]string, targetPort int32) error {
	desired := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:      svcName,
			Namespace: namespace,
			Labels: map[string]string{
				"app":          appLabel,
				labelManagedBy: labelManagedByValue,
			},
		},
		Spec: corev1.ServiceSpec{
			Selector: selector,
			Ports: []corev1.ServicePort{
				{
					Name:       "http",
					Port:       80,
					TargetPort: intstr.FromInt32(targetPort),
					Protocol:   corev1.ProtocolTCP,
				},
			},
		},
	}

	existing, err := d.client.CoreV1().Services(namespace).Get(ctx, svcName, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		_, err = d.client.CoreV1().Services(namespace).Create(ctx, desired, metav1.CreateOptions{})
		return err
	}
	if err != nil {
		return err
	}

	updated := existing.DeepCopy()
	updated.Labels = desired.Labels
	updated.Spec.Selector = desired.Spec.Selector
	updated.Spec.Ports = desired.Spec.Ports
	_, err = d.client.CoreV1().Services(namespace).Update(ctx, updated, metav1.UpdateOptions{})
	return err
}

func (d *K8sDeployer) switchPrimaryServiceColor(ctx context.Context, namespace, svcName, appLabel, color string, targetPort int32) error {
	return d.applyService(ctx, namespace, svcName, appLabel, map[string]string{"app": appLabel, "color": color}, targetPort)
}

func (d *K8sDeployer) applyIngress(ctx context.Context, namespace, ingressName, serviceName, appLabel string, m ManifestConfig, isCanary bool) error {
	host := strings.TrimSpace(m.IngressHost)
	if host == "" {
		return nil
	}
	ingressClass := "nginx"
	pathType := networkingv1.PathTypePrefix

	annotations := map[string]string{}
	if isCanary {
		annotations["nginx.ingress.kubernetes.io/canary"] = "true"
		annotations["nginx.ingress.kubernetes.io/canary-weight"] = strconv.Itoa(m.CanaryWeight)
	}

	var tls []networkingv1.IngressTLS
	if m.IngressTLS {
		tls = []networkingv1.IngressTLS{
			{
				Hosts:      []string{host},
				SecretName: fmt.Sprintf("%s-tls", serviceName),
			},
		}
	}

	desired := &networkingv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{
			Name:        ingressName,
			Namespace:   namespace,
			Annotations: annotations,
			Labels: map[string]string{
				"app":          appLabel,
				labelManagedBy: labelManagedByValue,
			},
		},
		Spec: networkingv1.IngressSpec{
			IngressClassName: &ingressClass,
			TLS:              tls,
			Rules: []networkingv1.IngressRule{
				{
					Host: host,
					IngressRuleValue: networkingv1.IngressRuleValue{
						HTTP: &networkingv1.HTTPIngressRuleValue{
							Paths: []networkingv1.HTTPIngressPath{
								{
									Path:     "/",
									PathType: &pathType,
									Backend: networkingv1.IngressBackend{
										Service: &networkingv1.IngressServiceBackend{
											Name: serviceName,
											Port: networkingv1.ServiceBackendPort{
												Number: 80,
											},
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}

	existing, err := d.client.NetworkingV1().Ingresses(namespace).Get(ctx, ingressName, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		_, err = d.client.NetworkingV1().Ingresses(namespace).Create(ctx, desired, metav1.CreateOptions{})
		return err
	}
	if err != nil {
		return err
	}

	updated := existing.DeepCopy()
	updated.Labels = desired.Labels
	updated.Annotations = desired.Annotations
	updated.Spec = desired.Spec
	_, err = d.client.NetworkingV1().Ingresses(namespace).Update(ctx, updated, metav1.UpdateOptions{})
	return err
}

func (d *K8sDeployer) waitForDeploymentReady(ctx context.Context, namespace, deployName string, emitLog func(LogEntry)) error {
	if d.skipRolloutWait {
		emitLog(LogEntry{Level: "info", Message: fmt.Sprintf("[k8s-watch] 已应用 Deployment/%s（跳过就绪等待模式）", deployName)})
		return nil
	}

	waitCtx, cancel := context.WithTimeout(ctx, d.waitTimeout)
	defer cancel()

	interval := d.pollInterval
	if interval <= 0 {
		interval = 2 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	var lastReady int32 = -1
	lastWarning := ""
	lastFailure := ""

	checkOnce := func() (done bool, err error) {
		dep, err := d.client.AppsV1().Deployments(namespace).Get(waitCtx, deployName, metav1.GetOptions{})
		if err != nil {
			return false, fmt.Errorf("get deployment %s/%s: %w", namespace, deployName, err)
		}
		desired := int32(1)
		if dep.Spec.Replicas != nil {
			desired = *dep.Spec.Replicas
		}
		if desired == 0 {
			return true, nil
		}

		if dep.Status.ReadyReplicas != lastReady {
			lastReady = dep.Status.ReadyReplicas
			emitLog(LogEntry{
				Level:   "info",
				Message: fmt.Sprintf("[k8s-watch] Deployment/%s 就绪进度: %d/%d Ready (updated=%d, available=%d)", deployName, dep.Status.ReadyReplicas, desired, dep.Status.UpdatedReplicas, dep.Status.AvailableReplicas),
			})
		}

		if dep.Status.ObservedGeneration >= dep.Generation &&
			dep.Status.UpdatedReplicas >= desired &&
			dep.Status.ReadyReplicas >= desired &&
			dep.Status.AvailableReplicas >= desired && dep.Status.UnavailableReplicas == 0 && dep.Status.Replicas <= desired {
			return true, nil
		}

		// Surface Pod diagnostic warnings while waiting so operators get immediate feedback.
		if dep.Spec.Selector != nil && len(dep.Spec.Selector.MatchLabels) > 0 {
			selector := metav1.FormatLabelSelector(dep.Spec.Selector)
			pods, listErr := d.client.CoreV1().Pods(namespace).List(waitCtx, metav1.ListOptions{LabelSelector: selector})
			if listErr == nil {
				failure := ""
				warnMsg := ""
				for i := range pods.Items {
					summary := summarizePod(&pods.Items[i])
					if dep.Labels[labelTrack] == "canary" && canaryFailure(summary) && failure == "" {
						failure = summary.Name + "/" + summary.Reason
						if failure == lastFailure {
							return false, fmt.Errorf("金丝雀持续异常：%s", summary.Diagnosis)
						}
					}
					if warnMsg == "" && !summary.Ready && summary.Reason != "" && summary.Reason != "ContainerCreating" && summary.Reason != "PodInitializing" && summary.Reason != "Running" {
						warnMsg = fmt.Sprintf("[k8s-watch] Pod %s 异常（%s）：%s 建议：%s", summary.Name, summary.Reason, summary.Diagnosis, summary.Suggestion)
					}
				}
				if warnMsg != "" && warnMsg != lastWarning {
					lastWarning = warnMsg
					emitLog(LogEntry{Level: "warn", Message: warnMsg})
				}
				lastFailure = failure
			} else {
				lastFailure = ""
			}
		}

		return false, nil
	}

	if done, err := checkOnce(); err != nil {
		return err
	} else if done {
		return nil
	}

	for {
		select {
		case <-waitCtx.Done():
			if ctx.Err() != nil {
				emitLog(LogEntry{Level: "warn", Message: "[k8s-watch] 发布等待已取消"})
				return ctx.Err()
			}
			msg := fmt.Sprintf("等待 Deployment/%s 就绪超时（>%s）", deployName, d.waitTimeout)
			if lastWarning != "" {
				msg = fmt.Sprintf("%s；最近诊断：%s", msg, lastWarning)
			}
			emitLog(LogEntry{Level: "error", Message: "[k8s-watch] " + msg})
			return fmt.Errorf("%s", msg)
		case <-ticker.C:
			done, err := checkOnce()
			if err != nil {
				return err
			}
			if done {
				return nil
			}
		}
	}
}

// GetWorkloadStatus inspects live Deployments, primary Service (to identify Blue-Green active color),
// and Pods matching app=<appCode>, enriching unhealthy Pods with plain-Chinese diagnostics.
func (d *K8sDeployer) GetWorkloadStatus(ctx context.Context, namespace, appCode string) (*WorkloadStatus, error) {
	if d.client == nil {
		return nil, fmt.Errorf("kubernetes client is not initialized")
	}
	ns := strings.TrimSpace(namespace)
	if ns == "" {
		ns = "default"
	}
	app := strings.TrimSpace(appCode)
	if app == "" {
		return nil, fmt.Errorf("appCode is required")
	}

	status := &WorkloadStatus{
		Namespace:    ns,
		WorkloadName: app,
		Pods:         []PodSummary{},
	}

	// Detect active Blue-Green color from primary Service selector.
	if svc, err := d.client.CoreV1().Services(ns).Get(ctx, app, metav1.GetOptions{}); err == nil && svc != nil {
		if c := strings.TrimSpace(svc.Spec.Selector["color"]); c != "" {
			status.ActiveColor = c
		}
	}

	// Discover live Deployments for this application.
	depList, err := d.client.AppsV1().Deployments(ns).List(ctx, metav1.ListOptions{
		LabelSelector: fmt.Sprintf("app=%s", app),
	})
	if err != nil {
		return nil, fmt.Errorf("list deployments in %s: %w", ns, err)
	}

	var activeDep *appsv1.Deployment
	if len(depList.Items) > 0 {
		activeDep = pickActiveDeployment(depList.Items, app, status.ActiveColor)
	} else {
		// Fallback to direct lookup by name if Deployment lacks metadata label app=<appCode>.
		candidateName := app
		if status.ActiveColor != "" {
			candidateName = fmt.Sprintf("%s-%s", app, status.ActiveColor)
		}
		if dep, getErr := d.client.AppsV1().Deployments(ns).Get(ctx, candidateName, metav1.GetOptions{}); getErr == nil {
			activeDep = dep
		}
	}

	if activeDep != nil {
		status.WorkloadName = activeDep.Name
		if activeDep.Spec.Replicas != nil {
			status.DesiredReplicas = *activeDep.Spec.Replicas
		}
		status.ReadyReplicas = activeDep.Status.ReadyReplicas
		status.AvailableReplicas = activeDep.Status.AvailableReplicas
		if len(activeDep.Spec.Template.Spec.Containers) > 0 {
			status.CurrentImage = activeDep.Spec.Template.Spec.Containers[0].Image
		}
	}

	// List all Pods matching app=<appCode>.
	podList, err := d.client.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{
		LabelSelector: fmt.Sprintf("app=%s", app),
	})
	if err != nil {
		return nil, fmt.Errorf("list pods in %s: %w", ns, err)
	}

	sort.Slice(podList.Items, func(i, j int) bool {
		if !podList.Items[i].CreationTimestamp.Equal(&podList.Items[j].CreationTimestamp) {
			return podList.Items[i].CreationTimestamp.After(podList.Items[j].CreationTimestamp.Time)
		}
		return podList.Items[i].Name < podList.Items[j].Name
	})

	var unhealthyPods []PodSummary
	var readyPodCount int32
	for i := range podList.Items {
		ps := summarizePod(&podList.Items[i])
		status.Pods = append(status.Pods, ps)
		if ps.Ready {
			readyPodCount++
		} else {
			unhealthyPods = append(unhealthyPods, ps)
		}
		if status.CurrentImage == "" && ps.Image != "" {
			status.CurrentImage = ps.Image
		}
	}

	if len(status.Pods) > 0 {
		podMetrics := d.podMetrics(ctx, ns)
		for i := range status.Pods {
			pod := &status.Pods[i]
			current := podMetrics[types.NamespacedName{Namespace: ns, Name: pod.Name}]
			pod.CPUUsageMillis = current.cpuMillis
			pod.MemoryUsageBytes = current.memoryBytes
		}
	}

	if activeDep == nil && len(status.Pods) > 0 {
		status.DesiredReplicas = int32(len(status.Pods))
		status.ReadyReplicas = readyPodCount
		status.AvailableReplicas = readyPodCount
	}

	// Compute overall health and plain-Chinese summary.
	if activeDep == nil && len(status.Pods) == 0 {
		status.Healthy = false
		status.Summary = fmt.Sprintf("命名空间 %s 下暂未发现 %s 的运行实例", ns, app)
		return status, nil
	}

	if activeDep != nil {
		status.Healthy = status.DesiredReplicas > 0 &&
			status.ReadyReplicas >= status.DesiredReplicas &&
			len(unhealthyPods) == 0
	} else {
		status.Healthy = len(status.Pods) > 0 && len(unhealthyPods) == 0
	}

	if status.Healthy {
		if status.ActiveColor != "" {
			status.Summary = fmt.Sprintf("服务运行健康：%d/%d 个副本已就绪（当前蓝绿流量：%s）", status.ReadyReplicas, status.DesiredReplicas, status.ActiveColor)
		} else {
			status.Summary = fmt.Sprintf("服务运行健康：%d/%d 个副本已就绪", status.ReadyReplicas, status.DesiredReplicas)
		}
	} else if len(unhealthyPods) > 0 {
		first := unhealthyPods[0]
		status.Summary = fmt.Sprintf("发现 %d 个异常 Pod（%s：%s）", len(unhealthyPods), first.Name, first.Diagnosis)
	} else {
		status.Summary = fmt.Sprintf("工作负载尚未就绪：%d/%d 个副本已就绪", status.ReadyReplicas, status.DesiredReplicas)
	}

	return status, nil
}

func pickActiveDeployment(deps []appsv1.Deployment, app, activeColor string) *appsv1.Deployment {
	if activeColor != "" {
		wantName := fmt.Sprintf("%s-%s", app, activeColor)
		for i := range deps {
			if deps[i].Name == wantName || deps[i].Labels["color"] == activeColor {
				return &deps[i]
			}
		}
	}
	for i := range deps {
		if deps[i].Name == app {
			return &deps[i]
		}
	}
	for i := range deps {
		if deps[i].Labels[labelTrack] != "canary" {
			return &deps[i]
		}
	}
	return &deps[0]
}

func summarizePod(pod *corev1.Pod) PodSummary {
	summary := PodSummary{
		Name:      pod.Name,
		Phase:     string(pod.Status.Phase),
		NodeName:  pod.Spec.NodeName,
		CreatedAt: pod.CreationTimestamp.Time,
	}
	if len(pod.Spec.Containers) > 0 {
		summary.Image = pod.Spec.Containers[0].Image
	}

	var waitingReason, waitingMsg, terminatedReason string
	var exitCode int32

	// Check init containers first for initialization failures.
	for _, cs := range pod.Status.InitContainerStatuses {
		summary.Restarts += cs.RestartCount
		if cs.State.Waiting != nil && cs.State.Waiting.Reason != "" {
			waitingReason = cs.State.Waiting.Reason
			waitingMsg = cs.State.Waiting.Message
		}
		if cs.State.Terminated != nil && cs.State.Terminated.ExitCode != 0 {
			terminatedReason = cs.State.Terminated.Reason
			exitCode = cs.State.Terminated.ExitCode
		}
	}

	allReady := len(pod.Status.ContainerStatuses) > 0 && pod.Status.Phase == corev1.PodRunning
	for _, cs := range pod.Status.ContainerStatuses {
		summary.Restarts += cs.RestartCount
		if cs.Image != "" && summary.Image == "" {
			summary.Image = cs.Image
		}
		if !cs.Ready {
			allReady = false
		}
		if cs.State.Waiting != nil && cs.State.Waiting.Reason != "" && waitingReason == "" {
			waitingReason = cs.State.Waiting.Reason
			waitingMsg = cs.State.Waiting.Message
		}
		if cs.State.Terminated != nil && terminatedReason == "" {
			if cs.State.Terminated.Reason != "" || cs.State.Terminated.ExitCode != 0 {
				terminatedReason = cs.State.Terminated.Reason
				exitCode = cs.State.Terminated.ExitCode
			}
		}
		// When a container is currently not ready (e.g., in CrashLoopBackOff), inspect
		// LastTerminationState to uncover root causes such as OOMKilled (exit code 137).
		if !cs.Ready && cs.LastTerminationState.Terminated != nil && terminatedReason == "" {
			terminatedReason = cs.LastTerminationState.Terminated.Reason
			exitCode = cs.LastTerminationState.Terminated.ExitCode
		}
	}

	// Check scheduling conditions for Pending pods.
	if pod.Status.Phase == corev1.PodPending && waitingReason == "" {
		for _, cond := range pod.Status.Conditions {
			if cond.Type == corev1.PodScheduled && cond.Status == corev1.ConditionFalse {
				waitingReason = cond.Reason
				waitingMsg = cond.Message
				break
			}
		}
	}

	summary.Ready = allReady && waitingReason == "" && (terminatedReason == "" || terminatedReason == "Completed")

	switch {
	case terminatedReason == "OOMKilled" || exitCode == 137:
		summary.Reason = "OOMKilled"
	case waitingReason != "":
		summary.Reason = waitingReason
	case terminatedReason != "":
		summary.Reason = terminatedReason
	case pod.Status.Reason != "":
		summary.Reason = pod.Status.Reason
	default:
		summary.Reason = string(pod.Status.Phase)
	}

	if summary.Ready {
		summary.Reason = "Running"
		summary.Diagnosis, summary.Suggestion = TranslatePodProblem("Running", "", "", "", 0)
	} else {
		summary.Diagnosis, summary.Suggestion = TranslatePodProblem(
			string(pod.Status.Phase),
			waitingReason,
			waitingMsg,
			terminatedReason,
			exitCode,
		)
	}

	return summary
}

// GetPodLogs fetches the last tailLines lines of logs from a live Kubernetes Pod.
func (d *K8sDeployer) GetPodLogs(ctx context.Context, namespace, appCode, podName string, tailLines int64) (string, error) {
	if d.client == nil {
		return "", fmt.Errorf("kubernetes client is not initialized")
	}
	ns := strings.TrimSpace(namespace)
	if ns == "" {
		ns = "default"
	}
	name := strings.TrimSpace(podName)
	if name == "" {
		return "", fmt.Errorf("podName is required")
	}
	if tailLines <= 0 {
		tailLines = 200
	}

	pod, err := d.client.CoreV1().Pods(ns).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return "", fmt.Errorf("verify pod ownership: %w", err)
	}
	if appCode == "" || (pod.Labels["app"] != appCode && pod.Labels["app.kubernetes.io/name"] != appCode) {
		return "", fmt.Errorf("pod does not belong to this application")
	}
	req := d.client.CoreV1().Pods(ns).GetLogs(name, &corev1.PodLogOptions{
		TailLines: &tailLines,
	})
	stream, err := req.Stream(ctx)
	if err != nil {
		return "", fmt.Errorf("stream logs for pod %s/%s: %w", ns, name, err)
	}
	defer stream.Close()

	data, err := io.ReadAll(io.LimitReader(stream, maxPodLogBytes))
	if err != nil {
		return "", fmt.Errorf("read logs for pod %s/%s: %w", ns, name, err)
	}
	return string(data), nil
}
