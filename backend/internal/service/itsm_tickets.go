package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

type ITSMTarget struct {
	AppCode      string `json:"app_code,omitempty"`
	Cluster      string `json:"cluster,omitempty"`
	ClusterID    int64  `json:"cluster_id,omitempty"`
	Namespace    string `json:"namespace,omitempty"`
	ResourceName string `json:"resource_name,omitempty"`
}

type ITSMTicket struct {
	TicketID           string       `json:"ticket_id"`
	WorkflowInstanceID int64        `json:"workflow_instance_id,omitempty"`
	Category           string       `json:"category"`
	Kind              string       `json:"kind"`
	Title             string       `json:"title"`
	Summary           string       `json:"summary"`
	Status            string       `json:"status"`
	RiskLevel         string       `json:"risk_level"`
	Environment       string       `json:"environment"`
	IsProd            bool         `json:"is_prod"`
	TargetRef         ITSMTarget   `json:"target_ref"`
	Requester         string       `json:"requester"`
	Approvers         []string     `json:"approvers"`
	Votes             []ChangeVote `json:"votes"`
	RequiredApprovals int          `json:"required_approvals"`
	ApprovalMode      string       `json:"approval_mode"`
	ExpiresAt         *time.Time   `json:"expires_at"`
	CreatedAt         time.Time    `json:"created_at"`
	Payload           any          `json:"payload"`
	Result            any          `json:"result"`
	ErrorMessage      string       `json:"error_message"`
	CanApprove        bool         `json:"can_approve"`
	CanRetry          bool         `json:"can_retry"`
	mine              bool
}

type ITSMTicketList struct {
	Tickets          []ITSMTicket `json:"tickets"`
	PendingMineCount int          `json:"pending_mine_count"`
	CreatedByMeCount int          `json:"created_by_me_count"`
	TotalCount       int          `json:"total_count"`
}

func (s *KubeDockService) ListITSMTickets(ctx context.Context, member TeamMember, scope, category, status, query string) (ITSMTicketList, error) {
	result := ITSMTicketList{Tickets: []ITSMTicket{}}
	changes, err := s.ListChangeRequests(ctx, "", member.Username)
	if err != nil {
		return result, err
	}
	approvals := s.ListApprovals()
	tickets := make([]ITSMTicket, 0, len(changes)+len(approvals))
	now := time.Now()
	for _, item := range approvals {
		if s.CanAccessApp(member, item.AppCode, false) {
			tickets = append(tickets, s.releaseTicket(item, member))
		}
	}
	s.mu.RLock()
	for _, change := range changes {
		tickets = append(tickets, s.changeTicketLocked(change, member, now))
	}
	s.mu.RUnlock()
	query = strings.ToLower(strings.TrimSpace(query))
	for _, ticket := range tickets {
		if category != "" && category != ticket.Category || status != "" && status != ticket.Status {
			continue
		}
		target := ticket.TargetRef
		haystack := strings.Join([]string{ticket.TicketID, ticket.Title, ticket.Summary, ticket.Kind, ticket.Requester, ticket.Environment, target.AppCode, target.Cluster, target.Namespace, target.ResourceName}, " ")
		if !strings.Contains(strings.ToLower(haystack), query) {
			continue
		}
		result.TotalCount++
		if ticket.mine {
			result.CreatedByMeCount++
		}
		if ticket.CanApprove {
			result.PendingMineCount++
		}
		if scope == "pending_mine" && !ticket.CanApprove || scope == "created_by_me" && !ticket.mine {
			continue
		}
		result.Tickets = append(result.Tickets, ticket)
	}
	sort.Slice(result.Tickets, func(i, j int) bool {
		a, b := result.Tickets[i], result.Tickets[j]
		if a.CanApprove != b.CanApprove {
			return a.CanApprove
		}
		if (a.Status == "pending") != (b.Status == "pending") {
			return a.Status == "pending"
		}
		if a.CreatedAt.Equal(b.CreatedAt) {
			return a.TicketID < b.TicketID
		}
		return a.CreatedAt.After(b.CreatedAt)
	})
	return result, nil
}

func (s *KubeDockService) releaseTicket(a ApprovalItem, m TeamMember) ITSMTicket {
	s.mu.RLock()
	defer s.mu.RUnlock()
	id := "rel:" + strings.TrimPrefix(a.ID, "run:")
	t := ITSMTicket{TicketID: id, Category: "release_approval", Kind: "pipeline_approval", Title: a.AppName + " · " + a.StepName, Summary: a.Branch, Status: a.Status, RiskLevel: "high", Environment: "prod", IsProd: true, TargetRef: ITSMTarget{AppCode: a.AppCode}, Requester: a.Initiator, Approvers: append([]string{}, a.Policy.Approvers...), Votes: []ChangeVote{}, RequiredApprovals: 1, ApprovalMode: a.Policy.Mode, CreatedAt: a.CreatedAt, Payload: map[string]any{"run_id": a.RunID, "step_key": a.StepKey, "branch": a.Branch, "commit": a.Commit}}
	app := s.apps[a.AppCode]
	if app != nil {
		if env := findEnv(app, "prod"); env != nil {
			t.TargetRef.Cluster, t.TargetRef.Namespace = env.Cluster, env.Namespace
		}
	}
	if a.Policy.Mode == "all" {
		t.RequiredApprovals = len(t.Approvers)
	}
	if t.Status == "canceled" {
		t.Status = "failed"
		t.ErrorMessage = "Approval canceled"
	}
	for _, name := range a.ApprovedBy {
		t.Votes = append(t.Votes, ChangeVote{Username: name, Decision: "approve"})
	}
	if a.RejectedBy != "" {
		t.Votes = append(t.Votes, ChangeVote{Username: a.RejectedBy, Decision: "reject", Comment: a.Comment})
	}
	if a.Comment != "" {
		t.Result = a.Comment
	}
	name, _ := s.resolveActorLocked(m.Username)
	t.mine = a.Initiator == m.Username || a.Initiator == name
	t.CanApprove = t.Status == "pending" && !(a.Policy.ForbidSelfApprove && t.mine) && s.hasPermissionLocked(m.Username, PermReleaseApprove) && (slices.Contains(t.Approvers, m.Username) || slices.Contains(t.Approvers, m.DisplayName)) && !slices.Contains(a.ApprovedBy, name)
	return t
}

func (s *KubeDockService) changeTicketLocked(c ChangeRequest, m TeamMember, now time.Time) ITSMTicket {
	t := ITSMTicket{TicketID: fmt.Sprintf("chg:%d", c.ID), Category: "k8s_change", Kind: c.Kind, Title: c.Kind + " · " + c.ResourceName, Summary: c.Reason, Status: c.Status, RiskLevel: "high", Environment: c.EnvCode, IsProd: true, TargetRef: ITSMTarget{AppCode: c.AppCode, ClusterID: c.ClusterID, Namespace: c.Namespace, ResourceName: c.ResourceName}, Requester: c.Requester, Approvers: []string{}, Votes: append([]ChangeVote{}, c.Votes...), RequiredApprovals: 1, ApprovalMode: c.Policy.Mode, ExpiresAt: &c.ExpiresAt, CreatedAt: c.CreatedAt, Payload: c.CreateChangeRequest, mine: m.ID == c.RequesterID}
	if t.Environment == "" {
		t.Environment = "prod"
	}
	for _, cluster := range s.clusters {
		if cluster.ID == c.ClusterID {
			t.TargetRef.Cluster = cluster.Name
			break
		}
	}
	for _, id := range c.CandidateIDs {
		name := strconv.FormatInt(id, 10)
		for _, member := range s.members {
			if member.ID == id {
				name = member.Username
				break
			}
		}
		t.Approvers = append(t.Approvers, name)
	}
	if c.Policy.Mode == "all" {
		t.RequiredApprovals = len(c.CandidateIDs)
	}
	if c.Status == "succeeded" {
		t.Result = c.Message
	}
	if c.Status == "blocked_freeze" || c.Status == "stale" || c.Status == "failed" {
		t.Status, t.ErrorMessage = "failed", c.Message
	}
	current := now.Before(c.ExpiresAt)
	if !current && (c.Status == "pending" || c.Status == "blocked_freeze") {
		t.Status = "expired"
	}
	candidate := slices.Contains(c.CandidateIDs, m.ID)
	t.CanApprove = current && c.Status == "pending" && candidate && slices.Contains(s.candidatesLocked(c.Policy, s.apps[c.AppCode], c.RequesterID), m.ID) && !slices.ContainsFunc(c.Votes, func(v ChangeVote) bool { return v.VoterID == m.ID })
	t.CanRetry = current && (c.Status == "blocked_freeze" || c.Status == "failed" && c.Kind == "prod_scale") && (m.Role == RolePlatformAdmin || t.mine || candidate)
	return t
}

func (s *KubeDockService) DecideITSMRelease(id string, q ChangeDecision, actor string) (any, error) {
	if q.Decision != "approve" && q.Decision != "reject" {
		return nil, errors.New("invalid decision")
	}
	approved := q.Decision == "approve"
	if strings.HasPrefix(id, "demo:") {
		return s.DecideDemoApproval(id, actor, approved, q.Comment)
	}
	run, step, ok := strings.Cut(id, ":")
	number, err := strconv.ParseInt(run, 10, 64)
	if !ok || err != nil || number <= 0 || step == "" {
		return nil, errors.New("invalid release ticket ID")
	}
	if err = s.ApproveStep(number, step, approved, q.Comment, actor); err != nil {
		return nil, err
	}
	return map[string]string{"status": "recorded"}, nil
}

// RetryITSMChange extends the unified API to failed scale executions. The
// executor revalidates signatures, freeze, and the original target revision.
func (s *KubeDockService) RetryITSMChange(ctx context.Context, id int64, actor string) (*ChangeRequest, error) {
	s.mu.Lock()
	member, ok := s.activeMemberLocked(actor)
	var c ChangeRequest
	useLegacy := errors.New("use blocked change retry")
	err := s.changes.MutateChange(ctx, id, 0, nil, func(raw []byte) (string, []byte, error) {
		if err := json.Unmarshal(raw, &c); err != nil {
			return "", nil, err
		}
		if c.Status == "blocked_freeze" {
			return "", nil, useLegacy
		}
		if !ok || member.Role != RolePlatformAdmin && member.ID != c.RequesterID && !slices.Contains(c.CandidateIDs, member.ID) {
			return "", nil, errors.New("权限不足：无法重试")
		}
		if c.Status != "failed" || c.Kind != "prod_scale" || c.TargetReplicas == nil || !time.Now().Before(c.ExpiresAt) {
			return "", nil, errors.New("工单无法重试")
		}
		c.ID, c.Status, c.Message, c.UpdatedAt = id, "executing", "", time.Now().UTC()
		data, err := json.Marshal(c)
		return c.Status, data, err
	})
	if errors.Is(err, useLegacy) {
		s.mu.Unlock()
		return s.RetryChangeRequest(ctx, id, actor)
	}
	if err != nil {
		s.auditChangeLocked(actor, c.Kind, id, "blocked", err.Error())
		s.mu.Unlock()
		return nil, err
	}
	s.auditChangeLocked(actor, c.Kind, id, c.Status, c.diff())
	s.mu.Unlock()
	return s.executeChange(&c, actor)
}
