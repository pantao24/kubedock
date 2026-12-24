ALTER TABLE kubedock_state ADD COLUMN IF NOT EXISTS version BIGINT NOT NULL DEFAULT 1;
CREATE TABLE IF NOT EXISTS pipeline_runs (
    id BIGINT PRIMARY KEY,
    app_code TEXT NOT NULL,
    status TEXT NOT NULL,
    branch TEXT NOT NULL,
    commit_sha TEXT NOT NULL,
    triggered_by TEXT NOT NULL,
    execution_mode TEXT NOT NULL,
    started_at TIMESTAMPTZ NOT NULL,
    payload JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    finished_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS pipeline_steps (
    run_id BIGINT REFERENCES pipeline_runs(id) ON DELETE CASCADE,
    step_key TEXT,
    payload JSONB NOT NULL,
    PRIMARY KEY (run_id, step_key)
);
CREATE TABLE IF NOT EXISTS step_logs (
    run_id BIGINT REFERENCES pipeline_runs(id) ON DELETE CASCADE,
    step_key TEXT,
    seq INTEGER,
    level TEXT NOT NULL,
    message TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (run_id, step_key, seq)
);
CREATE TABLE IF NOT EXISTS auth_sessions (
    token_hash TEXT PRIMARY KEY,
    user_id BIGINT NOT NULL,
    username TEXT NOT NULL,
    role TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS auth_sessions_expiration ON auth_sessions(expires_at);
