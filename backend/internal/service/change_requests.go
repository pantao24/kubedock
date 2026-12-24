package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/kubedock/kubedock/internal/engine/cd"
)

type CreateChangeRequest struct {
	cd.ChangeFields
	Pod            string `json:"pod,omitempty"`
	Deployment     string `json:"deployment,omitempty"`
	Name           string `json:"name,omitempty"`
	Kind           string `json:"kind"`
	ClusterID      int64  `json:"cluster_id"`
	Namespace      string `json:"namespace"`
	ResourceKind   string `json:"resource_kind"`
	ResourceName   string `json:"resource_name"`
	AppCode        string `json:"app_code"`
	TargetReplicas *int32 `json:"target_replicas"`
	Reason         string `json:"reason"`
}

type ChangeVote struct {
	VoterID   int64     `json:"voter_id"`
	Username  string    `json:"username"`
	Decision  string    `json:"decision"`
	Comment   string    `json:"comment"`
	CreatedAt time.Time `json:"created_at"`
}

type ChangeRequest struct {
	ClusterName string           `json:"cluster_name,omitempty"`
	WriteBase   cd.WriteSnapshot `json:"write_base"`
	ConfigKeys  []string         `json:"config_keys,omitempty"`
	ExecUntil   time.Time        `json:"exec_until"`
	CreateChangeRequest
	ID              int64              `json:"id"`
	Status          string             `json:"status"`
	Message         string             `json:"message"`
	RequesterID     int64              `json:"requester_id"`
	Requester       string             `json:"requester"`
	EnvCode         string             `json:"env_code"`
	Base            cd.ScaleBase       `json:"base"`
	BaseReplicas    int32              `json:"base_replicas"`
	DesiredReplicas int32              `json:"desired_replicas"`
	Policy          ApprovalPolicyRule `json:"policy"`
	CandidateIDs    []int64            `json:"candidate_ids"`
	Votes           []ChangeVote       `json:"votes"`
	CreatedAt       time.Time          `json:"created_at"`
	ExpiresAt       time.Time          `json:"expires_at"`
	UpdatedAt       time.Time          `json:"updated_at"`
}

type ChangeDecision struct {
	Decision string `json:"decision"`
	Comment  string `json:"comment"`
}

func (s *KubeDockService) candidatesLocked(p ApprovalPolicyRule, a *AppSummary, requester int64) []int64 {
	return s.approverIDsLocked(p, a, requester, "change:approve")
}

func (s *KubeDockService) approverIDsLocked(p ApprovalPolicyRule, a *AppSummary, requester int64, perm string) []int64 {
	ids := []int64{}
	for _, m := range s.members {
		if m.Status != "active" || p.ForbidSelfApprove && m.ID == requester || !s.hasPermissionLocked(m.Username, perm) {
			continue
		}
		matches := func(n string) bool { return n == m.Username || n == m.DisplayName }
		yes := slices.Contains(p.ExplicitApprovers, m.Username)
		for _, src := range p.ApproverSources {
			if src == "platform_admin" && m.Role == RolePlatformAdmin {
				yes = true
			}
			if a == nil {
				continue
			}
			switch src {
			case "primary_owner":
				yes = yes || matches(a.PrimaryOwner)
			case "backup_owner":
				yes = yes || matches(a.BackupOwner)
			case "team_lead":
				for _, t := range s.teams {
					if t.ID == a.PrimaryTeamID && matches(t.Lead) {
						yes = true
					}
				}
			}
		}
		if yes {
			ids = append(ids, m.ID)
		}
	}
	slices.Sort(ids)
	return ids
}

func (s *KubeDockService) auditChangeLocked(actor, kind string, id int64, status, msg string) {
	n, r := s.resolveActorLocked(actor)
	s.recordAuditLocked(n, r, kind, fmt.Sprintf("change/%d", id), status, msg)
	s.persistAsyncLocked()
}

func (s *KubeDockService) CreateChangeRequest(ctx context.Context, q CreateChangeRequest, actor string) (result *ChangeRequest, err error) {
	defer func() {
		if err != nil {
			s.mu.Lock()
			s.auditChangeLocked(actor, q.Kind, 0, "blocked", err.Error())
			s.mu.Unlock()
		}
	}()
	if err := q.normalize(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(q.Reason) == "" {
		return nil, errors.New("请填写申请原因")
	}
	action, _ := changeAction(q.Kind)
	target := q.ResourceName
	if q.ResourceKind != "Deployment" {
		target = ""
	}
	s.mu.RLock()
	cfg, d, e := s.clusterByIDLocked(q.ClusterID)
	dec := s.evaluateTargetLocked(q.ClusterID, q.Namespace, action, actor, target)
	s.mu.RUnlock()
	if dec.Decision == Deny {
		return nil, dec.direct()
	}
	if e != nil {
		return nil, e
	}
	var base cd.ScaleBase
	var snapshot cd.WriteSnapshot
	if q.Kind == "prod_scale" {
		base, e = d.ReadScaleBase(ctx, q.Namespace, q.ResourceName)
	} else {
		snapshot, e = d.ReadWriteSnapshot(ctx, q.Kind, q.Namespace, q.ResourceName, q.Container)
		base = snapshot.ScaleBase
	}
	if e != nil {
		return nil, e
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.activeMemberLocked(actor)
	a, env, unique := s.changeBindingLocked(cfg.Name, q.Namespace, q.ResourceName, q.ResourceKind)
	perm, _ := s.resolveClusterPermissionsLocked(q.ClusterID, actor, q.Namespace)
	dec = s.evaluateTargetLocked(q.ClusterID, q.Namespace, action, actor, target)
	if !ok || !unique || perm == nil || q.ResourceKind != "Deployment" && perm.Namespaces[q.Namespace].shared || perm.ClusterName != cfg.Name || perm.Namespaces[q.Namespace].EnvTier != "prod" || dec.Decision == Deny {
		return nil, errors.New("权限不足：无权申请该生产资源变更")
	}
	if q.Kind != "prod_configmap_write" && base.UID == "" || q.Kind == "prod_scale" && base.Replicas == *q.TargetReplicas {
		return nil, errors.New("部署缺少 UID 或副本数未变化")
	}
	if a == nil && (q.AppCode != "" || q.ResourceKind == "Deployment" && (base.Managed || m.Role != RolePlatformAdmin)) || a != nil && (q.AppCode != "" && q.AppCode != a.Code || base.App != a.Code || !base.Managed || m.Role != RolePlatformAdmin && !scopedApp(m, a)) {
		return nil, errors.New("权限不足：无法验证目标应用归属")
	}
	now := time.Now().UTC()
	cr := &ChangeRequest{CreateChangeRequest: q, RequesterID: m.ID, Requester: m.Username, Status: "pending", CreatedAt: now, UpdatedAt: now, Base: base, BaseReplicas: base.Replicas, Votes: []ChangeVote{}}
	cr.ClusterName = cfg.Name
	cr.WriteBase = snapshot
	cr.setSummary()
	if a != nil {
		cr.AppCode = a.Code
		cr.EnvCode = env.Code
		cr.DesiredReplicas = env.Replicas
	}
	cr.Policy = s.changePolicyLocked(dec.PolicyID).clone()
	if cr.Policy.ID == 0 {
		return nil, errors.New("未配置审批策略")
	}
	cr.CandidateIDs = s.candidatesLocked(cr.Policy, a, m.ID)
	if cr.Policy.Mode == "all" {
		for _, u := range cr.Policy.ExplicitApprovers {
			member, active := s.activeMemberLocked(u)
			if !active || !slices.Contains(cr.CandidateIDs, member.ID) {
				return nil, errors.New("指定会签人不具备审批资格，请检查在职状态与禁自审规则")
			}
		}
	}
	if len(cr.CandidateIDs) == 0 {
		return nil, errors.New("没有符合资格的在职审批人，请调整审批策略或负责人")
	}
	cr.ExpiresAt = now.Add(time.Duration(cr.Policy.TimeoutHours) * time.Hour)
	if dec.ExpiresAt != nil && dec.ExpiresAt.Before(cr.ExpiresAt) {
		cr.ExpiresAt = *dec.ExpiresAt
	}
	b, e := json.Marshal(cr)
	if e != nil {
		return nil, e
	}
	cr.ID, e = s.changes.CreateChange(ctx, b)
	if e != nil {
		return nil, e
	}
	s.auditChangeLocked(actor, cr.Kind, cr.ID, cr.Status, cr.diff())
	s.notifyChange(cr, "approval_required", "生产变更待审批")
	return cr.public(), nil
}

func (c *ChangeRequest) diff() string {
	if c.Kind != "prod_scale" {
		return fmt.Sprintf("%s 集群 %d %s/%s", c.Kind, c.ClusterID, c.Namespace, c.ResourceName)
	}
	return fmt.Sprintf("集群 %d %s/%s 副本 %d → %d", c.ClusterID, c.Namespace, c.ResourceName, c.BaseReplicas, *c.TargetReplicas)
}

func (s *KubeDockService) ListChangeRequests(ctx context.Context, status, actor string) ([]ChangeRequest, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m, ok := s.activeMemberLocked(actor)
	if !ok {
		return nil, errors.New("权限不足：成员无效")
	}
	rows, e := s.changes.ListChanges(ctx, status)
	if e != nil {
		return nil, e
	}
	out := []ChangeRequest{}
	for _, row := range rows {
		var c ChangeRequest
		if e = json.Unmarshal(row.Data, &c); e != nil {
			return nil, e
		}
		c.ID = row.ID
		if m.Role == RolePlatformAdmin || m.ID == c.RequesterID || slices.Contains(c.CandidateIDs, m.ID) || slices.ContainsFunc(c.Votes, func(v ChangeVote) bool { return v.VoterID == m.ID }) {
			out = append(out, *c.public())
		}
	}
	return out, nil
}

func (s *KubeDockService) DecideChangeRequest(ctx context.Context, id int64, q ChangeDecision, actor string) (*ChangeRequest, error) {
	if q.Decision != "approve" && q.Decision != "reject" {
		return nil, errors.New("请选择批准或驳回")
	}
	return s.transitionChange(ctx, id, &q, actor)
}

func (s *KubeDockService) RetryChangeRequest(ctx context.Context, id int64, actor string) (*ChangeRequest, error) {
	return s.transitionChange(ctx, id, nil, actor)
}

func (s *KubeDockService) transitionChange(ctx context.Context, id int64, q *ChangeDecision, actor string) (*ChangeRequest, error) {
	s.mu.Lock()
	m, ok := s.activeMemberLocked(actor)
	var c ChangeRequest
	var voter int64
	var vote ChangeVote
	now := time.Now().UTC()
	if q != nil && ok {
		voter = m.ID
		vote = ChangeVote{m.ID, m.Username, q.Decision, q.Comment, now}
	}
	b, _ := json.Marshal(vote)
	err := s.changes.MutateChange(ctx, id, voter, b, func(raw []byte) (string, []byte, error) {
		if e := json.Unmarshal(raw, &c); e != nil {
			return "", nil, e
		}
		c.ID = id
		c.UpdatedAt = now
		if !ok {
			return "", nil, errors.New("权限不足：成员无效")
		}
		if !now.Before(c.ExpiresAt) {
			return "", nil, errors.New("变更申请已过期")
		}
		if q == nil {
			if c.Status != "blocked_freeze" && c.Status != "failed" {
				return "", nil, errors.New("仅可重试执行失败或封网阻断的工单")
			}
			if m.Role != RolePlatformAdmin && m.ID != c.RequesterID && !slices.Contains(c.CandidateIDs, m.ID) {
				return "", nil, errors.New("权限不足：无法重试")
			}
			c.Status = "executing"
		} else {
			if c.Status != "pending" {
				return "", nil, errors.New("工单已处理")
			}
			if !slices.Contains(c.CandidateIDs, m.ID) || !slices.Contains(s.candidatesLocked(c.Policy, s.apps[c.AppCode], c.RequesterID), m.ID) {
				return "", nil, errors.New("权限不足：不符合本工单审批条件")
			}
			for _, v := range c.Votes {
				if v.VoterID == m.ID {
					return "", nil, errors.New("请勿重复审批")
				}
			}
			c.Votes = append(c.Votes, vote)
			if vote.Decision == "reject" {
				c.Status = "rejected"
			} else if c.Policy.Mode == "any" || len(c.Votes) == len(c.CandidateIDs) {
				c.Status = "executing"
			}
		}
		data, e := json.Marshal(c)
		return c.Status, data, e
	})
	if err != nil {
		s.auditChangeLocked(actor, c.Kind, id, "blocked", err.Error())
		s.mu.Unlock()
		return nil, err
	}
	s.auditChangeLocked(actor, c.Kind, id, c.Status, c.diff())
	s.mu.Unlock()
	if c.Status == "executing" {
		if q != nil {
			s.notifyChange(&c, "approval_approved", "生产变更审批通过")
		}
		return s.executeChange(&c, actor)
	}
	if c.Status == "rejected" {
		s.notifyChange(&c, "approval_rejected", "生产变更审批驳回")
	}
	return c.public(), nil
}

func (s *KubeDockService) executeChange(c *ChangeRequest, actor string) (*ChangeRequest, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	finish := func(status, msg string) (*ChangeRequest, error) {
		c.Status = status
		c.Message = msg
		c.UpdatedAt = time.Now().UTC()
		save, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		err := s.changes.MutateChange(save, c.ID, 0, nil, func(raw []byte) (string, []byte, error) {
			var old ChangeRequest
			if json.Unmarshal(raw, &old) != nil || old.Status != "executing" {
				return "", nil, errors.New("工单状态冲突")
			}
			b, e := json.Marshal(c)
			return status, b, e
		})
		if err != nil {
			return nil, err
		}
		s.auditChangeLocked(actor, c.Kind, c.ID, status, c.diff()+" "+msg)
		if status == "succeeded" {
			s.notifyChange(c, "approval_execution_succeeded", "生产变更执行成功")
		} else {
			s.notifyChange(c, "approval_execution_failed", "生产变更执行受阻")
		}
		return c.public(), nil
	}
	for {
		cfg, d, e := s.clusterByIDLocked(c.ClusterID)
		if e != nil {
			return finish("failed", e.Error())
		}
		a, env, unique := s.changeBindingLocked(cfg.Name, c.Namespace, c.ResourceName, c.ResourceKind)
		if c.ClusterName != "" && c.ClusterName != cfg.Name || !unique || a == nil && c.AppCode != "" || a != nil && (a.Code != c.AppCode || env.Code != c.EnvCode || env.Replicas != c.DesiredReplicas) {
			return finish("stale", "平台配置或部署绑定已变化，请重新申请")
		}
		keys := scaleKeys(cfg.Name, c.Namespace, c.ResourceName, a, env)
		if c.Kind == "prod_configmap_write" {
			keys = []string{objectKey(cfg.Name, c.Namespace, "ConfigMap", c.ResourceName)}
		}
		release := s.claimLocked(keys)
		if release == nil {
			s.mu.Unlock()
			select {
			case <-ctx.Done():
				s.mu.Lock()
				return finish("failed", "等待部署锁超时")
			case <-time.After(25 * time.Millisecond):
			}
			s.mu.Lock()
			continue
		}
		defer release()
		m, ok := s.activeMemberLocked(c.Requester)
		action, _ := changeAction(c.Kind)
		target := c.ResourceName
		if c.ResourceKind != "Deployment" {
			target = ""
		}
		dec := s.evaluateTargetLocked(c.ClusterID, c.Namespace, action, c.Requester, target)
		permissions, _ := s.resolveClusterPermissionsLocked(c.ClusterID, c.Requester, c.Namespace)
		if !ok || m.ID != c.RequesterID || permissions == nil || permissions.Namespaces[c.Namespace].EnvTier != "prod" || c.ResourceKind != "Deployment" && permissions.Namespaces[c.Namespace].shared || dec.Decision == Deny || !time.Now().Before(c.ExpiresAt) || c.ResourceKind == "Deployment" && m.Role != RolePlatformAdmin && !scopedApp(m, a) {
			return finish("stale", "申请人权限、范围或有效期已变化")
		}
		policy := s.changePolicyLocked(dec.PolicyID)
		if dec.PolicyID != c.Policy.ID || policy.ID != c.Policy.ID || !policy.UpdatedAt.Equal(c.Policy.UpdatedAt) || !slices.Equal(c.CandidateIDs, s.candidatesLocked(policy, a, m.ID)) {
			return finish("stale", "审批策略或审批人资格已变化，请重新申请")
		}
		if len(c.Votes) == 0 || policy.Mode == "all" && len(c.Votes) != len(c.CandidateIDs) {
			return finish("stale", "缺少有效签署")
		}
		for _, v := range c.Votes {
			signer, active := s.activeMemberLocked(v.Username)
			if !active || v.Decision != "approve" || signer.ID != v.VoterID || !slices.Contains(c.CandidateIDs, v.VoterID) {
				return finish("stale", "审批人资格已变化")
			}
		}
		if a != nil && s.computeOrphanWarningLocked(a) != "" {
			return finish("stale", "服务缺少有效负责人，请先认领")
		}
		if policy.BlockDuringFreeze && s.freeze.Enabled {
			return finish("blocked_freeze", "生产封网中，解除后可重试")
		}
		final := c.Votes[len(c.Votes)-1].Username
		if c.Kind != "prod_scale" {
			s.mu.Unlock()
			status, msg := runApprovedWrite(ctx, d, c, final)
			s.mu.Lock()
			if c.Kind == "prod_exec" && status == "succeeded" {
				c.ExecUntil = time.Now().UTC().Add(30 * time.Minute)
			}
			return finish(status, msg)
		}
		s.mu.Unlock()
		_, err := d.ScaleIfUnchanged(ctx, c.Namespace, c.ResourceName, c.Base, *c.TargetReplicas, c.Requester, final, c.ID)
		s.mu.Lock()
		if errors.Is(err, cd.ErrScaleChanged) {
			return finish("stale", err.Error())
		}
		if err != nil {
			return finish("failed", err.Error())
		}
		a, env, _ = s.bindingLocked(cfg.Name, c.Namespace, c.ResourceName)
		syncScale(a, env, *c.TargetReplicas)
		if e := s.flushScaleLocked(); e != nil {
			s.auditChangeLocked(actor, c.Kind, c.ID, "executing", "集群已写入，平台快照待对账")
			return nil, e
		}
		return finish("succeeded", "副本数已更新")
	}
}

// A successful change must not be marked complete ahead of its desired state.
// Both snapshot writers take s.mu before snapshotWriter, never the reverse.
func (s *KubeDockService) flushScaleLocked() error {
	if s.store == nil {
		return nil
	}
	b, err := s.marshalStateLocked()
	if err != nil {
		return err
	}
	s.snapshotWriter.Lock()
	defer s.snapshotWriter.Unlock()
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	if err = s.store.SaveState(ctx, controlPlaneStateKey, b); err != nil {
		return err
	}
	s.pendingSnapshot = nil
	return nil
}

// ReconcileExecutingChanges runs after clients are attached at startup.
// Never replay a possibly completed write. Only a matching UID, request marker
// and target count allow advancing desired state after a crash.
func (s *KubeDockService) ReconcileExecutingChanges(ctx context.Context) error {
	rows, err := s.changes.ListChanges(ctx, "executing")
	if err != nil {
		return err
	}
	var result error
	for _, row := range rows {
		var c ChangeRequest
		if err = json.Unmarshal(row.Data, &c); err != nil {
			return err
		}
		c.ID = row.ID
		if c.Kind == "prod_scale" {
			err = s.reconcileScale(ctx, &c)
		} else {
			err = s.reconcileWrite(ctx, &c)
		}
		if err != nil {
			result = err
		}
	}
	return result
}

func (s *KubeDockService) reconcileScale(ctx context.Context, c *ChangeRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg, d, err := s.clusterByIDLocked(c.ClusterID)
	if err != nil {
		return err
	}
	a, env, unique := s.bindingLocked(cfg.Name, c.Namespace, c.ResourceName)
	release := s.claimLocked(scaleKeys(cfg.Name, c.Namespace, c.ResourceName, a, env))
	if release == nil {
		return errors.New("部署锁被占用")
	}
	defer release()
	s.mu.Unlock()
	base, err := d.ReadScaleBase(ctx, c.Namespace, c.ResourceName)
	s.mu.Lock()
	if err != nil {
		return err
	}
	c.Status = "failed"
	c.Message = "执行中断，无法确认结果，请人工核对。未重复下发"
	if unique && base.UID == c.Base.UID && base.LastChange == fmt.Sprint(c.ID) && base.Replicas == *c.TargetReplicas && (a == nil && c.AppCode == "" || a != nil && a.Code == c.AppCode && env.Code == c.EnvCode && (env.Replicas == c.DesiredReplicas || env.Replicas == base.Replicas)) {
		syncScale(a, env, base.Replicas)
		if err = s.flushScaleLocked(); err != nil {
			return err
		}
		c.Status = "succeeded"
		c.Message = "已核对集群并恢复平台副本数"
	}
	c.UpdatedAt = time.Now().UTC()
	err = s.changes.MutateChange(ctx, c.ID, 0, nil, func(raw []byte) (string, []byte, error) {
		var old ChangeRequest
		if json.Unmarshal(raw, &old) != nil || old.Status != "executing" {
			return "", nil, errors.New("工单状态已变化")
		}
		b, e := json.Marshal(c)
		return c.Status, b, e
	})
	if err == nil {
		s.auditChangeLocked(c.Requester, c.Kind, c.ID, c.Status, c.Message)
	}
	return err
}
