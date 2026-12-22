package service

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

type Role string

const (
	RolePlatformAdmin Role = "platform_admin"
	RoleAppOwner      Role = "app_owner"
	RoleDeveloper     Role = "developer"
	RoleViewer        Role = "viewer"
)

type Project struct {
	ID          int64     `json:"id"`
	Code        string    `json:"code"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Lead        string    `json:"lead"`
	Namespaces  []string  `json:"namespaces"`
	AppCount    int       `json:"app_count"`
	CreatedAt   time.Time `json:"created_at"`
}

type TeamMember struct {
	ID           int64     `json:"id"`
	Username     string    `json:"username"`
	DisplayName  string    `json:"display_name"`
	Email        string    `json:"email"`
	TeamID       string    `json:"team_id"`
	Department   string    `json:"department"`
	Status       string    `json:"status"` // "active" / "departed" / "transferred"
	Role         Role      `json:"role"`
	ProjectScope string    `json:"project_scope"` // "*" or project code
	OwnedApps    []string  `json:"owned_apps"`
	CreatedAt    time.Time `json:"created_at"`
}

type ApprovalPolicy struct {
	Mode              string   `json:"mode"`                // "any" (OR) or "all" (AND)
	ForbidSelfApprove bool     `json:"forbid_self_approve"` // prevent initiator from self-approving
	Approvers         []string `json:"approvers"`
	TimeoutHours      int      `json:"timeout_hours"`
}

type FreezeWindowState struct {
	Enabled   bool      `json:"enabled"`
	Reason    string    `json:"reason"`
	UpdatedBy string    `json:"updated_by"`
	UpdatedAt time.Time `json:"updated_at"`
}

type ApprovalItem struct {
	ID           string         `json:"id"` // "run:<runID>:<stepKey>" or "demo:<id>"
	RunID        int64          `json:"run_id"`
	RunNumber    int            `json:"run_number"`
	StepKey      string         `json:"step_key"`
	StepName     string         `json:"step_name"`
	AppCode      string         `json:"app_code"`
	AppName      string         `json:"app_name"`
	ProjectCode  string         `json:"project_code"`
	ProjectName  string         `json:"project_name"`
	Tier         string         `json:"tier"`
	Branch       string         `json:"branch"`
	Commit       string         `json:"commit"`
	Initiator    string         `json:"initiator"`
	Policy       ApprovalPolicy `json:"policy"`
	ApprovedBy   []string       `json:"approved_by"`
	RejectedBy   string         `json:"rejected_by,omitempty"`
	Comment      string         `json:"comment,omitempty"`
	Status       string         `json:"status"` // pending / approved / rejected / canceled
	IsDemoTicket bool           `json:"is_demo_ticket,omitempty"`
	CreatedAt    time.Time      `json:"created_at"`
	UpdatedAt    time.Time      `json:"updated_at"`
}

type AuditLog struct {
	ID        int64     `json:"id"`
	Actor     string    `json:"actor"`
	Role      Role      `json:"role"`
	Action    string    `json:"action"`
	Resource  string    `json:"resource"`
	Status    string    `json:"status"` // allowed / blocked
	Detail    string    `json:"detail"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *KubeDockService) seedGovernanceData() {
	now := time.Now()
	s.projects = []Project{
		{
			ID:          1,
			Code:        "trade-center",
			Name:        "交易中心",
			Description: "核心订单、购物车与履约交易链路（P0 高可用保障）",
			Lead:        "张伟",
			Namespaces:  []string{"dev-trade", "prod-trade"},
			CreatedAt:   now.Add(-72 * time.Hour),
		},
		{
			ID:          2,
			Code:        "payment-core",
			Name:        "支付清算",
			Description: "资金渠道、支付网关与账务核对（双人会签强合规）",
			Lead:        "陈浩",
			Namespaces:  []string{"dev-pay", "prod-pay"},
			CreatedAt:   now.Add(-60 * time.Hour),
		},
		{
			ID:          3,
			Code:        "growth-web",
			Name:        "用户与增长",
			Description: "C 端商城门户、活动页与营销增长服务",
			Lead:        "王芳",
			Namespaces:  []string{"dev-web", "prod-web"},
			CreatedAt:   now.Add(-48 * time.Hour),
		},
	}
	s.nextProjectID = 4

	s.members = []TeamMember{
		{
			ID:           1,
			Username:     "zhangwei",
			DisplayName:  "张伟",
			Email:        "zhangwei@acme.dev",
			TeamID:       "team-sre",
			Department:   "基础架构部",
			Status:       "active",
			Role:         RolePlatformAdmin,
			ProjectScope: "*",
			OwnedApps:    []string{"order-api", "pay-gateway"},
			CreatedAt:    now.Add(-90 * time.Hour),
		},
		{
			ID:           2,
			Username:     "limin",
			DisplayName:  "李敏",
			Email:        "limin@acme.dev",
			TeamID:       "team-trade",
			Department:   "电商研发部",
			Status:       "active",
			Role:         RoleAppOwner,
			ProjectScope: "trade-center",
			OwnedApps:    []string{"order-api"},
			CreatedAt:    now.Add(-80 * time.Hour),
		},
		{
			ID:           3,
			Username:     "chenhao",
			DisplayName:  "陈浩",
			Email:        "chenhao@acme.dev",
			TeamID:       "team-pay",
			Department:   "金融技术部",
			Status:       "active",
			Role:         RoleAppOwner,
			ProjectScope: "payment-core",
			OwnedApps:    []string{"pay-gateway"},
			CreatedAt:    now.Add(-75 * time.Hour),
		},
		{
			ID:           4,
			Username:     "xiaoming",
			DisplayName:  "小明",
			Email:        "xiaoming@acme.dev",
			TeamID:       "team-trade",
			Department:   "电商研发部",
			Status:       "active",
			Role:         RoleDeveloper,
			ProjectScope: "trade-center",
			OwnedApps:    []string{},
			CreatedAt:    now.Add(-40 * time.Hour),
		},
		{
			ID:           5,
			Username:     "auditor",
			DisplayName:  "合规观察员",
			Email:        "audit@acme.dev",
			TeamID:       "team-sre",
			Department:   "基础架构部",
			Status:       "active",
			Role:         RoleViewer,
			ProjectScope: "*",
			OwnedApps:    []string{},
			CreatedAt:    now.Add(-30 * time.Hour),
		},
		{
			ID:           6,
			Username:     "wangfang",
			DisplayName:  "王芳",
			Email:        "wangfang@acme.dev",
			TeamID:       "team-growth",
			Department:   "电商研发部",
			Status:       "active",
			Role:         RoleAppOwner,
			ProjectScope: "growth-web",
			OwnedApps:    []string{"web-portal"},
			CreatedAt:    now.Add(-70 * time.Hour),
		},
	}
	s.nextMemberID = 7

	s.freeze = FreezeWindowState{
		Enabled:   false,
		Reason:    "常态化发布窗口开放中（大促或节假日可由平台管理员一键封网）",
		UpdatedBy: "张伟",
		UpdatedAt: now.Add(-6 * time.Hour),
	}

	// Seed 1 realistic pending approval ticket so Approval Center shines right out of the box
	s.demoApprovals = []ApprovalItem{
		{
			ID:          "demo:101",
			RunID:       0,
			RunNumber:   18,
			StepKey:     "approve-prod",
			StepName:    "生产环境审批（双人会签）",
			AppCode:     "pay-gateway",
			AppName:     "支付网关服务",
			ProjectCode: "payment-core",
			ProjectName: "支付清算",
			Tier:        "P0",
			Branch:      "release/v3.2",
			Commit:      "a94f2d1",
			Initiator:   "小明",
			Policy: ApprovalPolicy{
				Mode:              "all",
				ForbidSelfApprove: true,
				Approvers:         []string{"张伟", "陈浩"},
				TimeoutHours:      24,
			},
			ApprovedBy:   []string{"陈浩"},
			Status:       "pending",
			IsDemoTicket: true,
			CreatedAt:    now.Add(-18 * time.Minute),
			UpdatedAt:    now.Add(-6 * time.Minute),
		},
	}

	s.auditLogs = []AuditLog{
		{
			ID:        1,
			Actor:     "张伟",
			Role:      RolePlatformAdmin,
			Action:    "connect_cluster",
			Resource:  "cluster/k8s-prod-cluster",
			Status:    "allowed",
			Detail:    "接入生产 K8s 集群 v1.30.5（6 Nodes）并通过 RBAC 权限校验",
			CreatedAt: now.Add(-5 * time.Hour),
		},
		{
			ID:        2,
			Actor:     "小明",
			Role:      RoleDeveloper,
			Action:    "approve_step",
			Resource:  "app/order-api/prod",
			Status:    "blocked",
			Detail:    "越权拦截：普通研发（Developer）无权审批生产环境发布",
			CreatedAt: now.Add(-3 * time.Hour),
		},
		{
			ID:        3,
			Actor:     "李敏",
			Role:      RoleAppOwner,
			Action:    "approve_step",
			Resource:  "app/order-api/prod (v1.4.0)",
			Status:    "allowed",
			Detail:    "审批通过生产蓝绿发布：验证 Dev 回归测试全部通过",
			CreatedAt: now.Add(-2 * time.Hour),
		},
		{
			ID:        4,
			Actor:     "陈浩",
			Role:      RoleAppOwner,
			Action:    "approve_step",
			Resource:  "app/pay-gateway/prod (release/v3.2)",
			Status:    "allowed",
			Detail:    "会签 1/2 已通过，等待第二位负责人（张伟）复核放行",
			CreatedAt: now.Add(-6 * time.Minute),
		},
	}
	s.nextAuditID = 5
}

func (s *KubeDockService) recordAuditLocked(actor string, role Role, action, resource, status, detail string) {
	item := AuditLog{
		ID:        s.nextAuditID,
		Actor:     actor,
		Role:      role,
		Action:    action,
		Resource:  resource,
		Status:    status,
		Detail:    detail,
		CreatedAt: time.Now(),
	}
	s.nextAuditID++
	s.auditLogs = append(s.auditLogs, item)
	s.persistAuditAsyncLocked(item)
}

func (s *KubeDockService) ListProjects() []Project {
	s.mu.RLock()
	defer s.mu.RUnlock()
	counts := make(map[string]int)
	for _, a := range s.apps {
		counts[a.ProjectCode]++
	}
	out := make([]Project, len(s.projects))
	for i, p := range s.projects {
		p.AppCount = counts[p.Code]
		p.Namespaces = append([]string(nil), p.Namespaces...)
		out[i] = p
	}
	return out
}

func (s *KubeDockService) CreateProject(actor, code, name, desc, lead string, namespaces []string) (*Project, error) {
	code = strings.ToLower(strings.TrimSpace(code))
	if !validAppCodeRe.MatchString(code) {
		return nil, errors.New("项目英文标识须为小写字母开头，仅含小写字母/数字/中划线")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("项目名称不能为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	actorName, actorRole := s.resolveActorLocked(actor)
	if actorRole != RolePlatformAdmin {
		s.recordAuditLocked(actorName, actorRole, "create_project", "project/"+code, "blocked", "仅平台管理员可新建业务线项目")
		return nil, errors.New("权限不足：仅平台管理员（Platform Admin）可以创建新项目")
	}
	for _, p := range s.projects {
		if p.Code == code {
			return nil, fmt.Errorf("项目标识 %q 已存在", code)
		}
	}
	if strings.TrimSpace(lead) == "" {
		lead = actorName
	}
	item := Project{
		ID:          s.nextProjectID,
		Code:        code,
		Name:        name,
		Description: strings.TrimSpace(desc),
		Lead:        strings.TrimSpace(lead),
		Namespaces:  namespaces,
		CreatedAt:   time.Now(),
	}
	s.nextProjectID++
	s.projects = append(s.projects, item)
	s.recordAuditLocked(actorName, actorRole, "create_project", "project/"+code, "allowed", fmt.Sprintf("新建项目「%s」，负责人：%s", name, item.Lead))
	s.persistAsyncLocked()
	return &item, nil
}

func (s *KubeDockService) ListMembers() []TeamMember {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]TeamMember, len(s.members))
	for i, m := range s.members {
		m.OwnedApps = append([]string(nil), m.OwnedApps...)
		out[i] = m
	}
	return out
}

func (s *KubeDockService) AddMember(actor, username, displayName, email string, role Role, scope string, ownedApps []string, teamInfo ...string) (*TeamMember, error) {
	if strings.TrimSpace(username) == "" || strings.TrimSpace(displayName) == "" {
		return nil, errors.New("账号和姓名不能为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	actorName, actorRole := s.resolveActorLocked(actor)
	if !s.hasPermissionLocked(actor, PermOrgManage) {
		s.recordAuditLocked(actorName, actorRole, "add_member", "member/"+username, "blocked", "缺少组织管理权限")
		return nil, errors.New("权限不足：需要组织管理权限")
	}
	if s.roleLocked(string(role)) == nil {
		return nil, fmt.Errorf("不支持的角色: %s", role)
	}
	username, displayName = strings.TrimSpace(username), strings.TrimSpace(displayName)
	for _, m := range s.members {
		if m.Username == username || m.DisplayName == displayName || m.Username == displayName || m.DisplayName == username {
			return nil, errors.New("账号或姓名已存在")
		}
	}
	if strings.TrimSpace(scope) == "" {
		scope = "*"
	}
	teamID := "team-trade"
	dept := ""
	if len(teamInfo) > 0 && strings.TrimSpace(teamInfo[0]) != "" {
		teamID = strings.TrimSpace(teamInfo[0])
	}
	if len(teamInfo) > 1 && strings.TrimSpace(teamInfo[1]) != "" {
		dept = strings.TrimSpace(teamInfo[1])
	}
	if dept == "" {
		dept = s.teamDeptLocked(teamID)
	}
	item := TeamMember{
		ID:           s.nextMemberID,
		Username:     strings.TrimSpace(username),
		DisplayName:  strings.TrimSpace(displayName),
		Email:        strings.TrimSpace(email),
		TeamID:       teamID,
		Department:   dept,
		Status:       "active",
		Role:         role,
		ProjectScope: scope,
		OwnedApps:    ownedApps,
		CreatedAt:    time.Now(),
	}
	s.nextMemberID++
	s.members = append(s.members, item)
	s.recordAuditLocked(actorName, actorRole, "add_member", "member/"+item.DisplayName, "allowed", fmt.Sprintf("添加成员「%s」至 %s，授予角色 %s（范围：%s）", item.DisplayName, s.teamNameLocked(teamID), role, scope))
	s.persistAsyncLocked()
	return &item, nil
}

func (s *KubeDockService) DeleteMember(actor string, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	actorName, actorRole := s.resolveActorLocked(actor)
	if actorRole != RolePlatformAdmin {
		s.recordAuditLocked(actorName, actorRole, "delete_member", fmt.Sprintf("member/%d", id), "blocked", "越权拦截：非平台管理员尝试移除成员")
		return errors.New("权限不足：仅平台管理员可移除成员")
	}
	for i, m := range s.members {
		if m.ID == id {
			if s.lastAdminLocked(m) {
				return errors.New("必须保留至少一名在职平台管理员")
			}
			s.clusterGrants = slices.DeleteFunc(s.clusterGrants, func(g ClusterNamespaceGrant) bool { return g.SubjectType == "member" && g.SubjectID == m.Username })
			s.revokeSessionsLocked(id)
			s.members = append(s.members[:i], s.members[i+1:]...)
			s.recordAuditLocked(actorName, actorRole, "delete_member", "member/"+m.DisplayName, "allowed", fmt.Sprintf("移除成员「%s」的平台权限", m.DisplayName))
			s.persistAsyncLocked()
			return nil
		}
	}
	return fmt.Errorf("member %d not found", id)
}

func (s *KubeDockService) GetFreezeWindow() FreezeWindowState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.freeze
}

func (s *KubeDockService) SetFreezeWindow(actor string, enabled bool, reason string) (*FreezeWindowState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	actorName, actorRole := s.resolveActorLocked(actor)
	if actorRole != RolePlatformAdmin {
		s.recordAuditLocked(actorName, actorRole, "toggle_freeze", "platform/prod-freeze", "blocked", "越权拦截：仅平台管理员可开关全局生产封网")
		return nil, errors.New("权限不足：仅平台管理员（Platform Admin）可以开启或解除全局生产封网")
	}
	if strings.TrimSpace(reason) == "" {
		if enabled {
			reason = "大促/重大保障封网期间，禁止常规生产发布（紧急回滚仍放行）"
		} else {
			reason = "封网已解除，恢复正常生产审批发布窗口"
		}
	}
	s.freeze = FreezeWindowState{
		Enabled:   enabled,
		Reason:    strings.TrimSpace(reason),
		UpdatedBy: actorName,
		UpdatedAt: time.Now(),
	}
	actionDesc := "解除全局生产封网"
	if enabled {
		actionDesc = "开启全局生产封网：" + s.freeze.Reason
	}
	s.recordAuditLocked(actorName, actorRole, "toggle_freeze", "platform/prod-freeze", "allowed", actionDesc)
	s.persistAsyncLocked()
	cp := s.freeze
	return &cp, nil
}

func (s *KubeDockService) ListAuditLogs() []AuditLog {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := slices.Clone(s.auditLogs)
	slices.Reverse(out)
	return out
}

func (s *KubeDockService) ListApprovals() []ApprovalItem {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]ApprovalItem, 0, len(s.demoApprovals)+len(s.runs))

	// Live runs containing approval steps
	for _, r := range s.runs {
		app := s.apps[r.AppCode]
		if app == nil {
			continue
		}
		for _, st := range r.Steps {
			if st.Type != "approval" {
				continue
			}
			status := "pending"
			switch st.Status {
			case "waiting_approval":
				status = "pending"
			case "succeeded":
				status = "approved"
			case "rejected":
				status = "rejected"
			case "canceled", "skipped":
				status = "canceled"
			default:
				continue
			}
			recKey := fmt.Sprintf("run:%d:%s", r.ID, st.Key)
			approvedBy := append([]string(nil), s.runApprovals[recKey]...)
			out = append(out, ApprovalItem{
				ID:          recKey,
				RunID:       r.ID,
				RunNumber:   r.RunNumber,
				StepKey:     st.Key,
				StepName:    st.Name,
				AppCode:     app.Code,
				AppName:     app.Name,
				ProjectCode: app.ProjectCode,
				ProjectName: app.ProjectName,
				Tier:        app.Tier,
				Branch:      r.Branch,
				Commit:      r.Commit,
				Initiator:   r.Initiator,
				Policy:      app.ApprovalPolicy,
				ApprovedBy:  approvedBy,
				Status:      status,
				CreatedAt:   r.CreatedAt,
				UpdatedAt:   time.Now(),
			})
		}
	}

	if !s.auth.demo {
		return out
	}
	// Demo approval tickets
	for _, d := range s.demoApprovals {
		cp := d
		cp.ApprovedBy = append([]string(nil), d.ApprovedBy...)
		out = append(out, cp)
	}
	return out
}

func (s *KubeDockService) DecideDemoApproval(id, actor string, approved bool, comment string) (*ApprovalItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	actorName, actorRole := s.resolveActorLocked(actor)

	if !s.auth.demo {
		return nil, errors.New("严格模式已关闭演示审批")
	}
	for i := range s.demoApprovals {
		item := &s.demoApprovals[i]
		if item.ID != id {
			continue
		}
		if item.Status != "pending" {
			return nil, errors.New("该审批单已处理完成")
		}
		if err := s.validateApprovalGuardrailsLocked(actorName, actorRole, item.AppCode, item.Initiator, item.Policy, approved); err != nil {
			return nil, err
		}
		item.Comment = comment
		item.UpdatedAt = time.Now()
		if !approved {
			item.Status = "rejected"
			item.RejectedBy = actorName
			s.recordAuditLocked(actorName, actorRole, "reject_step", fmt.Sprintf("app/%s/prod", item.AppCode), "allowed", fmt.Sprintf("拒绝生产发布审批：%s", comment))
			cp := *item
			return &cp, nil
		}

		already := false
		for _, u := range item.ApprovedBy {
			if u == actorName {
				already = true
				break
			}
		}
		if !already {
			item.ApprovedBy = append(item.ApprovedBy, actorName)
		}

		// Check OR vs AND completion
		if item.Policy.Mode == "all" && len(item.Policy.Approvers) > 0 {
			allDone := true
			for _, reqApprover := range item.Policy.Approvers {
				found := false
				for _, u := range item.ApprovedBy {
					if u == reqApprover {
						found = true
						break
					}
				}
				if !found {
					allDone = false
					break
				}
			}
			if allDone {
				item.Status = "approved"
			}
		} else {
			item.Status = "approved"
		}
		s.recordAuditLocked(actorName, actorRole, "approve_step", fmt.Sprintf("app/%s/prod", item.AppCode), "allowed", fmt.Sprintf("生产审批通过（当前状态：%s，备注：%s）", item.Status, comment))
		s.persistAsyncLocked()
		cp := *item
		return &cp, nil
	}
	return nil, fmt.Errorf("approval ticket %q not found", id)
}

func (s *KubeDockService) validateApprovalGuardrailsLocked(actorName string, actorRole Role, appCode, initiator string, policy ApprovalPolicy, approved bool) error {
	if actorRole == RoleDeveloper || actorRole == RoleViewer {
		s.recordAuditLocked(actorName, actorRole, "approve_step", fmt.Sprintf("app/%s/prod", appCode), "blocked", fmt.Sprintf("越权拦截：角色 %s 无权审批生产发布", actorRole))
		return fmt.Errorf("权限不足：当前身份「%s」角色为 %s，无权审批生产环境发布（需应用负责人或平台管理员）", actorName, actorRole)
	}
	if approved && s.freeze.Enabled {
		s.recordAuditLocked(actorName, actorRole, "approve_step", fmt.Sprintf("app/%s/prod", appCode), "blocked", "全局生产封网生效中，拦截常规生产审批放行")
		return fmt.Errorf("全局生产封网生效中（%s）：禁止审批放行常规生产发布，仅允许紧急回滚", s.freeze.Reason)
	}
	if approved {
		if app := s.apps[appCode]; app != nil {
			if orphanMsg := s.computeOrphanWarningLocked(app); orphanMsg != "" {
				s.recordAuditLocked(actorName, actorRole, "approve_step", fmt.Sprintf("app/%s/prod", appCode), "blocked", "孤儿服务拦截："+orphanMsg)
				return fmt.Errorf("孤儿服务拦截：%s。请先在治理中心或应用页认领新负责人后再放行生产发布（紧急回滚不受影响）", orphanMsg)
			}
		}
	}
	if approved && policy.ForbidSelfApprove && initiator != "" && initiator == actorName {
		s.recordAuditLocked(actorName, actorRole, "approve_step", fmt.Sprintf("app/%s/prod", appCode), "blocked", fmt.Sprintf("触发防自审红线：发起人「%s」不能审批自己发起的生产发布", actorName))
		return fmt.Errorf("触发防自审红线：该服务已开启「禁止自审」，发起人「%s」不能审批自己的发布单，请切换至另一位负责人复核", actorName)
	}
	// If App Owner, verify they own this app or are in approvers list
	if actorRole == RoleAppOwner {
		allowed := false
		for _, ap := range policy.Approvers {
			if ap == actorName {
				allowed = true
				break
			}
		}
		if app := s.apps[appCode]; app != nil {
			for _, ow := range app.Owners {
				if ow == actorName {
					allowed = true
					break
				}
			}
		}
		if !allowed {
			s.recordAuditLocked(actorName, actorRole, "approve_step", fmt.Sprintf("app/%s/prod", appCode), "blocked", fmt.Sprintf("跨服务越权拦截：「%s」不是 %s 的负责人或指定审批人", actorName, appCode))
			return fmt.Errorf("权限隔离拦截：「%s」不是服务 %s 的负责人或指定审批人，不能越权审批其他团队的服务", actorName, appCode)
		}
	}
	return nil
}
