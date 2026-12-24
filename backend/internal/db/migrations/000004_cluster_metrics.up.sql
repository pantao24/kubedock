CREATE TABLE IF NOT EXISTS cluster_metric_samples (
    cluster_id bigint NOT NULL,
    sampled_at timestamptz NOT NULL,
    payload jsonb NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS cluster_metric_samples_cluster_time
    ON cluster_metric_samples (cluster_id, sampled_at DESC);

CREATE INDEX IF NOT EXISTS cluster_metric_samples_retention
    ON cluster_metric_samples (sampled_at);
