package service

import (
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kubedock/kubedock/internal/engine/cd"
	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func scaleFixture(t *testing.T) (*KubeDockService, *fake.Clientset, CreateChangeRequest) {
	t.Helper()
	s := newTestService()
	client := fake.NewSimpleClientset()
	d := cd.NewK8sDeployerFromClient(client, time.Minute, true)
	s.clusterDeployers[2] = d
	e := findEnv(s.apps["order-api"], "prod")
	e.Strategy = cd.StrategyRolling
	e.ActiveColor = ""
	spec, _, err := s.driftSpec("order-api", "prod")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.Deploy(t.Context(), spec, func(cd.LogEntry) {}); err != nil {
		t.Fatal(err)
	}
	deps := client.AppsV1().Deployments(e.Namespace)
	dep, err := deps.Get(t.Context(), "order-api", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	dep.UID = "deployment-1"
	dep.ResourceVersion = "8"
	dep.Annotations["custom"] = "preserved"
	if _, err = deps.Update(t.Context(), dep, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	client.ClearActions()
	n := int32(6)
	return s, client, CreateChangeRequest{Kind: "prod_scale", ClusterID: 2, Namespace: e.Namespace, ResourceKind: "Deployment", ResourceName: "order-api", TargetReplicas: &n, Reason: "流量增长"}
}

func openScale(t *testing.T, s *KubeDockService, q CreateChangeRequest) *ChangeRequest {
	t.Helper()
	r, err := s.CreateChangeRequest(t.Context(), q, "xiaoming")
	if err != nil || r.Status != "pending" || r.BaseReplicas != 4 || len(r.CandidateIDs) != 2 {
		t.Fatal(r, err)
	}
	return r
}

func voteScale(t *testing.T, s *KubeDockService, id int64, actor string) *ChangeRequest {
	t.Helper()
	r, err := s.DecideChangeRequest(t.Context(), id, ChangeDecision{Decision: "approve"}, actor)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestChangeRequestConcurrentScaleAndDrift(t *testing.T) {
	s, k, q := scaleFixture(t)
	if _, err := s.ScaleClusterDeployment(t.Context(), 2, q.Namespace, q.ResourceName, 6, "zhangwei"); !IsPermissionDeniedErr(err) {
		t.Fatal("mandatory approval bypass", err)
	}
	r1 := openScale(t, s, q)
	n := int32(8)
	q.TargetReplicas = &n
	r2 := openScale(t, s, q)
	var wg sync.WaitGroup
	var statuses [2]string
	for i, r := range []*ChangeRequest{r1, r2} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, e := s.DecideChangeRequest(t.Context(), r.ID, ChangeDecision{Decision: "approve"}, "limin")
			if e != nil {
				t.Error(e)
				return
			}
			statuses[i] = got.Status
		}()
	}
	wg.Wait()
	slices.Sort(statuses[:])
	if statuses != [2]string{"stale", "succeeded"} {
		t.Fatal(statuses)
	}
	updates := 0
	for _, a := range k.Actions() {
		if a.GetVerb() == "update" && a.GetResource().Resource == "deployments" {
			updates++
		}
	}
	dep, err := k.AppsV1().Deployments(q.Namespace).Get(t.Context(), "order-api", metav1.GetOptions{})
	if err != nil || updates != 1 {
		t.Fatal(err, updates)
	}
	ann := dep.Annotations
	if ann["custom"] != "preserved" || ann["kubedock.io/last-operator"] != "xiaoming" || ann["kubedock.io/last-approver"] != "limin" || ann["kubedock.io/change-request-id"] == "" || ann["kubedock.io/last-operated-at"] == "" {
		t.Fatal(ann)
	}
	env := findEnv(s.apps["order-api"], "prod")
	if env.Replicas != *dep.Spec.Replicas || env.LiveYAML == "" {
		t.Fatal(env)
	}
	drift, err := s.GetEnvDriftReport(t.Context(), "order-api", "prod")
	if err != nil || drift.SyncStatus != "Synced" {
		t.Fatal(err, drift)
	}
}

func TestChangeRequestFreezeAndRetry(t *testing.T) {
	s, k, q := scaleFixture(t)
	r := openScale(t, s, q)
	if _, e := s.SetFreezeWindow("zhangwei", true, "测试"); e != nil {
		t.Fatal(e)
	}
	if voteScale(t, s, r.ID, "limin").Status != "blocked_freeze" {
		t.Fatal("freeze bypass")
	}
	for _, a := range k.Actions() {
		if a.GetVerb() == "update" {
			t.Fatal("write during freeze")
		}
	}
	s.SetFreezeWindow("zhangwei", false, "")
	got, e := s.RetryChangeRequest(t.Context(), r.ID, "xiaoming")
	if e != nil || got.Status != "succeeded" {
		t.Fatal(got, e)
	}
	if _, e = s.RetryChangeRequest(t.Context(), r.ID, "zhangwei"); e == nil {
		t.Fatal("replayed")
	}
}

func TestChangeRequestDuplicateVoteAndRestart(t *testing.T) {
	s, k, q := scaleFixture(t)
	s.policies[0].Mode = "all"
	r := openScale(t, s, q)
	if voteScale(t, s, r.ID, "limin").Status != "pending" {
		t.Fatal("partial quorum")
	}
	next := newTestService()
	next.changes = s.changes
	next.policies = s.policies
	next.clusterDeployers = s.clusterDeployers
	next.apps = s.apps
	if _, e := next.DecideChangeRequest(t.Context(), r.ID, ChangeDecision{Decision: "approve"}, "limin"); e == nil {
		t.Fatal("duplicate vote")
	}
	if voteScale(t, next, r.ID, "zhangwei").Status != "succeeded" {
		t.Fatal("missing execution")
	}
	if _, e := s.DecideChangeRequest(t.Context(), r.ID, ChangeDecision{Decision: "approve"}, "zhangwei"); e == nil {
		t.Fatal("duplicate execution")
	}
	updates := 0
	for _, a := range k.Actions() {
		if a.GetVerb() == "update" {
			updates++
		}
	}
	if updates != 1 {
		t.Fatal(updates)
	}
}

func TestChangeRequestStaleAndVisibility(t *testing.T) {
	s, k, q := scaleFixture(t)
	r := openScale(t, s, q)
	items, e := s.ListChangeRequests(t.Context(), "pending", "auditor")
	if e != nil || len(items) != 0 {
		t.Fatal(items, e)
	}
	for _, u := range []string{"xiaoming", "auditor", "chenhao"} {
		if _, e := s.DecideChangeRequest(t.Context(), r.ID, ChangeDecision{Decision: "reject"}, u); !IsPermissionDeniedErr(e) {
			t.Fatal(u, e)
		}
	}
	deps := k.AppsV1().Deployments(q.Namespace)
	d, _ := deps.Get(t.Context(), q.ResourceName, metav1.GetOptions{})
	d.UID = "replacement"
	deps.Update(t.Context(), d, metav1.UpdateOptions{})
	if voteScale(t, s, r.ID, "limin").Status != "stale" {
		t.Fatal("overwrote replacement")
	}
}

func TestRBACSharedNamespaceIsolation(t *testing.T) {
	s, k, q := scaleFixture(t)
	s.apps["other"] = &AppSummary{Code: "other", PrimaryTeamID: "else", ProjectCode: "else", Environments: []EnvState{{Code: "prod", Namespace: q.Namespace, Cluster: "k8s-prod-cluster"}}}
	_, err := k.AppsV1().Deployments(q.Namespace).Create(t.Context(), &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "other", Namespace: q.Namespace, Labels: map[string]string{"app": "other", "kubedock.io/managed-by": "kubedock"}}}, metav1.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	deps, _, err := s.ListClusterWorkloads(t.Context(), 2, q.Namespace, "xiaoming")
	if err != nil || len(deps) != 1 || deps[0].Name != "order-api" {
		t.Fatal(err, deps)
	}
	openScale(t, s, q)
	q.ResourceName = "other"
	if _, err = s.CreateChangeRequest(t.Context(), q, "xiaoming"); !IsPermissionDeniedErr(err) {
		t.Fatal(err)
	}
	if _, err = s.GetClusterDeploymentYAML(t.Context(), 2, q.Namespace, "other", "xiaoming"); !IsPermissionDeniedErr(err) {
		t.Fatal(err)
	}
}

func TestRBACV2MigrationAndStrictest(t *testing.T) {
	roles := []RoleDefinition{{Code: "legacy", Permissions: []string{PermNonprodWorkloadOps, PermClusterAdmin}}, {Code: "limited", Permissions: []string{PermNonprodWorkloadOps}}}
	migrateRoles(roles)
	migrateRoles(roles)
	if roles[0].Rules["role:assign"] != "" || roles[1].ProdRules["resource:scale"] != "" || roles[1].Rules["resource:scale"] != Allow {
		t.Fatal(roles)
	}
	s, _, q := scaleFixture(t)
	for _, actor := range []string{"zhangwei", "limin", "xiaoming"} {
		if d := s.EvaluateClusterAction(2, q.Namespace, "resource:scale", actor); d.Decision != Approve || d.PolicyID != 1 {
			t.Fatal(actor, d)
		}
	}
	s.policies = nil
	if d := s.EvaluateClusterAction(2, q.Namespace, "resource:scale", "xiaoming"); d.Decision != Deny || !strings.Contains(d.Reason, "策略") {
		t.Fatal(d)
	}
	s.roles[2].ProdRules["resource:scale"] = Deny
	_, err := s.CreateClusterGrant(CreateClusterGrantRequest{ClusterID: 2, Namespace: q.Namespace, SubjectType: "member", SubjectID: "xiaoming", RoleCode: "platform_admin"}, "zhangwei")
	if err != nil || s.EvaluateClusterAction(2, q.Namespace, "resource:scale", "xiaoming").Decision != Deny {
		t.Fatal(err)
	}
}

func TestRBACDelegationAndUnreachableApproval(t *testing.T) {
	s, _, q := scaleFixture(t)
	req := CreateRoleRequest{Code: "manager", Name: "授权员", Rules: map[string]ActionState{"role:define": Allow, "role:assign": Allow, "grant:manage": Allow}, ProdRules: map[string]ActionState{}}
	if _, e := s.CreateRole(req, "zhangwei"); e != nil {
		t.Fatal(e)
	}
	if _, e := s.UpdateMemberRole(5, "manager", "zhangwei"); e != nil {
		t.Fatal(e)
	}
	if _, e := s.UpdateRole(req.Code, req, "auditor"); !IsPermissionDeniedErr(e) {
		t.Fatal(e)
	}
	if _, e := s.UpdateMemberRole(4, "platform_admin", "auditor"); !IsPermissionDeniedErr(e) {
		t.Fatal(e)
	}
	req.Code = "new_role"
	req.Rules["resource:exec"] = Allow
	if _, e := s.CreateRole(req, "auditor"); !IsPermissionDeniedErr(e) {
		t.Fatal(e)
	}
	s.policies[0].ApproverSources = nil
	s.policies[0].ExplicitApprovers = []string{"xiaoming"}
	if _, err := s.CreateChangeRequest(t.Context(), q, "xiaoming"); err == nil || !strings.Contains(err.Error(), "在职审批人") {
		t.Fatal(err)
	}
}

func TestChangeRequestPermissionRevocationAndLock(t *testing.T) {
	s, _, q := scaleFixture(t)
	r := openScale(t, s, q)
	s.mu.Lock()
	release := s.claimLocked(s.envKeysLocked("order-api:prod"))
	s.mu.Unlock()
	if e := s.RestartClusterDeployment(t.Context(), 2, q.Namespace, q.ResourceName, "limin"); e == nil {
		t.Fatal("deployment lock ignored")
	}
	s.mu.Lock()
	release()
	s.mu.Unlock()
	if _, e := s.UpdateMemberRole(4, "viewer", "zhangwei"); e != nil {
		t.Fatal(e)
	}
	if v := voteScale(t, s, r.ID, "limin"); v.Status != "stale" {
		t.Fatal(v)
	}
}

func TestRBACApprovalQualification(t *testing.T) {
	s := newTestService()
	r := startProductionRun(t, s, true)
	_, err := s.CreateRole(CreateRoleRequest{Code: "no_vote", Name: "仅查看", Rules: map[string]ActionState{"app:read": Allow}, ProdRules: map[string]ActionState{}}, "zhangwei")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.UpdateMemberRole(3, "no_vote", "zhangwei"); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"chenhao", "limin", "auditor"} {
		if err = s.ApproveStep(r, "gate", true, "", u); !IsPermissionDeniedErr(err) {
			t.Fatal(u, err)
		}
	}
}

func TestChangeRequestRecoveryAfterKubernetesUpdate(t *testing.T) {
	s, k, q := scaleFixture(t)
	r := openScale(t, s, q)
	if v := voteScale(t, s, r.ID, "limin"); v.Status != "succeeded" {
		t.Fatal(v)
	}
	// Simulate a crash just before finalizing the state and row.
	err := s.changes.MutateChange(t.Context(), r.ID, 0, nil, func(raw []byte) (string, []byte, error) {
		var old ChangeRequest
		if err := json.Unmarshal(raw, &old); err != nil {
			return "", nil, err
		}
		old.Status = "executing"
		b, e := json.Marshal(old)
		return old.Status, b, e
	})
	if err != nil {
		t.Fatal(err)
	}
	findEnv(s.apps["order-api"], "prod").Replicas = 4
	k.ClearActions()
	if err := s.ReconcileExecutingChanges(t.Context()); err != nil {
		t.Fatal(err)
	}
	if findEnv(s.apps["order-api"], "prod").Replicas != 6 {
		t.Fatal("desired state not restored")
	}
	for _, a := range k.Actions() {
		if a.GetVerb() == "update" {
			t.Fatal("replayed scale")
		}
	}
	items, err := s.ListChangeRequests(t.Context(), "succeeded", "xiaoming")
	if err != nil || len(items) != 1 {
		t.Fatal(err, items)
	}
}

func TestRBACV1SnapshotUpgrade(t *testing.T) {
	s := newTestService()
	before := persistedSnapshot{Apps: s.apps, Members: s.members, Roles: []RoleDefinition{{Code: "limited", Permissions: []string{PermNonprodWorkloadOps}}}, ClusterGrants: []ClusterNamespaceGrant{{ID: 29, RoleCode: "limited", SubjectType: "member", SubjectID: "xiaoming", Namespace: "test", ClusterID: 1}}}
	raw, _ := json.Marshal(before)
	st := &snapshotStore{raw: raw, writes: make(chan []byte, 2), resume: make(chan struct{})}
	close(st.resume)
	if err := s.AttachStore(t.Context(), st, ""); err != nil {
		t.Fatal(err)
	}
	st.raw = <-st.writes
	var after persistedSnapshot
	if err := json.Unmarshal(st.raw, &after); err != nil || after.RBACVersion != 2 || len(after.Policies) != 4 || after.ClusterGrants[0].ID != 29 || after.Roles[0].Rules["resource:scale"] != Allow {
		t.Fatal(err, after.Roles)
	}
	if err := newTestService().AttachStore(t.Context(), st, ""); err != nil || len(st.writes) != 0 {
		t.Fatal("migration not idempotent", err)
	}
}
