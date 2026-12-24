package cd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
)

const canaryPoolLabel = "kubedock.io/canary-pool"
const canaryWeightAnnotation = "nginx.ingress.kubernetes.io/canary-weight"
const canaryStableColorAnnotation = "kubedock.io/canary-stable-color"

func canaryPool(spec DeploySpec) string {
	if spec.ReleaseID == 0 {
		return spec.WorkloadName
	}
	return strconv.FormatInt(spec.ReleaseID, 10)
}

func CanaryMode(m ManifestConfig) string {
	if m.EnableIngress && strings.TrimSpace(m.IngressHost) != "" {
		return "ingress_weight"
	}
	return "replica_ratio"
}

func (spec DeploySpec) canaryMode() string {
	if spec.CanaryTrafficMode != "" {
		return spec.CanaryTrafficMode
	}
	return CanaryMode(spec.Manifest)
}

// ResolveCanaryMode discovers the configured NGINX class when the cluster
// credential can read it. Namespace-scoped credentials retain the configured mode.
func (d *K8sDeployer) ResolveCanaryMode(ctx context.Context, m ManifestConfig) (string, error) {
	mode := CanaryMode(m)
	if mode != "ingress_weight" {
		return mode, nil
	}
	class, err := d.client.NetworkingV1().IngressClasses().Get(ctx, "nginx", metav1.GetOptions{})
	switch {
	case apierrors.IsForbidden(err):
		return mode, nil
	case apierrors.IsNotFound(err):
		return "replica_ratio", nil
	case err != nil:
		return "", err
	case class.Spec.Controller != "k8s.io/ingress-nginx":
		return "replica_ratio", nil
	default:
		return mode, nil
	}
}

func (d *K8sDeployer) ActivateCanary(ctx context.Context, spec DeploySpec, emit func(LogEntry)) error {
	if spec.canaryMode() == "ingress_weight" {
		return d.SetCanaryWeight(ctx, spec, normalizeManifest(spec.Manifest).CanaryWeight)
	}
	return d.enableReplicaCanary(ctx, spec, emit)
}

func (d *K8sDeployer) canaryReplicas(ctx context.Context, spec DeploySpec, weight int) (int32, error) {
	if spec.canaryMode() == "ingress_weight" {
		return 1, nil
	}
	stableName := spec.WorkloadName
	svc, err := d.client.CoreV1().Services(spec.Namespace).Get(ctx, stableName, metav1.GetOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return 0, err
	}
	if svc != nil {
		color := svc.Spec.Selector["color"]
		if color == "" && svc.Spec.Selector[canaryPoolLabel] == canaryPool(spec) {
			color = svc.Annotations[canaryStableColorAnnotation]
		}
		if color != "" {
			stableName += "-" + color
		}
	}
	dep, err := d.client.AppsV1().Deployments(spec.Namespace).Get(ctx, stableName, metav1.GetOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return 0, err
	}
	stable := int64(max(1, spec.Replicas))
	if dep != nil && dep.Spec.Replicas != nil {
		stable = int64(max(1, *dep.Spec.Replicas))
	}
	// Round to the nearest supported ratio while keeping a live canary.
	return int32(max(1, (stable*int64(weight)+int64(100-weight)/2)/int64(100-weight))), nil
}

func (d *K8sDeployer) enableReplicaCanary(ctx context.Context, spec DeploySpec, emit func(LogEntry)) error {
	ns, name := spec.Namespace, spec.WorkloadName
	services := d.client.CoreV1().Services(ns)
	svc, err := services.Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	} // First deployment has no stable traffic.
	if err != nil {
		return err
	}
	if svc.Spec.Selector[canaryPoolLabel] == canaryPool(spec) {
		return nil
	}
	for _, port := range svc.Spec.Ports {
		if port.TargetPort.IntVal > 0 && port.TargetPort.IntVal != spec.Manifest.Port {
			return fmt.Errorf("副本比例灰度要求稳定版与金丝雀使用相同的 Service 目标端口")
		}
	}
	stable := name
	if color := svc.Spec.Selector["color"]; color != "" {
		stable += "-" + color
	}
	deployments := d.client.AppsV1().Deployments(ns)
	dep, err := deployments.Get(ctx, stable, metav1.GetOptions{})
	if err != nil {
		return err
	}
	if dep.Spec.Template.Labels[canaryPoolLabel] != canaryPool(spec) {
		if dep.Spec.Template.Labels == nil {
			dep.Spec.Template.Labels = map[string]string{}
		}
		dep.Spec.Template.Labels[canaryPoolLabel] = canaryPool(spec)
		if _, err := deployments.Update(ctx, dep, metav1.UpdateOptions{}); err != nil {
			return err
		}
	}
	if err := d.waitForDeploymentReady(ctx, ns, stable, emit); err != nil {
		return err
	}
	if svc.Annotations == nil {
		svc.Annotations = map[string]string{}
	}
	// Store the original selector so abort can restore blue/green as well as rolling.
	if color := svc.Spec.Selector["color"]; color != "" {
		svc.Annotations[canaryStableColorAnnotation] = color
	}
	svc.Spec.Selector = map[string]string{"app": spec.AppCode, canaryPoolLabel: canaryPool(spec)}
	_, err = services.Update(ctx, svc, metav1.UpdateOptions{})
	return err
}

func (d *K8sDeployer) SetCanaryWeight(ctx context.Context, spec DeploySpec, weight int) error {
	name := spec.WorkloadName + "-canary"
	if spec.canaryMode() == "ingress_weight" {
		ing := d.client.NetworkingV1().Ingresses(spec.Namespace)
		return retry.RetryOnConflict(retry.DefaultRetry, func() error {
			obj, err := ing.Get(ctx, name, metav1.GetOptions{})
			if err != nil {
				return err
			}
			if obj.Labels["app"] != spec.AppCode || obj.Labels[labelManagedBy] != labelManagedByValue {
				return fmt.Errorf("Ingress/%s 未由该应用管理", name)
			}
			if obj.Annotations == nil {
				obj.Annotations = map[string]string{}
			}
			obj.Annotations[canaryWeightAnnotation] = strconv.Itoa(weight)
			_, err = ing.Update(ctx, obj, metav1.UpdateOptions{})
			return err
		})
	}
	replicas, err := d.canaryReplicas(ctx, spec, weight)
	if err != nil {
		return err
	}
	deps := d.client.AppsV1().Deployments(spec.Namespace)
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		deployment, err := deps.Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return err
		}
		deployment.Spec.Replicas = &replicas
		_, err = deps.Update(ctx, deployment, metav1.UpdateOptions{})
		return err
	})
}

func (d *K8sDeployer) CleanupCanary(ctx context.Context, spec DeploySpec) error {
	ns, name := spec.Namespace, spec.WorkloadName
	services := d.client.CoreV1().Services(ns)
	err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		svc, err := services.Get(ctx, name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		color := svc.Annotations[canaryStableColorAnnotation]
		if svc.Spec.Selector[canaryPoolLabel] == canaryPool(spec) {
			svc.Spec.Selector = stableSelector(spec.AppCode)
			if color != "" {
				svc.Spec.Selector = map[string]string{"app": spec.AppCode, "color": color}
			}
		} else if color == "" {
			return nil
		}
		delete(svc.Annotations, canaryStableColorAnnotation)
		_, err = services.Update(ctx, svc, metav1.UpdateOptions{})
		return err
	})
	if err != nil {
		return err
	}
	canary := name + "-canary"
	if spec.canaryMode() == "ingress_weight" {
		if err := d.SetCanaryWeight(ctx, spec, 0); err != nil && !apierrors.IsNotFound(err) {
			return err
		}
	}
	return errors.Join(d.deleteWorkloadResources(ctx, ns, canary, spec.AppCode),
		deleteManaged(ctx, d.client.CoreV1().ConfigMaps(ns), canary+"-config", spec.AppCode))
}

func canaryFailure(p PodSummary) bool {
	return !p.Ready && (p.Reason == "CrashLoopBackOff" || p.Reason == "ImagePullBackOff" || p.Reason == "OOMKilled")
}

func (d *K8sDeployer) CanaryProblem(ctx context.Context, spec DeploySpec) (string, string, error) {
	pods, err := d.client.CoreV1().Pods(spec.Namespace).List(ctx, metav1.ListOptions{LabelSelector: fmt.Sprintf("app=%s,%s=canary", spec.AppCode, labelTrack)})
	if err != nil {
		return "", "", err
	}
	for i := range pods.Items {
		pod := &pods.Items[i]
		p := summarizePod(pod)
		if !canaryFailure(p) {
			continue
		}
		for _, c := range append(pod.Status.InitContainerStatuses, pod.Status.ContainerStatuses...) {
			if c.Ready || (c.State.Waiting == nil && c.State.Terminated == nil && c.LastTerminationState.Terminated == nil) {
				continue
			}
			n := int64(50)
			opts := &corev1.PodLogOptions{Container: c.Name, TailLines: &n, Previous: c.LastTerminationState.Terminated != nil}
			req := d.client.CoreV1().Pods(spec.Namespace).GetLogs(pod.Name, opts)
			stream, e := req.Stream(ctx)
			if e != nil {
				continue
			}
			b, _ := io.ReadAll(io.LimitReader(stream, 16<<10))
			stream.Close()
			return p.Diagnosis, string(b), nil
		}
		return p.Diagnosis, "", nil
	}
	return "", "", nil
}

func (d *K8sDeployer) CanaryReady(ctx context.Context, spec DeploySpec) (bool, error) {
	dep, err := d.client.AppsV1().Deployments(spec.Namespace).Get(ctx, spec.WorkloadName+"-canary", metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if d.skipRolloutWait {
		return true, nil
	}
	desired := int32(1)
	if dep.Spec.Replicas != nil {
		desired = *dep.Spec.Replicas
	}
	return dep.Status.ObservedGeneration >= dep.Generation && dep.Status.UpdatedReplicas >= desired &&
		dep.Status.ReadyReplicas >= desired && dep.Status.AvailableReplicas >= desired && dep.Status.UnavailableReplicas == 0, nil
}
