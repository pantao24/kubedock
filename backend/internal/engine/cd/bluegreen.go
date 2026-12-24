package cd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"
)

// BlueGreenPreviewResult describes the preview state after standby deployment becomes Ready
// and before live traffic is cut over.
type BlueGreenPreviewResult struct {
	ActiveColor    string
	PreviewColor   string
	PreviewService string
	RenderedYAML   string
}

// OppositeColor returns the standby Blue-Green color opposite to active.
func OppositeColor(active string) string {
	if strings.EqualFold(strings.TrimSpace(active), "green") {
		return "blue"
	}
	return "green"
}

// NormalizeBlueGreenColors resolves the current live color and next preview color.
func NormalizeBlueGreenColors(active string) (stableColor, previewColor string) {
	stable := strings.ToLower(strings.TrimSpace(active))
	if stable != "blue" && stable != "green" {
		stable = "blue"
	}
	return stable, OppositeColor(stable)
}

// DeployBlueGreenPreview deploys the standby color Deployment, waits for all replicas
// to become Ready, and updates the <app>-preview Service to route verification traffic
// to the preview color. The primary Service <app> is intentionally left untouched so
// production traffic stays on the stable color until an explicit cutover is triggered.
func (d *K8sDeployer) DeployBlueGreenPreview(ctx context.Context, spec DeploySpec, emitLog func(LogEntry)) (*BlueGreenPreviewResult, error) {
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
	spec.Strategy = StrategyBlueGreen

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

	// Prefer the live primary Service selector when detecting the active color.
	activeColor := strings.TrimSpace(spec.ActiveColor)
	if svc, err := d.client.CoreV1().Services(namespace).Get(ctx, name, metav1.GetOptions{}); err == nil && svc != nil {
		if c := strings.TrimSpace(svc.Spec.Selector["color"]); c == "blue" || c == "green" {
			activeColor = c
		}
	}
	stableColor, previewColor := NormalizeBlueGreenColors(activeColor)
	spec.ActiveColor = stableColor

	emitLog(LogEntry{
		Level:   "info",
		Message: fmt.Sprintf("[blue-green] 开始蓝绿预览部署 %s/%s（当前活跃色=%s，预览新色=%s，镜像=%s，副本数=%d）", namespace, name, stableColor, previewColor, spec.Image, replicas),
	})

	if err := d.EnsureNamespace(ctx, namespace); err != nil {
		emitLog(LogEntry{Level: "error", Message: fmt.Sprintf("[blue-green] 命名空间 %s 准备失败: %v", namespace, err)})
		return nil, err
	}
	if spec.RegistryPullSecret != nil {
		if err := d.syncRegistrySecret(ctx, namespace, spec.RegistryPullSecret); err != nil {
			return nil, err
		}
	}

	plainEnvs, secretEnvs := splitEnvVars(manifest.EnvVars)
	if len(plainEnvs) > 0 {
		if err := d.applyConfigMap(ctx, namespace, name, appLabel, plainEnvs); err != nil {
			emitLog(LogEntry{Level: "error", Message: fmt.Sprintf("[blue-green] 更新 ConfigMap/%s-config 失败: %v", name, err)})
			return nil, err
		}
	}

	if err := d.prepareBlueGreenPreview(ctx, spec, name, appLabel, namespace, stableColor, previewColor, plainEnvs, secretEnvs, emitLog); err != nil {
		return nil, err
	}

	emitLog(LogEntry{
		Level:   "info",
		Message: fmt.Sprintf("[blue-green] 预览环境就绪，停留在 waiting_cutover：主 Service/%s 仍指向旧色 color=%s，请通过预览 Service/%s-preview 验货后执行切流。", name, stableColor, name),
	})

	return &BlueGreenPreviewResult{
		ActiveColor:    stableColor,
		PreviewColor:   previewColor,
		PreviewService: fmt.Sprintf("%s-preview.%s.svc", name, namespace),
		RenderedYAML:   RenderBlueGreenPreviewYAML(spec, stableColor, previewColor),
	}, nil
}

// prepareBlueGreenPreview applies the standby color Deployment, waits for readiness,
// and points the <app>-preview Service to the standby color without mutating the primary Service.
func (d *K8sDeployer) prepareBlueGreenPreview(
	ctx context.Context,
	spec DeploySpec,
	name, appLabel, namespace, stableColor, previewColor string,
	plainEnvs, secretEnvs []EnvVarSpec,
	emitLog func(LogEntry),
) error {
	standbyName := fmt.Sprintf("%s-%s", name, previewColor)
	emitLog(LogEntry{
		Level:   "info",
		Message: fmt.Sprintf("[blue-green] 当前活跃色=%s -> 准备部署备用版本 Deployment/%s（color=%s）", stableColor, standbyName, previewColor),
	})

	standbyDep := buildDeploymentObject(spec, name, standbyName, appLabel, namespace, previewColor, false, spec.Replicas, plainEnvs, secretEnvs)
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
		"color": previewColor,
	}
	if err := d.applyService(ctx, namespace, previewSvcName, appLabel, previewSelector, spec.Manifest.Port); err != nil {
		emitLog(LogEntry{Level: "error", Message: fmt.Sprintf("[blue-green] 同步预览 Service/%s 失败: %v", previewSvcName, err)})
		return err
	}
	emitLog(LogEntry{Level: "info", Message: fmt.Sprintf("[blue-green] 已同步预览 Service/%s -> color=%s", previewSvcName, previewColor)})
	return nil
}

// CutoverBlueGreen atomically patches the primary Service selector to route 100% live
// traffic to targetColor while retaining the previous color Deployment warm for instant rollback.
func (d *K8sDeployer) CutoverBlueGreen(ctx context.Context, spec DeploySpec, targetColor string, emitLog func(LogEntry)) error {
	if emitLog == nil {
		emitLog = func(LogEntry) {}
	}
	if d.client == nil {
		return fmt.Errorf("kubernetes client is not initialized")
	}
	targetColor = strings.ToLower(strings.TrimSpace(targetColor))
	if targetColor != "blue" && targetColor != "green" {
		return fmt.Errorf("无效的蓝绿目标颜色: %q", targetColor)
	}

	manifest := normalizeManifest(spec.Manifest)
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

	// Ensure the target color Deployment exists before switching live traffic.
	targetDepName := fmt.Sprintf("%s-%s", name, targetColor)
	dep, err := d.client.AppsV1().Deployments(namespace).Get(ctx, targetDepName, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("目标颜色 Deployment/%s 不可用: %w", targetDepName, err)
	}
	if dep.Spec.Replicas != nil && *dep.Spec.Replicas == 0 {
		return fmt.Errorf("目标颜色 Deployment/%s 副本数为 0，禁止切流", targetDepName)
	}

	if err := d.patchPrimaryServiceSelector(ctx, namespace, name, appLabel, map[string]string{
		"app":   appLabel,
		"color": targetColor,
	}, manifest.Port); err != nil {
		emitLog(LogEntry{Level: "error", Message: fmt.Sprintf("[blue-green] 原子切流主 Service/%s 至 color=%s 失败: %v", name, targetColor, err)})
		return err
	}
	emitLog(LogEntry{Level: "info", Message: fmt.Sprintf("[blue-green] 已毫秒级原子 Patch 主 Service/%s selector -> color=%s", name, targetColor)})

	if manifest.EnableIngress && strings.TrimSpace(manifest.IngressHost) != "" {
		if err := d.applyIngress(ctx, namespace, name, name, appLabel, manifest, false); err != nil {
			emitLog(LogEntry{Level: "error", Message: fmt.Sprintf("[blue-green] 同步主 Ingress/%s 失败: %v", name, err)})
			return err
		}
	} else {
		if err := deleteManaged(ctx, d.client.NetworkingV1().Ingresses(namespace), name, appLabel); err != nil {
			return fmt.Errorf("清理已禁用的 Ingress: %w", err)
		}
	}
	return nil
}

// RollbackBlueGreen restores live traffic back to stableColor (when already cut over)
// or scales down the unswitched preview Deployment (when aborted during waiting_cutover).
func (d *K8sDeployer) RollbackBlueGreen(ctx context.Context, spec DeploySpec, stableColor, previewColor string, wasCutover bool, emitLog func(LogEntry)) error {
	if emitLog == nil {
		emitLog = func(LogEntry) {}
	}
	if d.client == nil {
		return fmt.Errorf("kubernetes client is not initialized")
	}

	manifest := normalizeManifest(spec.Manifest)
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

	stableColor = strings.ToLower(strings.TrimSpace(stableColor))
	previewColor = strings.ToLower(strings.TrimSpace(previewColor))

	if wasCutover {
		selector := stableSelector(appLabel)
		if stableColor == "blue" || stableColor == "green" {
			selector = map[string]string{
				"app":   appLabel,
				"color": stableColor,
			}
		}
		if err := d.patchPrimaryServiceSelector(ctx, namespace, name, appLabel, selector, manifest.Port); err != nil {
			emitLog(LogEntry{Level: "error", Message: fmt.Sprintf("[blue-green] 回滚主 Service/%s 至旧色 color=%s 失败: %v", name, stableColor, err)})
			return err
		}
		emitLog(LogEntry{Level: "info", Message: fmt.Sprintf("[blue-green] 已毫秒级原子 Patch 主 Service/%s 切回旧色 color=%s", name, stableColor)})
		return nil
	}

	// Preview was never cut over; scale preview deployment to 0 if not serving primary traffic.
	if previewColor == "blue" || previewColor == "green" {
		if err := d.scaleBlueGreenDeploymentZero(ctx, namespace, name, previewColor, emitLog); err != nil {
			return err
		}
	}
	return nil
}

// CleanupBlueGreen scales the inactive oldColor Deployment replicas down to 0 after
// the new color has been verified stable in production.
func (d *K8sDeployer) CleanupBlueGreen(ctx context.Context, spec DeploySpec, oldColor string, emitLog func(LogEntry)) error {
	if emitLog == nil {
		emitLog = func(LogEntry) {}
	}
	if d.client == nil {
		return fmt.Errorf("kubernetes client is not initialized")
	}
	oldColor = strings.ToLower(strings.TrimSpace(oldColor))
	if oldColor != "blue" && oldColor != "green" {
		return fmt.Errorf("无效的旧版本颜色: %q", oldColor)
	}

	name := strings.TrimSpace(spec.WorkloadName)
	if name == "" {
		name = strings.TrimSpace(spec.AppCode)
	}
	namespace := strings.TrimSpace(spec.Namespace)
	if namespace == "" {
		namespace = "default"
	}

	return d.scaleBlueGreenDeploymentZero(ctx, namespace, name, oldColor, emitLog)
}

func (d *K8sDeployer) scaleBlueGreenDeploymentZero(ctx context.Context, namespace, name, color string, emitLog func(LogEntry)) error {
	// Safety check: refuse to scale down the color currently receiving primary traffic.
	if svc, err := d.client.CoreV1().Services(namespace).Get(ctx, name, metav1.GetOptions{}); err == nil && svc != nil {
		if svc.Spec.Selector["color"] == color {
			return fmt.Errorf("安全拦截：主 Service/%s 当前正指向 color=%s，禁止将其缩容至 0", name, color)
		}
	} else if err != nil && !apierrors.IsNotFound(err) {
		return err
	}

	deployName := fmt.Sprintf("%s-%s", name, color)
	deps := d.client.AppsV1().Deployments(namespace)
	err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		dep, err := deps.Get(ctx, deployName, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		zero := int32(0)
		dep.Spec.Replicas = &zero
		_, err = deps.Update(ctx, dep, metav1.UpdateOptions{})
		return err
	})
	if err != nil {
		return fmt.Errorf("缩容旧版本 Deployment/%s 失败: %w", deployName, err)
	}
	emitLog(LogEntry{
		Level:   "info",
		Message: fmt.Sprintf("[blue-green] 已将旧版本 Deployment/%s 副本缩容至 0，释放集群资源。", deployName),
	})
	return nil
}

// patchPrimaryServiceSelector atomically patches an existing primary Service's selector
// using RFC 6902 JSON Patch (removing any stale labels like kubedock.io/track), or creates
// the Service if this is the very first deployment.
func (d *K8sDeployer) patchPrimaryServiceSelector(ctx context.Context, namespace, svcName, appLabel string, selector map[string]string, targetPort int32) error {
	services := d.client.CoreV1().Services(namespace)
	existing, err := services.Get(ctx, svcName, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return d.applyService(ctx, namespace, svcName, appLabel, selector, targetPort)
	}
	if err != nil {
		return err
	}

	type patchOp struct {
		Op    string `json:"op"`
		Path  string `json:"path"`
		Value any    `json:"value,omitempty"`
	}
	op := "replace"
	if existing.Spec.Selector == nil {
		op = "add"
	}
	ops := []patchOp{
		{Op: op, Path: "/spec/selector", Value: selector},
	}
	if targetPort > 0 && len(existing.Spec.Ports) > 0 && existing.Spec.Ports[0].TargetPort.IntVal != targetPort {
		ops = append(ops, patchOp{Op: "replace", Path: "/spec/ports/0/targetPort", Value: targetPort})
	}
	patchBytes, err := json.Marshal(ops)
	if err != nil {
		return err
	}
	if _, err := services.Patch(ctx, svcName, types.JSONPatchType, patchBytes, metav1.PatchOptions{}); err != nil {
		return errors.Join(fmt.Errorf("patch service %s/%s selector", namespace, svcName), err)
	}
	return nil
}

// RenderBlueGreenPreviewYAML renders the YAML snapshot for a Blue-Green preview deployment
// where Deployment/<app>-<previewColor> and Service/<app>-preview target previewColor while
// primary Service/<app> remains routed to stableColor.
func RenderBlueGreenPreviewYAML(spec DeploySpec, stableColor, previewColor string) string {
	rendered := RenderDeploymentYAML(spec, previewColor)
	// RenderDeploymentYAML points primary Service to targetColor (previewColor) and
	// preview Service to opposite(targetColor). Adjust selectors so the preview YAML
	// accurately reflects waiting_cutover: primary -> stableColor, preview -> previewColor.
	oldPrimary := fmt.Sprintf("  name: %s\n  namespace: %s\nspec:\n  selector:\n    app: %s\n    color: %s",
		spec.WorkloadName, spec.Namespace, spec.AppCode, previewColor)
	newPrimary := fmt.Sprintf("  name: %s\n  namespace: %s\nspec:\n  selector:\n    app: %s\n    color: %s",
		spec.WorkloadName, spec.Namespace, spec.AppCode, stableColor)
	rendered = strings.Replace(rendered, oldPrimary, newPrimary, 1)

	oldPreview := fmt.Sprintf("  name: %s-preview\n  namespace: %s\nspec:\n  selector:\n    app: %s\n    color: %s",
		spec.WorkloadName, spec.Namespace, spec.AppCode, stableColor)
	newPreview := fmt.Sprintf("  name: %s-preview\n  namespace: %s\nspec:\n  selector:\n    app: %s\n    color: %s",
		spec.WorkloadName, spec.Namespace, spec.AppCode, previewColor)
	rendered = strings.Replace(rendered, oldPreview, newPreview, 1)
	return rendered
}
