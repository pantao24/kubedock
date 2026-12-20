package ci

import (
	"context"
	"strings"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	ktesting "k8s.io/client-go/testing"
)

func TestKanikoGitCheckoutAndPodLimits(t *testing.T) {
	t.Setenv("KUBEDOCK_CI_JOB_DEADLINE_SECONDS", "120")
	r := NewK8sJobRunnerFromClient(fake.NewSimpleClientset(), "ci", time.Millisecond, true)
	spec := StepSpec{RunID: 42, StepKey: "build", StepType: "kaniko_build", Image: "gcr.io/kaniko-project/executor:v1.23.2", UseRealKaniko: true, Repository: "https://git.example.org/app.git", Branch: "main", Commit: strings.Repeat("abcde", 8), Dockerfile: "build/Dockerfile"}
	if err := validateContext(spec); err != nil {
		t.Fatal(err)
	}
	job := r.BuildJobSpec(spec)
	pod := job.Spec.Template.Spec
	if job.Spec.ActiveDeadlineSeconds == nil || *job.Spec.ActiveDeadlineSeconds != 120 || pod.AutomountServiceAccountToken == nil || *pod.AutomountServiceAccountToken {
		t.Fatal("missing deadline/token controls")
	}
	for _, c := range append(pod.InitContainers, pod.Containers...) {
		for _, key := range []corev1.ResourceName{corev1.ResourceCPU, corev1.ResourceMemory} {
			req, limit := c.Resources.Requests[key], c.Resources.Limits[key]
			if req.Sign() <= 0 || limit.Cmp(req) < 0 {
				t.Fatalf("%s %s resource caps missing", c.Name, key)
			}
		}
	}
	if len(pod.InitContainers) != 1 || pod.InitContainers[0].Name != "git-checkout" || len(pod.Volumes) != 1 || pod.Volumes[0].EmptyDir == nil {
		t.Fatal("wrong Git workspace")
	}
	args := strings.Join(pod.Containers[0].Args, " ")
	if !strings.Contains(args, "--context=dir:///workspace") || !strings.Contains(args, "--dockerfile=build/Dockerfile") {
		t.Fatal(args)
	}
	got := map[string]string{}
	for _, v := range pod.InitContainers[0].Env {
		got[v.Name] = v.Value
	}
	if got["KUBEDOCK_COMMIT"] != spec.Commit || got["KUBEDOCK_BRANCH"] != "main" || got["KUBEDOCK_REPOSITORY"] != spec.Repository {
		t.Fatal("missing checkout metadata")
	}
	spec.Commit = "--option"
	if validateContext(spec) == nil {
		t.Fatal("invalid commit accepted")
	}
	spec.Commit = ""
	if err := validateContext(spec); err != nil {
		t.Fatal(err)
	}
	spec.DockerfileContent = "FROM scratch"
	if len(r.BuildJobSpec(spec).Spec.Template.Spec.InitContainers) != 2 {
		t.Fatal("generated Dockerfile skipped Git checkout")
	}
}

func TestKanikoDemoOwnedConfigMapAndCleanup(t *testing.T) {
	client := fake.NewSimpleClientset()
	r := NewK8sJobRunnerFromClient(client, "ci", time.Millisecond, true)
	client.PrependReactor("create", "jobs", func(action ktesting.Action) (bool, runtime.Object, error) {
		job := action.(ktesting.CreateAction).GetObject().(*batchv1.Job)
		job.UID = "uid-123"
		job.Status.Succeeded = 1
		return false, nil, nil
	})
	spec := StepSpec{RunID: 42, StepKey: "build", StepType: "kaniko_build", Image: "gcr.io/kaniko-project/executor:v1.23.2", UseRealKaniko: true, Repository: "https://github.com/acme/example.git", DockerfileContent: "FROM nginx", ContextFiles: map[string]string{"index.html": "demo"}}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	demoLog := false
	if err := r.RunStep(ctx, spec, func(l LogEntry) { demoLog = demoLog || strings.Contains(l.Message, "[demo-context]") }); err != nil {
		t.Fatal(err)
	}
	jobs, _ := client.BatchV1().Jobs("ci").List(ctx, metav1.ListOptions{})
	if !demoLog || len(jobs.Items) != 1 || jobs.Items[0].Spec.TTLSecondsAfterFinished == nil || jobs.Items[0].Spec.Template.Spec.InitContainers[0].Name != "prepare-context" {
		t.Fatal("expected demo job with TTL")
	}
	var cm *corev1.ConfigMap
	for _, a := range client.Actions() {
		if a.Matches("create", "configmaps") {
			cm = a.(ktesting.CreateAction).GetObject().(*corev1.ConfigMap)
		}
	}
	if cm == nil || len(cm.OwnerReferences) != 1 {
		t.Fatal("missing owner")
	}
	owner := cm.OwnerReferences[0]
	if owner.Kind != "Job" || owner.APIVersion != "batch/v1" || owner.UID != "uid-123" || owner.Name != jobs.Items[0].Name {
		t.Fatal(owner)
	}
	remaining, err := client.CoreV1().ConfigMaps("ci").List(ctx, metav1.ListOptions{})
	if err != nil || len(remaining.Items) != 0 {
		t.Fatal("leaked ConfigMap")
	}
}
