package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/kubedock/kubedock/internal/db"
)

type IAMServiceAccount struct {
	ID            int64     `json:"id"`
	Name          string    `json:"name"`
	DisplayName   string    `json:"display_name"`
	Description   string    `json:"description"`
	RoleID        string    `json:"role_id"`
	ScopeType     string    `json:"scope_type"`
	ScopeRef      string    `json:"scope_ref"`
	OwnerUsername string    `json:"owner_username"`
	Status        string    `json:"status"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type IAMToken struct {
	ID          int64      `json:"id"`
	TokenType   string     `json:"token_type"`
	OwnerType   string     `json:"owner_type"`
	OwnerID     int64      `json:"owner_id"`
	Name        string     `json:"name"`
	TokenPrefix string     `json:"token_prefix"`
	Scopes      []string   `json:"scopes_json"`
	ExpiresAt   *time.Time `json:"expires_at"`
	LastUsedAt  *time.Time `json:"last_used_at"`
	RevokedAt   *time.Time `json:"revoked_at"`
	CreatedBy   string     `json:"created_by"`
	CreatedAt   time.Time  `json:"created_at"`
}

func iamTokenAudit(ctx context.Context, q db.IAMQueries, actor TeamMember, action, resource, status, detail string) error {
	_, err := q.Exec(ctx, `INSERT INTO audit_logs(actor,role,action,resource,status,detail) VALUES($1,$2,$3,$4,$5,$6)`, actor.Username, actor.Role, action, resource, status, detail)
	return err
}

func (s *KubeDockService) IAMServiceAccounts(ctx context.Context, actor TeamMember) ([]IAMServiceAccount, error) {
	store, err := s.iamStore(ctx)
	if err != nil {
		return nil, err
	}
	items, err := iamList[IAMServiceAccount](ctx, store.IAMQueries(), `SELECT to_jsonb(iam_service_accounts) FROM iam_service_accounts ORDER BY id`)
	if err == nil {
		err = iamTokenAudit(ctx, store.IAMQueries(), actor, "iam.service_account.list", "service_accounts", "succeeded", "")
	}
	return items, err
}

func (s *KubeDockService) WriteIAMServiceAccount(ctx context.Context, actor TeamMember, id int64, in *IAMServiceAccount) (out IAMServiceAccount, err error) {
	store, err := s.iamStore(ctx)
	if err != nil {
		return out, err
	}
	if in != nil {
		if in.Status == "" {
			in.Status = "active"
		}
		if in.ScopeType == "" {
			in.ScopeType = "global"
		}
		in.Name = strings.TrimSpace(in.Name)
		s.mu.RLock()
		validRole := s.roleLocked(in.RoleID) != nil
		s.mu.RUnlock()
		if in.Name == "" || !validRole || !validIAMScope(in.ScopeType, in.ScopeRef) || (in.Status != "active" && in.Status != "disabled") {
			return out, ErrIAMInvalid
		}
	}
	err = store.IAMTransaction(ctx, func(q db.IAMQueries) error {
		var err error
		action := "update"
		switch {
		case in == nil:
			action = "delete"
			err = q.QueryRow(ctx, `DELETE FROM iam_service_accounts WHERE id=$1 RETURNING to_jsonb(iam_service_accounts)`, id).Scan(&out)
		case id == 0:
			action = "create"
			err = q.QueryRow(ctx, `INSERT INTO iam_service_accounts(name,display_name,description,role_id,scope_type,scope_ref,status,owner_username)
   VALUES($1,$2,$3,$4,$5,$6,$7,$8) RETURNING to_jsonb(iam_service_accounts)`, in.Name, in.DisplayName, in.Description, in.RoleID, in.ScopeType, in.ScopeRef, in.Status, actor.Username).Scan(&out)
		default:
			err = q.QueryRow(ctx, `UPDATE iam_service_accounts SET name=$2,display_name=$3,description=$4,role_id=$5,scope_type=$6,scope_ref=$7,status=$8,updated_at=now()
   WHERE id=$1 RETURNING to_jsonb(iam_service_accounts)`, id, in.Name, in.DisplayName, in.Description, in.RoleID, in.ScopeType, in.ScopeRef, in.Status).Scan(&out)
		}
		if err != nil {
			return err
		}
		return iamTokenAudit(ctx, q, actor, "iam.service_account."+action, strconv.FormatInt(out.ID, 10), "succeeded", "")
	})
	return out, iamError(err)
}

func (s *KubeDockService) IAMTokens(ctx context.Context, actor TeamMember, own bool) ([]IAMToken, error) {
	store, err := s.iamStore(ctx)
	if err != nil {
		return nil, err
	}
	items, err := iamList[IAMToken](ctx, store.IAMQueries(), `SELECT `+db.IAMTokenJSON+` FROM iam_api_tokens
 WHERE NOT $1 OR (owner_type='user' AND owner_id=(SELECT id FROM iam_users WHERE username=$2)) ORDER BY id`, own, actor.Username)
	if err == nil {
		err = iamTokenAudit(ctx, store.IAMQueries(), actor, "iam.token.list", "tokens", "succeeded", "")
	}
	return items, err
}

func iamTokenHash(plain string) string {
	digest := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(digest[:])
}

func (s *KubeDockService) CreateIAMToken(ctx context.Context, actor TeamMember, own bool, in IAMToken) (out IAMToken, plain string, err error) {
	store, err := s.iamStore(ctx)
	if err != nil {
		return out, "", err
	}
	if in.TokenType == "" {
		in.TokenType = "pat"
	}
	if own {
		in.OwnerID = 0
	}
	if strings.TrimSpace(in.Name) == "" || (in.ExpiresAt != nil && !in.ExpiresAt.After(time.Now())) {
		return out, "", ErrIAMInvalid
	}
	if in.Scopes == nil {
		in.Scopes = []string{}
	}
	prefix := "kd_pat_"
	in.OwnerType = "user"
	switch in.TokenType {
	case "pat":
	case "service_account":
		if own {
			return out, "", ErrIAMInvalid
		}
		prefix = "kd_sa_"
		in.OwnerType = "service_account"
	default:
		return out, "", ErrIAMInvalid
	}
	secret := make([]byte, 32)
	if _, err = rand.Read(secret); err != nil {
		return out, "", err
	}
	plain = prefix + hex.EncodeToString(secret)
	err = store.IAMTransaction(ctx, func(q db.IAMQueries) error {
		var ownerID int64
		var err error
		if in.OwnerType == "user" {
			if in.OwnerID == 0 {
				// A legacy login can precede the next snapshot-based IAM import.
				if _, err = q.Exec(ctx, `INSERT INTO iam_users(username,display_name,email)
              VALUES($1,$2,$3) ON CONFLICT(username) DO NOTHING`, actor.Username, actor.DisplayName, actor.Email); err != nil {
					return err
				}
			}
			err = q.QueryRow(ctx, `SELECT id FROM iam_users WHERE status='active' AND (($1=0 AND username=$2) OR id=$1) FOR UPDATE`, in.OwnerID, actor.Username).Scan(&ownerID)
		} else {
			err = q.QueryRow(ctx, `SELECT id FROM iam_service_accounts WHERE id=$1 AND status='active' FOR UPDATE`, in.OwnerID).Scan(&ownerID)
		}
		if err != nil {
			return err
		}
		err = q.QueryRow(ctx, `INSERT INTO iam_api_tokens(token_type,owner_type,owner_id,name,token_prefix,token_hash,scopes_json,expires_at,created_by)
  VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING `+db.IAMTokenJSON,
			in.TokenType, in.OwnerType, ownerID, in.Name, plain[:len(prefix)+6], iamTokenHash(plain), in.Scopes, in.ExpiresAt, actor.Username).Scan(&out)
		if err != nil {
			return err
		}
		return iamTokenAudit(ctx, q, actor, "iam.token.create", strconv.FormatInt(out.ID, 10), "succeeded", out.TokenPrefix)
	})
	if err != nil {
		return IAMToken{}, "", iamError(err)
	}
	return out, plain, nil
}

func (s *KubeDockService) RevokeIAMToken(ctx context.Context, actor TeamMember, own bool, id int64) error {
	store, err := s.iamStore(ctx)
	if err != nil {
		return err
	}
	return iamError(store.IAMTransaction(ctx, func(q db.IAMQueries) error {
		var prefix string
		err := q.QueryRow(ctx, `UPDATE iam_api_tokens SET revoked_at=COALESCE(revoked_at,now()) WHERE id=$1
  AND (NOT $2 OR (owner_type='user' AND owner_id=(SELECT id FROM iam_users WHERE username=$3))) RETURNING token_prefix`, id, own, actor.Username).Scan(&prefix)
		if err != nil {
			return err
		}
		return iamTokenAudit(ctx, q, actor, "iam.token.revoke", strconv.FormatInt(id, 10), "succeeded", prefix)
	}))
}

const iamSAActorPrefix = "service-account:"

func (s *KubeDockService) machineMemberLocked(ctx context.Context, username string) (TeamMember, bool) {
	store, ok := s.store.(iamStore)
	if !ok {
		return TeamMember{}, false
	}
	account, err := loadActiveMachineAccount(ctx, store.IAMQueries(), username)
	if err != nil || s.roleLocked(account.RoleID) == nil {
		return TeamMember{}, false
	}
	project := ""
	if account.ScopeType == "global" {
		project = "*"
	} else if account.ScopeType == "project" {
		project = account.ScopeRef
	}
	return TeamMember{ID: -account.ID, Username: username, DisplayName: username, Status: "active", Role: Role(account.RoleID), ProjectScope: project}, true
}

func loadActiveMachineAccount(ctx context.Context, q db.IAMQueries, username string) (IAMServiceAccount, error) {
	var account IAMServiceAccount
	id, err := strconv.ParseInt(strings.TrimPrefix(username, iamSAActorPrefix), 10, 64)
	if err != nil {
		return account, err
	}
	err = q.QueryRow(ctx, `SELECT to_jsonb(iam_service_accounts) FROM iam_service_accounts WHERE id=$1 AND status='active'`, id).Scan(&account)
	return account, err
}

type IAMBearer struct {
	Token     IAMToken
	ScopeType string
	ScopeRef  string
}

func (s *KubeDockService) ResolveSession(ctx context.Context, cookie, demo, bearer string) (TeamMember, IAMBearer, bool) {
	if bearer == "" {
		m, ok := s.Authenticate(cookie, demo)
		return m, IAMBearer{}, ok
	}
	var result IAMBearer
	if !strings.HasPrefix(bearer, "kd_pat_") && !strings.HasPrefix(bearer, "kd_sa_") {
		return TeamMember{}, result, false
	}
	store, err := s.iamStore(ctx)
	if err != nil {
		return TeamMember{}, result, false
	}
	q := store.IAMQueries()
	var username string
	err = q.QueryRow(ctx, `SELECT (to_jsonb(t)-'token_hash'),COALESCE(u.username,''),COALESCE(a.scope_type,''),COALESCE(a.scope_ref,'')
 FROM iam_api_tokens t LEFT JOIN iam_users u ON t.owner_type='user' AND u.id=t.owner_id
 LEFT JOIN iam_service_accounts a ON t.owner_type='service_account' AND a.id=t.owner_id
 WHERE token_hash=$1 AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at>now())
 AND (u.status='active' OR a.status='active')`, iamTokenHash(bearer)).Scan(&result.Token, &username, &result.ScopeType, &result.ScopeRef)
	if err != nil {
		return TeamMember{}, IAMBearer{}, false
	}
	if result.Token.OwnerType == "service_account" {
		username = fmt.Sprintf("%s%d", iamSAActorPrefix, result.Token.OwnerID)
	}
	s.mu.RLock()
	m, ok := s.activeMemberLocked(username)
	s.mu.RUnlock()
	return m, result, ok && m.Username == username
}

func (s *KubeDockService) AuditBearer(ctx context.Context, actor TeamMember, b IAMBearer, pattern string, allowed bool) error {
	store, err := s.iamStore(ctx)
	if err != nil {
		return err
	}
	status := "blocked"
	if allowed {
		status = "allowed"
	}
	if err = iamTokenAudit(ctx, store.IAMQueries(), actor, "iam.token.use", pattern, status, b.Token.TokenPrefix); err != nil {
		return err
	}
	if b.Token.LastUsedAt == nil || time.Since(*b.Token.LastUsedAt) >= time.Minute {
		go func() {
			touch, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_, _ = store.IAMQueries().Exec(touch, `UPDATE iam_api_tokens SET last_used_at=now() WHERE id=$1 AND (last_used_at IS NULL OR last_used_at<now()-interval '1 minute')`, b.Token.ID)
		}()
	}
	return nil
}
