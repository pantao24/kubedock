package service

import (
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"
)

type ActionState string

const (
	Allow   ActionState = "allow"
	Approve ActionState = "approve"
	Deny    ActionState = "deny"
)

func definition(code string) PermissionDefinition {
	for _, p := range PermissionCatalog() {
		if p.Code == code {
			return p
		}
	}
	return PermissionDefinition{}
}

func tiered(code string) bool {
	return strings.HasPrefix(code, "resource:") || strings.HasPrefix(code, "release:") && code != "release:approve" || strings.HasPrefix(code, "cluster:drift_") || code == "cluster:yaml_apply"
}

func (r RoleDefinition) state(code, tier string) ActionState {
	if tier == "prod" && tiered(code) {
		return r.ProdRules[code]
	}
	return r.Rules[code]
}

func (r *RoleDefinition) project() {
	r.Permissions = []string{}
	for _, p := range PermissionCatalog() {
		if r.Rules[p.Code] == Allow {
			r.Permissions = append(r.Permissions, p.Code)
		}
	}
}

func allow(m map[string]ActionState, codes string) {
	for _, c := range strings.Fields(codes) {
		m[c] = Allow
	}
}

func builtinRoles() []RoleDefinition {
	now := time.Now()
	var out []RoleDefinition
	for i, code := range []string{"platform_admin", "app_owner", "developer", "viewer"} {
		r := RoleDefinition{Code: code, Name: []string{"平台管理员", "应用负责人", "开发人员", "观察员"}[i], Description: []string{"管理平台与集群", "负责应用交付和变更审批", "开发调试并申请生产扩缩容", "只读访问授权资源"}[i], IsBuiltin: true, CreatedAt: now, UpdatedAt: now, Rules: map[string]ActionState{}, ProdRules: map[string]ActionState{}, AllNamespaces: i == 0}
		allow(r.Rules, "app:read resource:read")
		allow(r.ProdRules, "resource:read")
		switch i {
		case 0, 1:
			for _, p := range PermissionCatalog() {
				if i == 0 || p.Group == "apps" || p.Group == "resources" {
					r.Rules[p.Code] = Allow
				}
				if i == 0 && tiered(p.Code) {
					r.ProdRules[p.Code] = Allow
				}
			}
			if i == 1 {
				allow(r.Rules, "cluster:yaml_apply cluster:drift_sync change:approve audit:read")
				allow(r.ProdRules, "resource:logs resource:restart release:rollback")
				r.ProdRules["resource:scale"] = Approve
				r.ProdRules["release:deploy"] = Approve
			}
		case 2:
			allow(r.Rules, "resource:logs resource:exec resource:scale resource:restart resource:delete_pod resource:edit_compute resource:edit_env resource:configmap_write pipeline:run swimlane:manage")
			allow(r.ProdRules, "resource:logs")
			r.ProdRules["resource:scale"] = Approve
		case 3:
			allow(r.Rules, "audit:read")
		}
		r.project()
		out = append(out, r)
	}
	return out
}

// Legacy role scopes are carried over without granting new approval authority.
func migrateRoles(rs []RoleDefinition) {
	for i := range rs {
		r := &rs[i]
		if r.Rules != nil {
			continue
		}
		if r.Code == "platform_admin" {
			admin := builtinRoles()[0]
			r.Rules, r.ProdRules, r.AllNamespaces = admin.Rules, admin.ProdRules, true
			r.project()
			continue
		}
		r.Rules = map[string]ActionState{}
		r.ProdRules = map[string]ActionState{}
		for _, c := range r.Permissions {
			m := r.Rules
			if strings.HasPrefix(c, "cluster:prod:") || c == PermAppEditProd {
				m = r.ProdRules
			}
			switch c {
			case PermClusterAdmin:
				r.AllNamespaces = true
				for _, p := range PermissionCatalog() {
					if p.Group == "resources" || p.Group == "cluster_ops" && p.Code != "cluster:quota_manage" && !strings.HasPrefix(p.Code, "cluster:drift_") {
						if p.Code != "resource:pvc_mount" {
							r.Rules[p.Code] = Allow
							if tiered(p.Code) {
								r.ProdRules[p.Code] = Allow
							}
						}
					}
				}
			case PermOrgManage:
				allow(m, "role:define role:assign grant:manage")
			case PermAppEditNonprod, PermAppEditProd:
				allow(m, "resource:edit_compute resource:edit_env")
				if r.IsBuiltin && r.Code == "app_owner" && c == PermAppEditNonprod {
					allow(m, "app:edit_meta pipeline:edit release:deploy")
				}
			case PermNonprodLogs, PermProdLogs:
				allow(m, "resource:logs")
			case PermNonprodExec, PermProdExec:
				allow(m, "resource:exec")
			case PermNonprodWorkloadOps, PermProdWorkloadOps:
				allow(m, "resource:scale resource:restart resource:delete_pod")
			case PermNonprodEditConfig:
				allow(m, "resource:configmap_write")
			case PermNonprodApplyDelete, PermProdApplyDelete:
				allow(m, "cluster:yaml_apply resource:delete resource:delete_pod resource:secret_rotate resource:pvc_create resource:service_write resource:ingress_write resource:edit_workload_spec")
				if c == PermProdApplyDelete {
					allow(m, "resource:configmap_write")
				}
			case PermNSRead:
				allow(m, "resource:read")
				allow(r.ProdRules, "resource:read")
			case PermDriftSync:
				allow(m, "cluster:drift_sync")
			case PermReleaseRollback:
				allow(m, c)
				if r.Code == "app_owner" {
					allow(r.ProdRules, c)
				}
			case PermAppRead, PermAppCreate, PermPipelineRun, PermReleaseApprove, PermSwimlaneManage, PermAuditRead:
				allow(m, c)
			}
		}
		r.project()
	}
}

func (s *KubeDockService) delegateLocked(actor string, r *RoleDefinition, target string) error {
	m, ok := s.activeMemberLocked(actor)
	if !ok || r == nil {
		return errors.New("权限不足：成员或角色无效")
	}
	if m.Role == RolePlatformAdmin {
		return nil
	}
	own := s.roleLocked(string(m.Role))
	if own == nil || target == m.Username || r.AllNamespaces && !own.AllNamespaces || r.Code == "platform_admin" {
		return errors.New("权限不足：不能向自身或超范围授权")
	}
	for _, p := range PermissionCatalog() {
		for _, tier := range []string{"nonprod", "prod"} {
			v, w := r.state(p.Code, tier), own.state(p.Code, tier)
			if v == Allow && w != Allow || v == Approve && w != Allow && w != Approve {
				return fmt.Errorf("权限不足：不能授予 %s", p.Code)
			}
		}
	}
	return nil
}

func (s *KubeDockService) setRulesLocked(actor string, r *RoleDefinition, q CreateRoleRequest) error {
	if q.Permissions != nil || q.Rules == nil || q.ProdRules == nil {
		return errors.New("请提交完整的 rules 和 prod_rules，旧版 permissions 仅供读取")
	}
	m, _ := s.activeMemberLocked(actor)
	if m.Role != RolePlatformAdmin {
		if string(m.Role) == r.Code {
			return errors.New("权限不足：禁止编辑自身角色")
		}
		for _, g := range s.clusterGrants {
			if g.RoleCode == r.Code && (g.SubjectType == "member" && g.SubjectID == m.Username || g.SubjectType == "team" && g.SubjectID == m.TeamID) {
				return errors.New("权限不足：禁止编辑自身授权角色")
			}
		}
	}
	for i, rules := range []map[string]ActionState{q.Rules, q.ProdRules} {
		for c, v := range rules {
			p := definition(c)
			if p.Code == "" || i == 1 && !tiered(c) || v != Allow && v != Deny && !(v == Approve && p.SupportsApprove) {
				return fmt.Errorf("无效动作或审批状态 %s", c)
			}
		}
	}
	next := *r
	next.Rules = maps.Clone(q.Rules)
	next.ProdRules = maps.Clone(q.ProdRules)
	next.project()
	if err := s.delegateLocked(actor, &next, ""); err != nil {
		return err
	}
	*r = next
	return nil
}
