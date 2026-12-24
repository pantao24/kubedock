package cd

import (
	"context"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestK8sDeployerRollingCreateAndUpdate(t *testing.T) {
	ctx := context.Background()
	client := fake.NewSimpleClientset()
	deployer := NewK8sDeployerFromClient(client, 5*time.Second, true)

	const secretPlaintext = "ultra-secret-db-password-never-leak"
	var logs []LogEntry
	emitLog := func(e LogEntry) { logs = append(logs, e) }

	spec := DeploySpec{
		ReleaseID:    101,
		AppCode:      "trade-api",
		Namespace:    "dev-trade",
		WorkloadName: "trade-api",
		Image:        "ghcr.io/kubedock/trade-api:v1.0.0",
		Strategy:     StrategyRolling,
		Replicas:     2,
		Manifest: ManifestConfig{
			Port:          8080,
			CPURequest:    "200m",
			CPULimit:      "1000m",
			MemoryRequest: "256Mi",
			MemoryLimit:   "512Mi",
			HealthPath:    "/healthz",
			EnableIngress: true,
			IngressHost:   "trade.dev.local",
			IngressTLS:    true,
			EnvVars: []EnvVarSpec{
				{Key: "APP_ENV", Value: "dev", IsSecret: false},
				{Key: "LOG_LEVEL", Value: "debug", IsSecret: false},
				{Key: "DB_PASSWORD", Value: secretPlaintext, IsSecret: true},
			},
		},
	}

	res, err := deployer.Deploy(ctx, spec, emitLog)
	if err != nil {
		t.Fatalf("initial rolling deploy failed: %v", err)
	}
	if strings.Contains(res.RenderedYAML, secretPlaintext) {
		t.Fatal("rendered YAML leaked plaintext secret")
	}
	for _, entry := range logs {
		if strings.Contains(entry.Message, secretPlaintext) {
			t.Fatalf("deploy log leaked plaintext secret: %s", entry.Message)
		}
	}

	// Verify Namespace auto-created.
	ns, err := client.CoreV1().Namespaces().Get(ctx, "dev-trade", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected namespace dev-trade to be created: %v", err)
	}
	if ns.Labels[labelManagedBy] != labelManagedByValue {
		t.Errorf("expected namespace managed-by label %q, got %q", labelManagedByValue, ns.Labels[labelManagedBy])
	}

	// Verify ConfigMap has only non-secret values.
	cm, err := client.CoreV1().ConfigMaps("dev-trade").Get(ctx, "trade-api-config", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected ConfigMap trade-api-config: %v", err)
	}
	if cm.Data["APP_ENV"] != "dev" || cm.Data["LOG_LEVEL"] != "debug" {
		t.Errorf("unexpected ConfigMap data: %#v", cm.Data)
	}
	if _, leaked := cm.Data["DB_PASSWORD"]; leaked {
		t.Fatal("ConfigMap must NEVER contain secret env var keys or values")
	}

	// Verify Deployment spec, probes, resources, rolling strategy, and env refs.
	dep, err := client.AppsV1().Deployments("dev-trade").Get(ctx, "trade-api", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected Deployment trade-api: %v", err)
	}
	if dep.Spec.Replicas == nil || *dep.Spec.Replicas != 2 {
		t.Fatalf("expected replicas=2, got %v", dep.Spec.Replicas)
	}
	if dep.Spec.Strategy.Type != appsv1.RollingUpdateDeploymentStrategyType ||
		dep.Spec.Strategy.RollingUpdate == nil ||
		dep.Spec.Strategy.RollingUpdate.MaxSurge.String() != "25%" ||
		dep.Spec.Strategy.RollingUpdate.MaxUnavailable.IntVal != 0 {
		t.Fatalf("unexpected rolling update strategy: %#v", dep.Spec.Strategy)
	}
	if dep.Labels[labelManagedBy] != labelManagedByValue || dep.Labels["app"] != "trade-api" {
		t.Errorf("unexpected deployment labels: %#v", dep.Labels)
	}

	c := dep.Spec.Template.Spec.Containers[0]
	if c.Image != "ghcr.io/kubedock/trade-api:v1.0.0" {
		t.Errorf("unexpected image: %s", c.Image)
	}
	if len(c.Ports) != 1 || c.Ports[0].ContainerPort != 8080 {
		t.Errorf("unexpected container ports: %#v", c.Ports)
	}
	if c.ReadinessProbe == nil || c.ReadinessProbe.HTTPGet == nil || c.ReadinessProbe.HTTPGet.Path != "/healthz" {
		t.Errorf("unexpected readiness probe: %#v", c.ReadinessProbe)
	}
	if c.LivenessProbe == nil || c.LivenessProbe.HTTPGet == nil || c.LivenessProbe.HTTPGet.Path != "/healthz" {
		t.Errorf("unexpected liveness probe: %#v", c.LivenessProbe)
	}

	foundSecretRef := false
	for _, ev := range c.Env {
		if ev.Value == secretPlaintext {
			t.Fatal("container env contains plaintext secret value")
		}
		if ev.Name == "DB_PASSWORD" {
			if ev.ValueFrom == nil || ev.ValueFrom.SecretKeyRef == nil ||
				ev.ValueFrom.SecretKeyRef.Name != "trade-api-secret" ||
				ev.ValueFrom.SecretKeyRef.Key != "DB_PASSWORD" {
				t.Fatalf("DB_PASSWORD must reference secretKeyRef trade-api-secret/DB_PASSWORD, got %#v", ev.ValueFrom)
			}
			foundSecretRef = true
		}
	}
	if !foundSecretRef {
		t.Fatal("expected DB_PASSWORD env var referencing SecretKeyRef")
	}

	// Verify Service and Ingress created.
	svc, err := client.CoreV1().Services("dev-trade").Get(ctx, "trade-api", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected Service trade-api: %v", err)
	}
	if svc.Spec.Selector["app"] != "trade-api" || svc.Spec.Ports[0].TargetPort != intstr.FromInt32(8080) {
		t.Errorf("unexpected Service spec: %#v", svc.Spec)
	}

	ing, err := client.NetworkingV1().Ingresses("dev-trade").Get(ctx, "trade-api", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected Ingress trade-api: %v", err)
	}
	if len(ing.Spec.Rules) != 1 || ing.Spec.Rules[0].Host != "trade.dev.local" {
		t.Errorf("unexpected Ingress rules: %#v", ing.Spec.Rules)
	}
	if len(ing.Spec.TLS) != 1 || ing.Spec.TLS[0].SecretName != "trade-api-tls" {
		t.Errorf("unexpected Ingress TLS: %#v", ing.Spec.TLS)
	}

	// Update existing Deployment (v2.0.0, 3 replicas, invalid resource string falls back safely).
	spec.ReleaseID = 102
	spec.Image = "ghcr.io/kubedock/trade-api:v2.0.0"
	spec.Replicas = 3
	spec.Manifest.CPULimit = "not-a-valid-quantity"
	spec.Manifest.EnvVars[1].Value = "info"

	if _, err := deployer.Deploy(ctx, spec, emitLog); err != nil {
		t.Fatalf("rolling update failed: %v", err)
	}

	dep2, err := client.AppsV1().Deployments("dev-trade").Get(ctx, "trade-api", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get updated deployment failed: %v", err)
	}
	if *dep2.Spec.Replicas != 3 {
		t.Errorf("expected updated replicas=3, got %d", *dep2.Spec.Replicas)
	}
	if dep2.Spec.Template.Spec.Containers[0].Image != "ghcr.io/kubedock/trade-api:v2.0.0" {
		t.Errorf("expected updated image v2.0.0, got %s", dep2.Spec.Template.Spec.Containers[0].Image)
	}
	if dep2.Spec.Template.Spec.Containers[0].Resources.Limits.Cpu().String() != "1" {
		t.Errorf("expected safe fallback CPU limit 1000m (1), got %s", dep2.Spec.Template.Spec.Containers[0].Resources.Limits.Cpu().String())
	}

	cm2, err := client.CoreV1().ConfigMaps("dev-trade").Get(ctx, "trade-api-config", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get updated configmap failed: %v", err)
	}
	if cm2.Data["LOG_LEVEL"] != "info" {
		t.Errorf("expected updated LOG_LEVEL=info, got %q", cm2.Data["LOG_LEVEL"])
	}
}

func TestK8sDeployerBlueGreenAndRollback(t *testing.T) {
	ctx := context.Background()
	replicas := int32(2)

	// Seed existing live blue Deployment and primary Service pointing to color=blue.
	client := fake.NewSimpleClientset(
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "prod-shop"}},
		&appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "order-api-blue",
				Namespace: "prod-shop",
				Labels:    map[string]string{"app": "order-api", "color": "blue"},
			},
			Spec: appsv1.DeploymentSpec{
				Replicas: &replicas,
				Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "order-api", "color": "blue"}},
				Template: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "order-api", "color": "blue"}},
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{{Name: "order-api", Image: "ghcr.io/kubedock/order-api:v1.0.0"}},
					},
				},
			},
		},
		&corev1.Service{
			ObjectMeta: metav1.ObjectMeta{Name: "order-api", Namespace: "prod-shop"},
			Spec: corev1.ServiceSpec{
				Selector: map[string]string{"app": "order-api", "color": "blue"},
				Ports:    []corev1.ServicePort{{Name: "http", Port: 80, TargetPort: intstr.FromInt32(8080)}},
			},
		},
	)

	deployer := NewK8sDeployerFromClient(client, 5*time.Second, true)

	// Step 1: Blue -> Green deploy.
	res, err := deployer.Deploy(ctx, DeploySpec{
		ReleaseID:     201,
		AppCode:       "order-api",
		Namespace:     "prod-shop",
		WorkloadName:  "order-api",
		Image:         "ghcr.io/kubedock/order-api:v2.0.0",
		PreviousImage: "ghcr.io/kubedock/order-api:v1.0.0",
		Strategy:      StrategyBlueGreen,
		ActiveColor:   "blue",
		Replicas:      2,
		Manifest:      DefaultManifestConfig(),
	}, nil)
	if err != nil {
		t.Fatalf("blue-green deploy failed: %v", err)
	}
	if res.NewActiveColor != "green" {
		t.Fatalf("expected NewActiveColor=green, got %q", res.NewActiveColor)
	}

	// Verify green Deployment created with v2 image.
	greenDep, err := client.AppsV1().Deployments("prod-shop").Get(ctx, "order-api-green", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected order-api-green Deployment: %v", err)
	}
	if greenDep.Spec.Template.Spec.Containers[0].Image != "ghcr.io/kubedock/order-api:v2.0.0" {
		t.Errorf("unexpected green image: %s", greenDep.Spec.Template.Spec.Containers[0].Image)
	}
	if greenDep.Spec.Template.Labels["color"] != "green" {
		t.Errorf("expected green pod label, got %#v", greenDep.Spec.Template.Labels)
	}

	// Verify old blue Deployment is retained untouched for instant rollback.
	blueDep, err := client.AppsV1().Deployments("prod-shop").Get(ctx, "order-api-blue", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected old order-api-blue Deployment to be retained: %v", err)
	}
	if blueDep.Spec.Template.Spec.Containers[0].Image != "ghcr.io/kubedock/order-api:v1.0.0" {
		t.Errorf("expected old blue deployment to retain v1.0.0, got %s", blueDep.Spec.Template.Spec.Containers[0].Image)
	}

	// Verify preview Service created pointing to standby color (green).
	previewSvc, err := client.CoreV1().Services("prod-shop").Get(ctx, "order-api-preview", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected order-api-preview Service: %v", err)
	}
	if previewSvc.Spec.Selector["color"] != "green" {
		t.Errorf("expected preview Service color=green, got %#v", previewSvc.Spec.Selector)
	}

	// Verify primary Service atomically switched to green.
	primarySvc, err := client.CoreV1().Services("prod-shop").Get(ctx, "order-api", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get primary service failed: %v", err)
	}
	if primarySvc.Spec.Selector["color"] != "green" {
		t.Fatalf("expected primary Service selector color=green, got %#v", primarySvc.Spec.Selector)
	}

	// Step 2: Rollback from green -> blue.
	rbRes, err := deployer.Deploy(ctx, DeploySpec{
		ReleaseID:     202,
		AppCode:       "order-api",
		Namespace:     "prod-shop",
		WorkloadName:  "order-api",
		Image:         "ghcr.io/kubedock/order-api:v1.0.0",
		PreviousImage: "ghcr.io/kubedock/order-api:v2.0.0",
		Strategy:      StrategyBlueGreen,
		ActiveColor:   "green",
		Replicas:      2,
		IsRollback:    true,
		Manifest:      DefaultManifestConfig(),
	}, nil)
	if err != nil {
		t.Fatalf("blue-green rollback failed: %v", err)
	}
	if rbRes.NewActiveColor != "blue" {
		t.Fatalf("expected rollback NewActiveColor=blue, got %q", rbRes.NewActiveColor)
	}

	primarySvcAfterRb, err := client.CoreV1().Services("prod-shop").Get(ctx, "order-api", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get primary service after rollback failed: %v", err)
	}
	if primarySvcAfterRb.Spec.Selector["color"] != "blue" {
		t.Fatalf("expected primary Service switched back to color=blue, got %#v", primarySvcAfterRb.Spec.Selector)
	}
}

func TestK8sDeployerCanaryDeployAndCleanup(t *testing.T) {
	ctx := context.Background()
	client := fake.NewSimpleClientset()
	deployer := NewK8sDeployerFromClient(client, 5*time.Second, true)

	manifest := DefaultManifestConfig()
	manifest.EnableIngress = true
	manifest.IngressHost = "pay.kubedock.local"
	manifest.CanaryWeight = 20

	_, err := deployer.Deploy(ctx, DeploySpec{
		ReleaseID:    301,
		AppCode:      "pay-api",
		Namespace:    "prod-pay",
		WorkloadName: "pay-api",
		Image:        "ghcr.io/kubedock/pay-api:v3.1.0",
		Strategy:     StrategyCanary,
		Replicas:     3,
		Manifest:     manifest,
	}, nil)
	if err != nil {
		t.Fatalf("canary deploy failed: %v", err)
	}

	// Verify canary Deployment (1 replica) and canary Ingress (weight=20) were created during rollout.
	var sawCanaryDeployment, sawCanaryIngress bool
	for _, action := range client.Actions() {
		createAct, ok := action.(k8stesting.CreateAction)
		if !ok {
			continue
		}
		switch obj := createAct.GetObject().(type) {
		case *appsv1.Deployment:
			if obj.Name == "pay-api-canary" && obj.Spec.Replicas != nil && *obj.Spec.Replicas == 1 {
				sawCanaryDeployment = true
			}
		case *networkingv1.Ingress:
			if obj.Name == "pay-api-canary" &&
				obj.Annotations["nginx.ingress.kubernetes.io/canary"] == "true" &&
				obj.Annotations["nginx.ingress.kubernetes.io/canary-weight"] == "20" {
				sawCanaryIngress = true
			}
		}
	}
	if !sawCanaryDeployment {
		t.Fatal("expected pay-api-canary Deployment (1 replica) to be created during canary deploy")
	}
	if !sawCanaryIngress {
		t.Fatal("expected pay-api-canary Ingress with nginx canary annotations to be created during canary deploy")
	}

	// Verify primary Deployment was promoted to new image with full replicas.
	primaryDep, err := client.AppsV1().Deployments("prod-pay").Get(ctx, "pay-api", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected primary pay-api Deployment: %v", err)
	}
	if primaryDep.Spec.Template.Spec.Containers[0].Image != "ghcr.io/kubedock/pay-api:v3.1.0" {
		t.Errorf("expected promoted image v3.1.0, got %s", primaryDep.Spec.Template.Spec.Containers[0].Image)
	}
	if *primaryDep.Spec.Replicas != 3 {
		t.Errorf("expected primary replicas=3, got %d", *primaryDep.Spec.Replicas)
	}

	// Verify canary resources were cleaned up after promotion.
	if _, err := client.AppsV1().Deployments("prod-pay").Get(ctx, "pay-api-canary", metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("expected pay-api-canary Deployment to be deleted, got err=%v", err)
	}
	if _, err := client.CoreV1().Services("prod-pay").Get(ctx, "pay-api-canary", metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("expected pay-api-canary Service to be deleted, got err=%v", err)
	}
	if _, err := client.NetworkingV1().Ingresses("prod-pay").Get(ctx, "pay-api-canary", metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("expected pay-api-canary Ingress to be deleted, got err=%v", err)
	}
}

func TestGetWorkloadStatusHealthyAndUnhealthy(t *testing.T) {
	ctx := context.Background()
	replicas := int32(2)
	now := metav1.Now()

	t.Run("healthy blue-green workload", func(t *testing.T) {
		client := fake.NewSimpleClientset(
			&corev1.Service{
				ObjectMeta: metav1.ObjectMeta{Name: "billing", Namespace: "prod"},
				Spec:       corev1.ServiceSpec{Selector: map[string]string{"app": "billing", "color": "green"}},
			},
			&appsv1.Deployment{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "billing-green",
					Namespace: "prod",
					Labels:    map[string]string{"app": "billing", "color": "green"},
				},
				Spec: appsv1.DeploymentSpec{
					Replicas: &replicas,
					Template: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{
							Containers: []corev1.Container{{Name: "billing", Image: "ghcr.io/kubedock/billing:v1.5.0"}},
						},
					},
				},
				Status: appsv1.DeploymentStatus{
					ReadyReplicas:     2,
					AvailableReplicas: 2,
				},
			},
			&corev1.Pod{
				ObjectMeta: metav1.ObjectMeta{
					Name:              "billing-green-abc",
					Namespace:         "prod",
					Labels:            map[string]string{"app": "billing", "color": "green"},
					CreationTimestamp: now,
				},
				Spec: corev1.PodSpec{
					NodeName:   "orbstack",
					Containers: []corev1.Container{{Name: "billing", Image: "ghcr.io/kubedock/billing:v1.5.0"}},
				},
				Status: corev1.PodStatus{
					Phase: corev1.PodRunning,
					ContainerStatuses: []corev1.ContainerStatus{
						{Name: "billing", Ready: true, Image: "ghcr.io/kubedock/billing:v1.5.0"},
					},
				},
			},
			&corev1.Pod{
				ObjectMeta: metav1.ObjectMeta{
					Name:              "billing-green-def",
					Namespace:         "prod",
					Labels:            map[string]string{"app": "billing", "color": "green"},
					CreationTimestamp: now,
				},
				Spec: corev1.PodSpec{
					NodeName:   "orbstack",
					Containers: []corev1.Container{{Name: "billing", Image: "ghcr.io/kubedock/billing:v1.5.0"}},
				},
				Status: corev1.PodStatus{
					Phase: corev1.PodRunning,
					ContainerStatuses: []corev1.ContainerStatus{
						{Name: "billing", Ready: true, Image: "ghcr.io/kubedock/billing:v1.5.0"},
					},
				},
			},
		)

		deployer := NewK8sDeployerFromClient(client, 5*time.Second, true)
		st, err := deployer.GetWorkloadStatus(ctx, "prod", "billing")
		if err != nil {
			t.Fatalf("GetWorkloadStatus failed: %v", err)
		}
		if !st.Healthy {
			t.Fatalf("expected healthy workload, got summary=%q", st.Summary)
		}
		if st.ActiveColor != "green" || st.WorkloadName != "billing-green" {
			t.Errorf("unexpected active workload: color=%q name=%q", st.ActiveColor, st.WorkloadName)
		}
		if st.DesiredReplicas != 2 || st.ReadyReplicas != 2 || st.AvailableReplicas != 2 {
			t.Errorf("unexpected replica counts: %+v", st)
		}
		if st.CurrentImage != "ghcr.io/kubedock/billing:v1.5.0" {
			t.Errorf("unexpected current image: %q", st.CurrentImage)
		}
		if len(st.Pods) != 2 {
			t.Fatalf("expected 2 pods, got %d", len(st.Pods))
		}
		for _, p := range st.Pods {
			if !p.Ready || p.Diagnosis != "运行正常" {
				t.Errorf("expected healthy pod summary, got %+v", p)
			}
		}
	})

	t.Run("failing pods with Chinese diagnostics", func(t *testing.T) {
		client := fake.NewSimpleClientset(
			&appsv1.Deployment{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "worker",
					Namespace: "staging",
					Labels:    map[string]string{"app": "worker"},
				},
				Spec: appsv1.DeploymentSpec{
					Replicas: &replicas,
					Template: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{
							Containers: []corev1.Container{{Name: "worker", Image: "ghcr.io/kubedock/worker:bad"}},
						},
					},
				},
				Status: appsv1.DeploymentStatus{
					ReadyReplicas:     0,
					AvailableReplicas: 0,
				},
			},
			// Pod 1: OOMKilled in LastTerminationState while backing off.
			&corev1.Pod{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "worker-oom",
					Namespace: "staging",
					Labels:    map[string]string{"app": "worker"},
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{Name: "worker", Image: "ghcr.io/kubedock/worker:bad"}},
				},
				Status: corev1.PodStatus{
					Phase: corev1.PodRunning,
					ContainerStatuses: []corev1.ContainerStatus{
						{
							Name:         "worker",
							Ready:        false,
							RestartCount: 4,
							State: corev1.ContainerState{
								Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"},
							},
							LastTerminationState: corev1.ContainerState{
								Terminated: &corev1.ContainerStateTerminated{Reason: "OOMKilled", ExitCode: 137},
							},
						},
					},
				},
			},
			// Pod 2: ImagePullBackOff.
			&corev1.Pod{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "worker-img",
					Namespace: "staging",
					Labels:    map[string]string{"app": "worker"},
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{Name: "worker", Image: "ghcr.io/kubedock/worker:nonexistent"}},
				},
				Status: corev1.PodStatus{
					Phase: corev1.PodPending,
					ContainerStatuses: []corev1.ContainerStatus{
						{
							Name:  "worker",
							Ready: false,
							State: corev1.ContainerState{
								Waiting: &corev1.ContainerStateWaiting{
									Reason:  "ImagePullBackOff",
									Message: "Back-off pulling image",
								},
							},
						},
					},
				},
			},
			// Pod 3: CrashLoopBackOff with non-OOM exit code.
			&corev1.Pod{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "worker-crash",
					Namespace: "staging",
					Labels:    map[string]string{"app": "worker"},
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{Name: "worker", Image: "ghcr.io/kubedock/worker:bad"}},
				},
				Status: corev1.PodStatus{
					Phase: corev1.PodRunning,
					ContainerStatuses: []corev1.ContainerStatus{
						{
							Name:         "worker",
							Ready:        false,
							RestartCount: 3,
							State: corev1.ContainerState{
								Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"},
							},
							LastTerminationState: corev1.ContainerState{
								Terminated: &corev1.ContainerStateTerminated{Reason: "Error", ExitCode: 1},
							},
						},
					},
				},
			},
		)

		deployer := NewK8sDeployerFromClient(client, 5*time.Second, true)
		st, err := deployer.GetWorkloadStatus(ctx, "staging", "worker")
		if err != nil {
			t.Fatalf("GetWorkloadStatus failed: %v", err)
		}
		if st.Healthy {
			t.Fatal("expected unhealthy status when pods are failing")
		}
		if !strings.Contains(st.Summary, "发现 3 个异常 Pod") {
			t.Errorf("unexpected summary: %q", st.Summary)
		}

		byName := make(map[string]PodSummary, len(st.Pods))
		for _, p := range st.Pods {
			byName[p.Name] = p
		}

		if p := byName["worker-oom"]; p.Reason != "OOMKilled" || !strings.Contains(p.Diagnosis, "内存超限") || !strings.Contains(p.Suggestion, "Memory Limit") {
			t.Errorf("unexpected OOMKilled diagnosis: %+v", p)
		}
		if p := byName["worker-img"]; p.Reason != "ImagePullBackOff" || !strings.Contains(p.Diagnosis, "拉取容器镜像失败") || !strings.Contains(p.Suggestion, "imagePullSecrets") {
			t.Errorf("unexpected ImagePullBackOff diagnosis: %+v", p)
		}
		if p := byName["worker-crash"]; p.Reason != "CrashLoopBackOff" || !strings.Contains(p.Diagnosis, "反复崩溃重启") || !strings.Contains(p.Suggestion, "日志") {
			t.Errorf("unexpected CrashLoopBackOff diagnosis: %+v", p)
		}
	})
}

func TestTranslatePodProblemTable(t *testing.T) {
	tests := []struct {
		name             string
		phase            string
		waitingReason    string
		waitingMsg       string
		terminatedReason string
		exitCode         int32
		wantDiagContains string
		wantSuggContains string
	}{
		{
			name:             "ImagePullBackOff",
			phase:            "Pending",
			waitingReason:    "ImagePullBackOff",
			waitingMsg:       "Back-off pulling image",
			wantDiagContains: "拉取容器镜像失败",
			wantSuggContains: "镜像地址",
		},
		{
			name:             "ErrImagePull",
			phase:            "Pending",
			waitingReason:    "ErrImagePull",
			waitingMsg:       "rpc error: not found",
			wantDiagContains: "拉取容器镜像失败",
			wantSuggContains: "imagePullSecrets",
		},
		{
			name:             "CrashLoopBackOff",
			phase:            "Running",
			waitingReason:    "CrashLoopBackOff",
			terminatedReason: "Error",
			exitCode:         1,
			wantDiagContains: "反复崩溃重启",
			wantSuggContains: "日志",
		},
		{
			name:             "OOMKilled by reason",
			phase:            "Running",
			terminatedReason: "OOMKilled",
			exitCode:         137,
			wantDiagContains: "内存超限",
			wantSuggContains: "Memory Limit",
		},
		{
			name:             "OOMKilled by exit code 137",
			phase:            "Failed",
			exitCode:         137,
			wantDiagContains: "OOMKilled",
			wantSuggContains: "内存",
		},
		{
			name:             "CreateContainerConfigError",
			phase:            "Pending",
			waitingReason:    "CreateContainerConfigError",
			wantDiagContains: "ConfigMap",
			wantSuggContains: "Secret",
		},
		{
			name:             "CreateContainerError",
			phase:            "Pending",
			waitingReason:    "CreateContainerError",
			wantDiagContains: "创建容器失败",
			wantSuggContains: "entrypoint",
		},
		{
			name:             "InvalidImageName",
			phase:            "Pending",
			waitingReason:    "InvalidImageName",
			wantDiagContains: "镜像名称格式不合法",
			wantSuggContains: "<registry>",
		},
		{
			name:             "RunContainerError",
			phase:            "Pending",
			waitingReason:    "RunContainerError",
			wantDiagContains: "容器进程无法启动",
			wantSuggContains: "启动命令",
		},
		{
			name:             "Pending Unschedulable",
			phase:            "Pending",
			waitingReason:    "Unschedulable",
			waitingMsg:       "0/1 nodes are available: Insufficient memory",
			wantDiagContains: "无法调度",
			wantSuggContains: "Requests",
		},
		{
			name:             "Pending generic",
			phase:            "Pending",
			wantDiagContains: "等待调度",
			wantSuggContains: "CPU/内存",
		},
		{
			name:             "Healthy Running",
			phase:            "Running",
			wantDiagContains: "运行正常",
			wantSuggContains: "健康",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diag, sugg := TranslatePodProblem(tc.phase, tc.waitingReason, tc.waitingMsg, tc.terminatedReason, tc.exitCode)
			if !strings.Contains(diag, tc.wantDiagContains) {
				t.Errorf("diagnosis %q does not contain %q", diag, tc.wantDiagContains)
			}
			if !strings.Contains(sugg, tc.wantSuggContains) {
				t.Errorf("suggestion %q does not contain %q", sugg, tc.wantSuggContains)
			}
		})
	}
}

func TestGetPodLogsAndRolloutWait(t *testing.T) {
	ctx := context.Background()
	replicas := int32(1)
	client := fake.NewSimpleClientset(
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "demo-pod-1",
				Namespace: "default",
				Labels:    map[string]string{"app": "demo"},
			},
			Spec: corev1.PodSpec{
				Containers: []corev1.Container{{Name: "demo", Image: "nginx:alpine"}},
			},
		},
		&appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{
				Name:       "demo",
				Namespace:  "default",
				Generation: 1,
			},
			Spec: appsv1.DeploymentSpec{
				Replicas: &replicas,
				Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "demo"}},
			},
			Status: appsv1.DeploymentStatus{
				ObservedGeneration: 1,
				UpdatedReplicas:    1,
				ReadyReplicas:      1,
				AvailableReplicas:  1,
			},
		},
	)

	deployer := NewK8sDeployerFromClient(client, 2*time.Second, false)

	if _, err := deployer.GetPodLogs(ctx, "default", "unrelated", "demo-pod-1", 50); err == nil {
		t.Fatal("read another app pod")
	}
	logs, err := deployer.GetPodLogs(ctx, "default", "demo", "demo-pod-1", 50)
	if err != nil {
		t.Fatalf("GetPodLogs failed: %v", err)
	}
	if logs == "" {
		t.Error("expected non-empty fake pod logs")
	}

	var emitted []LogEntry
	if err := deployer.waitForDeploymentReady(ctx, "default", "demo", func(e LogEntry) { emitted = append(emitted, e) }); err != nil {
		t.Fatalf("waitForDeploymentReady should succeed immediately for ready deployment: %v", err)
	}
	if len(emitted) == 0 {
		t.Error("expected progress log to be emitted during waitForDeploymentReady")
	}
}

func TestExclusiveServiceSelectorsAcrossStrategies(t *testing.T) {
	ctx := t.Context()
	client := fake.NewSimpleClientset()
	d := NewK8sDeployerFromClient(client, 0, true)
	spec := DeploySpec{AppCode: "shop", Namespace: "test", WorkloadName: "shop", Image: "shop:v1", Strategy: StrategyRolling, Replicas: 1, Manifest: DefaultManifestConfig()}
	deploy := func() {
		t.Helper()
		if _, err := d.Deploy(ctx, spec, nil); err != nil {
			t.Fatal(err)
		}
	}
	primary := func() labels.Selector {
		t.Helper()
		svc, err := client.CoreV1().Services("test").Get(ctx, "shop", metav1.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if svc.Spec.Ports[0].TargetPort.IntVal != spec.Manifest.Port {
			t.Fatalf("stale target port %v", svc.Spec.Ports)
		}
		return labels.SelectorFromSet(svc.Spec.Selector)
	}
	pods := func(name string) labels.Set {
		t.Helper()
		dep, err := client.AppsV1().Deployments("test").Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return dep.Spec.Template.Labels
	}
	deploy()
	stable := pods("shop")
	if stable[labelTrack] != "stable" || !primary().Matches(stable) {
		t.Fatal("rolling service not stable")
	}
	spec.Strategy = StrategyBlueGreen
	spec.ActiveColor = "blue"
	spec.Manifest.Port = 9090
	deploy()
	green := pods("shop-green")
	if primary().Matches(stable) || !primary().Matches(green) {
		t.Fatal("blue-green still matches rolling pods")
	}
	spec.Strategy = StrategyCanary
	deploy()
	var canary labels.Set
	var preview labels.Selector
	for _, action := range client.Actions() {
		create, ok := action.(k8stesting.CreateAction)
		if !ok {
			continue
		}
		switch obj := create.GetObject().(type) {
		case *appsv1.Deployment:
			if obj.Name == "shop-canary" {
				canary = obj.Spec.Template.Labels
			}
		case *corev1.Service:
			if obj.Name == "shop-canary" {
				preview = labels.SelectorFromSet(obj.Spec.Selector)
			}
		}
	}
	main := primary()
	if canary[labelTrack] != "canary" || !main.Matches(stable) || main.Matches(canary) || main.Matches(green) || preview == nil || !preview.Matches(canary) || preview.Matches(stable) || preview.Matches(green) {
		t.Fatalf("bad selectors %v %v", main, preview)
	}
}

func TestFailedCanaryCleanup(t *testing.T) {
	client := fake.NewSimpleClientset()
	d := NewK8sDeployerFromClient(client, 30*time.Millisecond, false)
	m := DefaultManifestConfig()
	m.EnableIngress = true
	m.IngressHost = "shop.local"
	_, err := d.Deploy(t.Context(), DeploySpec{AppCode: "shop", Namespace: "test", Image: "shop:v1", Strategy: StrategyCanary, Manifest: m}, nil)
	if err == nil || !strings.Contains(err.Error(), "超时") {
		t.Fatalf("expected timeout, got %v", err)
	}
	if _, err := client.AppsV1().Deployments("test").Get(t.Context(), "shop-canary", metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatal(err)
	}
	if _, err := client.CoreV1().Services("test").Get(t.Context(), "shop-canary", metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatal(err)
	}
	if _, err := client.NetworkingV1().Ingresses("test").Get(t.Context(), "shop-canary", metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatal(err)
	}
}

func TestK8sDeployerRegistryPullSecretRotation(t *testing.T) {
	ctx := t.Context()
	client := fake.NewSimpleClientset()
	deployer := NewK8sDeployerFromClient(client, time.Second, true)
	spec := DeploySpec{AppCode: "api", Namespace: "target", Image: "ghcr.io/org/api:v1", Strategy: StrategyRolling, Replicas: 1,
		RegistryPullSecret: &RegistryPullSecret{Name: "kubedock-regcred-42", DockerConfig: []byte(`{"auths":{"ghcr.io":{"auth":"old"}}}`)},
	}
	if _, err := deployer.Deploy(ctx, spec, nil); err != nil {
		t.Fatal(err)
	}
	deployments := client.AppsV1().Deployments(spec.Namespace)
	workload, err := deployments.Get(ctx, "api", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	workload.Spec.Template.Spec.ImagePullSecrets = append(workload.Spec.Template.Spec.ImagePullSecrets, corev1.LocalObjectReference{Name: "custom"})
	if _, err = deployments.Update(ctx, workload, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	spec.RegistryPullSecret.DockerConfig = []byte(`{"auths":{"ghcr.io":{"auth":"rotated"}}}`)
	spec.IsRollback = true
	result, err := deployer.Deploy(ctx, spec, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.RenderedYAML, "imagePullSecrets:\n        - name: kubedock-regcred-42") {
		t.Fatal("missing registry Secret in rendered YAML")
	}
	secrets := client.CoreV1().Secrets(spec.Namespace)
	secret, err := secrets.Get(ctx, spec.RegistryPullSecret.Name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if secret.Type != corev1.SecretTypeDockerConfigJson || secret.Labels[labelManagedBy] != labelManagedByValue ||
		string(secret.Data[corev1.DockerConfigJsonKey]) != string(spec.RegistryPullSecret.DockerConfig) {
		t.Fatal("registry Secret did not rotate")
	}
	client.ClearActions()
	if _, err = deployer.Deploy(ctx, spec, nil); err != nil {
		t.Fatal(err)
	}
	for _, action := range client.Actions() {
		if action.Matches("update", "secrets") || action.Matches("create", "secrets") {
			t.Fatal("unchanged registry credentials should not be rewritten")
		}
	}
	workload, err = deployments.Get(ctx, "api", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	pull := workload.Spec.Template.Spec.ImagePullSecrets
	if len(pull) != 2 || pull[0].Name != spec.RegistryPullSecret.Name || pull[1].Name != "custom" {
		t.Fatalf("unexpected pull secrets: %v", pull)
	}
}
