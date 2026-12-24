package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/provider/notify"
	"k8s.io/apimachinery/pkg/util/validation"
)

func changeAction(kind string) (action, resourceKind string) {
	switch kind {
	case "prod_scale":
		return "resource:scale", "Deployment"
	case "prod_exec":
		return "resource:exec", "Pod"
	case "prod_edit_compute":
		return "resource:edit_compute", "Deployment"
	case "prod_edit_env":
		return "resource:edit_env", "Deployment"
	case "prod_configmap_write":
		return "resource:configmap_write", "ConfigMap"
	}
	return "", ""
}

func (q *CreateChangeRequest) normalize() error {
	action, kind := changeAction(q.Kind)
	if action == "" {
		return errors.New("不支持的变更类型")
	}
	alias := q.Deployment
	if kind == "Pod" {
		alias = q.Pod
	}
	if kind == "ConfigMap" {
		alias = q.Name
	}
	if q.ResourceName == "" {
		q.ResourceName = alias
	}
	if q.ResourceKind == "" {
		q.ResourceKind = kind
	}
	if q.ResourceKind != kind || alias != "" && alias != q.ResourceName || len(validation.IsDNS1123Subdomain(q.ResourceName)) != 0 || len(validation.IsDNS1123Label(q.Namespace)) != 0 || isSystemNamespace(q.Namespace) {
		return errors.New("变更目标无效")
	}
	if q.Kind == "prod_scale" {
		if q.TargetReplicas == nil || *q.TargetReplicas < 0 || *q.TargetReplicas > 100 {
			return errors.New("副本数必须在 0 到 100 之间")
		}
	} else if kind != "ConfigMap" && len(validation.IsDNS1123Label(q.Container)) != 0 {
		return errors.New("请指定有效的容器名称")
	}
	return q.ChangeFields.Validate(q.Kind)
}

func (c ChangeRequest) public() *ChangeRequest {
	c.EnvVars = slices.Clone(c.EnvVars)
	for i := range c.EnvVars {
		c.EnvVars[i].Value = ""
		c.EnvVars[i].ValueFrom = nil
	}
	c.Data = nil
	return &c
}

func (s *KubeDockService) notifyChange(c *ChangeRequest, status, title string) {
	if !c.Policy.NotifyEnabled {
		return
	}
	msg := notify.Message{
		EventType: status, Title: title, Status: status, Actor: c.Requester, AppCode: c.AppCode, Environment: "prod",
		Timestamp: time.Now().UTC(),
		Summary:   fmt.Sprintf("工单 #%d｜%s｜集群 %d %s/%s｜申请人 %s｜过期 %s", c.ID, c.Kind, c.ClusterID, c.Namespace, c.ResourceName, c.Requester, c.ExpiresAt.Format(time.RFC3339)),
	}
	go s.dispatchNotificationsAsync(status, msg)
}

func (s *KubeDockService) execApprovalLocked(t ClusterExecTicket, decision PolicyDecision, d *cd.K8sDeployer) (time.Time, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	rows, err := s.changes.ListChanges(ctx, "succeeded")
	if err != nil {
		return time.Time{}, err
	}
	var until time.Time
	for _, row := range rows {
		var c ChangeRequest
		if err := json.Unmarshal(row.Data, &c); err != nil {
			return time.Time{}, err
		}
		if c.Kind != "prod_exec" || c.ClusterID != t.ClusterID || c.ClusterName != t.ClusterName || c.Namespace != t.Namespace || c.ResourceName != t.PodName || c.Container != t.Container || c.RequesterID != t.MemberID || c.Requester != t.ActorUsername || c.Policy.ID != decision.PolicyID || !time.Now().Before(c.ExecUntil) {
			continue
		}
		policy := s.changePolicyLocked(decision.PolicyID)
		if !policy.UpdatedAt.Equal(c.Policy.UpdatedAt) || policy.BlockDuringFreeze && s.freeze.Enabled {
			continue
		}
		current, err := d.ReadWriteSnapshot(ctx, c.Kind, c.Namespace, c.ResourceName, c.Container)
		if err != nil {
			return time.Time{}, err
		}
		if current.UID == c.Base.UID && c.ExecUntil.After(until) {
			until = c.ExecUntil
		}
	}
	return until, nil
}

func (c *ChangeRequest) setSummary() {
	c.ConfigKeys = slices.Sorted(maps.Keys(c.Data))
	slices.Sort(c.WriteBase.Keys)
}

func (s *KubeDockService) changeBindingLocked(cluster, ns, name, kind string) (*AppSummary, *EnvState, bool) {
	if kind != "Deployment" {
		return nil, nil, true
	}
	return s.bindingLocked(cluster, ns, name)
}

func runApprovedWrite(ctx context.Context, d *cd.K8sDeployer, c *ChangeRequest, approver string) (string, string) {
	current, err := d.ReadWriteSnapshot(ctx, c.Kind, c.Namespace, c.ResourceName, c.Container)
	if err != nil {
		return "failed", "无法读取变更目标"
	}
	if current.LastChange == fmt.Sprint(c.ID) && (current.UID == c.Base.UID || c.Kind == "prod_configmap_write" && c.Base.UID == "") {
		return "succeeded", "已确认工单写入标记"
	}
	if current.UID != c.Base.UID || c.Kind != "prod_exec" && current.ResourceVersion != c.Base.ResourceVersion {
		return "stale", "目标资源已变化，请重新申请"
	}
	if c.Kind == "prod_exec" {
		return "succeeded", "生产终端放行窗口已签发"
	}
	err = d.ApplyApprovedWrite(ctx, c.Kind, c.Namespace, c.ResourceName, c.ChangeFields, c.WriteBase, c.Requester, approver, c.ID)
	if errors.Is(err, cd.ErrScaleChanged) {
		return "stale", "目标资源已变化，请重新申请"
	}
	if err != nil {
		return "failed", "集群拒绝变更或执行结果无法确认"
	}
	return "succeeded", "生产资源已更新"
}

func (s *KubeDockService) reconcileWrite(ctx context.Context, c *ChangeRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c.Status, c.Message = "failed", "执行中断，无法确认结果。未重复下发"
	if c.Kind != "prod_exec" {
		cfg, d, err := s.clusterByIDLocked(c.ClusterID)
		if err != nil {
			return err
		}
		if cfg.Name == c.ClusterName {
			current, err := d.ReadWriteSnapshot(ctx, c.Kind, c.Namespace, c.ResourceName, c.Container)
			if err != nil {
				return err
			}
			if current.LastChange == fmt.Sprint(c.ID) && (current.UID == c.Base.UID || c.Kind == "prod_configmap_write" && c.Base.UID == "") {
				c.Status, c.Message = "succeeded", "已核对集群写入标记"
			}
		}
	}
	c.UpdatedAt = time.Now().UTC()
	err := s.changes.MutateChange(ctx, c.ID, 0, nil, func(raw []byte) (string, []byte, error) {
		var old ChangeRequest
		if err := json.Unmarshal(raw, &old); err != nil {
			return "", nil, err
		}
		if old.Status != "executing" {
			return "", nil, errors.New("工单状态已变化")
		}
		b, err := json.Marshal(c)
		return c.Status, b, err
	})
	if err == nil {
		s.auditChangeLocked(c.Requester, c.Kind, c.ID, c.Status, c.diff()+" "+c.Message)
		if c.Status == "succeeded" {
			s.notifyChange(c, "approval_execution_succeeded", "生产变更执行成功")
		} else {
			s.notifyChange(c, "approval_execution_failed", "生产变更执行失败")
		}
	}
	return err
}

type ApprovalRequiredError struct {
	Kind   string         `json:"kind"`
	Policy PolicyDecision `json:"policy"`
}

func (e *ApprovalRequiredError) Error() string { return "权限不足：" + e.Policy.Reason }

func (s *KubeDockService) execDecisionLocked(id int64, ns, actor string) PolicyDecision {
	p, err := s.resolveClusterPermissionsLocked(id, actor, ns)
	if err != nil || p.Namespaces[ns].shared || isSystemNamespace(ns) {
		return PolicyDecision{Decision: Deny, Reason: "目标不在终端授权范围内"}
	}
	return s.evaluateTargetLocked(id, ns, "resource:exec", actor, "")
}

func (s *KubeDockService) changePolicyLocked(id int64) ApprovalPolicyRule {
	for _, policy := range s.policies {
		if policy.ID == id && policy.Enabled {
			return policy
		}
	}
	return ApprovalPolicyRule{}
}
