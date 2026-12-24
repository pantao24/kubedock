package service

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/kubedock/kubedock/internal/db"
)

// IAMEnforcer evaluates a snapshot of roles and bindings without I/O.
type IAMEnforcer struct {
	Roles        []RoleDefinition
	Bindings     []IAMBinding
	Status       string
	machineScope *IAMBinding
}

func iamScopeMatches(b IAMBinding, kind, ref string) bool {
	return b.ScopeType == "global" && b.ScopeRef == "" ||
		b.ScopeType == kind && b.ScopeRef == ref ||
		kind == "namespace" && b.ScopeType == "cluster" && strings.HasPrefix(ref, b.ScopeRef+"/")
}

func iamRules(role RoleDefinition, action string, prod bool) ActionState {
	if prod {
		if state, ok := role.ProdRules[action]; ok {
			return state
		}
	}
	return role.Rules[action]
}

// The empty state means no IAM rule applied and permits callers to consult
// scoped legacy authorization.
func (e IAMEnforcer) decision(action, kind, ref string, prod bool, now time.Time) (ActionState, *time.Time) {
	if e.Status == "disabled" || e.Status == "departed" {
		return Deny, nil
	}
	if e.machineScope != nil && !iamScopeMatches(*e.machineScope, kind, ref) {
		return "", nil
	}
	var result ActionState
	var expiry *time.Time
	for _, b := range e.Bindings {
		if !iamScopeMatches(b, kind, ref) || b.ExpiresAt != nil && !b.ExpiresAt.After(now) {
			continue
		}
		for _, role := range e.Roles {
			if role.Code != b.RoleID {
				continue
			}
			state := iamRules(role, action, prod)
			if state == Deny {
				return Deny, b.ExpiresAt
			}
			if state != Allow && state != Approve {
				break
			}
			merged := iamMerge(result, state)
			if merged != result || state == result && (b.ExpiresAt == nil || expiry != nil && b.ExpiresAt.After(*expiry)) {
				expiry = b.ExpiresAt
			}
			result = merged
			break
		}
	}
	return result, expiry
}

func (e IAMEnforcer) EvaluateIAM(action, kind, ref string, prod bool, now time.Time) ActionState {
	if !validIAMScope(kind, ref) {
		return Deny
	}
	state, _ := e.decision(action, kind, ref, prod, now)
	return iamMerge(state, "")
}

func (s *KubeDockService) EvaluateIAM(username, action, scopeType, scopeRef string, isProd bool) ActionState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	state, _ := s.evaluateIAMLocked(username, action, scopeType, scopeRef, isProd)
	return iamMerge(state, "")
}

func (s *KubeDockService) evaluateIAMLocked(username, action, scopeType, scopeRef string, isProd bool) (ActionState, *time.Time) {
	if !validIAMScope(scopeType, scopeRef) {
		return Deny, nil
	}
	enforcer, err := s.iamEnforcerLocked(username)
	if err != nil {
		return Deny, nil
	}
	state, expiry := enforcer.decision(action, scopeType, scopeRef, isProd, time.Now())
	if state == "" && strings.HasPrefix(username, iamSAActorPrefix) {
		return Deny, nil
	}
	return state, expiry
}

func (s *KubeDockService) iamEnforcerLocked(username string) (IAMEnforcer, error) {
	var e IAMEnforcer
	store, ok := s.store.(iamStore)
	if !ok {
		return e, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if strings.HasPrefix(username, iamSAActorPrefix) {
		account, err := loadActiveMachineAccount(ctx, store.IAMQueries(), username)
		if err != nil {
			return e, err
		}
		binding := IAMBinding{RoleID: account.RoleID, ScopeType: account.ScopeType, ScopeRef: account.ScopeRef}
		e.machineScope = &binding
		e.Bindings, err = iamList[IAMBinding](ctx, store.IAMQueries(), `SELECT `+iamBindingJSON+` FROM iam_bindings
			WHERE subject_type='service_account' AND subject_id=$1 ORDER BY id`, strconv.FormatInt(account.ID, 10))
		e.Bindings = append(e.Bindings, binding)
		e.Roles = s.roles
		return e, err
	}
	// Imported bindings mirror legacy checks. Applying them again could broaden
	// the project, namespace, and ownership constraints of those checks.
	_, status, bindings, err := loadIAMEntitlements(ctx, store.IAMQueries(), username, false)
	e.Status, e.Bindings = status, bindings
	if len(bindings) > 0 {
		e.Roles = make([]RoleDefinition, len(s.roles))
		for i, role := range s.roles {
			e.Roles[i] = role.clone()
		}
	}
	return e, err
}

func loadIAMEntitlements(ctx context.Context, q db.IAMQueries, username string, includeLegacy bool) (int64, string, []IAMBinding, error) {
	var id int64
	var status string
	var bindings []IAMBinding
	err := q.QueryRow(ctx, `SELECT COALESCE(u.id,0),COALESCE(u.status,''),COALESCE((
  SELECT jsonb_agg((to_jsonb(b)-'legacy_key'-'group_id') || jsonb_build_object('inherited_from',
   CASE b.subject_type WHEN 'group' THEN 'group:'||g.code
    WHEN 'team' THEN 'team:'||u.team_id ELSE 'direct' END) ORDER BY b.id)
  FROM iam_bindings b LEFT JOIN iam_groups g ON g.id=b.group_id
  WHERE ($2 OR b.legacy_key IS NULL)
   AND (b.expires_at IS NULL OR b.expires_at>statement_timestamp())
   AND ((b.subject_type='user' AND b.subject_id=u.id::text)
    OR (b.subject_type='team' AND u.team_id<>'' AND b.subject_id=u.team_id)
    OR EXISTS(SELECT FROM iam_group_members m WHERE m.group_id=b.group_id AND m.user_id=u.id))
  ),'[]'::jsonb)
  FROM (SELECT $1::text AS username) principal LEFT JOIN iam_users u USING (username)`, username, includeLegacy).Scan(&id, &status, &bindings)
	return id, status, bindings, err
}
