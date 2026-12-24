package ci

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kubedock/kubedock/internal/engine/dag"
	"github.com/kubedock/kubedock/internal/provider/registry"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

var dns1123LabelRegex = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func TestBuildJobSpec(t *testing.T) {
	runner := NewK8sJobRunnerFromClient(fake.NewSimpleClientset(), "", 10*time.Millisecond, true)
	if runner.Namespace() != "kubedock-ci" {
		t.Fatalf("expected default namespace kubedock-ci, got %q", runner.Namespace())
	}

	t.Run("default alpine image and DNS sanitization with long step key", func(t *testing.T) {
		longStepKey := "Build_AND_Test__Very_Long_Step_Name_With_UPPERCASE_And_Special$$Chars_1234567890_Extra"
		spec := StepSpec{
			RunID:      42,
			StepKey:    longStepKey,
			StepName:   "Build and Test",
			StepType:   "container",
			Branch:     "main",
			Commit:     "abc1234",
			Repository: "https://github.com/acme/order-api.git",
		}

		job := runner.BuildJobSpec(spec)
		if job.Namespace != "kubedock-ci" {
			t.Errorf("expected namespace kubedock-ci, got %q", job.Namespace)
		}
		if len(job.Name) > 63 {
			t.Errorf("job name exceeds 63 chars: len=%d name=%q", len(job.Name), job.Name)
		}
		if !dns1123LabelRegex.MatchString(job.Name) {
			t.Errorf("job name %q is not a valid DNS-1123 label", job.Name)
		}
		if !strings.HasPrefix(job.Name, "kubedock-run-42-") {
			t.Errorf("job name %q missing expected prefix kubedock-run-42-", job.Name)
		}

		// Verify Job labels & Pod template labels
		for _, lbls := range []map[string]string{job.Labels, job.Spec.Template.Labels} {
			if lbls["app.kubernetes.io/managed-by"] != "kubedock" {
				t.Errorf("missing managed-by label, got %v", lbls)
			}
			if lbls["kubedock.io/run-id"] != "42" {
				t.Errorf("expected run-id label 42, got %q", lbls["kubedock.io/run-id"])
			}
			stepKeyLabel := lbls["kubedock.io/step-key"]
			if len(stepKeyLabel) == 0 || len(stepKeyLabel) > 63 || !dns1123LabelRegex.MatchString(stepKeyLabel) {
				t.Errorf("invalid step-key label %q", stepKeyLabel)
			}
		}

		// Verify BackoffLimit, TTLSecondsAfterFinished, RestartPolicy
		if job.Spec.BackoffLimit == nil || *job.Spec.BackoffLimit != 0 {
			t.Errorf("expected BackoffLimit=0, got %v", job.Spec.BackoffLimit)
		}
		if job.Spec.TTLSecondsAfterFinished == nil || *job.Spec.TTLSecondsAfterFinished != 300 {
			t.Errorf("expected TTLSecondsAfterFinished=300, got %v", job.Spec.TTLSecondsAfterFinished)
		}
		if job.Spec.Template.Spec.RestartPolicy != corev1.RestartPolicyNever {
			t.Errorf("expected RestartPolicy=Never, got %q", job.Spec.Template.Spec.RestartPolicy)
		}

		if len(job.Spec.Template.Spec.Containers) != 1 {
			t.Fatalf("expected 1 container, got %d", len(job.Spec.Template.Spec.Containers))
		}
		c := job.Spec.Template.Spec.Containers[0]
		if c.Image != "alpine:3.21" {
			t.Errorf("expected default image alpine:3.21, got %q", c.Image)
		}
		if len(c.Command) != 2 || c.Command[0] != "sh" || c.Command[1] != "-c" {
			t.Errorf("expected sh -c command, got %v", c.Command)
		}
		if len(c.Args) != 1 || c.Args[0] != "set -eu\n" || c.WorkingDir != "/workspace" {
			t.Fatalf("invalid script container: %v", c)
		}
	})

	t.Run("custom non-kaniko image", func(t *testing.T) {
		spec := StepSpec{
			RunID:    7,
			StepKey:  "unit-test",
			StepType: "container",
			Image:    "golang:1.24-alpine",
			Commands: []string{"go test ./...", "exit 7"},
		}
		job := runner.BuildJobSpec(spec)
		c := job.Spec.Template.Spec.Containers[0]
		if c.Image != "golang:1.24-alpine" {
			t.Errorf("expected custom image golang:1.24-alpine, got %q", c.Image)
		}
		if len(c.Command) != 2 || c.Command[0] != "sh" {
			t.Errorf("expected sh -c for custom non-kaniko image, got %v", c.Command)
		}
		if c.Args[0] != "set -eu\ngo test ./...\nexit 7" || job.Spec.Template.Spec.InitContainers[0].Name != "git-checkout" {
			t.Fatalf("missing real commands or checkout: %+v", job.Spec.Template.Spec)
		}

	})

	t.Run("custom kaniko image uses Kaniko args directly", func(t *testing.T) {
		spec := StepSpec{
			RunID:      9,
			StepKey:    "kaniko-build",
			StepType:   "kaniko_build",
			Image:      "gcr.io/kaniko-project/executor:latest",
			Repository: "https://github.com/acme/order-api.git",
			Branch:     "release/v2",
			Dockerfile: "build/Dockerfile",
			TargetTag:  "localhost:5000/acme/order-api:v2.0.0",
		}
		job := runner.BuildJobSpec(spec)
		c := job.Spec.Template.Spec.Containers[0]
		if c.Image != "gcr.io/kaniko-project/executor:latest" {
			t.Errorf("expected kaniko executor image, got %q", c.Image)
		}
		if len(c.Command) != 0 {
			t.Errorf("expected empty Command for kaniko executor entrypoint, got %v", c.Command)
		}
		joined := strings.Join(c.Args, " ")
		for _, want := range []string{
			"--dockerfile=build/Dockerfile",
			"--context=git://github.com/acme/order-api.git#refs/heads/release/v2",
			"--destination=localhost:5000/acme/order-api:v2.0.0",
			"--insecure",
		} {
			if !strings.Contains(joined, want) {
				t.Errorf("expected kaniko args %q to contain %q", joined, want)
			}
		}
	})
}

func TestBuildKanikoArgs(t *testing.T) {
	tests := []struct {
		name           string
		spec           StepSpec
		wantContains   []string
		wantNotContain []string
	}{
		{
			name: "remote registry without insecure flags",
			spec: StepSpec{
				Dockerfile: "Dockerfile.prod",
				Repository: "https://github.com/acme/web.git",
				Branch:     "main",
				TargetTag:  "ghcr.io/acme/web:v1.2.3",
			},
			wantContains: []string{
				"--dockerfile=Dockerfile.prod",
				"--context=git://github.com/acme/web.git#refs/heads/main",
				"--destination=ghcr.io/acme/web:v1.2.3",
			},
			wantNotContain: []string{"--insecure", "--skip-tls-verify", "--no-push"},
		},
		{
			name: "local host.internal registry enables insecure flags",
			spec: StepSpec{
				Dockerfile: ".generated.Dockerfile (KubeDock go template)",
				Repository: "http://gitea.local/acme/api.git",
				TargetTag:  "host.internal:5000/acme/api:dev",
			},
			wantContains: []string{
				"--dockerfile=.generated.Dockerfile",
				"--context=git://gitea.local/acme/api.git",
				"--destination=host.internal:5000/acme/api:dev",
				"--insecure",
			},
		},
		{
			name: "local 127.0.0.1 registry enables insecure flags",
			spec: StepSpec{
				TargetTag: "127.0.0.1:5000/demo/app:latest",
			},
			wantContains: []string{
				"--dockerfile=Dockerfile",
				"--context=dir:///workspace",
				"--destination=127.0.0.1:5000/demo/app:latest",
				"--insecure",
			},
		},
		{
			name: "no target tag falls back to no-push",
			spec: StepSpec{},
			wantContains: []string{
				"--dockerfile=Dockerfile",
				"--context=dir:///workspace",
				"--no-push",
			},
			wantNotContain: []string{"--destination=", "--insecure"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			args := BuildKanikoArgs(tc.spec)
			joined := strings.Join(args, " ")
			for _, w := range tc.wantContains {
				if !strings.Contains(joined, w) {
					t.Errorf("BuildKanikoArgs() = %v, missing %q", args, w)
				}
			}
			for _, nw := range tc.wantNotContain {
				if strings.Contains(joined, nw) {
					t.Errorf("BuildKanikoArgs() = %v, unexpectedly contained %q", args, nw)
				}
			}
		})
	}
}

func TestRunStepSuccess(t *testing.T) {
	client := fake.NewSimpleClientset()
	runner := NewK8sJobRunnerFromClient(client, "kubedock-ci", 10*time.Millisecond, true)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Simulate K8s Job controller marking the created Job as Succeeded.
	go func() {
		for {
			if ctx.Err() != nil {
				return
			}
			jobs, err := client.BatchV1().Jobs("kubedock-ci").List(ctx, metav1.ListOptions{})
			if err == nil && len(jobs.Items) > 0 {
				job := jobs.Items[0].DeepCopy()
				job.Status.Succeeded = 1
				_, _ = client.BatchV1().Jobs("kubedock-ci").UpdateStatus(ctx, job, metav1.UpdateOptions{})
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()

	var mu sync.Mutex
	var logs []LogEntry
	emit := func(e LogEntry) {
		mu.Lock()
		logs = append(logs, e)
		mu.Unlock()
	}

	err := runner.RunStep(ctx, StepSpec{
		RunID:      101,
		StepKey:    "unit-test",
		StepName:   "Unit Tests",
		StepType:   "container",
		Branch:     "main",
		Commit:     strings.Repeat("a", 40),
		Repository: "https://github.com/acme/order-api.git",
	}, emit)
	if err != nil {
		t.Fatalf("expected RunStep to succeed, got error: %v", err)
	}

	// Verify namespace was created with managed-by label.
	ns, err := client.CoreV1().Namespaces().Get(ctx, "kubedock-ci", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected namespace kubedock-ci to exist: %v", err)
	}
	if ns.Labels["kubedock.io/managed-by"] != "kubedock" {
		t.Errorf("expected namespace managed-by label, got %v", ns.Labels)
	}

	// Verify Job was created.
	jobs, err := client.BatchV1().Jobs("kubedock-ci").List(ctx, metav1.ListOptions{})
	if err != nil || len(jobs.Items) != 1 {
		t.Fatalf("expected 1 job in kubedock-ci, got %d (err=%v)", len(jobs.Items), err)
	}

	// Verify logs were emitted.
	mu.Lock()
	defer mu.Unlock()
	var createdLogged, succeededLogged bool
	for _, l := range logs {
		if strings.Contains(l.Message, "[k8s-job] Created Job kubedock-ci/") {
			createdLogged = true
		}
		if strings.Contains(l.Message, "succeeded") {
			succeededLogged = true
		}
	}
	if !createdLogged || !succeededLogged {
		t.Errorf("expected created and succeeded logs, got: %+v", logs)
	}
}

func TestRunStepSuccessWithPodLogStream(t *testing.T) {
	client := fake.NewSimpleClientset()
	runner := NewK8sJobRunnerFromClient(client, "kubedock-ci", 10*time.Millisecond, false)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Simulate K8s Job controller spawning a Pod that runs and completes.
	go func() {
		for {
			if ctx.Err() != nil {
				return
			}
			jobs, err := client.BatchV1().Jobs("kubedock-ci").List(ctx, metav1.ListOptions{})
			if err == nil && len(jobs.Items) > 0 {
				job := jobs.Items[0].DeepCopy()
				pod := &corev1.Pod{
					ObjectMeta: metav1.ObjectMeta{
						Name:      job.Name + "-pod",
						Namespace: "kubedock-ci",
						Labels: map[string]string{
							"job-name": job.Name,
						},
					},
					Status: corev1.PodStatus{
						Phase: corev1.PodRunning,
					},
				}
				_, _ = client.CoreV1().Pods("kubedock-ci").Create(ctx, pod, metav1.CreateOptions{})
				time.Sleep(30 * time.Millisecond)

				pod.Status.Phase = corev1.PodSucceeded
				_, _ = client.CoreV1().Pods("kubedock-ci").UpdateStatus(ctx, pod, metav1.UpdateOptions{})

				job.Status.Succeeded = 1
				_, _ = client.BatchV1().Jobs("kubedock-ci").UpdateStatus(ctx, job, metav1.UpdateOptions{})
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()

	var mu sync.Mutex
	var logs []LogEntry
	err := runner.RunStep(ctx, StepSpec{
		RunID:      102,
		StepKey:    "clone",
		Repository: "https://git.example.org/project", Branch: "main",
	}, func(e LogEntry) {
		mu.Lock()
		logs = append(logs, e)
		mu.Unlock()
	})
	if err != nil {
		t.Fatalf("expected RunStep with pod log streaming to succeed, got: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	var sawStreamLog bool
	for _, l := range logs {
		if strings.Contains(l.Message, "streaming container logs") || strings.Contains(l.Message, "fake logs") {
			sawStreamLog = true
		}
	}
	if !sawStreamLog {
		t.Errorf("expected pod log stream output, got: %+v", logs)
	}
}

func TestRunStepFailure(t *testing.T) {
	client := fake.NewSimpleClientset()
	runner := NewK8sJobRunnerFromClient(client, "kubedock-ci", 10*time.Millisecond, true)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Simulate Job failure with a terminated Pod reporting exit code 2.
	go func() {
		for {
			if ctx.Err() != nil {
				return
			}
			jobs, err := client.BatchV1().Jobs("kubedock-ci").List(ctx, metav1.ListOptions{})
			if err == nil && len(jobs.Items) > 0 {
				job := jobs.Items[0].DeepCopy()
				pod := &corev1.Pod{
					ObjectMeta: metav1.ObjectMeta{
						Name:      job.Name + "-pod",
						Namespace: "kubedock-ci",
						Labels: map[string]string{
							"job-name": job.Name,
						},
					},
					Status: corev1.PodStatus{
						Phase: corev1.PodFailed,
						ContainerStatuses: []corev1.ContainerStatus{
							{
								Name: "step",
								State: corev1.ContainerState{
									Terminated: &corev1.ContainerStateTerminated{
										ExitCode: 2,
										Reason:   "Error",
										Message:  "go test failed",
									},
								},
							},
						},
					},
				}
				_, _ = client.CoreV1().Pods("kubedock-ci").Create(ctx, pod, metav1.CreateOptions{})

				job.Status.Failed = 1
				job.Status.Conditions = []batchv1.JobCondition{
					{
						Type:    batchv1.JobFailed,
						Status:  corev1.ConditionTrue,
						Reason:  "BackoffLimitExceeded",
						Message: "Job has reached the specified backoff limit",
					},
				}
				_, _ = client.BatchV1().Jobs("kubedock-ci").UpdateStatus(ctx, job, metav1.UpdateOptions{})
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()

	var mu sync.Mutex
	var logs []LogEntry
	var stepErr error
	engine, err := dag.NewEngine([]dag.StepDef{
		{Key: "lint", Type: dag.StepTypeContainer},
		{Key: "build", Type: dag.StepTypeKanikoBuild, DependsOn: []string{"lint"}},
	}, 1, func(ctx context.Context, step dag.StepDef) error {
		if step.Key != "lint" {
			t.Error("downstream build executed")
			return nil
		}
		stepErr = runner.RunStep(ctx, StepSpec{
			RunID: 202, StepKey: step.Key, StepType: string(step.Type), Commands: []string{"exit 2"},
			Repository: "https://git.example.org/project", Commit: strings.Repeat("a", 40),
		}, func(e LogEntry) { mu.Lock(); logs = append(logs, e); mu.Unlock() })
		return stepErr
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.Run(ctx); err == nil {
		t.Fatal("expected DAG failure")
	}
	for _, state := range engine.Snapshot() {
		if state.Key == "build" && state.Status != dag.StatusSkipped {
			t.Fatalf("build status = %s", state.Status)
		}
		if state.Key == "lint" && state.Status != dag.StatusFailed {
			t.Fatalf("lint status = %s", state.Status)
		}
	}
	err = stepErr

	if err == nil {
		t.Fatalf("expected RunStep to fail when Job fails, got nil")
	}
	if !strings.Contains(err.Error(), "exit_code=2") || !strings.Contains(err.Error(), "reason=Error") {
		t.Errorf("expected descriptive error with exit_code=2 and reason=Error, got: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	var sawErrorLog bool
	for _, l := range logs {
		if l.Level == "error" && strings.Contains(l.Message, "exit_code=2") {
			sawErrorLog = true
		}
	}
	if !sawErrorLog {
		t.Errorf("expected error log entry, got: %+v", logs)
	}
}

func TestRunStepCancellation(t *testing.T) {
	client := fake.NewSimpleClientset()
	runner := NewK8sJobRunnerFromClient(client, "kubedock-ci", 10*time.Millisecond, true)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Cancel context as soon as the Job is observed in the fake cluster.
	jobObserved := make(chan string, 1)
	go func() {
		for {
			jobs, err := client.BatchV1().Jobs("kubedock-ci").List(context.Background(), metav1.ListOptions{})
			if err == nil && len(jobs.Items) > 0 {
				jobObserved <- jobs.Items[0].Name
				cancel()
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()

	var mu sync.Mutex
	var logs []LogEntry
	err := runner.RunStep(ctx, StepSpec{
		RunID:      303,
		StepKey:    "kaniko-build",
		Repository: "https://git.example.org/project", Branch: "main",
	}, func(e LogEntry) {
		mu.Lock()
		logs = append(logs, e)
		mu.Unlock()
	})

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got: %v", err)
	}

	select {
	case <-jobObserved:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for job creation before cancel")
	}

	// Verify active Job was deleted from the cluster.
	jobs, listErr := client.BatchV1().Jobs("kubedock-ci").List(context.Background(), metav1.ListOptions{})
	if listErr != nil {
		t.Fatalf("list jobs after cancel: %v", listErr)
	}
	if len(jobs.Items) != 0 {
		t.Errorf("expected active Job to be deleted on cancel, still found %d job(s)", len(jobs.Items))
	}

	for _, action := range client.Actions() {
		if action.Matches("delete", "jobs") {
			policy := action.(k8stesting.DeleteAction).GetDeleteOptions().PropagationPolicy
			if policy == nil || *policy != metav1.DeletePropagationBackground {
				t.Fatal("expected background cascading cleanup")
			}
		}
	}

	mu.Lock()
	defer mu.Unlock()
	var sawCancelWarn bool
	for _, l := range logs {
		if l.Level == "warn" && strings.Contains(l.Message, "Step canceled") {
			sawCancelWarn = true
		}
	}
	if !sawCancelWarn {
		t.Errorf("expected warn log about cancellation, got: %+v", logs)
	}
}

func TestKanikoRegistrySecret(t *testing.T) {
	for _, tc := range []struct{ endpoint, target, expectedFlag string }{
		{"https://ghcr.io", "ghcr.io/org/app:v1", ""},
		{"http://localhost:5001", "localhost:5001/org/app:v1", "--insecure"},
	} {
		t.Run(tc.endpoint, func(t *testing.T) {
			ctx := t.Context()
			client := fake.NewSimpleClientset()
			runner := NewK8sJobRunnerFromClient(client, "ci", time.Millisecond, true)
			cfg := registry.Config{Endpoint: tc.endpoint, Username: "robot", Password: "private-token"}
			data, err := registry.NewOCIProvider().DockerConfigJSON(cfg)
			if err != nil {
				t.Fatal(err)
			}
			http, tls, matches, err := registry.ImageTransport(cfg, tc.target)
			if err != nil || !matches {
				t.Fatalf("transport: %v, matches=%v", err, matches)
			}
			client.PrependReactor("create", "jobs", func(a k8stesting.Action) (bool, runtime.Object, error) {
				job := a.(k8stesting.CreateAction).GetObject().(*batchv1.Job)
				job.UID = "kaniko-uid"
				job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobFailed, Status: corev1.ConditionTrue, Message: cfg.Password}}
				return false, nil, nil
			})
			err = runner.RunStep(ctx, StepSpec{StepKey: "build", StepType: "kaniko_build", UseRealKaniko: true,
				Repository: "https://github.com/acme/demo", DockerfileContent: "FROM scratch",
				TargetTag: tc.target, RegistryDockerConfig: data, RegistryPlainHTTP: http, RegistrySkipTLSVerify: tls,
				RegistryRedactions: registry.CredentialRedactions(cfg), KanikoCache: true,
			}, func(entry LogEntry) {
				if strings.Contains(entry.Message, cfg.Password) {
					t.Error("credential leaked in log")
				}
			})
			if err == nil || strings.Contains(err.Error(), cfg.Password) {
				t.Fatal("expected redacted Job failure")
			}
			jobs, err := client.BatchV1().Jobs("ci").List(ctx, metav1.ListOptions{})
			if err != nil || len(jobs.Items) != 1 {
				t.Fatalf("missing build Job: %v", err)
			}
			job := jobs.Items[0]
			secret, err := client.CoreV1().Secrets("ci").Get(ctx, job.Name+"-registry", metav1.GetOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if secret.Type != corev1.SecretTypeDockerConfigJson || string(secret.Data[corev1.DockerConfigJsonKey]) != string(data) ||
				len(secret.OwnerReferences) != 1 || secret.OwnerReferences[0].UID != job.UID || secret.OwnerReferences[0].Name != job.Name {
				t.Fatal("invalid registry Secret")
			}
			pod := job.Spec.Template.Spec
			step := pod.Containers[0]
			args := strings.Join(step.Args, " ")
			if strings.Contains(args, "--insecure") != (tc.expectedFlag != "") || strings.Contains(args, "--skip-tls-verify") ||
				!strings.Contains(args, "--cache=true") || strings.Contains(args, cfg.Password) {
				t.Fatalf("unexpected Kaniko args: %s", args)
			}
			mount := step.VolumeMounts[len(step.VolumeMounts)-1]
			volume := pod.Volumes[len(pod.Volumes)-1]
			if mount.MountPath != "/kaniko/.docker" || !mount.ReadOnly || mount.Name != volume.Name ||
				volume.Secret.SecretName != secret.Name || volume.Secret.Items[0].Path != "config.json" {
				t.Fatal("invalid Docker config mount")
			}
		})
	}
}
