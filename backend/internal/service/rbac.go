package service

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/util/validation"
)

const (
	PermAppRead            = "app:read"
	PermAppCreate          = "app:create"
	PermAppEditNonprod     = "app:edit_nonprod"
	PermAppEditProd        = "app:edit_prod"
	PermPipelineRun        = "pipeline:run"
	PermReleaseApprove     = "release:approve"
	PermReleaseRollback    = "release:rollback"
	PermSwimlaneManage     = "swimlane:manage"
	PermDriftSync          = "drift:sync"
	PermNSRead             = "cluster:ns:read"
	PermNonprodLogs        = "cluster:nonprod:logs"
	PermNonprodExec        = "cluster:nonprod:exec"
	PermNonprodEditConfig  = "cluster:nonprod:edit_config"
	PermNonprodWorkloadOps = "cluster:nonprod:workload_ops"
	PermNonprodApplyDelete = "cluster:nonprod:apply_delete"
	PermProdLogs           = "cluster:prod:logs"
	PermProdWorkloadOps    = "cluster:prod:workload_ops"
	PermProdExec           = "cluster:prod:exec"
	PermProdApplyDelete    = "cluster:prod:apply_delete"
	PermClusterAdmin       = "cluster:admin"
	PermOrgManage          = "org:manage"
	PermSettingsManage     = "settings:manage"
	PermAuditRead          = "audit:read"
)

type PermissionDefinition struct {
	Code            string `json:"code"`
	Group           string `json:"group"`
	GroupLabel      string `json:"group_label"`
	Label           string `json:"label"`
	Description     string `json:"description"`
	SupportsApprove bool   `json:"supports_approve"`
}

func PermissionCatalog() []PermissionDefinition {
	return []PermissionDefinition{
		{"app:read", "apps", "应用与交付", "查看应用", "读取应用与交付记录", false},
		{"app:create", "apps", "应用与交付", "创建应用", "在项目内创建服务", false},
		{"app:edit_meta", "apps", "应用与交付", "编辑应用", "修改应用信息和归属", false},
		{"pipeline:edit", "apps", "应用与交付", "编辑流水线", "更新构建脚本与发布流程", false},
		{"pipeline:run", "apps", "应用与交付", "运行流水线", "触发或取消流水线", false},
		{"release:deploy", "apps", "应用与交付", "执行发布", "部署指定制品", true},
		{"release:approve", "apps", "应用与交付", "审批发布", "签署或驳回发布步骤", false},
		{"release:rollback", "apps", "应用与交付", "发布回滚", "恢复历史版本", false},
		{"swimlane:manage", "apps", "应用与交付", "管理泳道", "创建、更新或清理泳道", false},
		{"resource:read", "resources", "资源操作", "读取资源", "查看资源、事件与脱敏配置", false},
		{"resource:logs", "resources", "资源操作", "查看日志", "读取容器历史和实时日志", false},
		{"resource:exec", "resources", "资源操作", "容器终端", "连接容器交互终端", true},
		{"resource:scale", "resources", "资源操作", "扩缩容", "调整工作负载副本数", true},
		{"resource:restart", "resources", "资源操作", "滚动重启", "重启工作负载", false},
		{"resource:delete_pod", "resources", "资源操作", "删除容器组", "删除指定容器组以触发重建", false},
		{"resource:edit_compute", "resources", "资源操作", "资源配额", "修改计算资源请求和上限", true},
		{"resource:edit_env", "resources", "资源操作", "环境变量", "修改容器环境变量", true},
		{"resource:edit_workload_spec", "resources", "资源操作", "工作负载规格", "修改其他部署规格", false},
		{"resource:configmap_write", "resources", "资源操作", "写入配置", "创建和更新配置映射", true},
		{"resource:secret_rotate", "resources", "资源操作", "轮换密钥", "创建或更新密钥", false},
		{"resource:pvc_create", "resources", "资源操作", "创建存储卷", "创建持久卷声明", false},
		{"resource:pvc_mount", "resources", "资源操作", "挂载存储卷", "将卷挂载到工作负载", false},
		{"resource:service_write", "resources", "资源操作", "写入服务", "配置服务和端口", false},
		{"resource:ingress_write", "resources", "资源操作", "写入入口", "配置入口路由", false},
		{"resource:delete", "resources", "资源操作", "删除资源", "删除容器组以外的资源", false},
		{"cluster:add", "cluster_ops", "集群运维", "接入集群", "注册集群连接", false},
		{"cluster:test", "cluster_ops", "集群运维", "测试集群", "验证集群连通性", false},
		{"cluster:delete", "cluster_ops", "集群运维", "移除集群", "删除集群连接", false},
		{"cluster:namespace_create", "cluster_ops", "集群运维", "创建命名空间", "新增业务命名空间", false},
		{"cluster:quota_manage", "cluster_ops", "集群运维", "管理配额", "配置命名空间配额", false},
		{"cluster:node_cordon", "cluster_ops", "集群运维", "节点调度", "禁止或恢复节点调度", false},
		{"cluster:yaml_apply", "cluster_ops", "集群运维", "下发清单", "应用经授权的资源清单", false},
		{"cluster:drift_sync", "cluster_ops", "集群运维", "同步期望态", "下发平台配置到集群", false},
		{"cluster:drift_adopt", "cluster_ops", "集群运维", "接纳线上配置", "将线上设置同步回平台", false},
		{"env_catalog:manage", "governance", "平台治理", "环境目录", "维护标准环境", false},
		{"registry:manage", "governance", "平台治理", "镜像仓库", "维护仓库连接与凭据", false},
		{"git_webhook:manage", "governance", "平台治理", "代码集成", "管理代码凭据和回调", false},
		{"notify:manage", "governance", "平台治理", "通知渠道", "管理和测试通知渠道", false},
		{"freeze:manage", "governance", "平台治理", "生产封网", "开启或解除封网", false},
		{"sso:manage", "governance", "平台治理", "身份集成", "管理单点登录配置", false},
		{"org_team:manage", "governance", "平台治理", "组织团队", "管理项目、团队与交接", false},
		{"member:manage", "governance", "平台治理", "成员管理", "管理成员生命周期", false},
		{"role:define", "governance", "平台治理", "角色定义", "维护角色规则", false},
		{"role:assign", "governance", "平台治理", "分配角色", "调整成员角色", false},
		{"grant:manage", "governance", "平台治理", "临时授权", "管理命名空间授权", false},
		{"approval_policy:manage", "governance", "平台治理", "审批策略", "维护审批流程与约束", false},
		{"change:approve", "governance", "平台治理", "变更审批", "签署或驳回变更工单", false},
		{"audit:read", "governance", "平台治理", "审计记录", "查询操作审计日志", false},
	}
}

type RoleDefinition struct {
	Code          string                 `json:"code"`
	Name          string                 `json:"name"`
	Description   string                 `json:"description"`
	Rules         map[string]ActionState `json:"rules"`
	ProdRules     map[string]ActionState `json:"prod_rules"`
	Permissions   []string               `json:"permissions"`
	AllNamespaces bool                   `json:"all_namespaces"`
	IsBuiltin     bool                   `json:"is_builtin"`
	CreatedAt     time.Time              `json:"created_at"`
	UpdatedAt     time.Time              `json:"updated_at"`
}

type CreateRoleRequest struct {
	Code        string                 `json:"code"`
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Rules       map[string]ActionState `json:"rules"`
	ProdRules   map[string]ActionState `json:"prod_rules"`
	Permissions []string               `json:"permissions"`
}
type UpdateRoleRequest = CreateRoleRequest

func (s *KubeDockService) roleLocked(code string) *RoleDefinition {
	for i := range s.roles {
		if s.roles[i].Code == code {
			return &s.roles[i]
		}
	}
	return nil
}

func (s *KubeDockService) hasPermissionLocked(actor, permission string) bool {
	m, ok := s.activeMemberLocked(actor)
	if !ok {
		return false
	}
	enforcer, err := s.iamEnforcerLocked(m.Username)
	if err != nil {
		return false
	}
	if state, _ := enforcer.decision(permission, "global", "", permission == PermAppEditProd, time.Now()); state != "" {
		return state == Allow
	}
	r := s.roleLocked(string(m.Role))
	if r == nil {
		return false
	}
	if permission == PermClusterAdmin {
		return r.AllNamespaces
	}
	return r.Rules[permission] == Allow
}

func (s *KubeDockService) HasPermission(actor, permission string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.hasPermissionLocked(actor, permission)
}

func (r RoleDefinition) clone() RoleDefinition {
	r.Rules = maps.Clone(r.Rules)
	r.ProdRules = maps.Clone(r.ProdRules)
	r.Permissions = slices.Clone(r.Permissions)
	return r
}

func (s *KubeDockService) ListRoles() []RoleDefinition {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]RoleDefinition, 0, len(s.roles))
	for _, r := range s.roles {
		out = append(out, r.clone())
	}
	return out
}

var roleSlug = regexp.MustCompile("^[a-z][a-z0-9_-]{1,31}$")

// Keep the permission check, state change and audit in one critical section.
func (s *KubeDockService) changeRBAC(actor, action, target string, grant bool, change func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	name, role := s.resolveActorLocked(actor)
	var err error
	perm := "role:define"
	if grant {
		perm = "grant:manage"
	} else if action == "update_member_role" {
		perm = "role:assign"
	}
	if s.hasPermissionLocked(actor, perm) {
		err = change()
	} else {
		err = errors.New("权限不足：无权管理此授权")
	}
	if err != nil {
		s.recordAuditLocked(name, role, action, target, "blocked", err.Error())
		return err
	}
	s.recordAuditLocked(name, role, action, target, "allowed", "授权变更成功")
	s.persistAsyncLocked()
	return nil
}

func (s *KubeDockService) CreateRole(req CreateRoleRequest, actor string) (*RoleDefinition, error) {
	var result *RoleDefinition
	err := s.changeRBAC(actor, "create_role", "role/"+req.Code, false, func() error {
		if !roleSlug.MatchString(req.Code) || strings.TrimSpace(req.Name) == "" {
			return errors.New("角色名称不能为空，代码须以小写字母开头，长度为 2 至 32 位，仅支持小写字母、数字、下划线和连字符")
		}
		if s.roleLocked(req.Code) != nil {
			return errors.New("角色代码已存在")
		}
		now := time.Now()
		r := RoleDefinition{Code: req.Code, Name: strings.TrimSpace(req.Name), Description: req.Description, CreatedAt: now, UpdatedAt: now}
		if err := s.setRulesLocked(actor, &r, req); err != nil {
			return err
		}
		s.roles = append(s.roles, r.clone())
		result = &r
		return nil
	})
	return result, err
}

func (s *KubeDockService) UpdateRole(code string, req UpdateRoleRequest, actor string) (*RoleDefinition, error) {
	var result *RoleDefinition
	err := s.changeRBAC(actor, "update_role", "role/"+code, false, func() error {
		r := s.roleLocked(code)
		if r == nil {
			return errors.New("角色不存在")
		}
		if req.Code != "" && req.Code != code {
			return errors.New("角色代码不可修改")
		}
		if code == "platform_admin" {
			return errors.New("平台管理员不可修改")
		}
		if err := s.setRulesLocked(actor, r, req); err != nil {
			return err
		}
		if name := strings.TrimSpace(req.Name); name != "" {
			r.Name = name
		}
		r.Description = req.Description
		r.UpdatedAt = time.Now()
		cp := r.clone()
		result = &cp
		return nil
	})
	return result, err
}

func (s *KubeDockService) DeleteRole(code, actor string) error {
	return s.changeRBAC(actor, "delete_role", "role/"+code, false, func() error {
		r := s.roleLocked(code)
		if r == nil {
			return errors.New("角色不存在")
		}
		if r.IsBuiltin {
			return errors.New("不能删除内置角色")
		}
		for _, m := range s.members {
			if string(m.Role) == code {
				return errors.New("仍有成员使用此角色")
			}
		}
		for _, g := range s.clusterGrants {
			if g.RoleCode == code {
				return errors.New("请先撤销使用此角色的命名空间授权")
			}
		}
		s.roles = slices.DeleteFunc(s.roles, func(r RoleDefinition) bool { return r.Code == code })
		return nil
	})
}

func (s *KubeDockService) lastAdminLocked(m TeamMember) bool {
	if m.Status != "active" || m.Role != RolePlatformAdmin {
		return false
	}
	for _, other := range s.members {
		if other.ID != m.ID && other.Status == "active" && other.Role == RolePlatformAdmin {
			return false
		}
	}
	return true
}

func (s *KubeDockService) UpdateMemberRole(memberID int64, roleCode, actor string) (*TeamMember, error) {
	var result *TeamMember
	err := s.changeRBAC(actor, "update_member_role", fmt.Sprintf("member/%d/role/%s", memberID, roleCode), false, func() error {
		if s.roleLocked(roleCode) == nil {
			return errors.New("角色不存在")
		}
		for i, m := range s.members {
			if m.ID != memberID {
				continue
			}
			if admin, _ := s.activeMemberLocked(actor); admin.Role != RolePlatformAdmin && (m.Role == RolePlatformAdmin || admin.ProjectScope != "*" && admin.ProjectScope != m.ProjectScope) {
				return errors.New("权限不足：不能跨范围分配角色")
			}
			if err := s.delegateLocked(actor, s.roleLocked(roleCode), m.Username); err != nil {
				return err
			}
			if Role(roleCode) != RolePlatformAdmin && s.lastAdminLocked(m) {
				return errors.New("必须保留至少一名在职平台管理员")
			}
			m.Role = Role(roleCode)
			s.members[i] = m
			m.OwnedApps = slices.Clone(m.OwnedApps)
			result = &m
			return nil
		}
		return errors.New("成员不存在")
	})
	return result, err
}

type ClusterNamespaceGrant struct {
	ID          int64      `json:"id"`
	ClusterID   int64      `json:"cluster_id"`
	ClusterName string     `json:"cluster_name"`
	Namespace   string     `json:"namespace"`
	SubjectType string     `json:"subject_type"`
	SubjectID   string     `json:"subject_id"`
	SubjectName string     `json:"subject_name"`
	RoleCode    string     `json:"role_code"`
	Reason      string     `json:"reason"`
	GrantedBy   string     `json:"granted_by"`
	ExpiresAt   *time.Time `json:"expires_at"`
	CreatedAt   time.Time  `json:"created_at"`
	Expired     bool       `json:"expired"`
}

type CreateClusterGrantRequest struct {
	ClusterID   int64      `json:"cluster_id"`
	Namespace   string     `json:"namespace"`
	SubjectType string     `json:"subject_type"`
	SubjectID   string     `json:"subject_id"`
	RoleCode    string     `json:"role_code"`
	Reason      string     `json:"reason"`
	TTLHours    int        `json:"ttl_hours"`
	ExpiresAt   *time.Time `json:"expires_at"`
}

func cloneTime(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	cp := *t
	return &cp
}

func (s *KubeDockService) ListClusterGrants(clusterID int64) []ClusterNamespaceGrant {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []ClusterNamespaceGrant{}
	now := time.Now()
	for _, g := range s.clusterGrants {
		if clusterID > 0 && g.ClusterID != clusterID {
			continue
		}
		g.ExpiresAt = cloneTime(g.ExpiresAt)
		g.Expired = g.ExpiresAt != nil && !now.Before(*g.ExpiresAt)
		out = append(out, g)
	}
	return out
}

func (s *KubeDockService) CreateClusterGrant(req CreateClusterGrantRequest, actor string) (*ClusterNamespaceGrant, error) {
	var result *ClusterNamespaceGrant
	target := fmt.Sprintf("cluster/%d/%s/%s/%s/role/%s", req.ClusterID, req.Namespace, req.SubjectType, req.SubjectID, req.RoleCode)
	err := s.changeRBAC(actor, "create_cluster_grant", target, true, func() error {
		c, _, _ := s.clusterByIDLocked(req.ClusterID)
		if c.ID == 0 {
			return errors.New("集群不存在")
		}
		if len(validation.IsDNS1123Label(req.Namespace)) != 0 || isSystemNamespace(req.Namespace) {
			return errors.New("命名空间无效或受系统保护")
		}
		if s.roleLocked(req.RoleCode) == nil {
			return errors.New("角色不存在")
		}
		if err := s.delegateLocked(actor, s.roleLocked(req.RoleCode), req.SubjectID); err != nil {
			return err
		}
		m, _ := s.activeMemberLocked(actor)
		if m.Role != RolePlatformAdmin {
			p, e := s.resolveClusterPermissionsLocked(req.ClusterID, actor)
			if e != nil || (!p.AllNamespaces && (!p.Namespaces[req.Namespace].CanRead || p.Namespaces[req.Namespace].shared || p.Namespaces[req.Namespace].ExpiresAt != nil)) || req.SubjectType == "team" && req.SubjectID == m.TeamID {
				return errors.New("权限不足：禁止超范围或向自身授权")
			}
		}
		subject := ""
		switch req.SubjectType {
		case "member":
			if m, ok := s.activeMemberLocked(req.SubjectID); ok && m.Username == req.SubjectID {
				subject = m.DisplayName
			}
		case "team":
			for _, t := range s.teams {
				if t.ID == req.SubjectID {
					subject = t.Name
					break
				}
			}
		}
		if subject == "" {
			return errors.New("授权对象必须为在职成员账号或有效团队 ID")
		}
		now := time.Now()
		expiry := cloneTime(req.ExpiresAt)
		if req.TTLHours < 0 || req.TTLHours > int((1<<63-1)/time.Hour) || expiry != nil && (req.TTLHours != 0 || !expiry.After(now)) {
			return errors.New("请指定有效时长或未来的过期时间")
		}
		if req.TTLHours > 0 {
			t := now.Add(time.Duration(req.TTLHours) * time.Hour)
			expiry = &t
		}
		s.lastGrantID++
		g := ClusterNamespaceGrant{
			ID: s.lastGrantID, ClusterID: c.ID, ClusterName: c.Name, Namespace: req.Namespace,
			SubjectType: req.SubjectType, SubjectID: req.SubjectID, SubjectName: subject, RoleCode: req.RoleCode,
			Reason: strings.TrimSpace(req.Reason), GrantedBy: actor, CreatedAt: now, ExpiresAt: expiry,
		}
		s.clusterGrants = append(s.clusterGrants, g)
		g.ExpiresAt = cloneTime(expiry)
		result = &g
		return nil
	})
	return result, err
}

func (s *KubeDockService) RevokeClusterGrant(grantID int64, actor string) error {
	return s.revokeClusterGrant(0, grantID, actor)
}

func (s *KubeDockService) RevokeGrantInCluster(clusterID, grantID int64, actor string) error {
	if clusterID <= 0 {
		return errors.New("集群 ID 无效")
	}
	return s.revokeClusterGrant(clusterID, grantID, actor)
}

func (s *KubeDockService) revokeClusterGrant(clusterID, grantID int64, actor string) error {
	return s.changeRBAC(actor, "revoke_cluster_grant", fmt.Sprintf("grant/%d", grantID), true, func() error {
		for i, g := range s.clusterGrants {
			if g.ID == grantID && (clusterID == 0 || clusterID == g.ClusterID) {
				s.clusterGrants = slices.Delete(s.clusterGrants, i, i+1)
				return nil
			}
		}
		return errors.New("授权不存在")
	})
}

type NamespaceCapabilities struct {
	Actions     map[string]PolicyDecision `json:"actions"`
	shared      bool
	deployments map[string]string
	states      map[string]ActionState

	Namespace      string     `json:"namespace"`
	EnvTier        string     `json:"env_tier"`
	Sources        []string   `json:"sources"`
	CanRead        bool       `json:"can_read"`
	CanLogs        bool       `json:"can_logs"`
	CanExec        bool       `json:"can_exec"`
	CanEditConfig  bool       `json:"can_edit_config"`
	CanWorkloadOps bool       `json:"can_workload_ops"`
	CanApplyDelete bool       `json:"can_apply_delete"`
	ExpiresAt      *time.Time `json:"expires_at"`
}

type ClusterPermissionSummary struct {
	iam                 IAMEnforcer
	legacyAllNamespaces bool
	prodCluster         bool
	iamClusterAdmin     ActionState
	ClusterID           int64                            `json:"cluster_id"`
	ClusterName         string                           `json:"cluster_name"`
	Actor               string                           `json:"actor"`
	RoleCode            string                           `json:"role_code"`
	RoleName            string                           `json:"role_name"`
	Permissions         []string                         `json:"permissions"`
	IsClusterAdmin      bool                             `json:"is_cluster_admin"`
	AllNamespaces       bool                             `json:"all_namespaces"`
	Namespaces          map[string]NamespaceCapabilities `json:"namespaces"`
}

func (s *KubeDockService) ResolveClusterPermissions(clusterID int64, actor string) (*ClusterPermissionSummary, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.resolveClusterPermissionsLocked(clusterID, actor)
}

// ResolveClusterPermissionsContext enriches admin cluster permission summaries with live
// Kubernetes namespaces so newly created or unmanaged namespaces receive server decisions.
func (s *KubeDockService) ResolveClusterPermissionsContext(ctx context.Context, clusterID int64, actor string) (*ClusterPermissionSummary, error) {
	s.mu.RLock()
	p, err := s.resolveClusterPermissionsLocked(clusterID, actor)
	_, d, _ := s.clusterByIDLocked(clusterID)
	s.mu.RUnlock()
	if err != nil || p == nil || !p.AllNamespaces || d == nil {
		return p, err
	}
	qctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	liveNS, listErr := d.ListNamespaces(qctx)
	if listErr != nil || len(liveNS) == 0 {
		return p, nil
	}
	targets := make([]string, 0, len(liveNS))
	for _, ns := range liveNS {
		targets = append(targets, ns.Name)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.resolveClusterPermissionsLocked(clusterID, actor, targets...)
}

func (s *KubeDockService) resolveClusterPermissionsLocked(clusterID int64, actor string, targets ...string) (*ClusterPermissionSummary, error) {
	c, _, err := s.clusterByIDLocked(clusterID)
	if c.ID == 0 {
		return nil, err
	}
	p := &ClusterPermissionSummary{ClusterID: c.ID, ClusterName: c.Name, Actor: actor, Permissions: []string{}, Namespaces: map[string]NamespaceCapabilities{}}
	// resolveActorLocked defaults unknown users to viewer. Only accept a live identity.
	m, ok := s.activeMemberLocked(actor)
	if !ok {
		return p, nil
	}
	enforcer, iamErr := s.iamEnforcerLocked(m.Username)
	if iamErr != nil || enforcer.Status == "disabled" || enforcer.Status == "departed" {
		return p, nil
	}
	p.iam = enforcer
	p.prodCluster = c.Environment == "prod"
	clusterRef := fmt.Sprint(clusterID)
	now := time.Now()
	p.iamClusterAdmin, _ = enforcer.decision(PermClusterAdmin, "cluster", clusterRef, p.prodCluster, now)
	r := s.roleLocked(string(m.Role))
	if r == nil {
		return p, nil
	}
	p.Actor, p.RoleCode, p.RoleName, p.Permissions = m.Username, r.Code, r.Name, slices.Clone(r.Permissions)
	p.IsClusterAdmin = r.AllNamespaces
	p.AllNamespaces = p.IsClusterAdmin
	p.legacyAllNamespaces = p.AllNamespaces
	for _, b := range enforcer.Bindings {
		if b.ScopeType == "namespace" && !strings.HasPrefix(b.ScopeRef, clusterRef+"/") {
			continue
		}
		if b.ScopeType != "namespace" && !iamScopeMatches(b, "cluster", clusterRef) {
			continue
		}
		role := s.roleLocked(b.RoleID)
		if role != nil && (iamRules(*role, "resource:read", false) == Deny || iamRules(*role, "resource:read", true) == Deny) {
			p.AllNamespaces = false
		}
	}
	prod := map[string]bool{}
	bindings := map[string]map[string]*AppSummary{}
	projects := map[string]bool{}
	for _, app := range s.apps {
		for _, env := range app.Environments {
			if env.Cluster == c.Name {
				projects[app.ProjectCode] = true
				if bindings[env.Namespace] == nil {
					bindings[env.Namespace] = map[string]*AppSummary{}
				}
				bindings[env.Namespace][app.Code] = app
				if env.Code == "prod" {
					prod[env.Namespace] = true
				}
			}
		}
	}
	// Resolve the tier across all bindings before merging any rights. A shared
	// production binding must always outweigh a non-production one.
	merge := func(ns, source string, role *RoleDefinition, expiry *time.Time) {
		if ns == "" || isSystemNamespace(ns) && !p.IsClusterAdmin {
			return
		}
		cap := p.Namespaces[ns]
		cap.Namespace = ns
		if p.IsClusterAdmin {
			source = "admin"
		}
		if !slices.Contains(cap.Sources, source) {
			cap.Sources = append(cap.Sources, source)
		}
		if expiry != nil && (cap.ExpiresAt == nil || expiry.Before(*cap.ExpiresAt)) {
			cap.ExpiresAt = cloneTime(expiry)
		}
		tier := "nonprod"
		if isSystemNamespace(ns) {
			tier = "system"
		} else if c.Environment == "prod" || strings.HasPrefix(ns, "prod-") || prod[ns] {
			tier = "prod"
		}
		cap.EnvTier = tier
		if cap.states == nil {
			cap.states = map[string]ActionState{}
			cap.Actions = map[string]PolicyDecision{}
		}
		for _, item := range PermissionCatalog() {
			code := item.Code
			if item.Group != "resources" && code != "cluster:yaml_apply" {
				continue
			}
			v := role.state(code, tier)
			if r.state(code, tier) == Deny {
				v = Deny
			}
			until := cap.Actions[code].ExpiresAt
			if v != "" && strict(cap.states[code], v) == v {
				if cap.states[code] != v || expiry == nil || until != nil && expiry.After(*until) {
					until = expiry
				}
			}
			cap.states[code] = strict(cap.states[code], v)
			if state, expires := enforcer.decision(code, "namespace", clusterRef+"/"+ns, tier == "prod", now); state != "" {
				cap.states[code], until = state, expires
				if r.state(code, tier) == Deny {
					cap.states[code] = Deny
				}
			}
			if tier == "system" && code != "resource:read" && code != "resource:logs" {
				cap.states[code] = Deny
			}
			at := ""
			for _, a := range bindings[ns] {
				if at == "" || a.Tier < at {
					at = a.Tier
				}
			}
			d := s.decideLocked(cap.states[code], code, tier, at, until)
			for _, a := range bindings[ns] {
				if other := s.decideLocked(cap.states[code], code, tier, a.Tier, until); other.Decision != d.Decision && strict(d.Decision, other.Decision) == other.Decision {
					d = other
				}
			}
			cap.Actions[code] = d
		}
		ok := func(c string) bool { return cap.Actions[c].Decision == Allow }
		cap.CanRead = ok("resource:read")
		cap.CanExec = ok("resource:exec")
		cap.CanLogs = ok("resource:logs")
		cap.CanEditConfig = ok("resource:configmap_write")
		cap.CanWorkloadOps = ok("resource:scale") && ok("resource:restart") && ok("resource:delete_pod")
		cap.CanApplyDelete = cap.CanEditConfig && ok("resource:delete_pod") && ok("cluster:yaml_apply") && ok("resource:delete") && ok("resource:secret_rotate") && ok("resource:pvc_create") && ok("resource:service_write") && ok("resource:ingress_write") && ok("resource:edit_workload_spec")
		if len(bindings[ns]) > 1 && !p.AllNamespaces {
			cap.shared = true
			cap.deployments = map[string]string{}
			for _, a := range bindings[ns] {
				if scopedApp(m, a) {
					for _, e := range a.Environments {
						if e.Cluster == c.Name && e.Namespace == ns {
							n := workload(a, &e)
							if _, exists := cap.deployments[n]; exists {
								cap.deployments[n] = ""
							} else {
								cap.deployments[n] = a.Code
							}
						}
					}
				}
			}
		}
		p.Namespaces[ns] = cap
	}
	if p.IsClusterAdmin {
		for _, ns := range targets {
			merge(ns, "admin", r, nil)
		}
		for ns := range bindings {
			merge(ns, "admin", r, nil)
		}
		for _, ns := range []string{"default", "kube-system", "kube-public", "kube-node-lease"} {
			merge(ns, "admin", r, nil)
		}
	}
	for _, app := range s.apps {
		team := m.TeamID != "" && (app.PrimaryTeamID == m.TeamID || slices.Contains(app.CollabTeamIDs, m.TeamID))
		owner := func(name string) bool { return name != "" && (name == m.Username || name == m.DisplayName) }
		for _, env := range app.Environments {
			if env.Cluster != c.Name {
				continue
			}
			if team || p.IsClusterAdmin {
				merge(env.Namespace, "team", r, nil)
			}
			if owner(app.PrimaryOwner) || owner(app.BackupOwner) {
				merge(env.Namespace, "owner", r, nil)
			}
		}
	}
	codes := append(s.boundEnvCodesLocked(c.Name), c.Environment)
	for _, project := range s.projects {
		if !p.IsClusterAdmin && (m.ProjectScope == "" || m.ProjectScope != project.Code) {
			continue
		}
		for _, ns := range project.Namespaces {
			prefix, _, found := strings.Cut(ns, "-")
			if projects[project.Code] || found && slices.Contains(codes, prefix) {
				merge(ns, "project", r, nil)
			}
		}
	}
	for _, g := range s.clusterGrants {
		if g.ClusterID != clusterID || g.ExpiresAt != nil && !now.Before(*g.ExpiresAt) {
			continue
		}
		if (g.SubjectType == "member" && g.SubjectID == m.Username) || (g.SubjectType == "team" && m.TeamID != "" && g.SubjectID == m.TeamID) {
			if gr := s.roleLocked(g.RoleCode); gr != nil {
				merge(g.Namespace, "grant", gr, g.ExpiresAt)
			}
		}
	}
	if len(enforcer.Bindings) > 0 {
		candidates := append([]string{}, targets...)
		for ns := range bindings {
			candidates = append(candidates, ns)
		}
		for _, b := range enforcer.Bindings {
			if ns, ok := strings.CutPrefix(b.ScopeRef, clusterRef+"/"); ok && b.ScopeType == "namespace" {
				candidates = append(candidates, ns)
			}
		}
		for _, ns := range candidates {
			if _, ok := p.Namespaces[ns]; ok || len(validation.IsDNS1123Label(ns)) != 0 {
				continue
			}
			for _, b := range enforcer.Bindings {
				if iamScopeMatches(b, "namespace", clusterRef+"/"+ns) {
					merge(ns, b.InheritedFrom, &RoleDefinition{}, nil)
					break
				}
			}
		}
	}
	return p, nil
}

func (p *ClusterPermissionSummary) canRead(ns string) bool {
	if cap, ok := p.Namespaces[ns]; ok {
		return cap.CanRead
	}
	if !isSystemNamespace(ns) || p.IsClusterAdmin {
		prod := p.prodCluster || strings.HasPrefix(ns, "prod-")
		if state, _ := p.iam.decision("resource:read", "namespace", fmt.Sprintf("%d/%s", p.ClusterID, ns), prod, time.Now()); state != "" {
			return state == Allow
		}
	}
	return (p.legacyAllNamespaces || p.AllNamespaces) && slices.Contains(p.Permissions, "resource:read")
}

func (p *ClusterPermissionSummary) authorize(ns, action string) error {
	denied := fmt.Errorf("权限不足：无权在集群 %s 的命名空间 %q 执行 %s", p.ClusterName, ns, action)
	if action == "cluster_admin" {
		if (p.iamClusterAdmin == Allow || p.iamClusterAdmin == "" && p.IsClusterAdmin) && !isSystemNamespace(ns) {
			return nil
		}
		return errors.New("权限不足：此操作需要集群管理权限且不能修改系统命名空间")
	}
	if len(validation.IsDNS1123Label(ns)) != 0 {
		return denied
	}
	cap := p.Namespaces[ns]
	allowed := false
	switch action {
	case "read":
		allowed = p.canRead(ns)
	case "logs":
		allowed = cap.CanLogs
	case "exec":
		allowed = cap.CanExec
	case "edit_config":
		allowed = cap.CanEditConfig
	case "workload_ops":
		allowed = cap.CanWorkloadOps
	case "apply_delete":
		allowed = cap.CanApplyDelete
	default:
		allowed = cap.Actions[action].Decision == Allow
	}
	if isSystemNamespace(ns) && action != "read" && action != "logs" && action != "resource:read" && action != "resource:logs" {
		return denied
	}
	if allowed {
		return nil
	}
	return denied
}

func (s *KubeDockService) authorizeClusterActionLocked(clusterID int64, ns, action, actor string) error {
	p, err := s.resolveClusterPermissionsLocked(clusterID, actor, ns)
	if err != nil {
		return err
	}
	if action == "cluster:node_cordon" || action == "cluster:namespace_create" {
		kind, ref := "cluster", fmt.Sprint(clusterID)
		if ns != "" {
			kind, ref = "namespace", ref+"/"+ns
		}
		prod := p.prodCluster || strings.HasPrefix(ns, "prod-") || p.Namespaces[ns].EnvTier == "prod"
		state, _ := p.iam.decision(action, kind, ref, prod, time.Now())
		if p.RoleCode != "" && !isSystemNamespace(ns) && (state == Allow || state == "" && s.hasPermissionLocked(actor, action)) {
			return nil
		}
		return errors.New("权限不足：缺少集群操作权限")
	}
	if p.Namespaces[ns].shared {
		return errors.New("权限不足：共享空间需要验证资源归属")
	}
	return p.authorize(ns, action)
}

func (s *KubeDockService) AuthorizeClusterAction(clusterID int64, namespace, action, actor string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.authorizeClusterActionLocked(clusterID, namespace, action, actor)
}

// AuditRouteAccess records the matched pattern only. URLs and bodies may contain credentials.
func (s *KubeDockService) AuditRouteAccess(m TeamMember, pattern string, allowed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if allowed {
		s.recordAuditLocked(m.DisplayName, m.Role, "route_access", pattern, "allowed", "访问权限校验通过")
	} else {
		s.recordAuditLocked(m.DisplayName, m.Role, "route_access", pattern, "blocked", "缺少访问权限")
	}
}
