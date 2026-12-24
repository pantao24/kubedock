package cd

import (
	"context"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestSwimlaneRoutingLifecycle(t *testing.T) {
	ctx := context.Background()
	client := fake.NewSimpleClientset()
	d := NewK8sDeployerFromClient(client, time.Second, true)
	spec := DeploySpec{AppCode: "shop-lane-promo", WorkloadName: "shop-lane-promo", Namespace: "dev", Image: "shop:test", Replicas: 1, Strategy: StrategyRolling, Manifest: DefaultManifestConfig()}
	spec.Manifest.EnableIngress = true
	spec.Manifest.IngressHost = "shop.dev.example"
	ingresses := client.NetworkingV1().Ingresses(spec.Namespace)
	name := spec.WorkloadName + "-canary"
	for _, header := range []string{"X-KubeDock-Lane", "X-Custom-Lane"} {
		routing, err := d.DeploySwimlane(ctx, spec, "lane-promo", header)
		if err != nil || routing.Mode != "ingress_header" || routing.IngressName != name {
			t.Fatalf("deploy: %+v, %v", routing, err)
		}
		ingress, err := ingresses.Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if ingress.Labels[swimlaneLabel] != "lane-promo" || ingress.Spec.Rules[0].Host != spec.Manifest.IngressHost || ingress.Spec.Rules[0].HTTP.Paths[0].Backend.Service.Name != spec.WorkloadName {
			t.Fatalf("unexpected route: %+v", ingress)
		}
		for key, want := range map[string]string{"canary": "true", "canary-by-header": header, "canary-by-header-value": "lane-promo"} {
			if got := ingress.Annotations["nginx.ingress.kubernetes.io/"+key]; got != want {
				t.Errorf("%s = %q, want %q", key, got, want)
			}
		}
	}
	spec.Manifest.EnableIngress = false
	routing, err := d.DeploySwimlane(ctx, spec, "lane-promo", "X-KubeDock-Lane")
	if err != nil || routing.Mode != "service_only" || routing.IngressName != "" {
		t.Fatalf("service only: %+v, %v", routing, err)
	}
	if _, err := ingresses.Get(ctx, name, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("disabled route remains: %v", err)
	}
	spec.Manifest.EnableIngress = true
	if _, err := d.DeploySwimlane(ctx, spec, "lane-promo", "X-KubeDock-Lane"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := d.DeleteSwimlaneWorkload(ctx, spec.Namespace, spec.WorkloadName); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ingresses.Get(ctx, name, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Errorf("expected Ingress removed: %v", err)
	}
	if _, err := client.CoreV1().Services(spec.Namespace).Get(ctx, spec.WorkloadName, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Errorf("expected Service removed: %v", err)
	}
	if _, err := client.AppsV1().Deployments(spec.Namespace).Get(ctx, spec.WorkloadName, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Errorf("expected Deployment removed: %v", err)
	}
}
