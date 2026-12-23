package cd

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type ScaleBase struct {
	LastChange      string `json:"-"`
	UID             string `json:"uid"`
	ResourceVersion string `json:"resource_version"`
	Replicas        int32  `json:"replicas"`
	App             string `json:"app"`
	Managed         bool   `json:"managed"`
}

var ErrScaleChanged = errors.New("工作负载已变化，请重新申请")

func (d *K8sDeployer) ReadScaleBase(ctx context.Context, ns, name string) (ScaleBase, error) {
	dep, err := d.client.AppsV1().Deployments(ns).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return ScaleBase{}, err
	}
	n := int32(1)
	if dep.Spec.Replicas != nil {
		n = *dep.Spec.Replicas
	}
	return ScaleBase{dep.Annotations["kubedock.io/change-request-id"], string(dep.UID), dep.ResourceVersion, n, dep.Labels["app"], dep.Labels[labelManagedBy] == labelManagedByValue}, nil
}

// ScaleIfUnchanged checks the approved identity and field then performs a versioned Update.
// Controller status changes alone do not invalidate the approved diff.
func (d *K8sDeployer) ScaleIfUnchanged(ctx context.Context, ns, name string, base ScaleBase, target int32, operator, approver string, id int64) (*ClusterDeploymentInfo, error) {
	if target < 0 || target > 100 {
		return nil, errors.New("副本数必须在 0 到 100 之间")
	}
	client := d.client.AppsV1().Deployments(ns)
	dep, err := client.Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil, ErrScaleChanged
	}
	if err != nil {
		return nil, err
	}
	n := int32(1)
	if dep.Spec.Replicas != nil {
		n = *dep.Spec.Replicas
	}
	if string(dep.UID) != base.UID || n != base.Replicas || dep.Labels["app"] != base.App || (dep.Labels[labelManagedBy] == labelManagedByValue) != base.Managed {
		return nil, ErrScaleChanged
	}
	dep.Spec.Replicas = &target
	stampOperatorAnnotations(&dep.ObjectMeta, operator)
	if id != 0 {
		dep.Annotations["kubedock.io/last-approver"] = approver
		dep.Annotations["kubedock.io/change-request-id"] = strconv.FormatInt(id, 10)
	}
	updated, err := client.Update(ctx, dep, metav1.UpdateOptions{})
	if apierrors.IsConflict(err) || apierrors.IsNotFound(err) {
		return nil, ErrScaleChanged
	}
	if err != nil {
		return nil, fmt.Errorf("扩缩容失败: %w", err)
	}
	info := buildDeploymentInfo(*updated)
	return &info, nil
}
