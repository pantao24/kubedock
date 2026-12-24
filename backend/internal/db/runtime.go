package db

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type RuntimeLog struct {
	RunID          int64
	StepKey        string
	Seq            int
	Level, Message string
	CreatedAt      time.Time
}

type RuntimeStore interface {
	SaveRun(context.Context, int64, string, string, time.Time, *time.Time, json.RawMessage, map[string]json.RawMessage) error
	AppendStepLog(context.Context, RuntimeLog) error
	LoadRuns(context.Context) ([]json.RawMessage, error)
	LoadStepLogs(context.Context) ([]RuntimeLog, error)
	SaveSession(context.Context, string, int64, string, string, time.Time) error
	DeleteSession(context.Context, string) error
	LoadSessions(context.Context) ([]RuntimeSession, error)
	SessionActive(context.Context, string) (bool, error)
}

type RuntimeSession struct {
	Hash     string
	UserID   int64
	Username string
	Expires  time.Time
}

func (s *PostgresStore) SaveRun(ctx context.Context, id int64, app, status string, created time.Time, finished *time.Time, payload json.RawMessage, steps map[string]json.RawMessage) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	result, err := tx.Exec(ctx, `INSERT INTO pipeline_runs(id,app_code,status,created_at,finished_at,payload,branch,commit_sha,triggered_by,execution_mode,started_at)
 VALUES($1,$2,$3,$4,$5,$6,$6::jsonb->>'branch',$6::jsonb->>'commit',$6::jsonb->>'initiator',$6::jsonb->>'execution_mode',$4) ON CONFLICT(id) DO UPDATE
 SET status=excluded.status, finished_at=excluded.finished_at, payload=excluded.payload, updated_at=now()
 WHERE pipeline_runs.created_at=excluded.created_at`, id, app, status, created, finished, payload)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return errors.New("pipeline run ID already exists")
	}
	for key, state := range steps {
		_, err = tx.Exec(ctx, `INSERT INTO pipeline_steps(run_id,step_key,payload) VALUES($1,$2,$3)
  ON CONFLICT(run_id,step_key) DO UPDATE SET payload=excluded.payload`, id, key, state)
		if err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) AppendStepLog(ctx context.Context, l RuntimeLog) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO step_logs(run_id,step_key,seq,level,message,created_at) VALUES($1,$2,$3,$4,$5,$6)`, l.RunID, l.StepKey, l.Seq, l.Level, l.Message, l.CreatedAt)
	return err
}

func (s *PostgresStore) LoadRuns(ctx context.Context) ([]json.RawMessage, error) {
	rows, err := s.pool.Query(ctx, `SELECT payload FROM pipeline_runs ORDER BY id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
}

func (s *PostgresStore) LoadStepLogs(ctx context.Context) ([]RuntimeLog, error) {
	rows, err := s.pool.Query(ctx, `SELECT run_id,step_key,seq,level,message,created_at FROM step_logs ORDER BY run_id,step_key,seq`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[RuntimeLog])
}

func (s *PostgresStore) SaveSession(ctx context.Context, hash string, id int64, name, role string, expires time.Time) error {
	_, err := s.pool.Exec(ctx, `WITH logged_in AS (UPDATE iam_users SET last_login_at=now() WHERE username=$3 RETURNING id) INSERT INTO auth_sessions(token_hash,user_id,username,role,expires_at,iam_user_id) VALUES($1,$2,$3,$4,$5,(SELECT id FROM logged_in))`, hash, id, name, role, expires)
	return err
}

func (s *PostgresStore) DeleteSession(ctx context.Context, hash string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM auth_sessions WHERE token_hash=$1`, hash)
	return err
}

func (s *PostgresStore) LoadSessions(ctx context.Context) ([]RuntimeSession, error) {
	if _, err := s.pool.Exec(ctx, `DELETE FROM auth_sessions WHERE expires_at<=now()`); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT token_hash,user_id,username,expires_at FROM auth_sessions WHERE expires_at>now()`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[RuntimeSession])
}

func (s *PostgresStore) SessionActive(ctx context.Context, hash string) (bool, error) {
	var active bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM auth_sessions WHERE token_hash=$1 AND expires_at>now())`, hash).Scan(&active)
	return active, err
}
