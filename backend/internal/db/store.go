package db

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

const governanceStateMigrationPath = "migrations/000002_governance_and_state.up.sql"

// AuditLogRow represents a single relational audit log record persisted in PostgreSQL.
type AuditLogRow struct {
	ID        int64     `json:"id"`
	Actor     string    `json:"actor"`
	Role      string    `json:"role"`
	Action    string    `json:"action"`
	Resource  string    `json:"resource"`
	Status    string    `json:"status"`
	Detail    string    `json:"detail"`
	CreatedAt time.Time `json:"created_at"`
}

// ReleaseSnapshotRow represents a persisted release snapshot record.
type ReleaseSnapshotRow struct {
	ID            int64     `json:"id"`
	AppCode       string    `json:"app_code"`
	Environment   string    `json:"environment"`
	Strategy      string    `json:"strategy"`
	Action        string    `json:"action"`
	Image         string    `json:"image"`
	PreviousImage string    `json:"previous_image"`
	ActiveColor   string    `json:"active_color"`
	Status        string    `json:"status"`
	RenderedYAML  string    `json:"rendered_yaml"`
	CreatedAt     time.Time `json:"created_at"`
}

// Store defines the persistence contract for KubeDock control-plane state,
// audit logs, and release snapshots.
type Store interface {
	ChangeStore
	Migrate(ctx context.Context) error
	Ping(ctx context.Context) error
	SaveState(ctx context.Context, key string, data []byte) error
	LoadState(ctx context.Context, key string) ([]byte, bool, error)
	AppendAuditLog(ctx context.Context, rec AuditLogRow) error
	ListAuditLogs(ctx context.Context, limit int) ([]AuditLogRow, error)
	UpsertReleaseSnapshot(ctx context.Context, rec ReleaseSnapshotRow) error
	Close()
}

// PostgresStore implements Store backed by a pgxpool PostgreSQL connection pool.
type PostgresStore struct {
	pool     *pgxpool.Pool
	stateMu  sync.Mutex
	versions map[string]int64
}

var _ Store = (*PostgresStore)(nil)

// NewPostgresStore parses the DSN, establishes a connection pool, and verifies connectivity.
// Raw DSN credentials are never logged or embedded in returned errors.
func NewPostgresStore(ctx context.Context, dsn string) (*PostgresStore, error) {
	if strings.TrimSpace(dsn) == "" {
		return nil, errors.New("postgres dsn is empty")
	}

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("invalid postgres connection string")
	}

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create postgres pool (%s): %w", SanitizeDSN(dsn), err)
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres (%s): %w", SanitizeDSN(dsn), err)
	}

	return &PostgresStore{pool: pool}, nil
}

// SanitizeDSN redacts any password in a PostgreSQL URL or keyword/value DSN
// so it is safe to include in logs or diagnostic messages.
func SanitizeDSN(dsn string) string {
	trimmed := strings.TrimSpace(dsn)
	if trimmed == "" {
		return ""
	}

	if strings.HasPrefix(strings.ToLower(trimmed), "postgres://") || strings.HasPrefix(strings.ToLower(trimmed), "postgresql://") {
		parsed, err := url.Parse(trimmed)
		if err != nil {
			return "<redacted-dsn>"
		}
		if parsed.User != nil {
			username := parsed.User.Username()
			if _, hasPassword := parsed.User.Password(); hasPassword {
				parsed.User = url.UserPassword(username, "REDACTED")
			}
		}
		query, err := url.ParseQuery(parsed.RawQuery)
		if err != nil {
			return "<redacted-dsn>"
		}
		for key := range query {
			if sensitiveDSNKey(key) {
				query.Set(key, "REDACTED")
			}
		}
		parsed.RawQuery = query.Encode()
		parsed.Fragment = ""
		return parsed.String()
	}

	// Parse complete values (including escaped quotes and spaces) or redact
	// the entire malformed DSN instead of printing an unparsed suffix.
	var fields []string
	for trimmed != "" {
		match := dsnField.FindStringSubmatch(trimmed)
		if match == nil {
			return "<redacted-dsn>"
		}
		value := match[2]
		if sensitiveDSNKey(match[1]) {
			value = "REDACTED"
		}
		fields = append(fields, match[1]+"="+value)
		trimmed = strings.TrimSpace(trimmed[len(match[0]):])
	}
	return strings.Join(fields, " ")
}

var dsnField = regexp.MustCompile(`^([a-zA-Z_][a-zA-Z_0-9]*)\s*=\s*('(?:\\.|[^'\\])*'|"(?:\\.|[^"\\])*"|(?:\\.|[^\s'"\\])+)(?:\s+|$)`)

func sensitiveDSNKey(key string) bool {
	switch strings.ToLower(key) {
	case "password", "passfile", "sslpassword":
		return true
	}
	return false
}

// Migrate applies the embedded control-plane schemas idempotently.
func (s *PostgresStore) Migrate(ctx context.Context) error {
	sqlBytes, err := migrationsFS.ReadFile(governanceStateMigrationPath)
	if err != nil {
		return fmt.Errorf("read embedded migration %s: %w", governanceStateMigrationPath, err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin migration transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(713061114)`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, string(sqlBytes)); err != nil {
		return fmt.Errorf("apply migration %s: %w", governanceStateMigrationPath, err)
	}

	for _, path := range []string{
		"migrations/000002_change_requests.up.sql",
		"migrations/000003_runtime_persistence.up.sql",
		"migrations/000004_cluster_metrics.up.sql",
		"migrations/000005_local_users.up.sql",
	} {
		ddl, err := migrationsFS.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read embedded migration %s: %w", path, err)
		}
		if _, err := tx.Exec(ctx, string(ddl)); err != nil {
			return fmt.Errorf("apply migration %s: %w", path, err)
		}
	}
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(564216006)"); err != nil {
		return err
	}
	iamDDL, err := migrationsFS.ReadFile("migrations/000006_iam_unified.up.sql")
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, string(iamDDL)); err != nil {
		return fmt.Errorf("apply IAM migration: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit migration %s: %w", governanceStateMigrationPath, err)
	}
	return nil
}

// Ping checks PostgreSQL connectivity.
func (s *PostgresStore) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

// SaveState atomically upserts a JSON control-plane state snapshot under key.
func (s *PostgresStore) SaveState(ctx context.Context, key string, data []byte) error {
	if strings.TrimSpace(key) == "" {
		return errors.New("state key must not be empty")
	}
	if !json.Valid(data) {
		return errors.New("state payload must be valid JSON")
	}

	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	version := s.versions[key]
	var next int64
	var err error
	if version == 0 {
		err = s.pool.QueryRow(ctx, `INSERT INTO kubedock_state (key,payload) VALUES ($1,$2)
    ON CONFLICT (key) DO NOTHING RETURNING version`, key, data).Scan(&next)
	} else {
		err = s.pool.QueryRow(ctx, `UPDATE kubedock_state SET payload=$3, updated_at=now(), version=version+1
    WHERE key=$1 AND version=$2 RETURNING version`, key, version, data).Scan(&next)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrStateConflict
	}
	if err != nil {
		return fmt.Errorf("save state %q: %w", key, err)
	}
	if s.versions == nil {
		s.versions = make(map[string]int64)
	}
	s.versions[key] = next
	return nil
}

var ErrStateConflict = errors.New("control plane snapshot version conflict")

// LoadState fetches a JSON state snapshot by key. Returns (nil, false, nil) if not found.
func (s *PostgresStore) LoadState(ctx context.Context, key string) ([]byte, bool, error) {
	if strings.TrimSpace(key) == "" {
		return nil, false, errors.New("state key must not be empty")
	}

	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	const q = `SELECT payload, version FROM kubedock_state WHERE key = $1`
	var data []byte
	var version int64
	err := s.pool.QueryRow(ctx, q, key).Scan(&data, &version)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("load state %q: %w", key, err)
	}
	if s.versions == nil {
		s.versions = make(map[string]int64)
	}
	s.versions[key] = version
	return data, true, nil
}

// AppendAuditLog inserts a new audit log entry.
func (s *PostgresStore) AppendAuditLog(ctx context.Context, rec AuditLogRow) error {
	createdAt := rec.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}

	const q = `
INSERT INTO audit_logs (actor, role, action, resource, status, detail, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
`
	if _, err := s.pool.Exec(
		ctx,
		q,
		rec.Actor,
		rec.Role,
		rec.Action,
		rec.Resource,
		rec.Status,
		rec.Detail,
		createdAt,
	); err != nil {
		return fmt.Errorf("append audit log: %w", err)
	}
	return nil
}

// ListAuditLogs returns up to limit audit log records ordered by newest first.
func (s *PostgresStore) ListAuditLogs(ctx context.Context, limit int) ([]AuditLogRow, error) {
	if limit <= 0 {
		limit = 100
	}

	const q = `
SELECT id, actor, role, action, resource, status, detail, created_at
FROM audit_logs
ORDER BY created_at DESC, id DESC
LIMIT $1
`
	rows, err := s.pool.Query(ctx, q, limit)
	if err != nil {
		return nil, fmt.Errorf("list audit logs: %w", err)
	}
	defer rows.Close()

	result := make([]AuditLogRow, 0)
	for rows.Next() {
		var row AuditLogRow
		if err := rows.Scan(
			&row.ID,
			&row.Actor,
			&row.Role,
			&row.Action,
			&row.Resource,
			&row.Status,
			&row.Detail,
			&row.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan audit log row: %w", err)
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate audit log rows: %w", err)
	}
	return result, nil
}

// UpsertReleaseSnapshot inserts or updates a release snapshot row by ID.
func (s *PostgresStore) UpsertReleaseSnapshot(ctx context.Context, rec ReleaseSnapshotRow) error {
	createdAt := rec.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}

	const q = `
INSERT INTO release_snapshots (
    id, app_code, environment, strategy, action, image, previous_image,
    active_color, status, rendered_yaml, created_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
ON CONFLICT (id) DO UPDATE SET
    app_code       = EXCLUDED.app_code,
    environment    = EXCLUDED.environment,
    strategy       = EXCLUDED.strategy,
    action         = EXCLUDED.action,
    image          = EXCLUDED.image,
    previous_image = EXCLUDED.previous_image,
    active_color   = EXCLUDED.active_color,
    status         = EXCLUDED.status,
    rendered_yaml  = EXCLUDED.rendered_yaml,
    created_at     = EXCLUDED.created_at
`
	if _, err := s.pool.Exec(
		ctx,
		q,
		rec.ID,
		rec.AppCode,
		rec.Environment,
		rec.Strategy,
		rec.Action,
		rec.Image,
		rec.PreviousImage,
		rec.ActiveColor,
		rec.Status,
		rec.RenderedYAML,
		createdAt,
	); err != nil {
		return fmt.Errorf("upsert release snapshot %d: %w", rec.ID, err)
	}
	return nil
}

// Close shuts down the underlying PostgreSQL connection pool.
func (s *PostgresStore) Close() {
	if s != nil && s.pool != nil {
		s.pool.Close()
	}
}
