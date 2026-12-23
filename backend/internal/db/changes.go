package db

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// ChangeMutation runs under a row lock. It must not perform network I/O.
type ChangeMutation func([]byte) (status string, data []byte, err error)
type ChangeStore interface {
	CreateChange(context.Context, []byte) (int64, error)
	ListChanges(context.Context, string) ([]ChangeRow, error)
	MutateChange(context.Context, int64, int64, []byte, ChangeMutation) error
}

type ChangeRow struct {
	ID     int64
	Status string
	Data   []byte
}

func (s *PostgresStore) CreateChange(ctx context.Context, b []byte) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, "INSERT INTO change_requests(status,payload) VALUES('pending',$1) RETURNING id", b).Scan(&id)
	return id, err
}

func (s *PostgresStore) ListChanges(ctx context.Context, status string) ([]ChangeRow, error) {
	rows, err := s.pool.Query(ctx, "SELECT id,status,payload FROM change_requests WHERE $1='' OR status=$1 ORDER BY id DESC", status)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[ChangeRow])
}

func (s *PostgresStore) MutateChange(ctx context.Context, id, voter int64, vote []byte, fn ChangeMutation) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var old []byte
		if err := tx.QueryRow(ctx, "SELECT payload FROM change_requests WHERE id=$1 FOR UPDATE", id).Scan(&old); err != nil {
			return err
		}
		status, data, err := fn(old)
		if err != nil {
			return err
		}
		if voter != 0 {
			if _, err = tx.Exec(ctx, "INSERT INTO change_request_votes(request_id,voter_id,payload) VALUES($1,$2,$3)", id, voter, vote); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, "UPDATE change_requests SET status=$2,payload=$3,updated_at=now() WHERE id=$1", id, status, data)
		return err
	})
}

type MemoryChangeStore struct {
	mu    sync.Mutex
	rows  []ChangeRow
	votes map[[2]int64][]byte
}

func NewMemoryChangeStore() *MemoryChangeStore {
	return &MemoryChangeStore{votes: make(map[[2]int64][]byte)}
}

func (s *MemoryChangeStore) CreateChange(ctx context.Context, b []byte) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := int64(len(s.rows) + 1)
	s.rows = append(s.rows, ChangeRow{id, "pending", slices.Clone(b)})
	return id, nil
}

func (s *MemoryChangeStore) ListChanges(ctx context.Context, status string) ([]ChangeRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []ChangeRow
	for i := len(s.rows) - 1; i >= 0; i-- {
		r := s.rows[i]
		if status == "" || status == r.Status {
			r.Data = slices.Clone(r.Data)
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *MemoryChangeStore) MutateChange(ctx context.Context, id, voter int64, vote []byte, fn ChangeMutation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id <= 0 || id > int64(len(s.rows)) {
		return errors.New("工单不存在")
	}
	r := &s.rows[id-1]
	status, data, err := fn(slices.Clone(r.Data))
	if err != nil {
		return err
	}
	if voter != 0 {
		k := [2]int64{id, voter}
		if _, ok := s.votes[k]; ok {
			return errors.New("请勿重复审批")
		}
		s.votes[k] = slices.Clone(vote)
	}
	r.Status = status
	r.Data = slices.Clone(data)
	return nil
}

// TryWriteLocks uses transaction-scoped advisory locks. No changes to application
// data are made in this transaction. A lost connection also releases the locks.
func (s *PostgresStore) TryWriteLocks(keys []string) (func(), error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	// Keep long deployments out of the pool used for votes and snapshots.
	conn, err := pgx.ConnectConfig(ctx, s.pool.Config().ConnConfig.Copy())
	if err != nil {
		return nil, err
	}
	release := func() {
		c, done := context.WithTimeout(context.Background(), time.Second)
		defer done()
		_ = conn.Close(c)
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		release()
		return nil, err
	}
	for _, key := range keys {
		var acquired bool
		if err := tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(hashtextextended($1,0))", key).Scan(&acquired); err != nil || !acquired {
			release()
			if err != nil {
				return nil, err
			}
			return nil, errors.New("目标正在变更")
		}
	}
	return release, nil
}
