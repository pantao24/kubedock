-- KubeDock Governance, Audit, Release Snapshots & Control-Plane State Schema (v0.2)
-- Fully self-contained and idempotent; safe to run repeatedly regardless of whether
-- 000001_init.up.sql was previously applied.

CREATE TABLE IF NOT EXISTS kubedock_state (
    key        TEXT PRIMARY KEY,
    payload    JSONB NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS audit_logs (
    id         BIGSERIAL PRIMARY KEY,
    actor      TEXT NOT NULL,
    role       TEXT NOT NULL,
    action     TEXT NOT NULL,
    resource   TEXT NOT NULL,
    status     TEXT NOT NULL,
    detail     TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Upgrade legacy audit_logs created by 000001_init.up.sql if it already existed.
ALTER TABLE audit_logs ADD COLUMN IF NOT EXISTS actor TEXT NOT NULL DEFAULT '';
ALTER TABLE audit_logs ADD COLUMN IF NOT EXISTS role TEXT NOT NULL DEFAULT '';
ALTER TABLE audit_logs ADD COLUMN IF NOT EXISTS resource TEXT NOT NULL DEFAULT '';
ALTER TABLE audit_logs ADD COLUMN IF NOT EXISTS status TEXT NOT NULL DEFAULT '';
ALTER TABLE audit_logs ADD COLUMN IF NOT EXISTS detail TEXT NOT NULL DEFAULT '';
ALTER TABLE audit_logs ALTER COLUMN action TYPE TEXT;

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM information_schema.columns
        WHERE table_schema = current_schema()
          AND table_name = 'audit_logs'
          AND column_name = 'resource_type'
    ) THEN
        ALTER TABLE audit_logs ALTER COLUMN resource_type DROP NOT NULL;
        ALTER TABLE audit_logs ALTER COLUMN resource_type SET DEFAULT '';
    END IF;

    IF EXISTS (
        SELECT 1 FROM information_schema.columns
        WHERE table_schema = current_schema()
          AND table_name = 'audit_logs'
          AND column_name = 'resource_id'
    ) THEN
        ALTER TABLE audit_logs ALTER COLUMN resource_id DROP NOT NULL;
        ALTER TABLE audit_logs ALTER COLUMN resource_id SET DEFAULT '';
    END IF;
END $$;

CREATE INDEX IF NOT EXISTS idx_audit_logs_created_at_desc
    ON audit_logs (created_at DESC);

CREATE TABLE IF NOT EXISTS release_snapshots (
    id             BIGINT PRIMARY KEY,
    app_code       TEXT NOT NULL,
    environment    TEXT NOT NULL,
    strategy       TEXT NOT NULL,
    action         TEXT NOT NULL,
    image          TEXT NOT NULL,
    previous_image TEXT NOT NULL,
    active_color   TEXT NOT NULL,
    status         TEXT NOT NULL,
    rendered_yaml  TEXT NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_release_snapshots_app_code_created_at_desc
    ON release_snapshots (app_code, created_at DESC);
