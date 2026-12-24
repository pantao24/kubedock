package cd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/yaml"
)

func stampOperatorAnnotations(meta *metav1.ObjectMeta, operator string) {
	if meta.Annotations == nil {
		meta.Annotations = map[string]string{}
	}
	if operator = strings.TrimSpace(operator); operator != "" {
		meta.Annotations["kubedock.io/last-operator"] = operator
	}
	meta.Annotations["kubedock.io/last-operated-at"] = time.Now().UTC().Format(time.RFC3339)
}

// ApplyYAMLResult summarizes the outcome of applying a Kubernetes YAML manifest.
type ApplyYAMLResult struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name"`
	Action    string `json:"action"` // created / updated
}

// isProtectedSystemNamespace guards critical Kubernetes control-plane namespaces against
// accidental mutation or deletion from the cluster console.
func isProtectedSystemNamespace(ns string) bool {
	switch strings.TrimSpace(ns) {
	case "kube-system", "kube-public", "kube-node-lease":
		return true
	default:
		return false
	}
}

// NormalizeResourceKind canonicalizes aliases before authorization and locking.
func NormalizeResourceKind(kind string) string { return normalizeResourceKind(kind) }
func normalizeResourceKind(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "statefulset", "statefulsets":
		return "StatefulSet"
	case "daemonset", "daemonsets":
		return "DaemonSet"
	case "job", "jobs":
		return "Job"
	case "cronjob", "cronjobs":
		return "CronJob"
	case "deployment", "deployments":
		return "Deployment"
	case "service", "services", "svc":
		return "Service"
	case "ingress", "ingresses", "ing":
		return "Ingress"
	case "configmap", "configmaps", "cm":
		return "ConfigMap"
	case "secret", "secrets":
		return "Secret"
	case "persistentvolumeclaim", "persistentvolumeclaims", "pvc":
		return "PersistentVolumeClaim"
	case "pod", "pods":
		return "Pod"
	case "namespace", "namespaces", "ns":
		return "Namespace"
	default:
		return strings.TrimSpace(kind)
	}
}

// GetResourceYAML returns clean YAML (managedFields stripped) for supported cluster resources.
// Secrets are intentionally rejected so plaintext secret values are never dumped to the browser.
func (d *K8sDeployer) GetResourceYAML(ctx context.Context, kind, namespace, name string) (string, error) {
	if d == nil || d.client == nil {
		return "", errors.New("kubernetes client is not initialized")
	}
	k := normalizeResourceKind(kind)
	var obj interface {
		metav1.Object
		runtime.Object
	}
	var err error
	var apiVersion string
	switch k {
	case "StatefulSet":
		obj, err = d.client.AppsV1().StatefulSets(namespace).Get(ctx, name, metav1.GetOptions{})
		apiVersion = "apps/v1"
	case "DaemonSet":
		obj, err = d.client.AppsV1().DaemonSets(namespace).Get(ctx, name, metav1.GetOptions{})
		apiVersion = "apps/v1"
	case "Job":
		obj, err = d.client.BatchV1().Jobs(namespace).Get(ctx, name, metav1.GetOptions{})
		apiVersion = "batch/v1"
	case "CronJob":
		obj, err = d.client.BatchV1().CronJobs(namespace).Get(ctx, name, metav1.GetOptions{})
		apiVersion = "batch/v1"
	case "Deployment":
		return d.GetDeploymentYAML(ctx, namespace, name)
	case "Pod":
		return d.GetClusterPodYAML(ctx, namespace, name)
	case "Service":
		obj, err := d.client.CoreV1().Services(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return "", fmt.Errorf("get service %s/%s: %w", namespace, name, err)
		}
		cp := obj.DeepCopy()
		cp.ManagedFields = nil
		if cp.APIVersion == "" {
			cp.APIVersion = "v1"
		}
		if cp.Kind == "" {
			cp.Kind = "Service"
		}
		raw, err := yaml.Marshal(cp)
		return string(raw), err
	case "Ingress":
		obj, err := d.client.NetworkingV1().Ingresses(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return "", fmt.Errorf("get ingress %s/%s: %w", namespace, name, err)
		}
		cp := obj.DeepCopy()
		cp.ManagedFields = nil
		if cp.APIVersion == "" {
			cp.APIVersion = "networking.k8s.io/v1"
		}
		if cp.Kind == "" {
			cp.Kind = "Ingress"
		}
		raw, err := yaml.Marshal(cp)
		return string(raw), err
	case "ConfigMap":
		obj, err := d.client.CoreV1().ConfigMaps(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return "", fmt.Errorf("get configmap %s/%s: %w", namespace, name, err)
		}
		cp := obj.DeepCopy()
		cp.ManagedFields = nil
		if cp.APIVersion == "" {
			cp.APIVersion = "v1"
		}
		if cp.Kind == "" {
			cp.Kind = "ConfigMap"
		}
		raw, err := yaml.Marshal(cp)
		return string(raw), err
	case "PersistentVolumeClaim":
		obj, err := d.client.CoreV1().PersistentVolumeClaims(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return "", fmt.Errorf("get pvc %s/%s: %w", namespace, name, err)
		}
		cp := obj.DeepCopy()
		cp.ManagedFields = nil
		if cp.APIVersion == "" {
			cp.APIVersion = "v1"
		}
		if cp.Kind == "" {
			cp.Kind = "PersistentVolumeClaim"
		}
		raw, err := yaml.Marshal(cp)
		return string(raw), err
	case "Secret":
		return "", errors.New("安全策略禁止导出 Secret 明文 YAML，请使用密钥键值表单进行增量更新")
	default:
		return "", fmt.Errorf("暂不支持导出 %q 类型的 YAML", kind)
	}
	if err != nil {
		return "", fmt.Errorf("get %s %s/%s: %w", k, namespace, name, err)
	}
	obj.SetManagedFields(nil)
	obj.GetObjectKind().SetGroupVersionKind(schema.FromAPIVersionAndKind(apiVersion, k))
	raw, err := yaml.Marshal(obj)
	return string(raw), err
}

// UpsertConfigMap creates or updates a ConfigMap with structured key-value data.
func (d *K8sDeployer) UpsertConfigMap(ctx context.Context, namespace, name string, data map[string]string, operator string) (*ClusterConfigMapInfo, string, error) {
	if d == nil || d.client == nil {
		return nil, "", errors.New("kubernetes client is not initialized")
	}
	namespace = strings.TrimSpace(namespace)
	name = strings.TrimSpace(name)
	if namespace == "" || !dns1123LabelRe.MatchString(name) {
		return nil, "", errors.New("命名空间不能为空，且 ConfigMap 名称需符合小写字母/数字/连字符规范")
	}
	if isProtectedSystemNamespace(namespace) {
		return nil, "", fmt.Errorf("安全护栏：禁止通过控制台修改系统命名空间 %q 下的 ConfigMap", namespace)
	}
	cleanData := make(map[string]string, len(data))
	for k, v := range data {
		key := strings.TrimSpace(k)
		if key != "" {
			cleanData[key] = v
		}
	}

	var saved *corev1.ConfigMap
	action := "updated"
	existing, err := d.client.CoreV1().ConfigMaps(namespace).Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		action = "created"
		obj := &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{
				Name:      name,
				Namespace: namespace,
			},
			Data: cleanData,
		}
		stampOperatorAnnotations(&obj.ObjectMeta, operator)
		saved, err = d.client.CoreV1().ConfigMaps(namespace).Create(ctx, obj, metav1.CreateOptions{})
		if err != nil {
			return nil, "", fmt.Errorf("create configmap %s/%s: %w", namespace, name, err)
		}
	} else if err != nil {
		return nil, "", fmt.Errorf("get configmap %s/%s: %w", namespace, name, err)
	} else {
		cp := existing.DeepCopy()
		cp.Data = cleanData
		stampOperatorAnnotations(&cp.ObjectMeta, operator)
		saved, err = d.client.CoreV1().ConfigMaps(namespace).Update(ctx, cp, metav1.UpdateOptions{})
		if err != nil {
			return nil, "", fmt.Errorf("update configmap %s/%s: %w", namespace, name, err)
		}
	}

	keys := make([]string, 0, len(saved.Data))
	for k := range saved.Data {
		keys = append(keys, k)
	}
	return &ClusterConfigMapInfo{
		Namespace: saved.Namespace,
		Name:      saved.Name,
		DataKeys:  keys,
		Data:      saved.Data,
		CreatedAt: saved.CreationTimestamp.Time,
	}, action, nil
}

// UpsertSecret creates a new Secret or incrementally patches keys on an existing Secret
// without ever returning plaintext secret values.
func (d *K8sDeployer) UpsertSecret(ctx context.Context, namespace, name, secretType string, setData map[string]string, deleteKeys []string, operator string) (*ClusterSecretInfo, string, error) {
	if d == nil || d.client == nil {
		return nil, "", errors.New("kubernetes client is not initialized")
	}
	namespace = strings.TrimSpace(namespace)
	name = strings.TrimSpace(name)
	if namespace == "" || !dns1123LabelRe.MatchString(name) {
		return nil, "", errors.New("命名空间不能为空，且 Secret 名称需符合小写字母/数字/连字符规范")
	}
	if isProtectedSystemNamespace(namespace) {
		return nil, "", fmt.Errorf("安全护栏：禁止通过控制台修改系统命名空间 %q 下的 Secret", namespace)
	}
	if strings.TrimSpace(secretType) == "" {
		secretType = string(corev1.SecretTypeOpaque)
	}

	var saved *corev1.Secret
	action := "updated"
	existing, err := d.client.CoreV1().Secrets(namespace).Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		action = "created"
		rawData := make(map[string][]byte, len(setData))
		for k, v := range setData {
			key := strings.TrimSpace(k)
			if key != "" {
				rawData[key] = []byte(v)
			}
		}
		if len(rawData) == 0 {
			return nil, "", errors.New("新建 Secret 至少需要填写 1 个键值对")
		}
		obj := &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Name:      name,
				Namespace: namespace,
			},
			Type: corev1.SecretType(secretType),
			Data: rawData,
		}
		stampOperatorAnnotations(&obj.ObjectMeta, operator)
		saved, err = d.client.CoreV1().Secrets(namespace).Create(ctx, obj, metav1.CreateOptions{})
		if err != nil {
			return nil, "", fmt.Errorf("create secret %s/%s: %w", namespace, name, err)
		}
	} else if err != nil {
		return nil, "", fmt.Errorf("get secret %s/%s: %w", namespace, name, err)
	} else {
		cp := existing.DeepCopy()
		if cp.Data == nil {
			cp.Data = map[string][]byte{}
		}
		for _, dk := range deleteKeys {
			delete(cp.Data, strings.TrimSpace(dk))
		}
		for k, v := range setData {
			key := strings.TrimSpace(k)
			if key != "" {
				cp.Data[key] = []byte(v)
			}
		}
		stampOperatorAnnotations(&cp.ObjectMeta, operator)
		saved, err = d.client.CoreV1().Secrets(namespace).Update(ctx, cp, metav1.UpdateOptions{})
		if err != nil {
			return nil, "", fmt.Errorf("update secret %s/%s: %w", namespace, name, err)
		}
	}

	keys := make([]string, 0, len(saved.Data))
	for k := range saved.Data {
		keys = append(keys, k)
	}
	return &ClusterSecretInfo{
		Namespace: saved.Namespace,
		Name:      saved.Name,
		Type:      string(saved.Type),
		DataKeys:  keys,
		KeyCount:  len(keys),
		CreatedAt: saved.CreationTimestamp.Time,
	}, action, nil
}

// CreatePVC creates a PersistentVolumeClaim in a business namespace.
func (d *K8sDeployer) CreatePVC(ctx context.Context, namespace, name, storageClass, size string, accessModes []string, operator string) (*ClusterPVCInfo, error) {
	if d == nil || d.client == nil {
		return nil, errors.New("kubernetes client is not initialized")
	}
	namespace = strings.TrimSpace(namespace)
	name = strings.TrimSpace(name)
	size = strings.TrimSpace(size)
	if namespace == "" || !dns1123LabelRe.MatchString(name) {
		return nil, errors.New("命名空间不能为空，且 PVC 名称需符合小写字母/数字/连字符规范")
	}
	if isProtectedSystemNamespace(namespace) {
		return nil, fmt.Errorf("安全护栏：禁止在系统命名空间 %q 下创建 PVC", namespace)
	}
	qty, err := resource.ParseQuantity(size)
	if err != nil || qty.Sign() <= 0 {
		return nil, errors.New("容量格式不正确（例如：5Gi、20Gi、500Mi）")
	}
	modes := make([]corev1.PersistentVolumeAccessMode, 0, len(accessModes))
	for _, m := range accessModes {
		switch strings.TrimSpace(m) {
		case "ReadWriteOnce":
			modes = append(modes, corev1.ReadWriteOnce)
		case "ReadOnlyMany":
			modes = append(modes, corev1.ReadOnlyMany)
		case "ReadWriteMany":
			modes = append(modes, corev1.ReadWriteMany)
		}
	}
	if len(modes) == 0 {
		modes = []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce}
	}

	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
		},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes: modes,
			Resources: corev1.VolumeResourceRequirements{
				Requests: corev1.ResourceList{
					corev1.ResourceStorage: qty,
				},
			},
		},
	}
	if sc := strings.TrimSpace(storageClass); sc != "" {
		pvc.Spec.StorageClassName = &sc
	}
	stampOperatorAnnotations(&pvc.ObjectMeta, operator)
	created, err := d.client.CoreV1().PersistentVolumeClaims(namespace).Create(ctx, pvc, metav1.CreateOptions{})
	if err != nil {
		return nil, fmt.Errorf("create pvc %s/%s: %w", namespace, name, err)
	}
	outModes := make([]string, 0, len(created.Spec.AccessModes))
	for _, m := range created.Spec.AccessModes {
		outModes = append(outModes, string(m))
	}
	scOut := ""
	if created.Spec.StorageClassName != nil {
		scOut = *created.Spec.StorageClassName
	}
	status := string(created.Status.Phase)
	if status == "" {
		status = "Pending"
	}
	return &ClusterPVCInfo{
		Namespace:    created.Namespace,
		Name:         created.Name,
		Status:       status,
		VolumeName:   created.Spec.VolumeName,
		StorageClass: scOut,
		Capacity:     qty.String(),
		AccessModes:  outModes,
		CreatedAt:    created.CreationTimestamp.Time,
	}, nil
}

// ResourceManifest holds the exact document and normalized target to authorize before applying.
type ResourceManifest struct {
	kind, namespace, name string
	data                  []byte
}

func (m *ResourceManifest) Target() (kind, namespace, name string) {
	return m.kind, m.namespace, m.name
}

func ParseResourceYAML(rawYAML, defaultNamespace string) (*ResourceManifest, error) {
	rawYAML = strings.TrimSpace(rawYAML)
	if rawYAML == "" {
		return nil, errors.New("YAML 内容不能为空")
	}
	jsonBytes, err := yaml.YAMLToJSON([]byte(rawYAML))
	if err != nil {
		return nil, fmt.Errorf("YAML 语法解析失败：%w", err)
	}
	var meta struct {
		APIVersion string `json:"apiVersion"`
		Kind       string `json:"kind"`
		Metadata   struct {
			Name      string `json:"name"`
			Namespace string `json:"namespace"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(jsonBytes, &meta); err != nil {
		return nil, fmt.Errorf("无法识别 Kubernetes 资源头：%w", err)
	}
	kind := normalizeResourceKind(meta.Kind)
	if kind == "" || strings.TrimSpace(meta.Metadata.Name) == "" {
		return nil, errors.New("YAML 必须包含有效的 kind 与 metadata.name")
	}
	ns := strings.TrimSpace(meta.Metadata.Namespace)
	if kind != "Namespace" {
		if ns == "" {
			ns = strings.TrimSpace(defaultNamespace)
		}
		if ns == "" || ns == "all" {
			ns = "default"
		}
	} else {
		ns = ""
	}
	return &ResourceManifest{kind, ns, meta.Metadata.Name, jsonBytes}, nil
}

// ApplyResourceYAML parses a single Kubernetes YAML manifest and performs a safe Create-or-Update
// for supported production resource kinds.
func (d *K8sDeployer) ApplyResourceYAML(ctx context.Context, rawYAML, defaultNamespace string, operator string) (*ApplyYAMLResult, error) {
	if d == nil || d.client == nil {
		return nil, errors.New("kubernetes client is not initialized")
	}

	m, err := ParseResourceYAML(rawYAML, defaultNamespace)
	if err != nil {
		return nil, err
	}
	return d.ApplyManifest(ctx, m, operator)
}

func (d *K8sDeployer) ApplyManifest(ctx context.Context, m *ResourceManifest, operator string) (*ApplyYAMLResult, error) {
	return d.ApplyManifestWithOptions(ctx, m, operator, false)
}

func (d *K8sDeployer) ApplyManifestWithOptions(ctx context.Context, m *ResourceManifest, operator string, dryRun bool) (*ApplyYAMLResult, error) {
	if d == nil || d.client == nil || m == nil {
		return nil, errors.New("missing client or manifest")
	}
	kind, ns, name := m.Target()
	jsonBytes := m.data
	if isProtectedSystemNamespace(ns) || IsProtectedService(kind, ns, name) {
		return nil, errors.New("安全护栏：禁止修改系统资源")
	}
	var createOpts metav1.CreateOptions
	var updateOpts metav1.UpdateOptions
	if dryRun {
		createOpts.DryRun = []string{metav1.DryRunAll}
		updateOpts.DryRun = []string{metav1.DryRunAll}
	}
	switch kind {
	case "Namespace":
		var obj corev1.Namespace
		if err := json.Unmarshal(jsonBytes, &obj); err != nil {
			return nil, fmt.Errorf("解析 Namespace 失败：%w", err)
		}
		if isProtectedSystemNamespace(obj.Name) {
			return nil, fmt.Errorf("安全护栏：禁止修改系统命名空间 %q", obj.Name)
		}
		stampOperatorAnnotations(&obj.ObjectMeta, operator)
		existing, err := d.client.CoreV1().Namespaces().Get(ctx, obj.Name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			if _, err := d.client.CoreV1().Namespaces().Create(ctx, &obj, createOpts); err != nil {
				return nil, fmt.Errorf("创建 Namespace 失败：%w", err)
			}
			return &ApplyYAMLResult{Kind: kind, Name: obj.Name, Action: "created"}, nil
		} else if err != nil {
			return nil, err
		}
		obj.ResourceVersion = existing.ResourceVersion
		if _, err := d.client.CoreV1().Namespaces().Update(ctx, &obj, updateOpts); err != nil {
			return nil, fmt.Errorf("更新 Namespace 失败：%w", err)
		}
		return &ApplyYAMLResult{Kind: kind, Name: obj.Name, Action: "updated"}, nil

	case "Deployment":
		var obj appsv1.Deployment
		if err := json.Unmarshal(jsonBytes, &obj); err != nil {
			return nil, fmt.Errorf("解析 Deployment 失败：%w", err)
		}
		obj.Namespace = ns
		stampOperatorAnnotations(&obj.ObjectMeta, operator)
		existing, err := d.client.AppsV1().Deployments(ns).Get(ctx, obj.Name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			if _, err := d.client.AppsV1().Deployments(ns).Create(ctx, &obj, createOpts); err != nil {
				return nil, fmt.Errorf("创建 Deployment 失败：%w", err)
			}
			return &ApplyYAMLResult{Kind: kind, Namespace: ns, Name: obj.Name, Action: "created"}, nil
		} else if err != nil {
			return nil, err
		}
		obj.ResourceVersion = existing.ResourceVersion
		if _, err := d.client.AppsV1().Deployments(ns).Update(ctx, &obj, updateOpts); err != nil {
			return nil, fmt.Errorf("更新 Deployment 失败：%w", err)
		}
		return &ApplyYAMLResult{Kind: kind, Namespace: ns, Name: obj.Name, Action: "updated"}, nil

	case "Service":
		var obj corev1.Service
		if err := json.Unmarshal(jsonBytes, &obj); err != nil {
			return nil, fmt.Errorf("解析 Service 失败：%w", err)
		}
		obj.Namespace = ns
		stampOperatorAnnotations(&obj.ObjectMeta, operator)
		existing, err := d.client.CoreV1().Services(ns).Get(ctx, obj.Name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			if _, err := d.client.CoreV1().Services(ns).Create(ctx, &obj, createOpts); err != nil {
				return nil, fmt.Errorf("创建 Service 失败：%w", err)
			}
			return &ApplyYAMLResult{Kind: kind, Namespace: ns, Name: obj.Name, Action: "created"}, nil
		} else if err != nil {
			return nil, err
		}
		obj.ResourceVersion = existing.ResourceVersion
		if obj.Spec.ClusterIP == "" {
			obj.Spec.ClusterIP = existing.Spec.ClusterIP
		}
		if _, err := d.client.CoreV1().Services(ns).Update(ctx, &obj, updateOpts); err != nil {
			return nil, fmt.Errorf("更新 Service 失败：%w", err)
		}
		return &ApplyYAMLResult{Kind: kind, Namespace: ns, Name: obj.Name, Action: "updated"}, nil

	case "Ingress":
		var obj networkingv1.Ingress
		if err := json.Unmarshal(jsonBytes, &obj); err != nil {
			return nil, fmt.Errorf("解析 Ingress 失败：%w", err)
		}
		obj.Namespace = ns
		stampOperatorAnnotations(&obj.ObjectMeta, operator)
		existing, err := d.client.NetworkingV1().Ingresses(ns).Get(ctx, obj.Name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			if _, err := d.client.NetworkingV1().Ingresses(ns).Create(ctx, &obj, createOpts); err != nil {
				return nil, fmt.Errorf("创建 Ingress 失败：%w", err)
			}
			return &ApplyYAMLResult{Kind: kind, Namespace: ns, Name: obj.Name, Action: "created"}, nil
		} else if err != nil {
			return nil, err
		}
		obj.ResourceVersion = existing.ResourceVersion
		if _, err := d.client.NetworkingV1().Ingresses(ns).Update(ctx, &obj, updateOpts); err != nil {
			return nil, fmt.Errorf("更新 Ingress 失败：%w", err)
		}
		return &ApplyYAMLResult{Kind: kind, Namespace: ns, Name: obj.Name, Action: "updated"}, nil

	case "ConfigMap":
		var obj corev1.ConfigMap
		if err := json.Unmarshal(jsonBytes, &obj); err != nil {
			return nil, fmt.Errorf("解析 ConfigMap 失败：%w", err)
		}
		obj.Namespace = ns
		stampOperatorAnnotations(&obj.ObjectMeta, operator)
		existing, err := d.client.CoreV1().ConfigMaps(ns).Get(ctx, obj.Name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			if _, err := d.client.CoreV1().ConfigMaps(ns).Create(ctx, &obj, createOpts); err != nil {
				return nil, fmt.Errorf("创建 ConfigMap 失败：%w", err)
			}
			return &ApplyYAMLResult{Kind: kind, Namespace: ns, Name: obj.Name, Action: "created"}, nil
		} else if err != nil {
			return nil, err
		}
		obj.ResourceVersion = existing.ResourceVersion
		if _, err := d.client.CoreV1().ConfigMaps(ns).Update(ctx, &obj, updateOpts); err != nil {
			return nil, fmt.Errorf("更新 ConfigMap 失败：%w", err)
		}
		return &ApplyYAMLResult{Kind: kind, Namespace: ns, Name: obj.Name, Action: "updated"}, nil

	case "Secret":
		var obj corev1.Secret
		if err := json.Unmarshal(jsonBytes, &obj); err != nil {
			return nil, fmt.Errorf("解析 Secret 失败：%w", err)
		}
		obj.Namespace = ns
		stampOperatorAnnotations(&obj.ObjectMeta, operator)
		existing, err := d.client.CoreV1().Secrets(ns).Get(ctx, obj.Name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			if _, err := d.client.CoreV1().Secrets(ns).Create(ctx, &obj, createOpts); err != nil {
				return nil, fmt.Errorf("创建 Secret 失败：%w", err)
			}
			return &ApplyYAMLResult{Kind: kind, Namespace: ns, Name: obj.Name, Action: "created"}, nil
		} else if err != nil {
			return nil, err
		}
		obj.ResourceVersion = existing.ResourceVersion
		if _, err := d.client.CoreV1().Secrets(ns).Update(ctx, &obj, updateOpts); err != nil {
			return nil, fmt.Errorf("更新 Secret 失败：%w", err)
		}
		return &ApplyYAMLResult{Kind: kind, Namespace: ns, Name: obj.Name, Action: "updated"}, nil

	case "PersistentVolumeClaim":
		var obj corev1.PersistentVolumeClaim
		if err := json.Unmarshal(jsonBytes, &obj); err != nil {
			return nil, fmt.Errorf("解析 PersistentVolumeClaim 失败：%w", err)
		}
		obj.Namespace = ns
		stampOperatorAnnotations(&obj.ObjectMeta, operator)
		existing, err := d.client.CoreV1().PersistentVolumeClaims(ns).Get(ctx, obj.Name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			if _, err := d.client.CoreV1().PersistentVolumeClaims(ns).Create(ctx, &obj, createOpts); err != nil {
				return nil, fmt.Errorf("创建 PVC 失败：%w", err)
			}
			return &ApplyYAMLResult{Kind: kind, Namespace: ns, Name: obj.Name, Action: "created"}, nil
		} else if err != nil {
			return nil, err
		}
		obj.ResourceVersion = existing.ResourceVersion
		if _, err := d.client.CoreV1().PersistentVolumeClaims(ns).Update(ctx, &obj, updateOpts); err != nil {
			return nil, fmt.Errorf("更新 PVC 失败：%w", err)
		}
		return &ApplyYAMLResult{Kind: kind, Namespace: ns, Name: obj.Name, Action: "updated"}, nil

	default:
		return nil, fmt.Errorf("暂不支持通过控制台直接 Apply 资源类型 %q（支持 Deployment / Service / Ingress / ConfigMap / Secret / PersistentVolumeClaim / Namespace）", kind)
	}
}

func IsProtectedService(kind, namespace, name string) bool {
	return normalizeResourceKind(kind) == "Service" && strings.TrimSpace(namespace) == "default" && strings.TrimSpace(name) == "kubernetes"
}

// DeleteResource safely deletes a Kubernetes resource while protecting critical system namespaces.
func (d *K8sDeployer) DeleteResource(ctx context.Context, kind, namespace, name string) error {
	if d == nil || d.client == nil {
		return errors.New("kubernetes client is not initialized")
	}
	k := normalizeResourceKind(kind)
	namespace = strings.TrimSpace(namespace)
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("资源名称不能为空")
	}
	if isProtectedSystemNamespace(namespace) {
		return fmt.Errorf("安全护栏：禁止通过控制台删除系统命名空间 %q 中的资源", namespace)
	}
	if IsProtectedService(k, namespace, name) {
		return errors.New("安全护栏：禁止删除 Kubernetes 核心 API Service (default/kubernetes)")
	}

	switch k {
	case "Deployment":
		return d.client.AppsV1().Deployments(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case "Service":
		return d.client.CoreV1().Services(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case "Ingress":
		return d.client.NetworkingV1().Ingresses(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case "ConfigMap":
		return d.client.CoreV1().ConfigMaps(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case "Secret":
		return d.client.CoreV1().Secrets(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case "PersistentVolumeClaim":
		return d.client.CoreV1().PersistentVolumeClaims(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case "Pod":
		return d.DeletePod(ctx, namespace, name)
	default:
		return fmt.Errorf("暂不支持删除 %q 类型资源", kind)
	}
}
