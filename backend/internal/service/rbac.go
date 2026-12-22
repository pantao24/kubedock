package service

import (
	"errors"
	"fmt"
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
	Code        string `json:"code"`
	Group       string `json:"group"`
	GroupLabel  string `json:"group_label"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

func PermissionCatalog() []PermissionDefinition {
	const apps, nonprod, prod, governance = "应用与交付", "非生产集群", "生产集群", "集群与平台治理"
	return []PermissionDefinition{
		{PermAppRead, "apps", apps, "查看应用", "查看应用、流水线与发布记录"},
		{PermAppCreate, "apps", apps, "创建应用", "在项目内创建应用"},
		{PermAppEditNonprod, "apps", apps, "编辑非生产环境", "修改应用的非生产环境配置"},
		{PermAppEditProd, "apps", apps, "编辑生产环境", "修改应用的生产环境配置"},
		{PermPipelineRun, "apps", apps, "运行流水线", "触发应用流水线"},
		{PermReleaseApprove, "apps", apps, "审批发布", "批准或拒绝待审批的发布"},
		{PermReleaseRollback, "apps", apps, "回滚发布", "回滚到历史版本"},
		{PermSwimlaneManage, "apps", apps, "管理泳道", "创建、变更和清理泳道"},
		{PermDriftSync, "apps", apps, "同步配置漂移", "同步应用配置与集群实际状态"},
		{PermNSRead, "cluster_nonprod", nonprod, "查看命名空间", "查看授权范围内的资源、事件与脱敏信息"},
		{PermNonprodLogs, "cluster_nonprod", nonprod, "查看日志", "查看非生产容器历史与实时日志"},
		{PermNonprodExec, "cluster_nonprod", nonprod, "进入终端", "连接非生产容器终端"},
		{PermNonprodEditConfig, "cluster_nonprod", nonprod, "编辑配置", "创建和修改非生产 ConfigMap"},
		{PermNonprodWorkloadOps, "cluster_nonprod", nonprod, "操作工作负载", "扩缩容、重启部署和删除非生产 Pod"},
		{PermNonprodApplyDelete, "cluster_nonprod", nonprod, "下发与删除资源", "下发非生产 YAML、管理密钥和存储卷、删除资源"},
		{PermProdLogs, "cluster_prod", prod, "查看生产日志", "查看生产容器历史与实时日志"},
		{PermProdWorkloadOps, "cluster_prod", prod, "操作生产工作负载", "扩缩容、重启部署和删除生产 Pod"},
		{PermProdExec, "cluster_prod", prod, "进入生产终端", "连接生产容器终端"},
		{PermProdApplyDelete, "cluster_prod", prod, "下发与删除生产资源", "下发生产 YAML、管理配置、密钥和存储卷、删除资源"},
		{PermClusterAdmin, "governance", governance, "管理集群", "管理集群接入、节点、命名空间与资源授权"},
		{PermOrgManage, "governance", governance, "管理组织", "管理成员角色与命名空间授权"},
		{PermSettingsManage, "governance", governance, "管理平台设置", "维护平台集成与系统设置"},
		{PermAuditRead, "governance", governance, "查看审计日志", "查看平台操作与权限拦截记录"},
	}
}

type RoleDefinition struct {
	Code        string    `json:"code"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Permissions []string  `json:"permissions"`
	IsBuiltin   bool      `json:"is_builtin"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type CreateRoleRequest struct {
	Code        string   `json:"code"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
}
type UpdateRoleRequest = CreateRoleRequest

func builtinRoles() []RoleDefinition {
	now := time.Now()
	role := func(code Role, name, desc string, perms ...string) RoleDefinition {
		return RoleDefinition{string(code), name, desc, perms, true, now, now}
	}
	var all []string
	for _, p := range PermissionCatalog() {
		all = append(all, p.Code)
	}
	return []RoleDefinition{
		role(RolePlatformAdmin, "平台管理员", "管理整个平台与所有集群", all...),
		role(RoleAppOwner, "应用负责人", "管理应用交付和授权范围内的工作负载",
			PermAppRead, PermAppCreate, PermAppEditNonprod, PermAppEditProd, PermPipelineRun,
			PermReleaseApprove, PermReleaseRollback, PermSwimlaneManage, PermDriftSync,
			PermNSRead, PermNonprodLogs, PermNonprodExec, PermNonprodEditConfig,
			PermNonprodWorkloadOps, PermNonprodApplyDelete, PermProdLogs, PermProdWorkloadOps, PermAuditRead),
		role(RoleDeveloper, "开发人员", "开发调试与非生产环境运维",
			PermAppRead, PermAppEditNonprod, PermPipelineRun, PermSwimlaneManage,
			PermNSRead, PermNonprodLogs, PermNonprodExec, PermNonprodEditConfig, PermNonprodWorkloadOps, PermProdLogs),
		role(RoleViewer, "观察员", "只读查看应用、命名空间与审计日志", PermAppRead, PermNSRead, PermAuditRead),
	}
}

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
	r := s.roleLocked(string(m.Role))
	return r != nil && slices.Contains(r.Permissions, permission)
}

func (s *KubeDockService) HasPermission(actor, permission string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.hasPermissionLocked(actor, permission)
}

func (r RoleDefinition) clone() RoleDefinition {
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

func validatePermissions(codes []string) ([]string, error) {
	catalog := PermissionCatalog()
	out := []string{}
	for _, p := range catalog {
		if slices.Contains(codes, p.Code) {
			out = append(out, p.Code)
		}
	}
	for _, code := range codes {
		if !slices.Contains(out, code) {
			return nil, fmt.Errorf("未知权限代码 %q", code)
		}
	}
	return out, nil
}

// Keep the permission check, state change and audit in one critical section.
func (s *KubeDockService) changeRBAC(actor, action, target string, grant bool, change func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	name, role := s.resolveActorLocked(actor)
	var err error
	if s.hasPermissionLocked(actor, PermOrgManage) || grant && s.hasPermissionLocked(actor, PermClusterAdmin) {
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
		perms, err := validatePermissions(req.Permissions)
		if err != nil {
			return err
		}
		now := time.Now()
		r := RoleDefinition{req.Code, strings.TrimSpace(req.Name), req.Description, perms, false, now, now}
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
		if req.Permissions != nil {
			perms, err := validatePermissions(req.Permissions)
			if err != nil {
				return err
			}
			if code == string(RolePlatformAdmin) && len(perms) != len(PermissionCatalog()) {
				return errors.New("平台管理员必须保留全部权限")
			}
			r.Permissions = perms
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
	ClusterID      int64                            `json:"cluster_id"`
	ClusterName    string                           `json:"cluster_name"`
	Actor          string                           `json:"actor"`
	RoleCode       string                           `json:"role_code"`
	RoleName       string                           `json:"role_name"`
	Permissions    []string                         `json:"permissions"`
	IsClusterAdmin bool                             `json:"is_cluster_admin"`
	AllNamespaces  bool                             `json:"all_namespaces"`
	Namespaces     map[string]NamespaceCapabilities `json:"namespaces"`
}

func (s *KubeDockService) ResolveClusterPermissions(clusterID int64, actor string) (*ClusterPermissionSummary, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.resolveClusterPermissionsLocked(clusterID, actor)
}

func (s *KubeDockService) resolveClusterPermissionsLocked(clusterID int64, actor string) (*ClusterPermissionSummary, error) {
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
	r := s.roleLocked(string(m.Role))
	if r == nil {
		return p, nil
	}
	p.Actor, p.RoleCode, p.RoleName, p.Permissions = m.Username, r.Code, r.Name, slices.Clone(r.Permissions)
	p.IsClusterAdmin = slices.Contains(r.Permissions, PermClusterAdmin)
	p.AllNamespaces = p.IsClusterAdmin
	prod := map[string]bool{}
	projects := map[string]bool{}
	for _, app := range s.apps {
		for _, env := range app.Environments {
			if env.Cluster == c.Name {
				projects[app.ProjectCode] = true
				if env.Code == "prod" {
					prod[env.Namespace] = true
				}
			}
		}
	}
	// Resolve the tier across all bindings before merging any rights. A shared
	// production binding must always outweigh a non-production one.
	merge := func(ns, source string, permissions []string, expiry *time.Time) {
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
		has := func(code string) bool { return p.IsClusterAdmin || slices.Contains(permissions, code) }
		cap.CanRead = cap.CanRead || has(PermNSRead)
		switch {
		case isSystemNamespace(ns):
			cap.EnvTier = "system"
			cap.CanLogs = p.IsClusterAdmin
		case c.Environment == "prod" || strings.HasPrefix(ns, "prod-") || prod[ns]:
			cap.EnvTier = "prod"
			cap.CanLogs = cap.CanLogs || has(PermProdLogs)
			cap.CanExec = cap.CanExec || has(PermProdExec)
			cap.CanWorkloadOps = cap.CanWorkloadOps || has(PermProdWorkloadOps)
			cap.CanApplyDelete = cap.CanApplyDelete || has(PermProdApplyDelete)
			cap.CanEditConfig = cap.CanApplyDelete
		default:
			cap.EnvTier = "nonprod"
			cap.CanLogs = cap.CanLogs || has(PermNonprodLogs)
			cap.CanExec = cap.CanExec || has(PermNonprodExec)
			cap.CanWorkloadOps = cap.CanWorkloadOps || has(PermNonprodWorkloadOps)
			cap.CanApplyDelete = cap.CanApplyDelete || has(PermNonprodApplyDelete)
			cap.CanEditConfig = cap.CanEditConfig || has(PermNonprodEditConfig)
		}
		p.Namespaces[ns] = cap
	}
	if p.IsClusterAdmin {
		for _, ns := range []string{"default", "kube-system", "kube-public", "kube-node-lease"} {
			merge(ns, "admin", nil, nil)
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
				merge(env.Namespace, "team", r.Permissions, nil)
			}
			if owner(app.PrimaryOwner) || owner(app.BackupOwner) {
				merge(env.Namespace, "owner", r.Permissions, nil)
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
				merge(ns, "project", r.Permissions, nil)
			}
		}
	}
	now := time.Now()
	for _, g := range s.clusterGrants {
		if g.ClusterID != clusterID || g.ExpiresAt != nil && !now.Before(*g.ExpiresAt) {
			continue
		}
		if (g.SubjectType == "member" && g.SubjectID == m.Username) || (g.SubjectType == "team" && m.TeamID != "" && g.SubjectID == m.TeamID) {
			if gr := s.roleLocked(g.RoleCode); gr != nil {
				merge(g.Namespace, "grant", gr.Permissions, g.ExpiresAt)
			}
		}
	}
	return p, nil
}

func (p *ClusterPermissionSummary) canRead(ns string) bool {
	return p.AllNamespaces || p.Namespaces[ns].CanRead
}

func (p *ClusterPermissionSummary) authorize(ns, action string) error {
	denied := fmt.Errorf("权限不足：无权在集群 %s 的命名空间 %q 执行 %s", p.ClusterName, ns, action)
	if action == "cluster_admin" {
		if p.IsClusterAdmin && !isSystemNamespace(ns) {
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
		allowed = cap.CanRead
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
		return denied
	}
	if isSystemNamespace(ns) && action != "read" && action != "logs" {
		return denied
	}
	if allowed || p.IsClusterAdmin {
		return nil
	}
	return denied
}

func (s *KubeDockService) authorizeClusterActionLocked(clusterID int64, ns, action, actor string) error {
	p, err := s.resolveClusterPermissionsLocked(clusterID, actor)
	if err != nil {
		return err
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
