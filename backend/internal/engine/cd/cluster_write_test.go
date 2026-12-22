package cd

import (
	"context"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestClusterResourceWriteAndGuardrails(t *testing.T) {
	ctx := context.Background()
	client := fake.NewSimpleClientset(
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "dev"}},
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "kube-system"}},
		&corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: "kubernetes", Namespace: "default"}},
	)
	d := NewK8sDeployerFromClient(client, time.Minute, true)

	// 1. ConfigMap create, update, read YAML, delete
	cm, action, err := d.UpsertConfigMap(ctx, "dev", "app-settings", map[string]string{"LOG_LEVEL": "info"})
	if err != nil || action != "created" || cm.Data["LOG_LEVEL"] != "info" {
		t.Fatalf("create configmap failed: cm=%+v action=%s err=%v", cm, action, err)
	}
	cm2, action2, err := d.UpsertConfigMap(ctx, "dev", "app-settings", map[string]string{"LOG_LEVEL": "debug", "TIMEOUT": "30s"})
	if err != nil || action2 != "updated" || len(cm2.Data) != 2 {
		t.Fatalf("update configmap failed: cm=%+v action=%s err=%v", cm2, action2, err)
	}
	cmYAML, err := d.GetResourceYAML(ctx, "ConfigMap", "dev", "app-settings")
	if err != nil || !strings.Contains(cmYAML, "TIMEOUT: 30s") {
		t.Fatalf("GetResourceYAML(ConfigMap) failed: %s err=%v", cmYAML, err)
	}

	// 2. Secret create & incremental patch (and refuse exporting plaintext Secret YAML)
	sec, secAction, err := d.UpsertSecret(ctx, "dev", "db-creds", "Opaque", map[string]string{"DB_USER": "root", "DB_PASS": "s3cr3t"}, nil)
	if err != nil || secAction != "created" || sec.KeyCount != 2 {
		t.Fatalf("create secret failed: sec=%+v action=%s err=%v", sec, secAction, err)
	}
	if _, err := d.GetResourceYAML(ctx, "Secret", "dev", "db-creds"); err == nil {
		t.Fatal("expected Secret plaintext YAML export to be rejected")
	}
	sec2, secAction2, err := d.UpsertSecret(ctx, "dev", "db-creds", "Opaque", map[string]string{"API_KEY": "k1"}, []string{"DB_USER"})
	if err != nil || secAction2 != "updated" || sec2.KeyCount != 2 {
		t.Fatalf("patch secret failed: sec=%+v action=%s err=%v", sec2, secAction2, err)
	}

	// 3. PVC create & read YAML
	pvc, err := d.CreatePVC(ctx, "dev", "pg-data", "local-path", "10Gi", []string{"ReadWriteOnce"})
	if err != nil || pvc.Capacity != "10Gi" {
		t.Fatalf("CreatePVC failed: pvc=%+v err=%v", pvc, err)
	}
	pvcYAML, err := d.GetResourceYAML(ctx, "PersistentVolumeClaim", "dev", "pg-data")
	if err != nil || !strings.Contains(pvcYAML, "pg-data") {
		t.Fatalf("GetResourceYAML(PVC) failed: %s err=%v", pvcYAML, err)
	}

	// 4. Generic ApplyResourceYAML (create + update Service)
	svcYAML := `
apiVersion: v1
kind: Service
metadata:
  name: demo-svc
  namespace: dev
spec:
  type: ClusterIP
  ports:
    - port: 80
      targetPort: 8080
`
	res, err := d.ApplyResourceYAML(ctx, svcYAML, "dev")
	if err != nil || res.Action != "created" || res.Kind != "Service" {
		t.Fatalf("ApplyResourceYAML create failed: res=%+v err=%v", res, err)
	}
	res2, err := d.ApplyResourceYAML(ctx, svcYAML, "dev")
	if err != nil || res2.Action != "updated" {
		t.Fatalf("ApplyResourceYAML update failed: res=%+v err=%v", res2, err)
	}

	// 5. System namespace & default/kubernetes protection guardrails
	if _, _, err := d.UpsertConfigMap(ctx, "kube-system", "bad", map[string]string{"a": "b"}); err == nil {
		t.Fatal("expected kube-system configmap write to be blocked")
	}
	if _, err := d.ApplyResourceYAML(ctx, "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: x\n  namespace: kube-system\ndata:\n  a: b\n", "dev"); err == nil {
		t.Fatal("expected kube-system YAML apply to be blocked")
	}
	if err := d.DeleteResource(ctx, "Service", "default", "kubernetes"); err == nil {
		t.Fatal("expected deleting default/kubernetes Service to be blocked")
	}
	if err := d.DeleteResource(ctx, "ConfigMap", "kube-system", "coredns"); err == nil {
		t.Fatal("expected deleting kube-system resource to be blocked")
	}

	// 6. Business namespace delete works cleanly
	if err := d.DeleteResource(ctx, "Service", "dev", "demo-svc"); err != nil {
		t.Fatalf("DeleteResource(Service) failed: %v", err)
	}
	if err := d.DeleteResource(ctx, "ConfigMap", "dev", "app-settings"); err != nil {
		t.Fatalf("DeleteResource(ConfigMap) failed: %v", err)
	}
}
