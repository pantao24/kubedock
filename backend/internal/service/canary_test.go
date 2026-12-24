package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kubedock/kubedock/internal/engine/cd"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

const testCanaryApp = "order-api"

func setupCanary(t *testing.T, envCode string, ingress bool) (*KubeDockService, *fake.Clientset, *EnvState) {
	t.Helper()
	s := newTestService()
	env := findEnv(s.apps[testCanaryApp], envCode)
	env.Cluster, env.CurrentImage, env.Replicas = localCluster, "shop:v1", 10
	env.Manifest.EnableIngress, env.Manifest.IngressHost, env.Manifest.CanaryWeight = ingress, "shop.local", 10
	client := fake.NewSimpleClientset()
	if ingress {
		_, err := client.NetworkingV1().IngressClasses().Create(t.Context(), &networkingv1.IngressClass{
			ObjectMeta: metav1.ObjectMeta{Name: "nginx"},
			Spec:       networkingv1.IngressClassSpec{Controller: "k8s.io/ingress-nginx"},
		}, metav1.CreateOptions{})
		if err != nil {
			t.Fatal(err)
		}
	}
	d := cd.NewK8sDeployerFromClient(client, time.Second, true)
	s.AttachK8sDeployer(d, "fake", 1)
	_, err := d.Deploy(t.Context(), cd.DeploySpec{AppCode: testCanaryApp, Namespace: env.Namespace,
		Image: env.CurrentImage, Strategy: cd.StrategyRolling, Replicas: env.Replicas, Manifest: env.Manifest}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s, client, env
}

func assertStableImage(t *testing.T, client *fake.Clientset, ns, image string) {
	t.Helper()
	dep, err := client.AppsV1().Deployments(ns).Get(t.Context(), testCanaryApp, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := dep.Spec.Template.Spec.Containers[0].Image; got != image {
		t.Fatalf("stable image %s, want %s", got, image)
	}
}

func assertCanaryGone(t *testing.T, client *fake.Clientset, ns string) {
	t.Helper()
	name := testCanaryApp + "-canary"
	if _, err := client.AppsV1().Deployments(ns).Get(t.Context(), name, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("canary deployment: %v", err)
	}
	if _, err := client.CoreV1().Services(ns).Get(t.Context(), name, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("canary service: %v", err)
	}
	if _, err := client.NetworkingV1().Ingresses(ns).Get(t.Context(), name, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("canary ingress: %v", err)
	}
}

func TestCanaryPausesAndPromotes(t *testing.T) {
	for _, tc := range []struct {
		name          string
		ingress, full bool
	}{
		{"ingress staged", true, false}, {"replicas staged", false, false}, {"direct full", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, client, env := setupCanary(t, "dev", tc.ingress)
			started, err := s.DeployLiveToK8s(t.Context(), testCanaryApp, "dev", "shop:v2", "zhangwei", cd.StrategyCanary)
			if err != nil {
				t.Fatal(err)
			}
			r := started.Release
			if r.CanaryState != canaryWaiting || r.Status != canaryWaiting || r.CanaryWeight != 10 || r.StableImage != "shop:v1" || env.CurrentImage != "shop:v1" {
				t.Fatalf("unexpected release %+v", r)
			}
			assertStableImage(t, client, env.Namespace, "shop:v1")
			if _, err := s.DeployLiveToK8s(t.Context(), testCanaryApp, "dev", "shop:v3", "zhangwei", cd.StrategyRolling); err == nil {
				t.Fatal("parallel deployment accepted")
			}
			if !tc.full {
				for _, target := range []int{30, 50} {
					req := CanaryControl{}
					if target == 50 {
						req.TargetWeight = target
					}
					next, err := s.ControlCanary(r.ID, "zhangwei", false, req)
					if err != nil {
						t.Fatal(err)
					}
					if next.CanaryState != canaryWaiting || next.CanaryWeight != target {
						t.Fatalf("unexpected state %+v", next)
					}
					if tc.ingress {
						ing, err := client.NetworkingV1().Ingresses(env.Namespace).Get(t.Context(), testCanaryApp+"-canary", metav1.GetOptions{})
						if err != nil || ing.Annotations["nginx.ingress.kubernetes.io/canary-weight"] != fmt.Sprint(target) {
							t.Fatalf("weight %d: %v", target, err)
						}
					} else {
						dep, err := client.AppsV1().Deployments(env.Namespace).Get(t.Context(), testCanaryApp+"-canary", metav1.GetOptions{})
						want := map[int]int32{30: 4, 50: 10}[target]
						if err != nil || *dep.Spec.Replicas != want || next.CanaryMode != "replica_ratio" {
							t.Fatalf("expected %d replicas: %v", want, err)
						}
					}
					assertStableImage(t, client, env.Namespace, "shop:v1")
				}
			}
			next, err := s.ControlCanary(r.ID, "zhangwei", false, CanaryControl{Full: tc.full})
			if err != nil {
				t.Fatal(err)
			}
			if next.CanaryState != "succeeded" || next.CanaryWeight != 100 || env.CurrentReleaseID != r.ID || env.CurrentImage != "shop:v2" {
				t.Fatalf("unexpected completion %+v", next)
			}
			assertStableImage(t, client, env.Namespace, "shop:v2")
			assertCanaryGone(t, client, env.Namespace)
		})
	}
}

func TestCanaryFreezeAbortAndRestore(t *testing.T) {
	s, client, env := setupCanary(t, "prod", true)
	store := &snapshotStore{writes: make(chan []byte, 16), resume: make(chan struct{})}
	close(store.resume)
	var err error
	store.raw, err = s.marshalStateLocked()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AttachStore(t.Context(), store, "masked"); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	id := s.nextRelID
	s.nextRelID++
	prod := findEnv(s.apps[testCanaryApp], "prod")
	unlock := s.claimLocked(s.envKeysLocked(testCanaryApp + ":prod"))
	spec := cd.DeploySpec{ReleaseID: id, AppCode: testCanaryApp, WorkloadName: testCanaryApp, Environment: "prod", ClusterName: prod.Cluster, Namespace: prod.Namespace, Image: "shop:v2", PreviousImage: prod.CurrentImage, Strategy: cd.StrategyCanary, Manifest: prod.Manifest, Replicas: prod.Replicas}
	deployer := s.k8sDeployer
	s.mu.Unlock()
	if err := s.startCanary(t.Context(), deployer, spec, "k8s_live", nil, unlock, func(cd.LogEntry) {}); err != nil {
		t.Fatal(err)
	}
	<-store.writes        // canary_deploying
	raw := <-store.writes // waiting_promote
	restored := newTestService()
	restoreStore := &snapshotStore{raw: raw, writes: make(chan []byte, 16), resume: store.resume}
	if err := restored.AttachStore(t.Context(), restoreStore, "masked"); err != nil {
		t.Fatal(err)
	}
	restored.AttachK8sDeployer(cd.NewK8sDeployerFromClient(client, time.Second, true), "fake", 1)
	restoredRelease, err := restored.GetRelease(id)
	if err != nil || restoredRelease.CanaryState != canaryWaiting || restoredRelease.CanaryWeight != 10 {
		t.Fatalf("failed to restore: %+v %v", restoredRelease, err)
	}
	if _, err := restored.ControlCanary(id, "auditor", true, CanaryControl{}); !errors.Is(err, ErrCanaryPermission) {
		t.Fatalf("unexpected authorization: %v", err)
	}
	if _, err := restored.SetFreezeWindow("zhangwei", true, "hold"); err != nil {
		t.Fatal(err)
	}
	if _, err := restored.ControlCanary(id, "zhangwei", false, CanaryControl{}); !errors.Is(err, ErrCanaryConflict) || !strings.Contains(err.Error(), "封网") {
		t.Fatalf("unexpected promote result: %v", err)
	}
	rec, err := restored.ControlCanary(id, "zhangwei", true, CanaryControl{Reason: "观察异常"})
	if err != nil || rec.CanaryState != "rolled_back" || rec.CanaryWeight != 0 || !strings.Contains(rec.DiagnosticSummary, "观察异常") {
		t.Fatalf("unexpected abort: %+v %v", rec, err)
	}
	restored.mu.RLock()
	last := restored.auditLogs[len(restored.auditLogs)-1]
	restored.mu.RUnlock()
	if last.Action != "canary_abort" || last.Status != "allowed" {
		t.Fatalf("missing audit: %+v", last)
	}
	assertStableImage(t, client, env.Namespace, "shop:v1")
	assertCanaryGone(t, client, env.Namespace)
}

func TestCanaryAutomaticRollback(t *testing.T) {
	t.Run("deploy timeout", func(t *testing.T) {
		s, client, env := setupCanary(t, "dev", true)
		s.AttachK8sDeployer(cd.NewK8sDeployerFromClient(client, 30*time.Millisecond, false), "fake", 1)
		if _, err := s.DeployLiveToK8s(t.Context(), testCanaryApp, "dev", "shop:v2", "zhangwei", cd.StrategyCanary); err == nil {
			t.Fatal("expected readiness timeout")
		}
		for _, r := range s.ListReleases(testCanaryApp) {
			if r.Image == "shop:v2" {
				if r.CanaryState != "rolled_back" || !strings.Contains(r.DiagnosticSummary, "超时") {
					t.Fatalf("unexpected release %+v", r)
				}
				assertStableImage(t, client, env.Namespace, "shop:v1")
				assertCanaryGone(t, client, env.Namespace)
				return
			}
		}
		t.Fatal("failed release is missing")
	})
	t.Run("crash during observation", func(t *testing.T) {
		s, client, env := setupCanary(t, "dev", true)
		result, err := s.DeployLiveToK8s(t.Context(), testCanaryApp, "dev", "shop:v2", "zhangwei", cd.StrategyCanary)
		if err != nil {
			t.Fatal(err)
		}
		pod := &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "shop-canary-crash", Labels: map[string]string{"app": testCanaryApp, "kubedock.io/track": "canary"}},
			Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{Name: "app", RestartCount: 2,
				State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}},
			}}},
		}
		if _, err := client.CoreV1().Pods(env.Namespace).Create(t.Context(), pod, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
		health := make(map[int64]canaryHealth)
		for _, expected := range []string{canaryWaiting, "rolled_back"} {
			if err := s.observeCanary(context.Background(), result.Release.ID, health); err != nil {
				t.Fatal(err)
			}
			rel, err := s.GetRelease(result.Release.ID)
			if err != nil || rel.CanaryState != expected {
				t.Fatalf("expected %s: %+v %v", expected, rel, err)
			}
			if expected == "rolled_back" && (!strings.Contains(rel.DiagnosticSummary, "反复崩溃重启") || rel.CanaryLogs == "") {
				t.Fatalf("missing diagnostics: %+v", rel)
			}
		}
		assertStableImage(t, client, env.Namespace, "shop:v1")
		assertCanaryGone(t, client, env.Namespace)
	})
}

func TestCanaryAbortInterruptsDeployment(t *testing.T) {
	s, client, env := setupCanary(t, "dev", true)
	s.AttachK8sDeployer(cd.NewK8sDeployerFromClient(client, 10*time.Second, false), "fake", 1)
	ns := env.Namespace
	completed := make(chan error, 1)
	go func() {
		_, err := s.DeployLiveToK8s(t.Context(), testCanaryApp, "dev", "shop:v2", "zhangwei", cd.StrategyCanary)
		completed <- err
	}()
	deadline := time.After(3 * time.Second)
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-deadline:
			t.Fatal("waiting for canary to start")
		case <-ticker.C:
			if _, err := client.AppsV1().Deployments(ns).Get(t.Context(), testCanaryApp+"-canary", metav1.GetOptions{}); err != nil {
				continue
			}
			for _, r := range s.ListReleases(testCanaryApp) {
				if r.CanaryState != canaryDeploying {
					continue
				}
				rec, err := s.ControlCanary(r.ID, "zhangwei", true, CanaryControl{Reason: "紧急中止"})
				if err != nil || rec.CanaryState != "rolled_back" || rec.CanaryActor == "system" {
					t.Fatalf("abort failed: %+v %v", rec, err)
				}
				if err := <-completed; !errors.Is(err, context.Canceled) {
					t.Fatalf("expected cancellation, got %v", err)
				}
				assertStableImage(t, client, ns, "shop:v1")
				assertCanaryGone(t, client, ns)
				return
			}
		}
	}
}

func TestCanaryFallsBackWithoutIngressClass(t *testing.T) {
	s, client, env := setupCanary(t, "dev", true)
	if err := client.NetworkingV1().IngressClasses().Delete(t.Context(), "nginx", metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	result, err := s.DeployLiveToK8s(t.Context(), testCanaryApp, "dev", "shop:v2", "zhangwei", cd.StrategyCanary)
	if err != nil || result.Release.CanaryMode != "replica_ratio" || !strings.Contains(result.Release.DiagnosticSummary, "副本") {
		t.Fatalf("missing fallback: %+v %v", result, err)
	}
	if _, err := client.NetworkingV1().Ingresses(env.Namespace).Get(t.Context(), testCanaryApp+"-canary", metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatal(err)
	}
	r, err := s.ControlCanary(result.Release.ID, "zhangwei", true, CanaryControl{})
	if err != nil || r.CanaryState != "rolled_back" {
		t.Fatalf("abort after fallback failed: %+v %v", r, err)
	}
	assertStableImage(t, client, env.Namespace, "shop:v1")
	assertCanaryGone(t, client, env.Namespace)
}
