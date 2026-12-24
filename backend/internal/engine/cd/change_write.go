package cd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/validation"
)

type ChangeFields struct {
	Container     string            `json:"container,omitempty"`
	CPURequest    string            `json:"cpu_request,omitempty"`
	CPULimit      string            `json:"cpu_limit,omitempty"`
	MemoryRequest string            `json:"memory_request,omitempty"`
	MemoryLimit   string            `json:"memory_limit,omitempty"`
	EnvVars       []core.EnvVar     `json:"env_vars"`
	Data          map[string]string `json:"data,omitempty"`
}

func (f ChangeFields) resourceLists() (core.ResourceList, core.ResourceList, error) {
	requests, limits := core.ResourceList{}, core.ResourceList{}
	for _, item := range []struct {
		name           core.ResourceName
		request, limit string
	}{
		{core.ResourceCPU, f.CPURequest, f.CPULimit}, {core.ResourceMemory, f.MemoryRequest, f.MemoryLimit},
	} {
		for _, field := range []struct {
			raw    string
			target core.ResourceList
		}{{item.request, requests}, {item.limit, limits}} {
			if field.raw == "" {
				continue
			}
			q, err := resource.ParseQuantity(field.raw)
			if err != nil || q.Sign() < 0 {
				return nil, nil, errors.New("CPU 或内存配额无效")
			}
			field.target[item.name] = q
		}
		req, lim := requests[item.name], limits[item.name]
		if _, ok := limits[item.name]; ok && req.Cmp(lim) > 0 {
			return nil, nil, errors.New("资源请求不能超过上限")
		}
	}
	return requests, limits, nil
}

func (f ChangeFields) Validate(kind string) error {
	switch kind {
	case "prod_edit_compute":
		_, _, err := f.resourceLists()
		return err
	case "prod_edit_env":
		if f.EnvVars == nil {
			return errors.New("请提供 env_vars 列表")
		}
		names := map[string]bool{}
		for _, v := range f.EnvVars {
			if len(validation.IsEnvVarName(v.Name)) != 0 || names[v.Name] || v.Value != "" && v.ValueFrom != nil {
				return errors.New("环境变量名称、重复项或值来源无效")
			}
			names[v.Name] = true
		}
	case "prod_configmap_write":
		if f.Data == nil {
			return errors.New("请提供 ConfigMap data")
		}
		for k := range f.Data {
			if len(validation.IsConfigMapKey(k)) != 0 {
				return errors.New("ConfigMap 键无效")
			}
		}
	}
	return nil
}

type WriteSnapshot struct {
	ScaleBase
	Compute *ChangeFields `json:"compute,omitempty"`
	Keys    []string      `json:"keys,omitempty"`
}

func (d *K8sDeployer) ReadWriteSnapshot(ctx context.Context, kind, ns, name, container string) (WriteSnapshot, error) {
	var b WriteSnapshot
	var meta metav1.Object
	var containers []core.Container
	switch kind {
	case "prod_exec":
		pod, err := d.client.CoreV1().Pods(ns).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return b, err
		}
		meta, containers = pod, pod.Spec.Containers
	case "prod_configmap_write":
		cm, err := d.client.CoreV1().ConfigMaps(ns).Get(ctx, name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return b, nil
		}
		if err != nil {
			return b, err
		}
		meta = cm
		for k := range cm.Data {
			b.Keys = append(b.Keys, k)
		}
	default:
		dep, err := d.client.AppsV1().Deployments(ns).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return b, err
		}
		meta, containers = dep, dep.Spec.Template.Spec.Containers
	}
	labels := meta.GetLabels()
	b.ScaleBase = ScaleBase{UID: string(meta.GetUID()), ResourceVersion: meta.GetResourceVersion(), LastChange: meta.GetAnnotations()["kubedock.io/change-request-id"], App: labels["app"], Managed: labels[labelManagedBy] == labelManagedByValue}
	if kind == "prod_configmap_write" {
		return b, nil
	}
	for _, c := range containers {
		if c.Name != container {
			continue
		}
		if kind == "prod_edit_compute" {
			quantity := func(list core.ResourceList, name core.ResourceName) string {
				if q, ok := list[name]; ok {
					return q.String()
				}
				return ""
			}
			b.Compute = &ChangeFields{CPURequest: quantity(c.Resources.Requests, core.ResourceCPU), CPULimit: quantity(c.Resources.Limits, core.ResourceCPU), MemoryRequest: quantity(c.Resources.Requests, core.ResourceMemory), MemoryLimit: quantity(c.Resources.Limits, core.ResourceMemory)}
		}
		return b, nil
	}
	return b, errors.New("目标容器不存在")
}

func (d *K8sDeployer) ApplyApprovedWrite(ctx context.Context, kind, ns, name string, f ChangeFields, b WriteSnapshot, actor, approver string, id int64) error {
	meta := metav1.ObjectMeta{ResourceVersion: b.ResourceVersion}
	stampOperatorAnnotations(&meta, actor)
	meta.Annotations["kubedock.io/change-request-id"] = strconv.FormatInt(id, 10)
	meta.Annotations["kubedock.io/last-approver"] = approver
	if kind == "prod_configmap_write" {
		client := d.client.CoreV1().ConfigMaps(ns)
		if b.UID == "" {
			meta.Name, meta.Namespace = name, ns
			_, err := client.Create(ctx, &core.ConfigMap{ObjectMeta: meta, Data: f.Data}, metav1.CreateOptions{})
			return err
		}
		cm, err := client.Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return err
		}
		if string(cm.UID) != b.UID || cm.ResourceVersion != b.ResourceVersion {
			return ErrScaleChanged
		}
		cm.Data = f.Data
		stampOperatorAnnotations(&cm.ObjectMeta, actor)
		for k, v := range meta.Annotations {
			cm.Annotations[k] = v
		}
		_, err = client.Update(ctx, cm, metav1.UpdateOptions{})
		return err
	}
	container := map[string]any{"name": f.Container}
	if kind == "prod_edit_env" {
		items := []any{map[string]string{"$patch": "replace"}}
		for _, v := range f.EnvVars {
			items = append(items, v)
		}
		container["env"] = items
	} else {
		requests, limits, err := f.resourceLists()
		if err != nil {
			return err
		}
		resources := map[string]any{}
		for field, list := range map[string]core.ResourceList{"requests": requests, "limits": limits} {
			values := map[string]any{"cpu": nil, "memory": nil}
			for name, q := range list {
				values[string(name)] = q.String()
			}
			resources[field] = values
		}
		container["resources"] = resources
	}
	patch := map[string]any{
		"metadata": map[string]any{"uid": b.UID, "resourceVersion": b.ResourceVersion, "annotations": meta.Annotations},
		"spec":     map[string]any{"template": map[string]any{"spec": map[string]any{"containers": []any{container}}}},
	}
	raw, err := json.Marshal(patch)
	if err != nil {
		return fmt.Errorf("构造部署补丁: %w", err)
	}
	_, err = d.client.AppsV1().Deployments(ns).Patch(ctx, name, types.StrategicMergePatchType, raw, metav1.PatchOptions{})
	return err
}
