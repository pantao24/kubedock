-- 000009_itsm_workflow.up.sql
-- KubeDock ITSM Unified Workflow Engine, Trigger Bindings, Versioned Ops Script Library,
-- Timed Freeze Windows, and Change Calendar persistence schema.

CREATE TABLE IF NOT EXISTS ops_scripts (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    code text NOT NULL,
    version integer NOT NULL CHECK (version >= 1),
    name text NOT NULL,
    language text NOT NULL CHECK (language IN ('shell', 'python')),
    image text NOT NULL DEFAULT '',
    content text NOT NULL,
    params_schema_json jsonb NOT NULL DEFAULT '[]'::jsonb,
    timeout_sec integer NOT NULL DEFAULT 120 CHECK (timeout_sec > 0),
    description text NOT NULL DEFAULT '',
    created_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (code, version)
);
CREATE INDEX IF NOT EXISTS ops_scripts_code_ver_idx ON ops_scripts (code, version DESC);

CREATE TABLE IF NOT EXISTS wf_definitions (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    code text NOT NULL,
    version integer NOT NULL CHECK (version >= 1),
    name text NOT NULL,
    category text NOT NULL DEFAULT 'general',
    description text NOT NULL DEFAULT '',
    risk_level text NOT NULL DEFAULT 'medium',
    form_schema_json jsonb NOT NULL DEFAULT '[]'::jsonb,
    graph_json jsonb NOT NULL DEFAULT '{}'::jsonb,
    sla_minutes integer NOT NULL DEFAULT 1440 CHECK (sla_minutes > 0),
    enabled boolean NOT NULL DEFAULT true,
    built_in boolean NOT NULL DEFAULT false,
    created_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (code, version)
);
CREATE INDEX IF NOT EXISTS wf_definitions_code_ver_idx ON wf_definitions (code, version DESC);

CREATE TABLE IF NOT EXISTS wf_trigger_bindings (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    trigger_event text NOT NULL,
    name text NOT NULL,
    priority integer NOT NULL DEFAULT 100,
    match_conditions_json jsonb NOT NULL DEFAULT '{}'::jsonb,
    definition_code text NOT NULL,
    enabled boolean NOT NULL DEFAULT true,
    created_by text NOT NULL DEFAULT '',
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS wf_trigger_bindings_event_idx
    ON wf_trigger_bindings (trigger_event, enabled, priority, id);

CREATE TABLE IF NOT EXISTS wf_instances (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    ticket_no text NOT NULL UNIQUE,
    definition_code text NOT NULL,
    definition_version integer NOT NULL,
    definition_snapshot_json jsonb NOT NULL,
    trigger_event text NOT NULL DEFAULT '',
    title text NOT NULL,
    category text NOT NULL DEFAULT 'general',
    priority text NOT NULL DEFAULT 'P2',
    risk_level text NOT NULL DEFAULT 'medium',
    environment text NOT NULL DEFAULT '',
    status text NOT NULL DEFAULT 'running',
    current_node_keys_json jsonb NOT NULL DEFAULT '[]'::jsonb,
    variables_json jsonb NOT NULL DEFAULT '{}'::jsonb,
    requester text NOT NULL,
    planned_start_at timestamptz,
    planned_end_at timestamptz,
    sla_due_at timestamptz,
    error_message text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz
);
CREATE INDEX IF NOT EXISTS wf_instances_status_idx ON wf_instances (status, created_at DESC);
CREATE INDEX IF NOT EXISTS wf_instances_requester_idx ON wf_instances (requester, created_at DESC);
CREATE INDEX IF NOT EXISTS wf_instances_planned_idx ON wf_instances (planned_start_at, planned_end_at);

CREATE TABLE IF NOT EXISTS wf_node_executions (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    instance_id bigint NOT NULL REFERENCES wf_instances(id) ON DELETE CASCADE,
    node_key text NOT NULL,
    node_type text NOT NULL,
    node_name text NOT NULL DEFAULT '',
    status text NOT NULL DEFAULT 'pending',
    assignee_list_json jsonb NOT NULL DEFAULT '[]'::jsonb,
    votes_json jsonb NOT NULL DEFAULT '[]'::jsonb,
    input_json jsonb NOT NULL DEFAULT '{}'::jsonb,
    output_json jsonb NOT NULL DEFAULT '{}'::jsonb,
    logs_text text NOT NULL DEFAULT '',
    external_ref text NOT NULL DEFAULT '',
    error_message text NOT NULL DEFAULT '',
    started_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz
);
CREATE INDEX IF NOT EXISTS wf_node_executions_inst_idx ON wf_node_executions (instance_id, id);

CREATE TABLE IF NOT EXISTS wf_activities (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    instance_id bigint NOT NULL REFERENCES wf_instances(id) ON DELETE CASCADE,
    node_key text NOT NULL DEFAULT '',
    actor text NOT NULL,
    action text NOT NULL,
    content text NOT NULL DEFAULT '',
    meta_json jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS wf_activities_inst_idx ON wf_activities (instance_id, id);

CREATE TABLE IF NOT EXISTS itsm_freeze_windows (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name text NOT NULL,
    reason text NOT NULL DEFAULT '',
    environments_json jsonb NOT NULL DEFAULT '["prod"]'::jsonb,
    start_at timestamptz NOT NULL,
    end_at timestamptz NOT NULL,
    enabled boolean NOT NULL DEFAULT true,
    allow_emergency_rollback boolean NOT NULL DEFAULT true,
    created_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (end_at > start_at)
);
CREATE INDEX IF NOT EXISTS itsm_freeze_windows_active_idx
    ON itsm_freeze_windows (enabled, start_at, end_at);
