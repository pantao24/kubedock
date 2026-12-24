package service

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

type ApprovalPolicyRule struct {
	ID                int64       `json:"id"`
	Code              string      `json:"code"`
	Name              string      `json:"name"`
	Description       string      `json:"description"`
	Action            string      `json:"action"`
	EnvTier           string      `json:"env_tier"`
	AppTier           string      `json:"app_tier"`
	MinDecision       ActionState `json:"min_decision"`
	Mode              string      `json:"mode"`
	ApproverSources   []string    `json:"approver_sources"`
	ExplicitApprovers []string    `json:"explicit_approvers"`
	ForbidSelfApprove bool        `json:"forbid_self_approve"`
	TimeoutHours      int         `json:"timeout_hours"`
	BlockDuringFreeze bool        `json:"block_during_freeze"`
	NotifyEnabled     bool        `json:"notify_enabled"`
	Enabled           bool        `json:"enabled"`
	UpdatedAt         time.Time   `json:"updated_at"`
}

type PolicyDecision struct {
	Decision   ActionState `json:"decision"`
	Reason     string      `json:"reason"`
	PolicyID   int64       `json:"policy_id"`
	PolicyName string      `json:"policy_name"`
	ExpiresAt  *time.Time  `json:"expires_at"`
}

func (p ApprovalPolicyRule) clone() ApprovalPolicyRule {
	p.ApproverSources = append([]string{}, p.ApproverSources...)
	p.ExplicitApprovers = append([]string{}, p.ExplicitApprovers...)
	return p
}

func defaultPolicies() []ApprovalPolicyRule {
	var out []ApprovalPolicyRule
	for i, c := range []string{"prod_scale_p0", "prod_scale_default", "prod_release_p0", "prod_release_default"} {
		a, n := "resource:scale", "生产扩缩容"
		if i >= 2 {
			a, n = "release:deploy", "生产发布"
		}
		t := "all"
		if i%2 == 0 {
			t = "P0"
			n = "P0 " + n
		}
		out = append(out, ApprovalPolicyRule{ID: int64(i + 1), Code: c, Name: n, Description: "生产变更须经独立审批", Action: a, EnvTier: "prod", AppTier: t, MinDecision: Approve, Mode: "any", ApproverSources: []string{"primary_owner", "backup_owner", "platform_admin"}, ExplicitApprovers: []string{}, ForbidSelfApprove: true, TimeoutHours: 24, BlockDuringFreeze: true, Enabled: true, UpdatedAt: time.Now().UTC()})
	}
	return out
}

func (s *KubeDockService) ListApprovalPolicies(actor string) ([]ApprovalPolicyRule, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.hasPermissionLocked(actor, "approval_policy:manage") {
		return nil, errors.New("权限不足：无法查看审批策略")
	}
	out := []ApprovalPolicyRule{}
	for _, p := range s.policies {
		out = append(out, p.clone())
	}
	return out, nil
}

func (s *KubeDockService) CreateApprovalPolicy(p ApprovalPolicyRule, actor string) (*ApprovalPolicyRule, error) {
	return s.savePolicy(0, &p, actor)
}

func (s *KubeDockService) UpdateApprovalPolicy(id int64, p ApprovalPolicyRule, actor string) (*ApprovalPolicyRule, error) {
	if id <= 0 {
		return nil, errors.New("策略编号无效")
	}
	return s.savePolicy(id, &p, actor)
}

func (s *KubeDockService) DeleteApprovalPolicy(id int64, actor string) error {
	_, err := s.savePolicy(id, nil, actor)
	return err
}

func (s *KubeDockService) savePolicy(id int64, p *ApprovalPolicyRule, actor string) (result *ApprovalPolicyRule, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer func() {
		n, r := s.resolveActorLocked(actor)
		status, detail := "allowed", "更新审批策略"
		if err != nil {
			status, detail = "blocked", err.Error()
		}
		s.recordAuditLocked(n, r, "approval_policy", fmt.Sprintf("policy/%d", id), status, detail)
		s.persistAsyncLocked()
	}()
	if !s.hasPermissionLocked(actor, "approval_policy:manage") {
		return nil, errors.New("权限不足：无法管理审批策略")
	}
	idx := -1
	for i, x := range s.policies {
		if x.ID == id {
			idx = i
		} else if p != nil && x.Code == p.Code {
			return nil, errors.New("策略代码重复")
		}
	}
	if id != 0 && idx < 0 {
		return nil, errors.New("策略不存在")
	}
	if p == nil {
		if idx < 0 {
			return nil, errors.New("策略不存在")
		}
		s.policies = slices.Delete(s.policies, idx, idx+1)
		return nil, nil
	}
	if !roleSlug.MatchString(p.Code) || strings.TrimSpace(p.Name) == "" || !definition(p.Action).SupportsApprove || !slices.Contains([]string{"prod", "nonprod", "all"}, p.EnvTier) || !slices.Contains([]string{"P0", "P1", "P2", "all"}, p.AppTier) || p.MinDecision != Allow && p.MinDecision != Approve || p.Mode != "all" && p.Mode != "any" || p.TimeoutHours < 1 || p.TimeoutHours > 8760 || len(p.ApproverSources)+len(p.ExplicitApprovers) == 0 {
		return nil, errors.New("审批规则、审批人或超时时间无效")
	}
	for _, src := range p.ApproverSources {
		if !slices.Contains([]string{"primary_owner", "backup_owner", "team_lead", "platform_admin"}, src) {
			return nil, errors.New("未知审批来源")
		}
	}
	for _, u := range p.ExplicitApprovers {
		if m, ok := s.activeMemberLocked(u); !ok || m.Username != u {
			return nil, errors.New("指定审批人必须为在职账号")
		}
	}
	for _, x := range s.policies {
		if x.ID != id && p.Enabled && x.Enabled && x.Action == p.Action && x.EnvTier == p.EnvTier && x.AppTier == p.AppTier {
			return nil, errors.New("同一范围已有启用策略")
		}
	}
	if idx < 0 {
		s.lastPolicyID++
		id = s.lastPolicyID
	}
	p.ID = id
	p.UpdatedAt = time.Now().UTC()
	if idx < 0 {
		s.policies = append(s.policies, p.clone())
	} else {
		s.policies[idx] = p.clone()
	}
	v := p.clone()
	return &v, nil
}

func strict(a, b ActionState) ActionState {
	if a == Deny || b == Deny {
		return Deny
	}
	if a == Approve || b == Approve {
		return Approve
	}
	if a == Allow || b == Allow {
		return Allow
	}
	return ""
}

func (s *KubeDockService) policyLocked(action, tier, appTier string) ApprovalPolicyRule {
	var best ApprovalPolicyRule
	// Mandatory approval wins over scope specificity. Exact application tier
	// then exact environment break ties for the candidate policy.
	score := -1
	for _, p := range s.policies {
		if !p.Enabled || p.Action != action || p.EnvTier != "all" && p.EnvTier != tier || p.AppTier != "all" && p.AppTier != appTier {
			continue
		}
		n := 0
		if p.MinDecision == Approve {
			n += 4
		}
		if p.AppTier != "all" {
			n += 2
		}
		if p.EnvTier != "all" {
			n++
		}
		if n > score {
			score = n
			best = p
		}
	}
	return best
}

func (s *KubeDockService) decideLocked(v ActionState, action, tier, appTier string, expiry *time.Time) PolicyDecision {
	d := PolicyDecision{Decision: Deny, Reason: "未授权或明确禁止", ExpiresAt: cloneTime(expiry)}
	if v != Allow && v != Approve {
		return d
	}
	p := s.policyLocked(action, tier, appTier)
	if (v == Approve || p.MinDecision == Approve) && tier != "prod" {
		d.Reason = "当前仅支持生产变更审批"
		return d
	}
	if v == Approve && p.ID == 0 {
		d.Reason = "未配置可执行的审批策略"
		return d
	}
	d.PolicyID = p.ID
	d.PolicyName = p.Name
	d.Decision = strict(v, p.MinDecision)
	d.Reason = "允许直接执行"
	if d.Decision == Approve {
		d.Reason = "需要审批：" + p.Name
	}
	return d
}

func (s *KubeDockService) EvaluateAction(action, tier, appTier, actor string) PolicyDecision {
	return s.evaluateScopedAction(action, tier, appTier, actor, "global", "")
}

func (s *KubeDockService) EvaluateAppAction(action, tier, actor string, app AppSummary) PolicyDecision {
	return s.evaluateScopedAction(action, tier, app.Tier, actor, "project", app.ProjectCode)
}

func (s *KubeDockService) evaluateScopedAction(action, tier, appTier, actor, scopeType, scopeRef string) PolicyDecision {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m, ok := s.activeMemberLocked(actor)
	if !ok || (tier != "prod" && tier != "nonprod") {
		return PolicyDecision{Decision: Deny, Reason: "身份或环境无效"}
	}
	state, expiry := s.evaluateIAMLocked(m.Username, action, scopeType, scopeRef, tier == "prod")
	if state == "" {
		if r := s.roleLocked(string(m.Role)); r != nil {
			state = r.state(action, tier)
		}
	}
	return s.decideLocked(state, action, tier, appTier, expiry)
}

func scopedApp(m TeamMember, a *AppSummary) bool {
	return a != nil && (inProject(m, a.ProjectCode) && m.ProjectScope != "" || m.TeamID != "" && (m.TeamID == a.PrimaryTeamID || slices.Contains(a.CollabTeamIDs, m.TeamID)) || ownsApp(m, a))
}

func workload(a *AppSummary, e *EnvState) string {
	if e.ActiveColor != "" && e.Strategy == "blue_green" {
		return a.Code + "-" + e.ActiveColor
	}
	return a.Code
}

func (s *KubeDockService) EvaluateClusterAction(id int64, ns, action, actor string) PolicyDecision {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.evaluateTargetLocked(id, ns, action, actor, "")
}

func (s *KubeDockService) evaluateTargetLocked(id int64, ns, action, actor, name string) PolicyDecision {
	deny := PolicyDecision{Decision: Deny, Reason: "目标不在授权范围内"}
	p, e := s.resolveClusterPermissionsLocked(id, actor, ns)
	if e != nil {
		return deny
	}
	cap := p.Namespaces[ns]
	if cap.shared && name != "" && cap.deployments[name] == "" {
		return deny
	}
	d, ok := cap.Actions[action]
	if !ok {
		return deny
	}
	if name != "" {
		for _, a := range s.apps {
			for _, env := range a.Environments {
				if env.Cluster == p.ClusterName && env.Namespace == ns && workload(a, &env) == name {
					return s.decideLocked(cap.states[action], action, cap.EnvTier, a.Tier, d.ExpiresAt)
				}
			}
		}
	}
	return d
}

func (d PolicyDecision) direct() error {
	if d.Decision != Allow {
		return errors.New("权限不足：" + d.Reason)
	}
	return nil
}
