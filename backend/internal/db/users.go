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

const userColumns = "id, username, display_name, email, role, password_hash, disabled, created_at, updated_at"

func scanLocalUser(row pgx.Row) (LocalUser, error) {
	var u LocalUser
	err := row.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Email, &u.Role, &u.PasswordHash, &u.Disabled, &u.CreatedAt, &u.UpdatedAt)
	return u, err
}

func (s *PostgresStore) FindLocalUser(ctx context.Context, username string) (LocalUser, error) {
	return scanLocalUser(s.pool.QueryRow(ctx, "SELECT "+userColumns+" FROM local_users WHERE username=$1", username))
}

func (s *PostgresStore) ListLocalUsers(ctx context.Context) ([]LocalUser, error) {
	rows, err := s.pool.Query(ctx, "SELECT "+userColumns+" FROM local_users ORDER BY username")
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
	return scanLocalUser(s.pool.QueryRow(ctx, "INSERT INTO local_users(username,display_name,email,role,password_hash,disabled) VALUES ($1,$2,$3,$4,$5,$6) RETURNING "+userColumns, u.Username, u.DisplayName, u.Email, u.Role, u.PasswordHash, u.Disabled))
}

func (s *PostgresStore) UpdateLocalUser(ctx context.Context, before, after LocalUser) (LocalUser, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return LocalUser{}, err
	}
	defer tx.Rollback(ctx)
	// Serialize account writers so two administrators cannot demote each other concurrently.
	if _, err := tx.Exec(ctx, "LOCK TABLE local_users IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return LocalUser{}, err
	}
	current, err := scanLocalUser(tx.QueryRow(ctx, "SELECT "+userColumns+" FROM local_users WHERE id=$1", before.ID))
	if err != nil {
		return LocalUser{}, err
	}
	if !current.UpdatedAt.Equal(before.UpdatedAt) || current.PasswordHash != before.PasswordHash || current.Disabled != before.Disabled || current.Role != before.Role || current.DisplayName != before.DisplayName || current.Email != before.Email {
		return LocalUser{}, ErrLocalUserChanged
	}
	if current.Role == "platform_admin" && !current.Disabled && (after.Disabled || after.Role != current.Role) {
		var other bool
		err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM local_users WHERE role='platform_admin' AND NOT disabled AND id<>$1)", before.ID).Scan(&other)
		if err != nil {
			return LocalUser{}, err
		}
		if !other {
			return LocalUser{}, ErrLastLocalAdmin
		}
	}
	updated, err := scanLocalUser(tx.QueryRow(ctx, "UPDATE local_users SET display_name=$2,email=$3,role=$4,password_hash=$5,disabled=$6,updated_at=clock_timestamp() WHERE id=$1 RETURNING "+userColumns, before.ID, after.DisplayName, after.Email, after.Role, after.PasswordHash, after.Disabled))
	if err != nil {
		return LocalUser{}, err
	}
	return updated, tx.Commit(ctx)
}
