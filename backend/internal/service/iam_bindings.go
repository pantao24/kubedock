package service

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/kubedock/kubedock/internal/db"
)

type IAMBinding struct {
	InheritedFrom string     `json:"inherited_from,omitempty"`
	ID            int64      `json:"id"`
	SubjectType   string     `json:"subject_type"`
	SubjectID     string     `json:"subject_id"`
	RoleID        string     `json:"role_id"`
	ScopeType     string     `json:"scope_type"`
	ScopeRef      string     `json:"scope_ref"`
	ExpiresAt     *time.Time `json:"expires_at"`
	Reason        string     `json:"reason"`
	CreatedBy     string     `json:"created_by"`
	CreatedAt     time.Time  `json:"created_at"`
}

type IAMBindingFilter struct {
	SubjectID, RoleID, ScopeType, ScopeRef string
}

const iamBindingJSON = "to_jsonb(iam_bindings) - 'legacy_key'"

func (s *KubeDockService) CanManageIAM(_ context.Context, actor TeamMember) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	e, err := s.iamEnforcerLocked(actor.Username)
	if err != nil {
		return false
	}
	state, _ := e.decision("role:assign", "global", "", false, time.Now())
	if state == Deny || state == Approve {
		return false
	}
	if actor.Role == RolePlatformAdmin {
		return true
	}
	now := time.Now()
	for _, binding := range e.Bindings {
		if binding.RoleID == string(RolePlatformAdmin) && iamScopeMatches(binding, "global", "") &&
			(binding.ExpiresAt == nil || binding.ExpiresAt.After(now)) {
			return state == Allow
		}
	}
	return false
}

func (s *KubeDockService) ListIAMBindings(ctx context.Context, f IAMBindingFilter) ([]IAMBinding, error) {
	store, err := s.iamStore(ctx)
	if err != nil {
		return nil, err
	}
	return iamList[IAMBinding](ctx, store.IAMQueries(), `SELECT `+iamBindingJSON+` FROM iam_bindings
 WHERE ($1='' OR subject_id=$1) AND ($2='' OR role_id=$2)
 AND ($3='' OR scope_type=$3) AND ($4='' OR scope_ref=$4)
 AND (expires_at IS NULL OR expires_at>now()) ORDER BY id`, f.SubjectID, f.RoleID, f.ScopeType, f.ScopeRef)
}

func validIAMScope(kind, ref string) bool {
	switch kind {
	case "global":
		return ref == ""
	case "project", "cluster":
		return ref != "" && !strings.Contains(ref, "/")
	case "namespace":
		cluster, ns, ok := strings.Cut(ref, "/")
		return ok && cluster != "" && ns != "" && !strings.Contains(ns, "/")
	}
	return false
}

func (s *KubeDockService) CreateIAMBinding(ctx context.Context, b IAMBinding, actor string) (IAMBinding, error) {
	store, err := s.iamStore(ctx)
	if err != nil {
		return IAMBinding{}, err
	}
	if !validIAMScope(b.ScopeType, b.ScopeRef) || (b.ExpiresAt != nil && !b.ExpiresAt.After(time.Now())) {
		return IAMBinding{}, ErrIAMInvalid
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.roleLocked(b.RoleID) == nil {
		return IAMBinding{}, ErrIAMInvalid
	}
	var saved IAMBinding
	err = store.IAMTransaction(ctx, func(q db.IAMQueries) error {
		switch b.SubjectType {
		case "user", "group":
			id, err := strconv.ParseInt(b.SubjectID, 10, 64)
			if err != nil || id <= 0 || strconv.FormatInt(id, 10) != b.SubjectID {
				return ErrIAMInvalid
			}
			var exists bool
			query := "SELECT EXISTS(SELECT FROM iam_users WHERE id=$1)"
			if b.SubjectType == "group" {
				query = "SELECT EXISTS(SELECT FROM iam_groups WHERE id=$1 FOR KEY SHARE)"
			}
			if err := q.QueryRow(ctx, query, id).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				return ErrIAMNotFound
			}
		case "service_account":
			if b.SubjectID == "" || strings.TrimSpace(b.SubjectID) != b.SubjectID {
				return ErrIAMInvalid
			}
		case "team":
			if !s.iamTeamExistsLocked(b.SubjectID) {
				return ErrIAMNotFound
			}
		default:
			return ErrIAMInvalid
		}
		return q.QueryRow(ctx, `INSERT INTO iam_bindings(subject_type,subject_id,role_id,scope_type,scope_ref,expires_at,reason,created_by)
   VALUES($1,$2,$3,$4,$5,$6,$7,$8) RETURNING `+iamBindingJSON,
			b.SubjectType, b.SubjectID, b.RoleID, b.ScopeType, b.ScopeRef, b.ExpiresAt, b.Reason, actor).Scan(&saved)
	})
	return saved, iamError(err)
}

func (s *KubeDockService) DeleteIAMBinding(ctx context.Context, id int64) error {
	store, err := s.iamStore(ctx)
	if err != nil {
		return err
	}
	tag, err := store.IAMQueries().Exec(ctx, "DELETE FROM iam_bindings WHERE id=$1", id)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrIAMNotFound
	}
	return err
}

type IAMEffectiveAction struct {
	Code     string               `json:"code"`
	Resource string               `json:"resource"`
	Action   string               `json:"action"`
	NonProd  ActionState          `json:"nonprod"`
	Prod     ActionState          `json:"prod"`
	Bindings []IAMEffectiveSource `json:"bindings"`
}

type IAMEffectiveSource struct {
	IAMBinding
	NonProd ActionState `json:"nonprod"`
	Prod    ActionState `json:"prod"`
}

type IAMEffectiveScope struct {
	ScopeType   string               `json:"scope_type"`
	ScopeRef    string               `json:"scope_ref"`
	Permissions []IAMEffectiveAction `json:"permissions"`
}

func (s *KubeDockService) IAMEffectivePermissions(ctx context.Context, username string) ([]IAMEffectiveScope, error) {
	store, err := s.iamStore(ctx)
	if err != nil {
		return nil, err
	}
	id, status, bindings, err := loadIAMEntitlements(ctx, store.IAMQueries(), username, true)
	if err != nil {
		return nil, iamError(err)
	}
	if id == 0 {
		return nil, ErrIAMNotFound
	}
	if status == "disabled" || status == "departed" {
		bindings = nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return iamEvaluate(bindings, s.roles, time.Now()), nil
}

func iamEvaluate(bindings []IAMBinding, roles []RoleDefinition, now time.Time) []IAMEffectiveScope {
	type scope struct{ kind, ref string }
	scopes := []scope{{"global", ""}}
	seen := map[scope]bool{scopes[0]: true}
	for _, b := range bindings {
		if b.ExpiresAt != nil && !b.ExpiresAt.After(now) {
			continue
		}
		key := scope{b.ScopeType, b.ScopeRef}
		if !seen[key] {
			seen[key] = true
			scopes = append(scopes, key)
		}
	}
	byRole := make(map[string]RoleDefinition, len(roles))
	for _, r := range roles {
		byRole[r.Code] = r
	}
	out := make([]IAMEffectiveScope, 0, len(scopes))
	for _, key := range scopes {
		entry := IAMEffectiveScope{ScopeType: key.kind, ScopeRef: key.ref}
		for _, p := range PermissionCatalog() {
			resource, action, _ := strings.Cut(p.Code, ":")
			item := IAMEffectiveAction{Code: p.Code, Resource: resource, Action: action, Bindings: []IAMEffectiveSource{}}
			enforcer := IAMEnforcer{Roles: roles, Bindings: bindings}
			item.NonProd = enforcer.EvaluateIAM(p.Code, key.kind, key.ref, false, now)
			item.Prod = enforcer.EvaluateIAM(p.Code, key.kind, key.ref, true, now)
			for _, b := range bindings {
				if !iamScopeMatches(b, key.kind, key.ref) || b.ExpiresAt != nil && !b.ExpiresAt.After(now) {
					continue
				}
				role, ok := byRole[b.RoleID]
				if !ok {
					continue
				}
				nonprod, prod := iamRules(role, p.Code, false), iamRules(role, p.Code, true)
				if nonprod == "" && prod == "" {
					continue
				}
				item.Bindings = append(item.Bindings, IAMEffectiveSource{IAMBinding: b, NonProd: iamMerge(nonprod, ""), Prod: iamMerge(prod, "")})
			}
			entry.Permissions = append(entry.Permissions, item)
		}
		out = append(out, entry)
	}
	return out
}

func iamMerge(a, b ActionState) ActionState {
	if a == Deny || b == Deny {
		return Deny
	}
	if a == Allow || b == Allow {
		return Allow
	}
	if a == Approve || b == Approve {
		return Approve
	}
	return Deny
}
