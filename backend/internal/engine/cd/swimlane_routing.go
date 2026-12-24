package cd

import (
	"context"
	"fmt"
	"strings"

	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type SwimlaneRouting struct {
	Mode        string
	IngressName string
	Note        string
}

const swimlaneLabel = "kubedock.io/swimlane"

// DeploySwimlane applies the workload and reconciles its header-only route.
// ingress-nginx supports one canary Ingress per primary Ingress rule.
func (d *K8sDeployer) DeploySwimlane(ctx context.Context, spec DeploySpec, lane, header string) (SwimlaneRouting, error) {
	manifest := spec.Manifest
	spec.Manifest.EnableIngress = false
	result := SwimlaneRouting{Mode: "service_only", Note: "基准环境未配置 Ingress 主机名"}
	if _, err := d.Deploy(ctx, spec, func(LogEntry) {}); err != nil {
		result.Note = "泳道工作负载部署未完成"
		return result, err
	}
	host := strings.TrimSpace(manifest.IngressHost)
	name := spec.WorkloadName + "-canary"
	if !manifest.EnableIngress || host == "" {
		err := deleteManaged(ctx, d.client.NetworkingV1().Ingresses(spec.Namespace), name, spec.AppCode)
		if err != nil {
			result.Note = "旧 Canary Ingress 清理失败"
		}
		return result, err
	}

	class, pathType := "nginx", networkingv1.PathTypePrefix
	desired := &networkingv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{
			Name: name, Namespace: spec.Namespace,
			Labels: map[string]string{"app": spec.AppCode, labelManagedBy: labelManagedByValue, swimlaneLabel: lane},
			Annotations: map[string]string{
				"nginx.ingress.kubernetes.io/canary":                 "true",
				"nginx.ingress.kubernetes.io/canary-by-header":       header,
				"nginx.ingress.kubernetes.io/canary-by-header-value": lane,
			},
		},
		Spec: networkingv1.IngressSpec{
			IngressClassName: &class,
			Rules: []networkingv1.IngressRule{{
				Host: host,
				IngressRuleValue: networkingv1.IngressRuleValue{HTTP: &networkingv1.HTTPIngressRuleValue{
					Paths: []networkingv1.HTTPIngressPath{{
						Path: "/", PathType: &pathType,
						Backend: networkingv1.IngressBackend{Service: &networkingv1.IngressServiceBackend{
							Name: spec.WorkloadName, Port: networkingv1.ServiceBackendPort{Number: 80},
						}},
					}},
				}},
			}},
		},
	}
	if err := d.applySwimlaneIngress(ctx, desired); err != nil {
		result.Note = "Canary Ingress 同步失败"
		return result, err
	}
	return SwimlaneRouting{Mode: "ingress_header", IngressName: name, Note: "已配置 Nginx Header 染色"}, nil
}

func (d *K8sDeployer) applySwimlaneIngress(ctx context.Context, desired *networkingv1.Ingress) error {
	client := d.client.NetworkingV1().Ingresses(desired.Namespace)
	existing, err := client.Get(ctx, desired.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		_, err = client.Create(ctx, desired, metav1.CreateOptions{})
		return err
	}
	if err != nil {
		return err
	}
	for _, label := range []string{"app", labelManagedBy, swimlaneLabel} {
		if existing.Labels[label] != desired.Labels[label] {
			return fmt.Errorf("Ingress %q 不属于此泳道", desired.Name)
		}
	}
	existing.Labels = desired.Labels
	existing.Annotations = desired.Annotations
	existing.Spec = desired.Spec
	_, err = client.Update(ctx, existing, metav1.UpdateOptions{})
	return err
}

func (d *K8sDeployer) DeleteSwimlaneWorkload(ctx context.Context, namespace, workload string) error {
	if err := deleteManaged(ctx, d.client.NetworkingV1().Ingresses(namespace), workload+"-canary", workload); err != nil {
		return err
	}
	return d.DeleteWorkload(ctx, namespace, workload)
}
