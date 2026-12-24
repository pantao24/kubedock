package db

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type LocalUser struct {
	ID           int64     `json:"id"`
	Username     string    `json:"username"`
	DisplayName  string    `json:"display_name"`
	Email        string    `json:"email"`
	Role         string    `json:"role"`
	PasswordHash string    `json:"-"`
	Disabled     bool      `json:"disabled"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type LocalUserStore interface {
	FindLocalUser(context.Context, string) (LocalUser, error)
	ListLocalUsers(context.Context) ([]LocalUser, error)
	InsertLocalUser(context.Context, LocalUser) (LocalUser, error)
	UpdateLocalUser(context.Context, LocalUser, LocalUser) (LocalUser, error)
}

var (
	ErrLastLocalAdmin   = errors.New("cannot disable or demote the last active local platform administrator")
	ErrLocalUserChanged = errors.New("local account changed concurrently")
)

const userColumns = `id, username, display_name, email,
 coalesce((SELECT role_id FROM iam_bindings WHERE subject_type='user' AND subject_id=iam_users.id::text
 AND scope_type='global' AND expires_at IS NULL
 ORDER BY (role_id='platform_admin') DESC,id LIMIT 1),'viewer'),
 password_hash, status<>'active', created_at, updated_at`

func scanLocalUser(row pgx.Row) (LocalUser, error) {
	var u LocalUser
	err := row.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Email, &u.Role, &u.PasswordHash, &u.Disabled, &u.CreatedAt, &u.UpdatedAt)
	return u, err
}

func (s *PostgresStore) FindLocalUser(ctx context.Context, username string) (LocalUser, error) {
	return scanLocalUser(s.pool.QueryRow(ctx, "SELECT "+userColumns+" FROM iam_users WHERE username=$1 AND source_type='local' AND password_hash<>''", username))
}

func (s *PostgresStore) ListLocalUsers(ctx context.Context) ([]LocalUser, error) {
	rows, err := s.pool.Query(ctx, "SELECT "+userColumns+" FROM iam_users WHERE source_type='local' AND password_hash<>'' ORDER BY username")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	users := []LocalUser{}
	for rows.Next() {
		u, err := scanLocalUser(rows)
		if err != nil {
			return nil, err
		}
		u.PasswordHash = ""
		users = append(users, u)
	}
	return users, rows.Err()
}

func (s *PostgresStore) InsertLocalUser(ctx context.Context, u LocalUser) (LocalUser, error) {
	var saved LocalUser
	err := s.IAMTransaction(ctx, func(q IAMQueries) error {
		if _, err := q.Exec(ctx, `INSERT INTO iam_users(username,display_name,email,password_hash,status)
VALUES ($1,$2,$3,$4,CASE WHEN $5 THEN 'disabled' ELSE 'active' END)
ON CONFLICT (username) DO UPDATE SET password_hash=excluded.password_hash, updated_at=clock_timestamp()
WHERE iam_users.source_type='local' AND iam_users.password_hash='' AND iam_users.status='active'`, u.Username, u.DisplayName, u.Email, u.PasswordHash, u.Disabled); err != nil {
			return err
		}
		var err error
		saved, err = scanLocalUser(q.QueryRow(ctx, "SELECT "+userColumns+" FROM iam_users WHERE username=$1 AND password_hash=$2", u.Username, u.PasswordHash))
		if err != nil {
			return err
		}
		if err := setLocalRole(ctx, q, saved.ID, u.Role); err != nil {
			return err
		}
		saved.Role = u.Role
		return nil
	})
	return saved, err
}

func (s *PostgresStore) UpdateLocalUser(ctx context.Context, before, after LocalUser) (LocalUser, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return LocalUser{}, err
	}
	defer tx.Rollback(ctx)
	// Serialize account writers so two administrators cannot demote each other concurrently.
	if _, err := tx.Exec(ctx, "LOCK TABLE iam_users IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return LocalUser{}, err
	}
	current, err := scanLocalUser(tx.QueryRow(ctx, "SELECT "+userColumns+" FROM iam_users WHERE id=$1", before.ID))
	if err != nil {
		return LocalUser{}, err
	}
	if !current.UpdatedAt.Equal(before.UpdatedAt) || current.PasswordHash != before.PasswordHash || current.Disabled != before.Disabled || current.Role != before.Role || current.DisplayName != before.DisplayName || current.Email != before.Email {
		return LocalUser{}, ErrLocalUserChanged
	}
	if current.Role == "platform_admin" && !current.Disabled && (after.Disabled || after.Role != current.Role) {
		var other bool
		err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM iam_users u JOIN iam_bindings b ON b.subject_type='user' AND b.subject_id=u.id::text WHERE b.role_id='platform_admin' AND b.scope_type='global' AND b.expires_at IS NULL AND u.source_type='local' AND u.password_hash<>'' AND u.status='active' AND u.id<>$1)", before.ID).Scan(&other)
		if err != nil {
			return LocalUser{}, err
		}
		if !other {
			return LocalUser{}, ErrLastLocalAdmin
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE iam_users SET display_name=$2,email=$3,password_hash=$4,
 status=CASE WHEN $5 THEN 'disabled' ELSE 'active' END,updated_at=clock_timestamp() WHERE id=$1`,
		before.ID, after.DisplayName, after.Email, after.PasswordHash, after.Disabled); err != nil {
		return LocalUser{}, err
	}
	if after.Role != before.Role {
		if _, err := tx.Exec(ctx, `DELETE FROM iam_bindings WHERE subject_type='user' AND subject_id=$1::bigint::text AND scope_type='global' AND role_id=$2 AND expires_at IS NULL`, before.ID, before.Role); err != nil {
			return LocalUser{}, err
		}
		if err := setLocalRole(ctx, tx, before.ID, after.Role); err != nil {
			return LocalUser{}, err
		}
	}
	if after.Disabled || before.PasswordHash != after.PasswordHash {
		if _, err := tx.Exec(ctx, "DELETE FROM auth_sessions WHERE iam_user_id=$1", before.ID); err != nil {
			return LocalUser{}, err
		}
	}
	updated, err := scanLocalUser(tx.QueryRow(ctx, "SELECT "+userColumns+" FROM iam_users WHERE id=$1", before.ID))
	if err != nil {
		return LocalUser{}, err
	}
	return updated, tx.Commit(ctx)
}

func setLocalRole(ctx context.Context, q IAMQueries, id int64, role string) error {
	_, err := q.Exec(ctx, `INSERT INTO iam_bindings(subject_type,subject_id,role_id,scope_type,legacy_key)
 SELECT 'user',$1::bigint::text,$2,'global','local-role:'||username FROM iam_users WHERE id=$1
 AND NOT EXISTS (SELECT FROM iam_bindings WHERE subject_type='user' AND subject_id=$1::bigint::text
 AND role_id=$2 AND scope_type='global' AND expires_at IS NULL)
 ON CONFLICT (legacy_key) DO UPDATE SET role_id=excluded.role_id`, id, role)
	return err
}
