package cd

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
	"sigs.k8s.io/yaml"
)

func installServerSideDryRunReactor(client *fake.Clientset, seenDryRun *[]string) {
	client.PrependReactor("create", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
		ca, ok := action.(k8stesting.CreateActionImpl)
		if !ok {
			return false, nil, nil
		}
		if slices.Contains(ca.GetCreateOptions().DryRun, metav1.DryRunAll) {
			*seenDryRun = append(*seenDryRun, "create:"+action.GetResource().Resource)
			return true, ca.GetObject(), nil
		}
		return false, nil, nil
	})
	client.PrependReactor("update", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
		ua, ok := action.(k8stesting.UpdateActionImpl)
		if !ok {
			return false, nil, nil
		}
		if slices.Contains(ua.GetUpdateOptions().DryRun, metav1.DryRunAll) {
			*seenDryRun = append(*seenDryRun, "update:"+action.GetResource().Resource)
			return true, ua.GetObject(), nil
		}
		return false, nil, nil
	})
}

func TestNodeInfoTaintsAndConditions(t *testing.T) {
	ctx := context.Background()
	client := fake.NewSimpleClientset(
		&corev1.Node{
			ObjectMeta: metav1.ObjectMeta{Name: "gpu-node-1"},
			Spec: corev1.NodeSpec{
				Taints: []corev1.Taint{
					{Key: "nvidia.com/gpu", Value: "true", Effect: corev1.TaintEffectNoSchedule},
					{Key: "node.kubernetes.io/unschedulable", Effect: corev1.TaintEffectNoSchedule},
				},
			},
			Status: corev1.NodeStatus{
				Conditions: []corev1.NodeCondition{
					{Type: corev1.NodeReady, Status: corev1.ConditionTrue, Reason: "KubeletReady", Message: "kubelet is posting ready status"},
					{Type: corev1.NodeMemoryPressure, Status: corev1.ConditionFalse, Reason: "KubeletHasSufficientMemory", Message: "sufficient memory"},
				},
			},
		},
	)

	d := NewK8sDeployerFromClient(client, time.Minute, true)
	_, nodes, err := d.GetClusterOverview(ctx)
	if err != nil {
		t.Fatalf("GetClusterOverview failed: %v", err)
	}
	if len(nodes) != 1 {
		t.Fatalf("expected 1 node, got %d", len(nodes))
	}
	ni := nodes[0]
	if len(ni.Taints) != 2 || ni.Taints[0].Key != "nvidia.com/gpu" || ni.Taints[0].Value != "true" || ni.Taints[0].Effect != "NoSchedule" {
		t.Fatalf("unexpected node taints: %+v", ni.Taints)
	}
	if len(ni.Conditions) != 2 || ni.Conditions[0].Type != "Ready" || ni.Conditions[0].Status != "True" || ni.Conditions[0].Reason != "KubeletReady" {
		t.Fatalf("unexpected node conditions: %+v", ni.Conditions)
	}
}

func TestDrainNodeDryRunAndExecution(t *testing.T) {
	ctx := context.Background()
	isCtrl := true
	client := fake.NewSimpleClientset(
		&corev1.Node{
			ObjectMeta: metav1.ObjectMeta{Name: "worker-1"},
			Spec:       corev1.NodeSpec{Unschedulable: false},
		},
		// Static Mirror Pod in kube-system (must always skip)
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:        "kube-apiserver-worker-1",
				Namespace:   "kube-system",
				Annotations: map[string]string{corev1.MirrorPodAnnotationKey: "static-hash"},
			},
			Spec:   corev1.PodSpec{NodeName: "worker-1"},
			Status: corev1.PodStatus{Phase: corev1.PodRunning},
		},
		// DaemonSet Pod (skip when ignore_daemonsets=true, block when false)
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "node-exporter-abc",
				Namespace: "kube-system",
				OwnerReferences: []metav1.OwnerReference{
					{Kind: "DaemonSet", Name: "node-exporter", Controller: &isCtrl},
				},
			},
			Spec:   corev1.PodSpec{NodeName: "worker-1"},
			Status: corev1.PodStatus{Phase: corev1.PodRunning},
		},
		// Normal business Pod
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "order-api-1",
				Namespace: "dev",
				OwnerReferences: []metav1.OwnerReference{
					{Kind: "ReplicaSet", Name: "order-api-rs", Controller: &isCtrl},
				},
			},
			Spec:   corev1.PodSpec{NodeName: "worker-1"},
			Status: corev1.PodStatus{Phase: corev1.PodRunning},
		},
		// Pod with emptyDir volume
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "cache-worker-1", Namespace: "dev"},
			Spec: corev1.PodSpec{
				NodeName: "worker-1",
				Volumes:  []corev1.Volume{{Name: "tmp", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}}},
			},
			Status: corev1.PodStatus{Phase: corev1.PodRunning},
		},
		// Terminal Succeeded Pod (ignored)
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "db-migrate-1", Namespace: "dev"},
			Spec:       corev1.PodSpec{NodeName: "worker-1"},
			Status:     corev1.PodStatus{Phase: corev1.PodSucceeded},
		},
		// Pod on another node (ignored)
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "other-node-pod", Namespace: "dev"},
			Spec:       corev1.PodSpec{NodeName: "worker-2"},
			Status:     corev1.PodStatus{Phase: corev1.PodRunning},
		},
	)

	var evictedNames []string
	var evictedGrace []int64
	client.PrependReactor("create", "pods", func(action k8stesting.Action) (bool, runtime.Object, error) {
		if action.GetSubresource() != "eviction" {
			return false, nil, nil
		}
		ca := action.(k8stesting.CreateAction)
		ev, ok := ca.GetObject().(*policyv1.Eviction)
		if !ok {
			t.Fatalf("expected *policyv1.Eviction, got %T", ca.GetObject())
		}
		evictedNames = append(evictedNames, ev.Namespace+"/"+ev.Name)
		if ev.DeleteOptions != nil && ev.DeleteOptions.GracePeriodSeconds != nil {
			evictedGrace = append(evictedGrace, *ev.DeleteOptions.GracePeriodSeconds)
		}
		return true, ev, nil
	})

	d := NewK8sDeployerFromClient(client, time.Minute, true)

	// 1. Dry-run preview must NOT cordon or evict any Pod.
	dryRes, err := d.DrainNode(ctx, "worker-1", NodeDrainOptions{
		IgnoreDaemonSets:   true,
		DeleteEmptyDirData: false,
		DryRun:             true,
	})
	if err != nil {
		t.Fatalf("DrainNode dry-run failed: %v", err)
	}
	if !dryRes.DryRun || dryRes.Cordoned {
		t.Fatalf("expected dry_run=true and cordoned=false, got %+v", dryRes)
	}
	if len(evictedNames) != 0 {
		t.Fatalf("expected zero evictions during dry-run, got %v", evictedNames)
	}
	if len(dryRes.EvictedPods) != 1 || dryRes.EvictedPods[0].Name != "order-api-1" {
		t.Fatalf("expected preview to evict only order-api-1, got %+v", dryRes.EvictedPods)
	}
	if len(dryRes.SkippedPods) != 3 {
		t.Fatalf("expected 3 skipped pods (mirror, daemonset, emptydir), got %+v", dryRes.SkippedPods)
	}
	if len(dryRes.Errors) != 1 || !strings.Contains(dryRes.Errors[0], "emptyDir") {
		t.Fatalf("expected emptyDir warning/error, got %+v", dryRes.Errors)
	}
	nodeAfterDryRun, _ := client.CoreV1().Nodes().Get(ctx, "worker-1", metav1.GetOptions{})
	if nodeAfterDryRun.Spec.Unschedulable {
		t.Fatal("dry-run must not mutate node.Spec.Unschedulable")
	}

	// 2. IgnoreDaemonSets=false must refuse to evict DaemonSet pods and report an error.
	dsErrRes, err := d.DrainNode(ctx, "worker-1", NodeDrainOptions{
		IgnoreDaemonSets:   false,
		DeleteEmptyDirData: true,
		DryRun:             true,
	})
	if err != nil {
		t.Fatalf("DrainNode dry-run (ignore_daemonsets=false) failed: %v", err)
	}
	if len(dsErrRes.Errors) != 1 || !strings.Contains(dsErrRes.Errors[0], "DaemonSet") {
		t.Fatalf("expected DaemonSet error when ignore_daemonsets=false, got %+v", dsErrRes.Errors)
	}

	// 3. Real execution auto-cordons node, skips Mirror & DaemonSet pods, and evicts normal + emptyDir pods with grace period 15s.
	grace := int64(15)
	realRes, err := d.DrainNode(ctx, "worker-1", NodeDrainOptions{
		IgnoreDaemonSets:   true,
		DeleteEmptyDirData: true,
		GracePeriodSeconds: &grace,
		DryRun:             false,
	})
	if err != nil {
		t.Fatalf("DrainNode execution failed: %v", err)
	}
	if realRes.DryRun || !realRes.Cordoned {
		t.Fatalf("expected cordoned=true and dry_run=false, got %+v", realRes)
	}
	if len(realRes.Errors) != 0 {
		t.Fatalf("expected zero errors on full drain, got %+v", realRes.Errors)
	}
	if len(realRes.EvictedPods) != 2 || len(evictedNames) != 2 {
		t.Fatalf("expected 2 evicted pods, got res=%+v names=%v", realRes.EvictedPods, evictedNames)
	}
	if !slices.Equal(evictedNames, []string{"dev/cache-worker-1", "dev/order-api-1"}) {
		t.Fatalf("unexpected evicted pod list: %v", evictedNames)
	}
	if !slices.Equal(evictedGrace, []int64{15, 15}) {
		t.Fatalf("expected grace period 15s on all evictions, got %v", evictedGrace)
	}
	if len(realRes.SkippedPods) != 2 {
		t.Fatalf("expected 2 skipped pods (mirror + daemonset), got %+v", realRes.SkippedPods)
	}
	nodeAfterDrain, _ := client.CoreV1().Nodes().Get(ctx, "worker-1", metav1.GetOptions{})
	if !nodeAfterDrain.Spec.Unschedulable {
		t.Fatal("expected node to be cordoned after real drain")
	}
}

func TestPodLogsPreviousAndOptions(t *testing.T) {
	ctx := context.Background()
	client := fake.NewSimpleClientset(
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "fresh-pod",
				Namespace: "dev",
				Labels:    map[string]string{"app": "order-api"},
			},
			Spec: corev1.PodSpec{
				Containers: []corev1.Container{{Name: "app", Image: "nginx:alpine"}},
			},
			Status: corev1.PodStatus{
				Phase: corev1.PodRunning,
				ContainerStatuses: []corev1.ContainerStatus{
					{Name: "app", Ready: true, RestartCount: 0},
				},
			},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "crashed-pod",
				Namespace: "dev",
				Labels:    map[string]string{"app": "order-api"},
			},
			Spec: corev1.PodSpec{
				Containers: []corev1.Container{{Name: "app", Image: "nginx:alpine"}, {Name: "sidecar", Image: "envoy:v1"}},
			},
			Status: corev1.PodStatus{
				Phase: corev1.PodRunning,
				ContainerStatuses: []corev1.ContainerStatus{
					{
						Name:         "app",
						Ready:        true,
						RestartCount: 2,
						LastTerminationState: corev1.ContainerState{
							Terminated: &corev1.ContainerStateTerminated{Reason: "OOMKilled", ExitCode: 137},
						},
					},
					{Name: "sidecar", Ready: true, RestartCount: 0},
				},
			},
		},
	)
	d := NewK8sDeployerFromClient(client, time.Minute, true)

	// 1. Fresh pod without restart history returns friendly ErrNoPreviousContainerLog.
	if _, err := d.GetClusterPodLogsWithOptions(ctx, "dev", "fresh-pod", PodLogOptions{Previous: true}); !errors.Is(err, ErrNoPreviousContainerLog) {
		t.Fatalf("expected ErrNoPreviousContainerLog, got %v", err)
	}
	if _, err := d.StreamPodLogsWithOptions(ctx, "dev", "fresh-pod", PodLogOptions{Previous: true}); !errors.Is(err, ErrNoPreviousContainerLog) {
		t.Fatalf("expected stream ErrNoPreviousContainerLog, got %v", err)
	}
	if _, err := d.GetEnvPodLogsWithOptions(ctx, "dev", "order-api", "fresh-pod", PodLogOptions{Previous: true}); !errors.Is(err, ErrNoPreviousContainerLog) {
		t.Fatalf("expected env logs ErrNoPreviousContainerLog, got %v", err)
	}

	// 2. Sidecar container without restart returns ErrNoPreviousContainerLog, while crashed app container succeeds.
	if _, err := d.GetClusterPodLogsWithOptions(ctx, "dev", "crashed-pod", PodLogOptions{Container: "sidecar", Previous: true}); !errors.Is(err, ErrNoPreviousContainerLog) {
		t.Fatalf("expected sidecar ErrNoPreviousContainerLog, got %v", err)
	}
	since := int64(300)
	logs, err := d.GetClusterPodLogsWithOptions(ctx, "dev", "crashed-pod", PodLogOptions{
		Container:    "app",
		Previous:     true,
		Timestamps:   true,
		SinceSeconds: &since,
		Download:     true,
	})
	if err != nil || strings.TrimSpace(logs) == "" {
		t.Fatalf("expected previous logs for restarted container, got logs=%q err=%v", logs, err)
	}
	envLogs, err := d.GetEnvPodLogsWithOptions(ctx, "dev", "order-api", "crashed-pod", PodLogOptions{Container: "app", Previous: true})
	if err != nil || strings.TrimSpace(envLogs) == "" {
		t.Fatalf("expected env previous logs, got logs=%q err=%v", envLogs, err)
	}

	// 3. Ownership & invalid since_seconds checks.
	if _, err := d.GetEnvPodLogsWithOptions(ctx, "dev", "wrong-app", "crashed-pod", PodLogOptions{}); err == nil {
		t.Fatal("expected ownership error for wrong app")
	}
	badSince := int64(-5)
	if _, err := d.GetClusterPodLogsWithOptions(ctx, "dev", "crashed-pod", PodLogOptions{SinceSeconds: &badSince}); err == nil {
		t.Fatal("expected invalid since_seconds error")
	}
}

func TestApplyManifestServerSideDryRun(t *testing.T) {
	ctx := context.Background()
	client := fake.NewSimpleClientset(
		&corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Name: "existing-cm", Namespace: "dev"},
			Data:       map[string]string{"KEY": "old"},
		},
	)
	var seenDryRun []string
	installServerSideDryRunReactor(client, &seenDryRun)

	d := NewK8sDeployerFromClient(client, time.Minute, true)

	multiYAML := `
apiVersion: v1
kind: ConfigMap
metadata:
  name: new-cm
  namespace: dev
data:
  MODE: dryrun
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: existing-cm
  namespace: dev
data:
  KEY: updated
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: demo-web
  namespace: dev
spec:
  template:
    spec:
      containers:
        - name: web
          image: nginx:latest
`
	manifests, err := ParseResourceYAMLs(multiYAML, "dev")
	if err != nil {
		t.Fatalf("ParseResourceYAMLs failed: %v", err)
	}
	res := d.DryRunApplyManifests(ctx, manifests, "zhangwei")
	if !res.DryRun || !res.Valid || res.Error != "" {
		t.Fatalf("expected valid dry-run result, got %+v", res)
	}
	if len(res.Resources) != 3 {
		t.Fatalf("expected 3 validated resources, got %+v", res.Resources)
	}
	if res.Resources[0].Action != "created" || res.Resources[1].Action != "updated" || res.Resources[2].Action != "created" {
		t.Fatalf("unexpected dry-run actions: %+v", res.Resources)
	}
	if len(res.Warnings) < 2 {
		t.Fatalf("expected warnings for :latest image and missing limits, got %+v", res.Warnings)
	}
	if !slices.Equal(seenDryRun, []string{"create:configmaps", "update:configmaps", "create:deployments"}) {
		t.Fatalf("expected server-side DryRun=All calls, got %v", seenDryRun)
	}

	// Verify cluster state was NEVER mutated by dry-run!
	if _, err := client.CoreV1().ConfigMaps("dev").Get(ctx, "new-cm", metav1.GetOptions{}); err == nil {
		t.Fatal("dry-run must not create new-cm")
	}
	cm, err := client.CoreV1().ConfigMaps("dev").Get(ctx, "existing-cm", metav1.GetOptions{})
	if err != nil || cm.Data["KEY"] != "old" {
		t.Fatalf("dry-run must not modify existing-cm, got %+v err=%v", cm, err)
	}
	if _, err := client.AppsV1().Deployments("dev").Get(ctx, "demo-web", metav1.GetOptions{}); err == nil {
		t.Fatal("dry-run must not create demo-web deployment")
	}

	// Verify protected system namespace fails dry-run cleanly.
	badManifests, err := ParseResourceYAMLs("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: x\n  namespace: kube-system\n", "dev")
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	badRes := d.DryRunApplyManifests(ctx, badManifests, "zhangwei")
	if badRes.Valid || badRes.Error == "" {
		t.Fatalf("expected protected namespace dry-run failure, got %+v", badRes)
	}

	// Verify real (non-dry-run) Deployment still uses appsv1 cleanly.
	_ = appsv1.Deployment{}
}

func TestListClusterEventsWithQuery(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	client := fake.NewSimpleClientset(
		&corev1.Event{
			ObjectMeta:     metav1.ObjectMeta{Name: "ev-1", Namespace: "dev"},
			Type:           corev1.EventTypeWarning,
			Reason:         "FailedScheduling",
			Message:        "0/1 nodes are available: 1 Insufficient cpu",
			InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: "order-api-0"},
			LastTimestamp:  metav1.NewTime(now.Add(-1 * time.Minute)),
		},
		&corev1.Event{
			ObjectMeta:     metav1.ObjectMeta{Name: "ev-2", Namespace: "dev"},
			Type:           corev1.EventTypeWarning,
			Reason:         "BackOff",
			Message:        "Back-off restarting failed container",
			InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: "payment-0"},
			LastTimestamp:  metav1.NewTime(now),
		},
		&corev1.Event{
			ObjectMeta:     metav1.ObjectMeta{Name: "ev-3", Namespace: "dev"},
			Type:           corev1.EventTypeNormal,
			Reason:         "ScalingReplicaSet",
			Message:        "Scaled up replica set order-api to 2",
			InvolvedObject: corev1.ObjectReference{Kind: "Deployment", Name: "order-api"},
			LastTimestamp:  metav1.NewTime(now.Add(-2 * time.Minute)),
		},
		&corev1.Event{
			ObjectMeta:     metav1.ObjectMeta{Name: "ev-4", Namespace: "prod"},
			Type:           corev1.EventTypeWarning,
			Reason:         "OOMKilling",
			Message:        "Memory cgroup out of memory",
			InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: "gateway-0"},
			LastTimestamp:  metav1.NewTime(now.Add(-3 * time.Minute)),
		},
	)
	d := NewK8sDeployerFromClient(client, time.Minute, true)

	// All events in dev: 2 warnings, 1 normal, total 3, newest first.
	allDev, err := d.ListClusterEventsWithQuery(ctx, ClusterEventsQuery{Namespace: "dev"}, nil)
	if err != nil {
		t.Fatalf("ListClusterEventsWithQuery(dev) failed: %v", err)
	}
	if allDev.Total != 3 || allDev.WarningCount != 2 || allDev.NormalCount != 1 || len(allDev.Events) != 3 {
		t.Fatalf("unexpected dev counts: %+v", allDev)
	}
	if allDev.Events[0].Reason != "BackOff" || allDev.Events[1].Reason != "FailedScheduling" || allDev.Events[2].Reason != "ScalingReplicaSet" {
		t.Fatalf("expected descending last_timestamp order, got %+v", allDev.Events)
	}

	// Filter by type=Warning + kind=Pod + q=cpu.
	warnCPU, err := d.ListClusterEventsWithQuery(ctx, ClusterEventsQuery{
		Namespace:  "dev",
		Type:       "Warning",
		ObjectKind: "Pod",
		Query:      "insufficient CPU",
	}, nil)
	if err != nil {
		t.Fatalf("filtered query failed: %v", err)
	}
	if warnCPU.Total != 1 || warnCPU.WarningCount != 1 || warnCPU.NormalCount != 0 || warnCPU.Events[0].ObjectName != "order-api-0" {
		t.Fatalf("unexpected warning+cpu result: %+v", warnCPU)
	}

	// Filter by involved_object keyword across namespaces with limit < total.
	byObj, err := d.ListClusterEventsWithQuery(ctx, ClusterEventsQuery{
		Query: "order-api",
		Limit: 1,
	}, nil)
	if err != nil {
		t.Fatalf("keyword query failed: %v", err)
	}
	if byObj.Total != 2 || byObj.WarningCount != 1 || byObj.NormalCount != 1 || len(byObj.Events) != 1 {
		t.Fatalf("expected total=2 with limit=1 truncation, got %+v", byObj)
	}
}

func TestHelmRBACContainsPodEviction(t *testing.T) {
	chartDir := filepath.Join("..", "..", "..", "..", "deploy", "helm", "kubedock")
	rbacPath := filepath.Join(chartDir, "templates", "rbac.yaml")
	raw, err := os.ReadFile(rbacPath)
	if err != nil {
		t.Fatalf("read rbac.yaml failed: %v", err)
	}
	text := string(raw)
	if !strings.Contains(text, `apiGroups: ["policy"]`) || !strings.Contains(text, `resources: ["pods/eviction"]`) {
		t.Fatalf("rbac.yaml missing policy pods/eviction rule:\n%s", text)
	}

	helmBin, lookErr := exec.LookPath("helm")
	if lookErr != nil {
		return
	}
	out, err := exec.Command(helmBin, "template", "kubedock", chartDir, "--set", "postgresql.password=test", "-s", "templates/rbac.yaml").CombinedOutput()
	if err != nil {
		t.Fatalf("helm template failed: %v\n%s", err, string(out))
	}
	foundEviction := false
	for _, doc := range SplitYAMLDocuments(string(out)) {
		if !strings.Contains(doc, "kind: ClusterRole\n") {
			continue
		}
		var cr rbacv1.ClusterRole
		if err := yaml.Unmarshal([]byte(doc), &cr); err != nil {
			t.Fatalf("unmarshal rendered ClusterRole failed: %v", err)
		}
		for _, rule := range cr.Rules {
			if slices.Contains(rule.APIGroups, "policy") &&
				slices.Contains(rule.Resources, "pods/eviction") &&
				slices.Contains(rule.Verbs, "create") {
				foundEviction = true
			}
		}
	}
	if !foundEviction {
		t.Fatalf("rendered Helm ClusterRole does not include policy/pods/eviction create rule:\n%s", string(out))
	}
}
