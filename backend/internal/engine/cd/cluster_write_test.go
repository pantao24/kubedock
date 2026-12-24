package cd

import (
	"context"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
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
	cm, action, err := d.UpsertConfigMap(ctx, "dev", "app-settings", map[string]string{"LOG_LEVEL": "info"}, "operator")
	if err != nil || action != "created" || cm.Data["LOG_LEVEL"] != "info" {
		t.Fatalf("create configmap failed: cm=%+v action=%s err=%v", cm, action, err)
	}
	cm2, action2, err := d.UpsertConfigMap(ctx, "dev", "app-settings", map[string]string{"LOG_LEVEL": "debug", "TIMEOUT": "30s"}, "operator")
	if err != nil || action2 != "updated" || len(cm2.Data) != 2 {
		t.Fatalf("update configmap failed: cm=%+v action=%s err=%v", cm2, action2, err)
	}
	cmYAML, err := d.GetResourceYAML(ctx, "ConfigMap", "dev", "app-settings")
	if err != nil || !strings.Contains(cmYAML, "TIMEOUT: 30s") {
		t.Fatalf("GetResourceYAML(ConfigMap) failed: %s err=%v", cmYAML, err)
	}

	// 2. Secret create & incremental patch (and refuse exporting plaintext Secret YAML)
	sec, secAction, err := d.UpsertSecret(ctx, "dev", "db-creds", "Opaque", map[string]string{"DB_USER": "root", "DB_PASS": "s3cr3t"}, nil, "operator")
	if err != nil || secAction != "created" || sec.KeyCount != 2 {
		t.Fatalf("create secret failed: sec=%+v action=%s err=%v", sec, secAction, err)
	}
	if _, err := d.GetResourceYAML(ctx, "Secret", "dev", "db-creds"); err == nil {
		t.Fatal("expected Secret plaintext YAML export to be rejected")
	}
	sec2, secAction2, err := d.UpsertSecret(ctx, "dev", "db-creds", "Opaque", map[string]string{"API_KEY": "k1"}, []string{"DB_USER"}, "operator")
	if err != nil || secAction2 != "updated" || sec2.KeyCount != 2 {
		t.Fatalf("patch secret failed: sec=%+v action=%s err=%v", sec2, secAction2, err)
	}

	// 3. PVC create & read YAML
	pvc, err := d.CreatePVC(ctx, "dev", "pg-data", "local-path", "10Gi", []string{"ReadWriteOnce"}, "operator")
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
	res, err := d.ApplyResourceYAML(ctx, svcYAML, "dev", "operator")
	if err != nil || res.Action != "created" || res.Kind != "Service" {
		t.Fatalf("ApplyResourceYAML create failed: res=%+v err=%v", res, err)
	}
	res2, err := d.ApplyResourceYAML(ctx, svcYAML, "dev", "operator")
	if err != nil || res2.Action != "updated" {
		t.Fatalf("ApplyResourceYAML update failed: res=%+v err=%v", res2, err)
	}

	// 5. System namespace & default/kubernetes protection guardrails
	if _, _, err := d.UpsertConfigMap(ctx, "kube-system", "bad", map[string]string{"a": "b"}, "operator"); err == nil {
		t.Fatal("expected kube-system configmap write to be blocked")
	}
	if _, err := d.ApplyResourceYAML(ctx, "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: x\n  namespace: kube-system\ndata:\n  a: b\n", "dev", "operator"); err == nil {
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

func TestOperatorAnnotations(t *testing.T) {
	ctx := t.Context()
	client := fake.NewSimpleClientset()
	d := NewK8sDeployerFromClient(client, time.Minute, true)
	check := func(obj metav1.Object, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		annotations := obj.GetAnnotations()
		if annotations["kubedock.io/last-operator"] != "alice" {
			t.Fatal(annotations)
		}
		if _, err := time.Parse(time.RFC3339, annotations["kubedock.io/last-operated-at"]); err != nil {
			t.Fatal(err)
		}
	}
	const actor = " alice "
	if _, err := d.CreateNamespace(ctx, "lab", nil, actor); err != nil {
		t.Fatal(err)
	}
	get := metav1.GetOptions{}
	check(client.CoreV1().Namespaces().Get(ctx, "lab", get))
	if _, _, err := d.UpsertConfigMap(ctx, "lab", "cfg", nil, actor); err != nil {
		t.Fatal(err)
	}
	check(client.CoreV1().ConfigMaps("lab").Get(ctx, "cfg", get))
	if _, _, err := d.UpsertSecret(ctx, "lab", "token", "Opaque", map[string]string{"key": "value"}, nil, actor); err != nil {
		t.Fatal(err)
	}
	check(client.CoreV1().Secrets("lab").Get(ctx, "token", get))
	if _, err := d.CreatePVC(ctx, "lab", "vol", "", "1Gi", nil, actor); err != nil {
		t.Fatal(err)
	}
	check(client.CoreV1().PersistentVolumeClaims("lab").Get(ctx, "vol", get))
	const manifest = "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: web\n  annotations:\n    kubedock.io/last-operator: forged\n    keep: value"
	if _, err := d.ApplyResourceYAML(ctx, manifest, "lab", actor); err != nil {
		t.Fatal(err)
	}
	deployments := client.AppsV1().Deployments("lab")
	check(deployments.Get(ctx, "web", get))
	if _, err := d.ScaleDeployment(ctx, "lab", "web", 2, "bob"); err != nil {
		t.Fatal(err)
	}
	dep, err := deployments.Get(ctx, "web", get)
	if err != nil || dep.Annotations["kubedock.io/last-operator"] != "bob" || dep.Annotations["keep"] != "value" {
		t.Fatalf("scale annotations: %v %v", dep, err)
	}
	if err := d.RestartDeployment(ctx, "lab", "web", actor); err != nil {
		t.Fatal(err)
	}
	check(deployments.Get(ctx, "web", get))
	if _, err := d.ApplyResourceYAML(ctx, "kind: Service\nmetadata:\n  name: kubernetes", "default", actor); err == nil {
		t.Fatal("protected Service modified")
	}
}

func TestGetWorkloadYAML(t *testing.T) {
	meta := metav1.ObjectMeta{
		Name: "example", Namespace: "dev",
		ManagedFields: []metav1.ManagedFieldsEntry{{Manager: "controller"}},
	}
	client := fake.NewSimpleClientset(
		&appsv1.StatefulSet{ObjectMeta: meta, Spec: appsv1.StatefulSetSpec{ServiceName: "headless"}},
		&appsv1.DaemonSet{ObjectMeta: meta, Spec: appsv1.DaemonSetSpec{
			Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{HostNetwork: true}},
		}},
		&batchv1.Job{ObjectMeta: meta, Spec: batchv1.JobSpec{
			Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{RestartPolicy: corev1.RestartPolicyNever}},
		}},
		&batchv1.CronJob{ObjectMeta: meta, Spec: batchv1.CronJobSpec{Schedule: "@daily"}},
	)
	d := NewK8sDeployerFromClient(client, time.Minute, true)
	for _, tc := range []struct{ kind, alias, version, spec string }{
		{"StatefulSet", "STATEFULSETS", "apps/v1", "serviceName: headless"},
		{"DaemonSet", "daemonsets", "apps/v1", "hostNetwork: true"},
		{"Job", "JOBS", "batch/v1", "restartPolicy: Never"},
		{"CronJob", "cronjobs", "batch/v1", "schedule:"},
	} {
		for _, kind := range []string{tc.kind, tc.alias} {
			t.Run(kind, func(t *testing.T) {
				out, err := d.GetResourceYAML(context.Background(), kind, "dev", "example")
				if err != nil {
					t.Fatal(err)
				}
				for _, field := range []string{"kind: " + tc.kind, "apiVersion: " + tc.version, "namespace: dev", tc.spec} {
					if !strings.Contains(out, field) {
						t.Errorf("YAML lacks %q: %s", field, out)
					}
				}
				if strings.Contains(out, "managedFields") {
					t.Errorf("YAML contains managedFields: %s", out)
				}
				if _, err := d.GetResourceYAML(context.Background(), kind, "other", "example"); err == nil {
					t.Error("expected workload in another namespace to be missing")
				}
			})
		}
	}
}
