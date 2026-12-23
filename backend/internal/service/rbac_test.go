package service

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kubedock/kubedock/internal/engine/cd"
	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
)

func TestRBACRolesAndSnapshots(t *testing.T) {
	s := newTestService()
	const admin = "zhangwei"
	roles := s.ListRoles()
	if len(roles) != 4 || len(PermissionCatalog()) != 48 {
		t.Fatal(roles)
	}
	for i, r := range roles {
		if !r.IsBuiltin || len(r.Permissions) != []int{48, 29, 12, 3}[i] || s.DeleteRole(r.Code, admin) == nil {
			t.Fatal(r)
		}
	}
	if _, err := s.UpdateRole("platform_admin", UpdateRoleRequest{Permissions: []string{PermOrgManage}}, admin); err == nil {
		t.Fatal("weakened administrator")
	}
	if _, err := s.UpdateMemberRole(1, "viewer", admin); err == nil {
		t.Fatal("last admin demoted")
	}
	for _, code := range []string{"A", "x", "bad slug", "developer", strings.Repeat("a", 33)} {
		if _, err := s.CreateRole(CreateRoleRequest{Code: code, Name: "test"}, admin); err == nil {
			t.Fatal(code)
		}
	}
	req := CreateRoleRequest{Code: "support_1", Name: "支持", Permissions: []string{"unknown"}}
	if _, err := s.CreateRole(req, admin); err == nil {
		t.Fatal("accepted unknown code")
	}
	req.Permissions = nil
	req.Rules = map[string]ActionState{"resource:read": Allow}
	req.ProdRules = map[string]ActionState{}
	if _, err := s.CreateRole(req, "limin"); !IsPermissionDeniedErr(err) {
		t.Fatal(err)
	}
	r, err := s.CreateRole(req, admin)
	if err != nil {
		t.Fatal(err)
	}
	r.Permissions[0] = PermClusterAdmin
	m, err := s.AddMember(admin, "support", "支持成员", "", Role(req.Code), "trade-center", nil)
	if err != nil || s.HasPermission(m.Username, PermClusterAdmin) {
		t.Fatal(err)
	}
	if _, err = s.UpdateRole(req.Code, UpdateRoleRequest{Rules: map[string]ActionState{"resource:read": Allow, "resource:logs": Allow}, ProdRules: map[string]ActionState{}}, admin); err != nil || !s.HasPermission(m.Username, "resource:logs") {
		t.Fatal(err)
	}
	if s.CanAccessApp(*m, "order-api", false) {
		t.Fatal("role without app:read read an app")
	}
	if _, err = s.SetMemberStatus(admin, m.ID, "departed"); err != nil {
		t.Fatal(err)
	}
	if s.DeleteRole(req.Code, admin) == nil {
		t.Fatal("deleted role assigned to inactive member")
	}
	if _, err = s.UpdateMemberRole(m.ID, "viewer", admin); err != nil {
		t.Fatal(err)
	}
	grant, err := s.CreateClusterGrant(CreateClusterGrantRequest{ClusterID: 1, Namespace: "temp", SubjectType: "member", SubjectID: "auditor", RoleCode: r.Code, TTLHours: 1}, admin)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := s.marshalStateLocked()
	if err != nil {
		t.Fatal(err)
	}
	recovered := newTestService()
	if err = recovered.AttachStore(t.Context(), &snapshotStore{raw: raw}, ""); err != nil {
		t.Fatal(err)
	}
	if len(recovered.ListRoles()) != 5 || len(recovered.ListClusterGrants(1)) != 1 || recovered.AuthorizeClusterAction(1, "temp", "logs", "auditor") != nil {
		t.Fatal("missing persisted authorization")
	}
	if err = recovered.RevokeClusterGrant(grant.ID, admin); err != nil {
		t.Fatal(err)
	}
	if err = recovered.DeleteRole(req.Code, admin); err != nil {
		t.Fatal(err)
	}
	var legacy persistedSnapshot
	if err = json.Unmarshal(raw, &legacy); err != nil {
		t.Fatal(err)
	}
	legacy.Roles = nil
	legacy.ClusterGrants = nil
	raw, err = json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	old := newTestService()
	if err = old.AttachStore(t.Context(), &snapshotStore{raw: raw}, ""); err != nil || len(old.ListRoles()) != 4 || !old.HasPermission(admin, PermClusterAdmin) {
		t.Fatal(err)
	}
}

func TestRBACScopeAndTier(t *testing.T) {
	s := newTestService()
	s.apps = map[string]*AppSummary{"example": {ProjectCode: "trade-center", PrimaryTeamID: "team-pay", CollabTeamIDs: []string{"team-trade"}, PrimaryOwner: "李敏", BackupOwner: "xiaoming", Environments: []EnvState{
		{Cluster: localCluster, Namespace: "dev-trade", Code: "dev"},
		{Cluster: localCluster, Namespace: "live", Code: "prod"},
		{Cluster: localCluster, Namespace: "kube-system", Code: "dev"},
		{Cluster: "elsewhere", Namespace: "hidden", Code: "dev"},
	}}}
	p, err := s.ResolveClusterPermissions(1, "xiaoming")
	if err != nil {
		t.Fatal(err)
	}
	dev := p.Namespaces["dev-trade"]
	for _, src := range []string{"team", "owner", "project"} {
		if !slices.Contains(dev.Sources, src) {
			t.Fatal(dev)
		}
	}
	if !dev.CanRead || !dev.CanLogs || !dev.CanExec || !dev.CanWorkloadOps || !dev.CanEditConfig || dev.CanApplyDelete {
		t.Fatal(dev)
	}
	for _, ns := range []string{"prod-trade", "live"} {
		cap := p.Namespaces[ns]
		if cap.EnvTier != "prod" || !cap.CanLogs || cap.CanExec || cap.CanEditConfig || cap.CanWorkloadOps || cap.CanApplyDelete {
			t.Fatal(cap)
		}
	}
	for _, test := range []struct {
		actor, ns, action string
		allow             bool
	}{
		{"zhangwei", "any", "read", true}, {"zhangwei", "any", "unknown", false}, {"zhangwei", "", "cluster_admin", true},
		{"limin", "dev-trade", "apply_delete", true}, {"limin", "live", "workload_ops", false}, {"limin", "live", "exec", false},
		{"xiaoming", "hidden", "read", false}, {"unknown", "dev-trade", "read", false}, {"xiaoming", "dev-trade", "cluster_admin", false},
		{"chenhao", "dev-trade", "exec", true}, {"auditor", "dev-trade", "read", false},
	} {
		err := s.AuthorizeClusterAction(1, test.ns, test.action, test.actor)
		if (err == nil) != test.allow || err != nil && !strings.HasPrefix(err.Error(), "权限不足：") {
			t.Fatalf("%+v: %v", test, err)
		}
	}
	for _, ns := range []string{"kube-system", "kube-public", "kube-node-lease"} {
		for _, action := range []string{"read", "logs", "exec", "edit_config", "workload_ops", "apply_delete", "cluster_admin"} {
			if (s.AuthorizeClusterAction(1, ns, action, "zhangwei") == nil) != (action == "read" || action == "logs") || s.AuthorizeClusterAction(1, ns, action, "xiaoming") == nil {
				t.Fatal(ns, action)
			}
		}
	}
	if _, err = s.SetMemberStatus("zhangwei", 4, "departed"); err != nil {
		t.Fatal(err)
	}
	if s.AuthorizeClusterAction(1, "dev-trade", "read", "xiaoming") == nil {
		t.Fatal("departed actor retained access")
	}
}

func TestRBACGrantUnionExpiryAndTicket(t *testing.T) {
	s := newTestService()
	s.AttachK8sDeployer(cd.NewK8sDeployerFromClient(fake.NewSimpleClientset(), time.Minute, true), "v1", 1)
	const admin = "zhangwei"
	req := CreateClusterGrantRequest{ClusterID: 1, Namespace: "lab", SubjectType: "member", SubjectID: "xiaoming", RoleCode: "viewer", TTLHours: 1}
	past := time.Now().Add(-time.Hour)
	for _, change := range []func(*CreateClusterGrantRequest){
		func(q *CreateClusterGrantRequest) { q.ClusterID = 800 }, func(q *CreateClusterGrantRequest) { q.SubjectID = "absent" }, func(q *CreateClusterGrantRequest) { q.RoleCode = "absent" }, func(q *CreateClusterGrantRequest) { q.Namespace = "kube-public" }, func(q *CreateClusterGrantRequest) { q.TTLHours = -1 }, func(q *CreateClusterGrantRequest) { q.TTLHours = 0; q.ExpiresAt = &past },
	} {
		bad := req
		change(&bad)
		if _, err := s.CreateClusterGrant(bad, admin); err == nil {
			t.Fatal(bad)
		}
	}
	g, err := s.CreateClusterGrant(req, admin)
	if err != nil || g.ExpiresAt == nil {
		t.Fatal(err)
	}
	*g.ExpiresAt = past
	if s.AuthorizeClusterAction(1, "lab", "read", "xiaoming") != nil || s.AuthorizeClusterAction(1, "lab", "exec", "xiaoming") == nil {
		t.Fatal("viewer grant inherited base role or mutable expiry")
	}
	req.SubjectType, req.SubjectID, req.RoleCode = "team", "team-trade", "platform_admin"
	team, err := s.CreateClusterGrant(req, admin)
	if err != nil || s.AuthorizeClusterAction(1, "lab", "apply_delete", "xiaoming") != nil || s.AuthorizeClusterAction(1, "", "cluster_admin", "xiaoming") == nil || s.AuthorizeClusterAction(2, "lab", "read", "xiaoming") == nil {
		t.Fatal("incorrect grant scope", err)
	}
	ticket, err := s.IssueClusterPodExecTicket(1, "lab", "web", "app", "auto", "xiaoming")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.RevokeGrantInCluster(2, team.ID, admin); err == nil {
		t.Fatal("revoked grant on wrong cluster")
	}
	if err = s.RevokeClusterGrant(team.ID, admin); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.ConsumeClusterPodExecTicket(ticket.Ticket, 1, "lab", "web"); !IsPermissionDeniedErr(err) {
		t.Fatal(err)
	}
	s.clusterGrants[0].ExpiresAt = &past
	if !s.ListClusterGrants(1)[0].Expired || s.AuthorizeClusterAction(1, "lab", "read", "xiaoming") == nil {
		t.Fatal("expired grant authorized")
	}
}

func TestClusterRBACFilteringAndApply(t *testing.T) {
	s := newTestService()
	var objects []runtime.Object
	for _, ns := range []string{"dev-trade", "hidden", "kube-system"} {
		meta := metav1.ObjectMeta{Namespace: ns, Name: "web"}
		objects = append(objects, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}},
			&appsv1.Deployment{ObjectMeta: meta}, &appsv1.StatefulSet{ObjectMeta: meta}, &appsv1.DaemonSet{ObjectMeta: meta}, &batchv1.Job{ObjectMeta: meta}, &batchv1.CronJob{ObjectMeta: meta}, &corev1.Pod{ObjectMeta: meta},
			&corev1.Service{ObjectMeta: meta}, &networkingv1.Ingress{ObjectMeta: meta}, &corev1.ConfigMap{ObjectMeta: meta}, &corev1.Secret{ObjectMeta: meta}, &corev1.PersistentVolumeClaim{ObjectMeta: meta},
			&corev1.Event{ObjectMeta: meta, InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: "web", Namespace: ns}})
	}
	objects = append(objects, &corev1.Event{ObjectMeta: metav1.ObjectMeta{Name: "node", Namespace: "dev-trade"}, InvolvedObject: corev1.ObjectReference{Kind: "Node"}, LastTimestamp: metav1.Now()})
	client := fake.NewSimpleClientset(objects...)
	s.AttachK8sDeployer(cd.NewK8sDeployerFromClient(client, time.Minute, true), "v1", 1)
	ctx := t.Context()
	const actor = "xiaoming"
	ns, err := s.ListClusterNamespaces(ctx, 1, actor)
	if err != nil || len(ns) != 1 || ns[0].Name != "dev-trade" {
		t.Fatal(ns, err)
	}
	ov, err := s.GetClusterOverview(ctx, 1, actor)
	if err != nil || ov.Overview == nil || len(ov.Overview.NamespaceUsage) != 1 || ov.Overview.NamespaceUsage[0].Namespace != "dev-trade" {
		t.Fatal(ov, err)
	}
	deps, pods, err := s.ListClusterWorkloads(ctx, 1, "", actor)
	if err != nil || len(deps) != 1 || len(pods) != 1 {
		t.Fatal(deps, pods, err)
	}
	b, err := s.ListClusterWorkloadsBundle(ctx, 1, "all", actor)
	if err != nil || len(b.Deployments) != 1 || len(b.StatefulSets) != 1 || len(b.DaemonSets) != 1 || len(b.Jobs) != 1 || len(b.CronJobs) != 1 || len(b.Pods) != 1 {
		t.Fatal(b, err)
	}
	n, err := s.ListClusterNetworkConfig(ctx, 1, "", actor)
	if err != nil || len(n.Services) != 1 || len(n.Ingresses) != 1 || len(n.ConfigMaps) != 1 || len(n.Secrets) != 1 || len(n.PVCs) != 1 {
		t.Fatal(n, err)
	}
	ev, err := s.ListClusterEvents(ctx, 1, "", 1, actor)
	if err != nil || len(ev) != 1 || ev[0].Namespace != "dev-trade" || ev[0].ObjectKind != "Pod" {
		t.Fatal(ev, err)
	}
	for _, manifest := range []string{"kind: ConfigMap\nmetadata: {name: test, namespace: hidden}", "kind: Namespace\nmetadata: {name: lab}", "kind: ConfigMap\nmetadata: {name: test, namespace: kube-system}"} {
		if _, err = s.ApplyClusterYAML(ctx, 1, manifest, "dev-trade", "limin"); !IsPermissionDeniedErr(err) {
			t.Fatal(err)
		}
	}
	if _, err = s.ApplyClusterYAML(ctx, 1, "kind: Service\nmetadata: {name: kubernetes}", "default", "zhangwei"); !IsPermissionDeniedErr(err) {
		t.Fatal(err)
	}
	if _, err = s.ApplyClusterYAML(ctx, 1, "kind: ConfigMap\nmetadata: {name: test, namespace: dev-trade}", "hidden", "limin"); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.UpsertClusterConfigMap(ctx, 1, "dev-trade", "web", map[string]string{"k": "v"}, actor); err != nil {
		t.Fatal(err)
	}
	cm, err := client.CoreV1().ConfigMaps("dev-trade").Get(ctx, "web", metav1.GetOptions{})
	if err != nil || cm.Annotations["kubedock.io/last-operator"] != actor {
		t.Fatal(cm, err)
	}
	if _, err = s.ApplyClusterYAML(ctx, 1, "kind: Secret\nmetadata: {name: test}\ndata: {secret: plaintext-marker}", "dev-trade", "limin"); err == nil {
		t.Fatal("malformed Secret accepted")
	}
	raw, _ := json.Marshal(s.ListAuditLogs())
	if strings.Contains(string(raw), "plaintext-marker") {
		t.Fatal("secret leaked into audit")
	}
}

func TestRBACCustomOrgManagerAndGrantLifecycle(t *testing.T) {
	s := newTestService()
	const admin = "zhangwei"
	_, err := s.CreateRole(CreateRoleRequest{Code: "org_manager", Name: "组织管理员", Rules: map[string]ActionState{"grant:manage": Allow, "member:manage": Allow, "role:assign": Allow, "app:read": Allow, "resource:read": Allow, "audit:read": Allow}, ProdRules: map[string]ActionState{"resource:read": Allow}}, admin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.UpdateMemberRole(4, "org_manager", admin); err != nil {
		t.Fatal(err)
	}
	m, err := s.AddMember("xiaoming", "guest", "访客", "", RoleViewer, "none", nil, "team-growth")
	if err != nil {
		t.Fatal(err)
	}
	if s.AuthorizeClusterAction(1, "", "cluster_admin", "xiaoming") == nil {
		t.Fatal("org manager is a cluster admin")
	}
	req := CreateClusterGrantRequest{ClusterID: 2, Namespace: "lab", SubjectType: "member", SubjectID: m.Username, RoleCode: "developer"}
	if _, err = s.CreateClusterGrant(req, "xiaoming"); !IsPermissionDeniedErr(err) {
		t.Fatal("超权限转授", err)
	}
	if _, err = s.CreateClusterGrant(req, admin); err != nil {
		t.Fatal(err)
	}
	p, err := s.ResolveClusterPermissions(2, m.Username)
	if err != nil || p.Namespaces["lab"].EnvTier != "prod" || p.Namespaces["lab"].CanExec || !p.Namespaces["lab"].CanLogs {
		t.Fatal(p, err)
	}
	if err = s.DeleteMember(admin, m.ID); err != nil || len(s.ListClusterGrants(2)) != 0 {
		t.Fatal(err)
	}
	if _, err = s.SetMemberStatus(admin, 1, "transferred"); err == nil {
		t.Fatal("last admin deactivated")
	}
	if err = s.DeleteMember(admin, 1); err == nil {
		t.Fatal("last admin deleted")
	}
}
