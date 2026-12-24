package db

import (
	"context"
	"encoding/json"
	"time"
)

// ClusterMetricStore is the optional history capability of a persistence store.
type ClusterMetricStore interface {
	RecordClusterMetric(ctx context.Context, clusterID int64, sampledAt time.Time, payload json.RawMessage) error
	ListClusterMetrics(ctx context.Context, clusterID int64) ([]json.RawMessage, error)
}

func (s *PostgresStore) RecordClusterMetric(ctx context.Context, clusterID int64, sampledAt time.Time, payload json.RawMessage) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	// Serialize the interval check with concurrent writers, including other API replicas.
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('cluster-metrics/' || $1::bigint::text, 0))", clusterID); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "DELETE FROM cluster_metric_samples WHERE sampled_at < now() - interval '24 hours'"); err != nil {
		return err
	}
	const insert = `
INSERT INTO cluster_metric_samples (cluster_id, sampled_at, payload)
SELECT $1, $2, $3
WHERE $2 >= now() - interval '24 hours'
  AND NOT EXISTS (
    SELECT 1 FROM cluster_metric_samples
    WHERE cluster_id = $1 AND sampled_at > $2 - interval '30 seconds'
  )`
	if _, err = tx.Exec(ctx, insert, clusterID, sampledAt, payload); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) ListClusterMetrics(ctx context.Context, clusterID int64) ([]json.RawMessage, error) {
	const query = `
SELECT payload FROM (
    SELECT sampled_at, payload FROM cluster_metric_samples
    WHERE cluster_id = $1 AND sampled_at >= now() - interval '24 hours'
    ORDER BY sampled_at DESC LIMIT 120
) AS recent ORDER BY sampled_at`
	rows, err := s.pool.Query(ctx, query, clusterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]json.RawMessage, 0)
	for rows.Next() {
		var raw json.RawMessage
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		out = append(out, raw)
	}
	return out, rows.Err()
}
