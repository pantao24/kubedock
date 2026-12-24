package service

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"slices"

	"github.com/kubedock/kubedock/internal/engine/dag"
)

func (s *KubeDockService) appDecisionLocked(actor, code, ec, action string) PolicyDecision {
	m, ok := s.activeMemberLocked(actor)
	a := s.apps[code]
	r := s.roleLocked(string(m.Role))
	if !ok || a == nil || r == nil || !ownsApp(m, a) && !inProject(m, a.ProjectCode) {
		return PolicyDecision{Decision: Deny, Reason: "无权访问该应用"}
	}
	tier := "nonprod"
	if ec == "prod" {
		tier = "prod"
	}
	if e := findEnv(a, ec); e != nil {
		for _, c := range s.clusters {
			if c.Name == e.Cluster && c.Environment == "prod" {
				tier = "prod"
			}
		}
		if len(e.Namespace) >= 5 && e.Namespace[:5] == "prod-" {
			tier = "prod"
		}
	}
	return s.decideLocked(r.state(action, tier), action, tier, a.Tier, nil)
}

// Bind each vote to the run's immutable plan, artifact and current production target.
func (s *KubeDockService) releaseBindingLocked(run *PipelineRun, gate string) [32]byte {
	a := s.apps[run.AppCode]
	b, _ := json.Marshal([]any{run.ID, gate, run.plan, run.Commit, run.image, run.Artifact, run.Strategy, findEnv(a, "prod"), a.ApprovalPolicy, s.policyLocked("release:deploy", "prod", a.Tier)})
	return sha256.Sum256(b)
}

func (s *KubeDockService) releasePolicyLocked(a *AppSummary, initiator string) ApprovalPolicy {
	local := a.ApprovalPolicy
	global := s.policyLocked("release:deploy", "prod", a.Tier)
	if global.ID == 0 {
		return local
	}
	local.ForbidSelfApprove = local.ForbidSelfApprove || global.ForbidSelfApprove
	if global.Mode == "all" {
		local.Mode = "all"
	}
	init, _ := s.activeMemberLocked(initiator)
	candidates := s.approverIDsLocked(global, a, init.ID, "release:approve")
	var names []string
	for _, m := range s.members {
		if slices.Contains(candidates, m.ID) && (len(local.Approvers) == 0 || slices.Contains(local.Approvers, m.DisplayName) || slices.Contains(local.Approvers, m.Username)) {
			names = append(names, m.DisplayName)
		}
	}
	if local.Mode == "all" && (len(names) < len(local.Approvers) || global.Mode == "all" && len(names) < len(candidates)) {
		names = nil
	}
	local.Approvers = names
	return local
}

func (s *KubeDockService) checkProductionStepLocked(app *AppSummary, run *PipelineRun, step dag.StepDef, require bool) error {
	if s.freeze.Enabled {
		return errors.New("全局生产封网生效中：禁止生产发布")
	}
	if warning := s.computeOrphanWarningLocked(app); warning != "" {
		return errors.New("孤儿服务拦截：" + warning)
	}
	if !require && s.policyLocked("release:deploy", "prod", app.Tier).MinDecision != Approve {
		return nil
	}
	states := run.engine.Snapshot()
	visited := map[string]bool{}
	var approved func(string) bool
	approved = func(key string) bool {
		if visited[key] {
			return false
		}
		visited[key] = true
		for _, st := range states {
			if st.Key != key || st.Status != dag.StatusSucceeded {
				continue
			}
			if st.Type == dag.StepTypeApproval {
				if run.bindings[key] != s.releaseBindingLocked(run, key) {
					return false
				}
				if run.workflowApproved != nil && run.workflowApproved[key] > 0 {
					return true
				}
				policy := s.releasePolicyLocked(app, run.Initiator)
				ids := run.signers[key]
				if len(ids) == 0 || policy.Mode == "all" && len(ids) != len(policy.Approvers) {
					return false
				}
				for _, id := range ids {
					if !slices.ContainsFunc(s.members, func(m TeamMember) bool {
						return m.ID == id && m.Status == "active" && s.hasPermissionLocked(m.Username, "release:approve") && slices.Contains(policy.Approvers, m.DisplayName)
					}) {
						return false
					}
				}
				return true
			}
			return slices.ContainsFunc(st.DependsOn, approved)
		}
		return false
	}
	if !slices.ContainsFunc(step.DependsOn, approved) {
		return errors.New("生产环境需要审批，缺少匹配目标和制品的有效签署")
	}
	return nil
}
