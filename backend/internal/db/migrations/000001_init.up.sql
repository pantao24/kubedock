-- KubeDock Initial PostgreSQL Schema (v0.1)

CREATE TABLE users (
    id            BIGSERIAL PRIMARY KEY,
    username      VARCHAR(64) NOT NULL UNIQUE,
    display_name  VARCHAR(128) NOT NULL,
    email         VARCHAR(128) NOT NULL UNIQUE,
    role          VARCHAR(32) NOT NULL DEFAULT 'developer',
    auth_provider VARCHAR(32) NOT NULL DEFAULT 'local',
    external_id   VARCHAR(128) NOT NULL DEFAULT '',
    password_hash TEXT,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE git_credentials (
    id               BIGSERIAL PRIMARY KEY,
    name             VARCHAR(128) NOT NULL UNIQUE,
    provider         VARCHAR(32) NOT NULL,
    auth_type        VARCHAR(32) NOT NULL,
    secret_encrypted BYTEA NOT NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE registry_credentials (
    id               BIGSERIAL PRIMARY KEY,
    name             VARCHAR(128) NOT NULL UNIQUE,
    provider         VARCHAR(32) NOT NULL DEFAULT 'generic', -- generic / harbor / ghcr / dockerhub / acr / tcr
    registry_host    VARCHAR(255) NOT NULL,
    username         VARCHAR(128) NOT NULL,
    secret_encrypted BYTEA NOT NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE clusters (
    id                   BIGSERIAL PRIMARY KEY,
    code                 VARCHAR(64) NOT NULL UNIQUE,
    name                 VARCHAR(128) NOT NULL,
    purpose              VARCHAR(32) NOT NULL DEFAULT 'both',
    api_server           VARCHAR(255) NOT NULL,
    kubeconfig_encrypted BYTEA NOT NULL,
    status               VARCHAR(32) NOT NULL DEFAULT 'active',
    created_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE projects (
    id          BIGSERIAL PRIMARY KEY,
    code        VARCHAR(64) NOT NULL UNIQUE,
    name        VARCHAR(128) NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE environments (
    id               BIGSERIAL PRIMARY KEY,
    code             VARCHAR(32) NOT NULL UNIQUE,
    name             VARCHAR(64) NOT NULL,
    sort_order       INT NOT NULL DEFAULT 0,
    require_approval BOOLEAN NOT NULL DEFAULT FALSE,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE applications (
    id                     BIGSERIAL PRIMARY KEY,
    project_id             BIGINT NOT NULL REFERENCES projects(id),
    code                   VARCHAR(64) NOT NULL UNIQUE,
    name                   VARCHAR(128) NOT NULL,
    git_provider           VARCHAR(32) NOT NULL DEFAULT 'github',
    repo_url               VARCHAR(255) NOT NULL,
    default_branch         VARCHAR(64) NOT NULL DEFAULT 'main',
    git_credential_id      BIGINT REFERENCES git_credentials(id),
    registry_credential_id BIGINT REFERENCES registry_credentials(id),
    image_repository       VARCHAR(255) NOT NULL,
    dockerfile_source      VARCHAR(32) NOT NULL DEFAULT 'repo', -- repo / template
    dockerfile_config_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    webhook_secret         VARCHAR(128) NOT NULL DEFAULT '',
    owner_user_id          BIGINT REFERENCES users(id),
    created_at             TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at             TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE app_environments (
    id                   BIGSERIAL PRIMARY KEY,
    app_id               BIGINT NOT NULL REFERENCES applications(id),
    env_id               BIGINT NOT NULL REFERENCES environments(id),
    cluster_id           BIGINT NOT NULL REFERENCES clusters(id),
    namespace            VARCHAR(128) NOT NULL,
    workload_kind        VARCHAR(32) NOT NULL DEFAULT 'Deployment',
    workload_name        VARCHAR(128) NOT NULL,
    container_name       VARCHAR(128) NOT NULL,
    deploy_strategy      VARCHAR(32) NOT NULL DEFAULT 'rolling', -- rolling / blue_green / canary
    strategy_config_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    workload_spec_json   JSONB NOT NULL DEFAULT '{}'::jsonb,
    deploy_timeout_sec   INT NOT NULL DEFAULT 300,
    env_vars_json        JSONB NOT NULL DEFAULT '{}'::jsonb,
    secrets_encrypted    BYTEA,
    current_release_id   BIGINT,
    active_color         VARCHAR(16) NOT NULL DEFAULT 'blue',
    created_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (app_id, env_id)
);

CREATE TABLE pipelines (
    id               BIGSERIAL PRIMARY KEY,
    app_id           BIGINT NOT NULL REFERENCES applications(id),
    name             VARCHAR(128) NOT NULL,
    source_type      VARCHAR(32) NOT NULL DEFAULT 'ui',
    yaml_path        VARCHAR(255) NOT NULL DEFAULT '.pipeline.yaml',
    trigger_branches TEXT[] NOT NULL DEFAULT ARRAY['main'],
    auto_trigger     BOOLEAN NOT NULL DEFAULT FALSE,
    build_cluster_id BIGINT NOT NULL REFERENCES clusters(id),
    build_namespace  VARCHAR(128) NOT NULL DEFAULT 'cicd-builds',
    definition_json  JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE pipeline_runs (
    id                  BIGSERIAL PRIMARY KEY,
    pipeline_id         BIGINT NOT NULL REFERENCES pipelines(id),
    app_id              BIGINT NOT NULL REFERENCES applications(id),
    run_number          INT NOT NULL,
    trigger_type        VARCHAR(32) NOT NULL,
    git_branch          VARCHAR(128) NOT NULL,
    git_commit          VARCHAR(64) NOT NULL DEFAULT '',
    commit_message      TEXT NOT NULL DEFAULT '',
    definition_snapshot JSONB NOT NULL DEFAULT '{}'::jsonb,
    status              VARCHAR(32) NOT NULL DEFAULT 'queued',
    triggered_by        BIGINT REFERENCES users(id),
    started_at          TIMESTAMPTZ,
    finished_at         TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (app_id, run_number)
);

CREATE TABLE pipeline_steps (
    id              BIGSERIAL PRIMARY KEY,
    pipeline_run_id BIGINT NOT NULL REFERENCES pipeline_runs(id) ON DELETE CASCADE,
    step_key        VARCHAR(64) NOT NULL,
    name            VARCHAR(128) NOT NULL,
    step_type       VARCHAR(32) NOT NULL,
    depends_on      TEXT[] NOT NULL DEFAULT ARRAY[]::TEXT[],
    config_json     JSONB NOT NULL DEFAULT '{}'::jsonb,
    status          VARCHAR(32) NOT NULL DEFAULT 'pending',
    external_ref    VARCHAR(255) NOT NULL DEFAULT '',
    exit_code       INT,
    error_message   TEXT NOT NULL DEFAULT '',
    started_at      TIMESTAMPTZ,
    finished_at     TIMESTAMPTZ,
    UNIQUE (pipeline_run_id, step_key)
);

CREATE TABLE step_logs (
    id               BIGSERIAL PRIMARY KEY,
    pipeline_step_id BIGINT NOT NULL REFERENCES pipeline_steps(id) ON DELETE CASCADE,
    seq              INT NOT NULL,
    level            VARCHAR(16) NOT NULL DEFAULT 'info',
    message          TEXT NOT NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_step_logs_step_seq ON step_logs (pipeline_step_id, seq);

CREATE TABLE artifacts (
    id              BIGSERIAL PRIMARY KEY,
    app_id          BIGINT NOT NULL REFERENCES applications(id),
    pipeline_run_id BIGINT REFERENCES pipeline_runs(id),
    image_tag       VARCHAR(128) NOT NULL,
    full_image      VARCHAR(512) NOT NULL,
    image_digest    VARCHAR(128) NOT NULL DEFAULT '',
    git_branch      VARCHAR(128) NOT NULL DEFAULT '',
    git_commit      VARCHAR(64) NOT NULL DEFAULT '',
    commit_message  TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (app_id, image_tag)
);

CREATE TABLE releases (
    id                       BIGSERIAL PRIMARY KEY,
    app_env_id               BIGINT NOT NULL REFERENCES app_environments(id),
    pipeline_run_id          BIGINT REFERENCES pipeline_runs(id),
    artifact_id              BIGINT REFERENCES artifacts(id),
    action                   VARCHAR(32) NOT NULL DEFAULT 'deploy',
    strategy                 VARCHAR(32) NOT NULL DEFAULT 'rolling',
    rollback_from_release_id BIGINT REFERENCES releases(id),
    image                    VARCHAR(512) NOT NULL,
    previous_image           VARCHAR(512) NOT NULL DEFAULT '',
    rendered_yaml_snapshot   TEXT NOT NULL DEFAULT '',
    config_snapshot_json     JSONB NOT NULL DEFAULT '{}'::jsonb,
    status                   VARCHAR(32) NOT NULL DEFAULT 'queued',
    summary                  TEXT NOT NULL DEFAULT '',
    triggered_by             BIGINT REFERENCES users(id),
    approved_by              BIGINT REFERENCES users(id),
    started_at               TIMESTAMPTZ,
    finished_at              TIMESTAMPTZ,
    created_at               TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at               TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX uq_releases_active_per_app_env
    ON releases (app_env_id)
    WHERE status IN ('queued', 'running');

CREATE TABLE notification_channels (
    id               BIGSERIAL PRIMARY KEY,
    name             VARCHAR(128) NOT NULL UNIQUE,
    channel_type     VARCHAR(32) NOT NULL,
    config_encrypted BYTEA NOT NULL,
    enabled          BOOLEAN NOT NULL DEFAULT TRUE,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE audit_logs (
    id            BIGSERIAL PRIMARY KEY,
    actor_user_id BIGINT REFERENCES users(id),
    action        VARCHAR(64) NOT NULL,
    resource_type VARCHAR(64) NOT NULL,
    resource_id   VARCHAR(64) NOT NULL,
    detail_json   JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
