package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/kubedock/kubedock/internal/db"
	"golang.org/x/crypto/bcrypt"
)

var (
	ErrIAMUnavailable = errors.New("IAM requires PostgreSQL")
	ErrIAMNotFound    = errors.New("IAM resource not found")
	ErrIAMConflict    = errors.New("IAM resource conflicts with existing data")
	ErrIAMInvalid     = errors.New("invalid IAM input")
)

type iamStore interface {
	IAMQueries() db.IAMQueries
	IAMTransaction(context.Context, func(db.IAMQueries) error) error
}

type IAMUser struct {
	ID          int64      `json:"id"`
	Username    string     `json:"username"`
	DisplayName string     `json:"display_name"`
	Email       string     `json:"email"`
	SourceType  string     `json:"source_type"`
	ExternalID  *string    `json:"external_id"`
	Status      string     `json:"status"`
	TeamID      string     `json:"team_id"`
	Department  string     `json:"department"`
	LastLoginAt *time.Time `json:"last_login_at"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

type IAMUserInput struct {
	Username    string   `json:"username"`
	DisplayName *string  `json:"display_name"`
	Email       *string  `json:"email"`
	TeamID      *string  `json:"team_id"`
	Department  *string  `json:"department"`
	Status      *string  `json:"status"`
	Password    string   `json:"password"`
	RoleIDs     []string `json:"role_ids"`
}

func (s *KubeDockService) iamStore(ctx context.Context) (iamStore, error) {
	s.mu.RLock()
	store, ok := s.store.(iamStore)
	s.mu.RUnlock()
	if !ok {
		return nil, ErrIAMUnavailable
	}
	return store, nil
}

func iamError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrIAMNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505", "23503":
			return ErrIAMConflict
		case "23514", "22021":
			return ErrIAMInvalid
		}
	}
	return err
}

// IAM projections explicitly remove credentials before serialization.
const iamUserJSON = "to_jsonb(iam_users) - 'password_hash' - 'source_id'"

func iamList[T any](ctx context.Context, q db.IAMQueries, statement string, args ...any) ([]T, error) {
	rows, err := q.Query(ctx, statement, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return pgx.CollectRows(rows, pgx.RowTo[T])
}

func validIAMStatus(status string) bool {
	switch status {
	case "active", "disabled", "departed", "transferred":
		return true
	}
	return false
}

func (s *KubeDockService) ListIAMUsers(ctx context.Context) ([]IAMUser, error) {
	store, err := s.iamStore(ctx)
	if err != nil {
		return nil, err
	}
	return iamList[IAMUser](ctx, store.IAMQueries(), "SELECT "+iamUserJSON+" FROM iam_users ORDER BY username")
}

func (s *KubeDockService) SaveIAMUser(ctx context.Context, username, actor string, input IAMUserInput) (IAMUser, error) {
	var user IAMUser
	create := username == ""
	if create {
		username = input.Username
	}
	if username == "" || len(username) > 128 || strings.ContainsAny(username, " /\\\t\n\r") ||
		(!create && input.Username != "" && username != input.Username) ||
		(input.Status != nil && !validIAMStatus(*input.Status)) ||
		(!create && len(input.RoleIDs) > 0) {
		return user, ErrIAMInvalid
	}
	store, err := s.iamStore(ctx)
	if err != nil {
		return user, err
	}
	hash := ""
	if create || input.Password != "" {
		if len(input.Password) < 8 || len(input.Password) > 72 {
			return user, ErrIAMInvalid
		}
		hashed, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
		if err != nil {
			return user, err
		}
		hash = string(hashed)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	err = store.IAMTransaction(ctx, func(q db.IAMQueries) error {
		if input.TeamID != nil && *input.TeamID != "" && !s.iamTeamExistsLocked(*input.TeamID) {
			return ErrIAMInvalid
		}
		if create {
			if err := q.QueryRow(ctx, `INSERT INTO iam_users(username,display_name,email,team_id,department,status,password_hash)
    VALUES($1,coalesce($2,$1),coalesce($3,''),coalesce($4,''),coalesce($5,''),coalesce($6,'active'),$7)
    RETURNING `+iamUserJSON, username, input.DisplayName, input.Email, input.TeamID, input.Department, input.Status, hash).Scan(&user); err != nil {
				return err
			}
			seen := map[string]bool{}
			for _, role := range input.RoleIDs {
				if seen[role] {
					continue
				}
				seen[role] = true
				if s.roleLocked(role) == nil {
					return ErrIAMInvalid
				}
				if _, err := q.Exec(ctx, `INSERT INTO iam_bindings(subject_type,subject_id,role_id,scope_type,created_by)
      VALUES('user',$1::bigint::text,$2,'global',$3)`, user.ID, role, actor); err != nil {
					return err
				}
			}
			return nil
		}
		var sourceType string
		if err := q.QueryRow(ctx, "SELECT source_type FROM iam_users WHERE username=$1 FOR UPDATE", username).Scan(&sourceType); err != nil {
			return err
		}
		if sourceType != "local" && (input.Email != nil || input.Department != nil || hash != "") {
			return ErrIAMInvalid
		}
		if err := q.QueryRow(ctx, `UPDATE iam_users SET display_name=coalesce($2,display_name), email=coalesce($3,email),
   team_id=coalesce($4,team_id), department=coalesce($5,department), status=coalesce($6,status),
   password_hash=coalesce(nullif($7,''),password_hash), updated_at=now()
   WHERE username=$1 RETURNING `+iamUserJSON, username, input.DisplayName, input.Email, input.TeamID, input.Department, input.Status, hash).Scan(&user); err != nil {
			return err
		}
		if user.Status != "active" || hash != "" {
			return revokeIAMSessions(ctx, q, user.ID)
		}
		return nil
	})
	if err == nil && (user.Status != "active" || (!create && hash != "")) {
		s.revokeIAMMemoryLocked(user.Username)
	}
	return user, iamError(err)
}

func revokeIAMSessions(ctx context.Context, q db.IAMQueries, id int64) error {
	_, err := q.Exec(ctx, "DELETE FROM auth_sessions WHERE iam_user_id=$1", id)
	return err
}

func (s *KubeDockService) revokeIAMMemoryLocked(username string) {
	for id, v := range s.auth.sessions {
		if v.username == username {
			delete(s.auth.sessions, id)
		}
	}
}

func (s *KubeDockService) iamTeamExistsLocked(id string) bool {
	for _, team := range s.teams {
		if team.ID == id {
			return true
		}
	}
	return false
}
