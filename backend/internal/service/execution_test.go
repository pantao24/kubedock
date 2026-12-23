package service

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/dag"
	"github.com/kubedock/kubedock/internal/provider/gitwebhook"
	"github.com/kubedock/kubedock/internal/provider/notify"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestSignedWebhookCommitAndMockIsolation(t *testing.T) {
	s := newTestService()
	s.cdDeployer = deployFunc(func(spec cd.DeploySpec) (*cd.DeployResult, error) {
		return &cd.DeployResult{RenderedYAML: "preview manifest", NewActiveColor: "green"}, nil
	})
	client := fake.NewSimpleClientset()
	s.AttachK8sDeployer(cd.NewK8sDeployerFromClient(client, 0, true), "test", 1)
	env := findEnv(s.apps["order-api"], "dev")
	env.CurrentImage, env.LiveYAML = "registry.example/real:v1", "existing manifest"
	s.apps["order-api"].PipelineSteps = []dag.StepDef{{Key: "build", Type: dag.StepTypeKanikoBuild}, {Key: "deploy", Type: dag.StepTypeK8sDeploy, DependsOn: []string{"build"}}}
	secret, err := s.RotateAppWebhookSecret("order-api", "zhangwei")
	if err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("a1", 20)
	body := []byte(fmt.Sprintf(`{"ref":"refs/heads/main","after":"%s","head_commit":{"id":"different"},"repository":{"html_url":"https://github.com/acme/order-api"}}`, sha))
	headers := gitwebhook.SignedPushHeaders("github", secret, body)
	_, run, err := s.HandleGitWebhook("github", "order-api", headers, body, "mock")
	if err != nil || run == nil || run.Commit != sha {
		t.Fatalf("run=%+v err=%v", run, err)
	}
	done := waitForRun(t, s, run.ID, "succeeded")
	if done.Artifact == nil || done.Artifact.Commit != sha || done.Artifact.ExecutionMode != "mock" {
		t.Fatal(done.Artifact)
	}
	rel := s.ListReleases("order-api")[0]
	if rel.ExecutionMode != "mock" || rel.Image != done.Artifact.FullImage {
		t.Fatal(rel)
	}
	if _, err := s.RollbackRelease(rel.ID, "zhangwei"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeployLiveToK8s(t.Context(), "order-api", "dev", rel.Image, "zhangwei", ""); err == nil {
		t.Fatal("mock artifact promoted")
	}
	if env.CurrentImage != "registry.example/real:v1" || env.LiveYAML != "existing manifest" || len(client.Actions()) != 0 {
		t.Fatal("mock changed live state")
	}
}

const testClusterYAML = `apiVersion: v1
kind: Config
current-context: bind
contexts:
- name: bind
  context: {cluster: remote, user: ci}
clusters:
- name: remote
  cluster: {server: "https://kube.example.test"}
users:
- name: ci
  user: {token: "confidential-test-credential"}
`

func TestClusterVerificationAndEncryptedRestore(t *testing.T) {
	s := newTestService()
	c, err := s.AddCluster("test", "dev", "", "demo-kubeconfig-content")
	if err != nil || c.Status != "unverified" || c.NodeCount != 0 {
		t.Fatalf("placeholder=%+v %v", c, err)
	}
	if _, err := s.TestClusterLive(t.Context(), c.ID); err == nil {
		t.Fatal("unconfigured probe succeeded")
	}
	if _, err := s.AddCluster("unsafe", "dev", "", strings.Replace(testClusterYAML, "token:", "tokenFile:", 1)); err == nil {
		t.Fatal("local token file allowed")
	}
	real, err := s.AddCluster("remote", "prod", "", testClusterYAML)
	if err != nil || real.Status != "unverified" {
		t.Fatal(err)
	}
	raw, err := s.marshalStateLocked()
	if err != nil || bytes.Contains(raw, []byte("confidential-test-credential")) {
		t.Fatalf("snapshot error or credential leak: %v", err)
	}
	next := newTestService()
	if err := next.AttachStore(t.Context(), &snapshotStore{raw: raw}, ""); err != nil {
		t.Fatal(err)
	}
	if next.clusterSecrets[real.ID] != testClusterYAML || next.clusterDeployers[real.ID] == nil {
		t.Fatal("cluster client not restored")
	}
}

func TestRemoteClusterIsolationAndAdoptZero(t *testing.T) {
	s := newTestService()
	// Isolate cluster selection from the default mandatory production approval.
	for i := range s.policies {
		if s.policies[i].Action == "release:deploy" {
			s.policies[i].MinDecision = Allow
		}
	}
	local := fake.NewSimpleClientset()
	s.AttachK8sDeployer(cd.NewK8sDeployerFromClient(local, 0, true), "test", 0)
	if _, err := s.DeployLiveToK8s(t.Context(), "order-api", "prod", "app:v2", "zhangwei", ""); err == nil || !strings.Contains(err.Error(), "未连接") {
		t.Fatalf("unexpected local fallback: %v", err)
	}
	c, err := s.AddCluster("remote", "dev", "", testClusterYAML)
	if err != nil {
		t.Fatal(err)
	}
	env := findEnv(s.apps["order-api"], "dev")
	env.Cluster = c.Name
	zero := int32(0)
	dep := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "order-api", Namespace: env.Namespace}, Spec: appsv1.DeploymentSpec{Replicas: &zero, Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "api", Image: "app:v2"}}}}}}
	remote := fake.NewSimpleClientset(dep)
	s.clusterDeployers[c.ID] = cd.NewK8sDeployerFromClient(remote, 0, true)
	if _, err := s.AdoptLiveToEnv(t.Context(), "order-api", "dev", "zhangwei"); err != nil {
		t.Fatal(err)
	}
	if env.Replicas != 0 || env.CurrentImage != "app:v2" || !strings.Contains(env.LiveYAML, "replicas: 0") {
		t.Fatalf("zero not adopted: %+v", env)
	}
	if _, err := s.SyncEnvToDesired(t.Context(), "order-api", "dev", "zhangwei"); err != nil {
		t.Fatal(err)
	}
	got, err := remote.AppsV1().Deployments(env.Namespace).Get(t.Context(), "order-api", metav1.GetOptions{})
	if err != nil || *got.Spec.Replicas != 0 {
		t.Fatalf("sync changed replicas: %v %v", got, err)
	}
	deployed, err := s.DeployLiveToK8s(t.Context(), "order-api", "dev", "app:v3", "zhangwei", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.RollbackRelease(deployed.Release.ID, "zhangwei"); err != nil {
		t.Fatal(err)
	}
	env.Cluster = localCluster
	if _, err = s.RollbackRelease(deployed.Release.ID, "zhangwei"); err == nil {
		t.Fatal("cross-cluster rollback allowed")
	}
	if len(local.Actions()) != 0 {
		t.Fatalf("wrong cluster used: %v", local.Actions())
	}
}

func TestAdoptAndSyncProductionGuardrails(t *testing.T) {
	s := newTestService()
	for _, reason := range []string{"封网", "孤儿服务"} {
		s.freeze.Enabled = reason == "封网"
		s.apps["order-api"].PrimaryOwner = "absent"
		for _, action := range []func(context.Context, string, string, string) (*SyncDriftResult, error){s.AdoptLiveToEnv, s.SyncEnvToDesired} {
			if _, err := action(t.Context(), "order-api", "prod", "zhangwei"); err == nil || !strings.Contains(err.Error(), reason) {
				t.Fatalf("expected %s: %v", reason, err)
			}
		}
	}
}

type notificationSink chan notify.Message

func (n notificationSink) Send(_ context.Context, _ notify.Target, m notify.Message) error {
	n <- m
	return nil
}

func TestRunEndNotifications(t *testing.T) {
	t.Setenv("KUBEDOCK_PUBLIC_URL", "https://dock.example.org/")
	for _, event := range []string{notify.EventDeploySucceeded, notify.EventDeployFailed} {
		s := newTestService()
		sink := make(notificationSink, 1)
		s.notifications = []NotificationChannel{{ID: 100, Enabled: true, Events: []string{event}}}
		s.notifySecrets[100] = "https://hooks.example.org/delivery"
		s.notifier = sink
		s.apps["order-api"].PipelineSteps = []dag.StepDef{{Key: "deploy", Type: dag.StepTypeK8sDeploy}}
		s.cdDeployer = deployFunc(func(spec cd.DeploySpec) (*cd.DeployResult, error) {
			if event == notify.EventDeployFailed {
				return nil, fmt.Errorf("failed")
			}
			return &cd.DeployResult{}, nil
		})
		run, err := s.TriggerRun("order-api", "main", "", "zhangwei")
		if err != nil {
			t.Fatal(err)
		}
		select {
		case msg := <-sink:
			if msg.EventType != event || msg.DetailURL != fmt.Sprintf("https://dock.example.org/runs/%d", run.ID) {
				t.Fatal(msg)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("missing %s", event)
		}
	}
}
