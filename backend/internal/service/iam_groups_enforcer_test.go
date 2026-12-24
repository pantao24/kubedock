package service

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/ci"
	"github.com/kubedock/kubedock/internal/realtime"
)

func TestIAMEnforcerScopePrecedence(t *testing.T) {
	const action = "resource:scale"
	now := time.Now()
	e := IAMEnforcer{
		Roles: []RoleDefinition{
			{Code: "review", Rules: map[string]ActionState{action: Approve}},
			{Code: "operator", Rules: map[string]ActionState{action: Allow}, ProdRules: map[string]ActionState{action: Approve}},
			{Code: "blocked", Rules: map[string]ActionState{action: Deny}},
		},
		Bindings: []IAMBinding{
			{RoleID: "review", ScopeType: "global"},
			{RoleID: "operator", ScopeType: "cluster", ScopeRef: "1"},
			{RoleID: "blocked", ScopeType: "namespace", ScopeRef: "1/restricted", ExpiresAt: &now},
		},
	}
	for _, tt := range []struct {
		kind, ref string
		prod      bool
		at        time.Time
		want      ActionState
	}{
		{"project", "trade", false, now, Approve},
		{"namespace", "11/lab", false, now, Approve},
		{"namespace", "1/lab", false, now, Allow},
		{"namespace", "1/lab", true, now, Approve},
		{"namespace", "1/restricted", false, now.Add(-time.Nanosecond), Deny},
		{"namespace", "1/restricted", false, now, Allow},
		{"namespace", "1/restricted", false, now.Add(time.Nanosecond), Allow},
		{"namespace", "malformed", false, now, Deny},
	} {
		if got := e.EvaluateIAM(action, tt.kind, tt.ref, tt.prod, tt.at); got != tt.want {
			t.Errorf("%s/%s prod=%v at %v: got %s want %s", tt.kind, tt.ref, tt.prod, tt.at, got, tt.want)
		}
	}
	for _, status := range []string{"disabled", "departed"} {
		e.Status = status
		if got := e.EvaluateIAM(action, "cluster", "1", false, now); got != Deny {
			t.Errorf("%s: %s", status, got)
		}
	}
}

func TestIAMGroupsPostgresInheritance(t *testing.T) {
	ctx, store := iamTestPostgres(t)
	svc := NewKubeDockService(ci.NewMockRunner(), cd.NewMockDeployer(), realtime.NewHub())
	if err := svc.AttachStore(ctx, store, ""); err != nil {
		t.Fatal(err)
	}
	q := store.IAMQueries()
	actor := TeamMember{Username: "zhangwei", Role: RolePlatformAdmin}
	input := IAMGroupInput{Code: "sre-oncall", Name: "SRE", SourceType: "oidc"}
	group, err := svc.SaveIAMGroup(ctx, 0, input, actor)
	if err != nil {
		t.Fatal(err)
	}
	input.Name = "SRE On Call"
	group, err = svc.SaveIAMGroup(ctx, group.ID, input, actor)
	if err != nil || group.Name != input.Name {
		t.Fatalf("update: %+v %v", group, err)
	}

	var first, second int64
	if err = q.QueryRow(ctx, "INSERT INTO iam_users(username) VALUES('group_test_first') RETURNING id").Scan(&first); err != nil {
		t.Fatal(err)
	}
	if err = q.QueryRow(ctx, "INSERT INTO iam_users(username) VALUES('group_test_second') RETURNING id").Scan(&second); err != nil {
		t.Fatal(err)
	}
	if err = svc.AddIAMGroupMembers(ctx, group.ID, []int64{first, second, first}, actor); err != nil {
		t.Fatal(err)
	}
	if err = svc.AddIAMGroupMembers(ctx, group.ID, []int64{first, 9223372036854775807}, actor); !errors.Is(err, ErrIAMConflict) {
		t.Fatalf("invalid batch: %v", err)
	}
	members, err := svc.ListIAMGroupMembers(ctx, group.ID)
	if err != nil || len(members) != 2 || members[0].AddedBy != actor.Username {
		t.Fatalf("members: %+v %v", members, err)
	}
	expires := time.Now().Add(time.Hour)
	binding, err := svc.CreateIAMBinding(ctx, IAMBinding{SubjectType: "group", SubjectID: fmt.Sprint(group.ID),
		RoleID: "developer", ScopeType: "cluster", ScopeRef: "1", ExpiresAt: &expires}, actor.Username)
	if err != nil {
		t.Fatal(err)
	}
	groups, err := svc.ListIAMGroups(ctx)
	if err != nil || len(groups) != 1 || groups[0].MemberCount != 2 || groups[0].BindingCount != 1 {
		t.Fatalf("groups: %+v %v", groups, err)
	}

	username := "group_test_first"
	if got := svc.EvaluateIAM(username, "resource:logs", "namespace", "1/dev-trade", false); got != Allow {
		t.Fatalf("inherited decision: %s", got)
	}
	if got := svc.EvaluateClusterAction(1, "dev-trade", "resource:logs", username); got.Decision != Allow {
		t.Fatalf("live RBAC: %+v", got)
	}
	if got := svc.EvaluateIAM(username, "resource:logs", "namespace", "2/dev-trade", false); got != Deny {
		t.Fatalf("cross-cluster decision: %s", got)
	}
	scopes, err := svc.IAMEffectivePermissions(ctx, username)
	if err != nil || len(scopes) != 2 {
		t.Fatalf("effective scopes: %+v %v", scopes, err)
	}
	found := false
	for _, permission := range scopes[1].Permissions {
		if permission.Code == "resource:logs" && len(permission.Bindings) == 1 && permission.Bindings[0].InheritedFrom == "group:sre-oncall" {
			found = true
		}
	}
	if !found {
		t.Fatal("missing group provenance")
	}
	for _, status := range []string{"disabled", "departed", "active"} {
		if _, err = q.Exec(ctx, "UPDATE iam_users SET status=$1 WHERE id=$2", status, first); err != nil {
			t.Fatal(err)
		}
		want := Deny
		if status == "active" {
			want = Allow
		}
		if got := svc.EvaluateClusterAction(1, "dev-trade", "resource:logs", username); got.Decision != want {
			t.Fatalf("%s: %+v", status, got)
		}
	}
	if err = svc.RemoveIAMGroupMember(ctx, group.ID, first, actor); err != nil {
		t.Fatal(err)
	}
	if got := svc.EvaluateClusterAction(1, "dev-trade", "resource:logs", username); got.Decision != Deny {
		t.Fatalf("membership removal: %+v", got)
	}
	if _, err = q.Exec(ctx, "UPDATE iam_bindings SET expires_at=now() WHERE id=$1", binding.ID); err != nil {
		t.Fatal(err)
	}
	if got := svc.EvaluateClusterAction(1, "dev-trade", "resource:logs", "group_test_second"); got.Decision != Deny {
		t.Fatalf("binding expiry: %+v", got)
	}
	if err = svc.DeleteIAMGroup(ctx, group.ID, actor); err != nil {
		t.Fatal(err)
	}
	audit := svc.ListAuditLogs()
	if len(audit) == 0 || audit[0].Action != "iam.group.delete" || audit[0].Actor != actor.Username {
		t.Fatal("missing group deletion audit")
	}
	if _, err = svc.GetIAMGroup(ctx, group.ID); !errors.Is(err, ErrIAMNotFound) {
		t.Fatalf("deleted group: %v", err)
	}
	var count int
	if err = q.QueryRow(ctx, `SELECT (SELECT count(*) FROM iam_group_members WHERE group_id=$1)
   +(SELECT count(*) FROM iam_bindings WHERE id=$2)`, group.ID, binding.ID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("cascade: count=%d err=%v", count, err)
	}
}
