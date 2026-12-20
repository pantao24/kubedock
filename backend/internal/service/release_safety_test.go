package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kubedock/kubedock/internal/db"
	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/dag"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

type deployFunc func(cd.DeploySpec) (*cd.DeployResult, error)

func (fn deployFunc) Deploy(_ context.Context, spec cd.DeploySpec, _ func(cd.LogEntry)) (*cd.DeployResult, error) {
	return fn(spec)
}

func waitForRun(t *testing.T, svc *KubeDockService, id int64, status string) *PipelineRun {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		run, err := svc.GetRun(id)
		if err != nil {
			t.Fatal(err)
		}
		if run.Status == status {
			return run
		}
		if run.FinishedAt != nil || time.Now().After(deadline) {
			t.Fatalf("want %s, got %s with steps %+v", status, run.Status, run.Steps)
		}
		time.Sleep(time.Millisecond)
	}
}

func startProductionRun(t *testing.T, svc *KubeDockService, withApproval bool) int64 {
	t.Helper()
	deploy := dag.StepDef{Key: "ship", Type: dag.StepTypeK8sDeploy, Config: map[string]string{"env": "prod"}}
	steps := []dag.StepDef{}
	if withApproval {
		steps = append(steps, dag.StepDef{Key: "gate", Type: dag.StepTypeApproval})
		deploy.DependsOn = []string{"gate"}
	}
	if _, err := svc.UpdateAppPipeline("pay-gateway", append(steps, deploy)); err != nil {
		t.Fatal(err)
	}
	// Use an initiator scoped to the payment project, separate from both approvers.
	svc.mu.Lock()
	for i := range svc.members {
		if svc.members[i].Username == "xiaoming" {
			svc.members[i].ProjectScope = "payment-core"
		}
	}
	svc.mu.Unlock()
	run, err := svc.TriggerRun("pay-gateway", "main", cd.StrategyRolling, "xiaoming")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.CancelRun(run.ID) })
	if withApproval {
		waitForRun(t, svc, run.ID, "waiting_approval")
	}
	return run.ID
}

func TestRunCoSignAndReject(t *testing.T) {
	svc := newTestService()
	svc.cdDeployer = deployFunc(func(spec cd.DeploySpec) (*cd.DeployResult, error) { return &cd.DeployResult{}, nil })
	id := startProductionRun(t, svc, true)
	for _, actor := range []string{"chenhao", "陈浩"} {
		if err := svc.ApproveStep(id, "gate", true, "ok", actor); err != nil {
			t.Fatal(err)
		}
	}
	run := waitForRun(t, svc, id, "waiting_approval")
	if run.Steps[0].Status != dag.StatusWaitingApproval || run.Steps[1].Status != dag.StatusPending {
		t.Fatal(run.Steps)
	}
	votes := svc.runApprovals[fmt.Sprintf("run:%d:gate", id)]
	if !slices.Equal(votes, []string{"陈浩"}) || svc.ListAuditLogs()[0].Status != "pending" {
		t.Fatalf("bad partial vote: %v", votes)
	}
	if err := svc.ApproveStep(id, "gate", true, "ok", "zhangwei"); err != nil {
		t.Fatal(err)
	}
	waitForRun(t, svc, id, "succeeded")
	if got := svc.ListReleases("pay-gateway"); len(got) != 1 || got[0].ExecutionMode != "mock" {
		t.Fatal(got)
	}
	before := len(svc.ListAuditLogs())
	if err := svc.ApproveStep(id, "gate", true, "late", "zhangwei"); err == nil || len(svc.ListAuditLogs()) != before {
		t.Fatal("recorded a late approval")
	}

	id = startProductionRun(t, svc, true)
	if err := svc.ApproveStep(id, "gate", false, "stop", "chenhao"); err != nil {
		t.Fatal(err)
	}
	rejected := waitForRun(t, svc, id, "rejected")
	if rejected.Steps[0].Status != dag.StatusRejected {
		t.Fatal(rejected.Steps)
	}
}

func TestProdGuardrailsAtDeployment(t *testing.T) {
	for _, want := range []string{"封网", "需要审批", "孤儿服务"} {
		t.Run(want, func(t *testing.T) {
			svc := newTestService()
			switch want {
			case "封网":
				_, err := svc.SetFreezeWindow("zhangwei", true, "hold")
				if err != nil {
					t.Fatal(err)
				}
			case "孤儿服务":
				svc.apps["pay-gateway"].PrimaryOwner = "absent"
			}
			id := startProductionRun(t, svc, false)
			run := waitForRun(t, svc, id, "failed")
			if !strings.Contains(run.Steps[0].Error, want) || len(svc.ListReleases("pay-gateway")) != 0 {
				t.Fatal(run.Steps)
			}
		})
	}
	if _, err := newTestService().UpdateAppPipeline("order-api", []dag.StepDef{{Key: "bad", Type: "invalid"}}); err == nil {
		t.Fatal("unknown step accepted")
	}
}

func TestRollbackAuthorizationLockAndReleaseMode(t *testing.T) {
	svc := newTestService()
	// Bind the test release explicitly to the real client. Seed releases are previews.
	svc.releases[0].ExecutionMode = "k8s_live"
	findEnv(svc.apps["order-api"], "prod").Cluster = localCluster
	target := svc.releases[0]
	for _, actor := range []string{"auditor", "xiaoming"} {
		if _, err := svc.RollbackRelease(target.ID, actor); err == nil {
			t.Fatalf("%s rolled back prod", actor)
		}
	}
	svc.activeEnv["order-api:prod"] = true
	if _, err := svc.RollbackRelease(target.ID, "limin"); err == nil {
		t.Fatal("busy env was not blocked")
	}
	delete(svc.activeEnv, "order-api:prod")
	svc.freeze.Enabled = true
	svc.apps["order-api"].PrimaryOwner = "absent"
	client := fake.NewSimpleClientset()
	svc.AttachK8sDeployer(cd.NewK8sDeployerFromClient(client, 0, true), "test", 0)
	svc.cdDeployer = deployFunc(func(spec cd.DeploySpec) (*cd.DeployResult, error) {
		if !svc.activeEnv["order-api:prod"] || !spec.IsRollback {
			t.Fatal("rollback was not locked")
		}
		return nil, errors.New("simulated rollback failed")
	})
	rec, err := svc.RollbackRelease(target.ID, "limin")
	if err != nil || rec.ExecutionMode != "k8s_live" || svc.activeEnv["order-api:prod"] {
		t.Fatalf("rollback %+v: %v", rec, err)
	}
	dep, err := client.AppsV1().Deployments("prod-trade").Get(t.Context(), "order-api-green", metav1.GetOptions{})
	if err != nil || dep.Spec.Template.Spec.Containers[0].Image != target.Image {
		t.Fatalf("rollback deployment: %v, %v", dep, err)
	}
	if a := svc.ListAuditLogs()[0]; a.Actor != "李敏" || a.Role != RoleAppOwner {
		t.Fatal(a)
	}
	svc.releases[0].ExecutionMode = "mock"
	if _, err := svc.RollbackRelease(target.ID, "limin"); err == nil || svc.activeEnv["order-api:prod"] {
		t.Fatal("mock failure leaked lock or reached real cluster")
	}
	svc.k8sDeployer = nil
	if _, err := svc.RollbackRelease(rec.ID, "limin"); err == nil || !strings.Contains(err.Error(), "未连接") {
		t.Fatal("live rollback fell back to mock")
	}
}

func TestCannotDeleteActiveEnvironment(t *testing.T) {
	svc := newTestService()
	svc.activeEnv["order-api:dev"] = true
	if err := svc.DeleteEnvironment("order-api", "dev", "limin"); err == nil {
		t.Fatal("removed active environment")
	}
	delete(svc.activeEnv, "order-api:dev")
	if err := svc.DeleteEnvironment("order-api", "dev", "limin"); err != nil {
		t.Fatal(err)
	}
}

func TestSwimlaneReorderAndCleanup(t *testing.T) {
	svc := newTestService()
	client := fake.NewSimpleClientset()
	svc.AttachK8sDeployer(cd.NewK8sDeployerFromClient(client, 0, true), "test", 0)
	lane, err := svc.CreateSwimlane("limin", "qa-check", "QA", "", "dev", 1)
	if err != nil {
		t.Fatal(err)
	}
	client.PrependReactor("create", "deployments", func(k8stesting.Action) (bool, runtime.Object, error) {
		if err := svc.DeleteSwimlane("limin", lane.Code); err == nil {
			t.Fatal("deleted active lane")
		}
		_, err := svc.CreateSwimlane("limin", "other", "Other", "", "dev", 1)
		return err != nil, nil, err
	})
	deployed, err := svc.DeployToSwimlane(t.Context(), lane.Code, "order-api", "main", "nginx", "limin", true)
	if err != nil || deployed.ID != lane.ID || len(deployed.Services) != 1 {
		t.Fatalf("%+v: %v", deployed, err)
	}
	entry := deployed.Services[0]
	if err := svc.DeleteSwimlane("limin", lane.Code); err != nil {
		t.Fatal(err)
	}
	if _, err := client.AppsV1().Deployments(entry.Namespace).Get(t.Context(), entry.WorkloadName, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatal("deployment remains", err)
	}
	if _, err := client.CoreV1().Services(entry.Namespace).Get(t.Context(), entry.WorkloadName, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatal("service remains", err)
	}
}

type snapshotStore struct {
	db.Store
	raw    []byte
	writes chan []byte
	resume chan struct{}
}

func (st *snapshotStore) Migrate(context.Context) error { return nil }
func (st *snapshotStore) LoadState(context.Context, string) ([]byte, bool, error) {
	return st.raw, true, nil
}
func (st *snapshotStore) AppendAuditLog(context.Context, db.AuditLogRow) error { return nil }
func (st *snapshotStore) SaveState(ctx context.Context, _ string, data []byte) error {
	st.writes <- data
	select {
	case <-st.resume:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestOrderedSnapshotsAndDeletedOwnerRecovery(t *testing.T) {
	svc := newTestService()
	st := &snapshotStore{raw: []byte("{"), writes: make(chan []byte, 4), resume: make(chan struct{})}
	if err := svc.AttachStore(t.Context(), st, "masked"); err == nil || svc.RuntimeStatus().PostgresConnected || len(st.writes) > 0 {
		t.Fatal("damaged snapshot accepted or overwritten")
	}
	st.raw, _ = svc.marshalStateLocked()
	if err := svc.AttachStore(t.Context(), st, "masked"); err != nil {
		t.Fatal(err)
	}
	nextWrite := func() []byte {
		select {
		case data := <-st.writes:
			return data
		case <-time.After(2 * time.Second):
			t.Fatal("missing snapshot")
			return nil
		}
	}
	var id int64
	for _, m := range svc.ListMembers() {
		if m.Username == "wangfang" {
			id = m.ID
		}
	}
	if err := svc.DeleteMember("zhangwei", id); err != nil {
		t.Fatal(err)
	}
	first := nextWrite()
	if items := svc.ListOrphanServices(); len(items) != 1 || items[0].AppCode != "web-portal" || !strings.Contains(items[0].Reason, "移除") {
		t.Fatal(items)
	}
	for _, reason := range []string{"first", "latest"} {
		if _, err := svc.SetFreezeWindow("zhangwei", true, reason); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-st.writes:
		t.Fatal("concurrent writes")
	case <-time.After(20 * time.Millisecond):
	}
	close(st.resume)
	latest := nextWrite()
	for i, raw := range [][]byte{first, latest} {
		recovered := newTestService()
		if err := recovered.AttachStore(t.Context(), &snapshotStore{raw: raw}, "masked"); err != nil {
			t.Fatal(err)
		}
		if len(recovered.ListOrphanServices()) != 1 {
			t.Fatal("deleted member was restored")
		}
		if i == 1 && recovered.GetFreezeWindow().Reason != "latest" {
			t.Fatal("obsolete snapshot committed")
		}
	}
}
