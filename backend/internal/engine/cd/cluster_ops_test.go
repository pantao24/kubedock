package cd

import (
	"context"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes/fake"
)

func TestClusterOverviewNodesAndMutations(t *testing.T) {
	ctx := context.Background()
	replicas := int32(2)
	client := fake.NewSimpleClientset(
		&corev1.Node{
			ObjectMeta: metav1.ObjectMeta{
				Name:   "node-1",
				Labels: map[string]string{"node-role.kubernetes.io/control-plane": ""},
			},
			Status: corev1.NodeStatus{
				Conditions: []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}},
				Addresses:  []corev1.NodeAddress{{Type: corev1.NodeInternalIP, Address: "10.0.0.10"}},
				Capacity: corev1.ResourceList{
					corev1.ResourceCPU:    resource.MustParse("4"),
					corev1.ResourceMemory: resource.MustParse("8Gi"),
					corev1.ResourcePods:   resource.MustParse("110"),
				},
				Allocatable: corev1.ResourceList{
					corev1.ResourceCPU:    resource.MustParse("4"),
					corev1.ResourceMemory: resource.MustParse("8Gi"),
					corev1.ResourcePods:   resource.MustParse("110"),
				},
				NodeInfo: corev1.NodeSystemInfo{
					KubeletVersion:          "v1.36.5",
					OSImage:                 "Ubuntu 24.04",
					ContainerRuntimeVersion: "containerd://2.0",
					Architecture:            "arm64",
				},
			},
		},
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "dev"}},
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "kube-system"}},
		&appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "order-api",
				Namespace: "dev",
				Labels:    map[string]string{labelManagedBy: labelManagedByValue},
			},
			Spec: appsv1.DeploymentSpec{
				Replicas: &replicas,
				Template: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{{Name: "app", Image: "localhost:5001/order-api:v1"}},
					},
				},
			},
			Status: appsv1.DeploymentStatus{ReadyReplicas: 2, AvailableReplicas: 2},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "order-api-abc", Namespace: "dev"},
			Spec: corev1.PodSpec{
				NodeName: "node-1",
				Containers: []corev1.Container{{
					Name:  "app",
					Image: "localhost:5001/order-api:v1",
					Resources: corev1.ResourceRequirements{
						Requests: corev1.ResourceList{
							corev1.ResourceCPU:    resource.MustParse("500m"),
							corev1.ResourceMemory: resource.MustParse("512Mi"),
						},
						Limits: corev1.ResourceList{
							corev1.ResourceCPU:    resource.MustParse("1000m"),
							corev1.ResourceMemory: resource.MustParse("1Gi"),
						},
					},
				}},
			},
			Status: corev1.PodStatus{
				Phase: corev1.PodRunning,
				PodIP: "10.244.0.8",
				ContainerStatuses: []corev1.ContainerStatus{{
					Name:  "app",
					Ready: true,
				}},
			},
		},
		&corev1.Service{
			ObjectMeta: metav1.ObjectMeta{Name: "order-api", Namespace: "dev"},
			Spec: corev1.ServiceSpec{
				Type:      corev1.ServiceTypeClusterIP,
				ClusterIP: "10.96.0.10",
				Ports:     []corev1.ServicePort{{Port: 80, TargetPort: intstr.FromInt(8080), Protocol: corev1.ProtocolTCP}},
			},
		},
		&networkingv1.Ingress{
			ObjectMeta: metav1.ObjectMeta{Name: "order-api", Namespace: "dev"},
			Spec: networkingv1.IngressSpec{
				Rules: []networkingv1.IngressRule{{Host: "order-api.dev.local"}},
			},
		},
		&corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Name: "app-cfg", Namespace: "dev"},
			Data:       map[string]string{"LOG_LEVEL": "info"},
		},
		&corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Name: "app-secret", Namespace: "dev"},
			Type:       corev1.SecretTypeOpaque,
			Data:       map[string][]byte{"DB_PASSWORD": []byte("super-secret-value")},
		},
		&corev1.Event{
			ObjectMeta:     metav1.ObjectMeta{Name: "ev-1", Namespace: "dev"},
			Type:           corev1.EventTypeWarning,
			Reason:         "FailedScheduling",
			Message:        "0/1 nodes are available: 1 Insufficient cpu.",
			InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: "order-api-abc"},
			LastTimestamp:  metav1.NewTime(time.Now()),
		},
	)

	d := NewK8sDeployerFromClient(client, time.Minute, true)

	ov, nodes, err := d.GetClusterOverview(ctx)
	if err != nil {
		t.Fatalf("GetClusterOverview failed: %v", err)
	}
	if ov.NodeCount != 1 || ov.ReadyNodeCount != 1 || ov.NamespaceCount != 2 || ov.DeploymentCount != 1 || ov.PodRunning != 1 || ov.WarningEvents != 1 {
		t.Fatalf("unexpected overview: %+v", ov)
	}
	if ov.CPURequestedMillis != 500 || ov.CPUCapacityMillis != 4000 {
		t.Fatalf("unexpected cpu stats: req=%d cap=%d", ov.CPURequestedMillis, ov.CPUCapacityMillis)
	}
	if len(nodes) != 1 || nodes[0].InternalIP != "10.0.0.10" || nodes[0].PodCount != 1 {
		t.Fatalf("unexpected nodes: %+v", nodes)
	}

	// Cordon & uncordon node
	ni, err := d.SetNodeCordoned(ctx, "node-1", true)
	if err != nil || !ni.Unschedulable {
		t.Fatalf("expected node cordoned, got ni=%+v err=%v", ni, err)
	}

	// Namespaces list + create + invalid name rejection
	nss, err := d.ListNamespaces(ctx)
	if err != nil || len(nss) != 2 || nss[0].Name != "dev" {
		t.Fatalf("unexpected namespaces: %+v err=%v", nss, err)
	}
	if _, err := d.CreateNamespace(ctx, "INVALID_NS", nil); err == nil {
		t.Fatal("expected invalid namespace error")
	}
	createdNS, err := d.CreateNamespace(ctx, "perf-lab", nil)
	if err != nil || createdNS.Name != "perf-lab" {
		t.Fatalf("CreateNamespace failed: %+v err=%v", createdNS, err)
	}

	// Workloads, scale, restart, YAML, delete pod
	deps, pods, err := d.ListClusterWorkloads(ctx, "dev")
	if err != nil || len(deps) != 1 || len(pods) != 1 || !deps[0].ManagedByKubeDock || !pods[0].Ready {
		t.Fatalf("unexpected workloads: deps=%+v pods=%+v err=%v", deps, pods, err)
	}
	scaled, err := d.ScaleDeployment(ctx, "dev", "order-api", 4)
	if err != nil || scaled.DesiredReplicas != 4 {
		t.Fatalf("ScaleDeployment failed: %+v err=%v", scaled, err)
	}
	if err := d.RestartDeployment(ctx, "dev", "order-api"); err != nil {
		t.Fatalf("RestartDeployment failed: %v", err)
	}
	depYAML, err := d.GetDeploymentYAML(ctx, "dev", "order-api")
	if err != nil || !strings.Contains(depYAML, "kubedock.io/restartedAt") {
		t.Fatalf("unexpected deployment yaml: %s err=%v", depYAML, err)
	}
	podYAML, err := d.GetClusterPodYAML(ctx, "dev", "order-api-abc")
	if err != nil || !strings.Contains(podYAML, "order-api-abc") {
		t.Fatalf("unexpected pod yaml: %s err=%v", podYAML, err)
	}

	// Network & Config (Secret value must NEVER be exposed)
	netCfg, err := d.ListClusterNetworkAndConfig(ctx, "dev")
	if err != nil || len(netCfg.Services) != 1 || len(netCfg.Ingresses) != 1 || len(netCfg.ConfigMaps) != 1 || len(netCfg.Secrets) != 1 {
		t.Fatalf("unexpected network config: %+v err=%v", netCfg, err)
	}
	if len(netCfg.Secrets[0].DataKeys) != 1 || netCfg.Secrets[0].DataKeys[0] != "DB_PASSWORD" {
		t.Fatalf("unexpected secret metadata: %+v", netCfg.Secrets[0])
	}

	// Events with plain-Chinese translation
	evs, err := d.ListClusterEvents(ctx, "dev", 20)
	if err != nil || len(evs) != 1 || !strings.Contains(evs[0].Diagnosis, "CPU") {
		t.Fatalf("unexpected events: %+v err=%v", evs, err)
	}

	// Delete pod
	if err := d.DeletePod(ctx, "dev", "order-api-abc"); err != nil {
		t.Fatalf("DeletePod failed: %v", err)
	}
}
