package service

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/kubedock/kubedock/internal/db"
)

type IAMBinding struct {
	ID          int64      `json:"id"`
	SubjectType string     `json:"subject_type"`
	SubjectID   string     `json:"subject_id"`
	RoleID      string     `json:"role_id"`
	ScopeType   string     `json:"scope_type"`
	ScopeRef    string     `json:"scope_ref"`
	ExpiresAt   *time.Time `json:"expires_at"`
	Reason      string     `json:"reason"`
	CreatedBy   string     `json:"created_by"`
	CreatedAt   time.Time  `json:"created_at"`
}

type IAMBindingFilter struct {
	SubjectID, RoleID, ScopeType, ScopeRef string
}

const iamBindingJSON = "to_jsonb(iam_bindings) - 'legacy_key'"

// CanManageIAM accepts the existing platform administrator role and explicit
// global IAM administrator bindings. Imported bindings remain a migration view
// of legacy roles, whose authorization is still decided by the legacy service.
func (s *KubeDockService) CanManageIAM(ctx context.Context, actor TeamMember) bool {
	if actor.Role == RolePlatformAdmin {
		return true
	}
	store, err := s.iamStore(ctx)
	if err != nil {
		return false
	}
	var allowed bool
	err = store.IAMQueries().QueryRow(ctx, `SELECT EXISTS(
	 SELECT FROM iam_users u JOIN iam_bindings b ON
	  ((b.subject_type='user' AND b.subject_id=u.id::text) OR
	   (b.subject_type='team' AND b.subject_id=u.team_id))
	 WHERE u.username=$1 AND u.status='active' AND b.role_id='platform_admin'
	  AND b.scope_type='global' AND b.scope_ref='' AND b.legacy_key IS NULL
	  AND (b.expires_at IS NULL OR b.expires_at>now())
	)`, actor.Username).Scan(&allowed)
	return err == nil && allowed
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
		case "user":
			id, err := strconv.ParseInt(b.SubjectID, 10, 64)
			if err != nil || id <= 0 || strconv.FormatInt(id, 10) != b.SubjectID {
				return ErrIAMInvalid
			}
			var exists bool
			if err := q.QueryRow(ctx, "SELECT EXISTS(SELECT FROM iam_users WHERE id=$1)", id).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				return ErrIAMNotFound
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
	var user IAMUser
	var bindings []IAMBinding
	err = store.IAMTransaction(ctx, func(q db.IAMQueries) error {
		if err := q.QueryRow(ctx, "SELECT "+iamUserJSON+" FROM iam_users WHERE username=$1", username).Scan(&user); err != nil {
			return err
		}
		if user.Status != "active" {
			return nil
		}
		var err error
		bindings, err = iamList[IAMBinding](ctx, q, `SELECT `+iamBindingJSON+` FROM iam_bindings
   WHERE ((subject_type='user' AND subject_id=$1) OR (subject_type='team' AND subject_id=$2))
   AND (expires_at IS NULL OR expires_at>now()) ORDER BY id`, strconv.FormatInt(user.ID, 10), user.TeamID)
		return err
	})
	if err != nil {
		return nil, iamError(err)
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
			item := IAMEffectiveAction{Code: p.Code, Resource: resource, Action: action, NonProd: Deny, Prod: Deny, Bindings: []IAMEffectiveSource{}}
			for _, b := range bindings {
				if b.ExpiresAt != nil && !b.ExpiresAt.After(now) {
					continue
				}
				if b.ScopeType != "global" && (b.ScopeType != key.kind || b.ScopeRef != key.ref) &&
					!(key.kind == "namespace" && b.ScopeType == "cluster" && strings.HasPrefix(key.ref, b.ScopeRef+"/")) {
					continue
				}
				role, ok := byRole[b.RoleID]
				if !ok {
					continue
				}
				n, p := iamMerge(Deny, role.state(p.Code, "nonprod")), iamMerge(Deny, role.state(p.Code, "prod"))
				if n == Deny && p == Deny {
					continue
				}
				item.NonProd = iamMerge(item.NonProd, n)
				item.Prod = iamMerge(item.Prod, p)
				item.Bindings = append(item.Bindings, IAMEffectiveSource{IAMBinding: b, NonProd: n, Prod: p})
			}
			entry.Permissions = append(entry.Permissions, item)
		}
		out = append(out, entry)
	}
	return out
}

func iamMerge(a, b ActionState) ActionState {
	if a == Allow || b == Allow {
		return Allow
	}
	if a == Approve || b == Approve {
		return Approve
	}
	return Deny
}
