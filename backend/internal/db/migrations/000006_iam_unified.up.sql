CREATE TABLE IF NOT EXISTS iam_identity_sources (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name text NOT NULL UNIQUE,
    source_type text NOT NULL CHECK (source_type IN ('local','ldap','oa_sync','oidc')),
    enabled boolean NOT NULL DEFAULT true,
    config_encrypted text NOT NULL,
    sync_cron text NOT NULL DEFAULT '',
    auto_disable_missing boolean NOT NULL DEFAULT false,
    last_sync_at timestamptz,
    last_sync_status text NOT NULL DEFAULT '',
    last_sync_summary jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS iam_users (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    username text NOT NULL UNIQUE,
    display_name text NOT NULL DEFAULT '',
    email text NOT NULL DEFAULT '',
    source_type text NOT NULL DEFAULT 'local' CHECK (source_type IN ('local','ldap','oa_sync','oidc')),
    source_id bigint REFERENCES iam_identity_sources(id) ON DELETE RESTRICT,
    external_id text,
    password_hash text NOT NULL DEFAULT '',
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active','disabled','departed','transferred')),
    team_id text NOT NULL DEFAULT '',
    department text NOT NULL DEFAULT '',
    last_login_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS iam_users_external_uidx
    ON iam_users(source_type, external_id) WHERE external_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS iam_users_source_idx ON iam_users(source_id);
ALTER TABLE auth_sessions ADD COLUMN IF NOT EXISTS iam_user_id bigint REFERENCES iam_users(id) ON DELETE CASCADE;
CREATE INDEX IF NOT EXISTS auth_sessions_iam_user_idx ON auth_sessions(iam_user_id);
CREATE TABLE IF NOT EXISTS iam_sync_logs (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    source_id bigint NOT NULL REFERENCES iam_identity_sources(id) ON DELETE CASCADE,
    mode text NOT NULL CHECK (mode IN ('dry_run','apply')),
    added_count integer NOT NULL,
    updated_count integer NOT NULL,
    disabled_count integer NOT NULL,
    status text NOT NULL,
    detail_json jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS iam_sync_logs_source_idx ON iam_sync_logs(source_id, id DESC);
CREATE TABLE IF NOT EXISTS iam_bindings (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    subject_type text NOT NULL CHECK (subject_type IN ('user','team')),
    subject_id text NOT NULL,
    role_id text NOT NULL,
    scope_type text NOT NULL CHECK (scope_type IN ('global','project','cluster','namespace')),
    scope_ref text NOT NULL DEFAULT '',
    expires_at timestamptz,
    reason text NOT NULL DEFAULT '',
    created_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    legacy_key text UNIQUE
);
CREATE INDEX IF NOT EXISTS iam_bindings_subject_idx ON iam_bindings(subject_type, subject_id);
CREATE TABLE IF NOT EXISTS iam_legacy_import (key text PRIMARY KEY);

CREATE OR REPLACE FUNCTION iam_import_legacy(snapshot jsonb) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    IF to_regclass('local_users') IS NOT NULL THEN
        EXECUTE $import$
            WITH imported AS (
            INSERT INTO iam_users(username, display_name, email, password_hash, status, team_id, department)
            SELECT u->>'username', coalesce(u->>'display_name',u->>'username'), coalesce(u->>'email',''),
                   coalesce(u->>'password_hash',''),
                   CASE WHEN u->>'disabled' = 'true' THEN 'disabled' WHEN u->>'status' IN ('active','disabled','departed','transferred') THEN u->>'status' ELSE 'active' END,
                   coalesce(u->>'team_id',''), coalesce(u->>'department','')
            FROM (SELECT to_jsonb(l) AS u FROM local_users l) src
            WHERE nullif(u->>'username','') IS NOT NULL
            ON CONFLICT (username) DO NOTHING RETURNING username
            )
            INSERT INTO iam_legacy_import(key) SELECT 'local-user:' || username FROM imported
            ON CONFLICT DO NOTHING
        $import$;
        EXECUTE $import$
            WITH fresh AS (
                INSERT INTO iam_legacy_import(key)
                SELECT 'local-role:' || (u->>'username')
                FROM (SELECT to_jsonb(l) AS u FROM local_users l) src
                WHERE nullif(u->>'username','') IS NOT NULL
                  AND coalesce(u->>'role_id',u->>'role_code',u->>'role','') <> ''
                ON CONFLICT DO NOTHING RETURNING key
            )
            INSERT INTO iam_bindings(subject_type, subject_id, role_id, scope_type, legacy_key)
            SELECT 'user', i.id::text, coalesce(u->>'role_id',u->>'role_code',u->>'role'), 'global', fresh.key
            FROM (SELECT to_jsonb(l) AS u FROM local_users l) src
            JOIN fresh ON fresh.key = ('local-role:' || (u->>'username'))
            JOIN iam_users i ON i.username = u->>'username'
        $import$;
    END IF;

    WITH members AS (
        SELECT * FROM jsonb_to_recordset(coalesce(nullif(snapshot->'members','null'),'[]')) AS m(
            username text, display_name text, email text, status text, team_id text, department text)
    ), fresh AS (
        INSERT INTO iam_legacy_import(key)
        SELECT 'profile:' || m.username FROM members m JOIN iam_users u USING (username)
        WHERE u.source_type='local' AND EXISTS (
            SELECT FROM iam_legacy_import WHERE key='local-user:' || m.username
        )
        ON CONFLICT DO NOTHING RETURNING key
    )
    UPDATE iam_users u SET
        display_name=coalesce(nullif(u.display_name,u.username),nullif(m.display_name,''),u.display_name),
        email=coalesce(nullif(u.email,''),m.email,''),
        team_id=coalesce(nullif(u.team_id,''),m.team_id,''),
        department=coalesce(nullif(u.department,''),m.department,''),
        status=CASE WHEN u.status='active' AND m.status IN ('disabled','departed','transferred')
                    THEN m.status ELSE u.status END
    FROM members m JOIN fresh ON fresh.key='profile:' || m.username WHERE u.username=m.username;

    INSERT INTO iam_users(username, display_name, email, status, team_id, department, created_at)
    SELECT m.username, coalesce(m.display_name,m.username), coalesce(m.email,''),
           CASE WHEN m.status IN ('active','disabled','departed','transferred') THEN m.status ELSE 'active' END,
           coalesce(m.team_id,''), coalesce(m.department,''), coalesce(m.created_at,now())
    FROM jsonb_to_recordset(coalesce(nullif(snapshot->'members','null'),'[]')) AS m(
        username text, display_name text, email text, status text, team_id text, department text, created_at timestamptz)
    WHERE nullif(m.username,'') IS NOT NULL ON CONFLICT (username) DO NOTHING;

    WITH members AS (
        SELECT * FROM jsonb_to_recordset(coalesce(nullif(snapshot->'members','null'),'[]')) AS m(
            username text, role text, project_scope text)
        WHERE nullif(role,'') IS NOT NULL AND nullif(username,'') IS NOT NULL
    ), fresh AS (
        INSERT INTO iam_legacy_import(key) SELECT 'member:' || username FROM members
        ON CONFLICT DO NOTHING RETURNING key
    )
    INSERT INTO iam_bindings(subject_type, subject_id, role_id, scope_type, scope_ref, legacy_key)
    SELECT 'user', u.id::text, m.role,
           CASE WHEN coalesce(m.project_scope,'') IN ('','*') THEN 'global' ELSE 'project' END,
           CASE WHEN coalesce(m.project_scope,'') IN ('','*') THEN '' ELSE m.project_scope END, fresh.key
    FROM members m JOIN fresh ON fresh.key = 'member:' || m.username
    JOIN iam_users u USING (username)
    WHERE NOT EXISTS (SELECT FROM iam_bindings b WHERE b.subject_type='user' AND b.subject_id=u.id::text
                      AND b.role_id=m.role AND b.scope_type='global');

    WITH grants AS (
        SELECT g.*, CASE WHEN g.subject_type='member' THEN u.id::text ELSE g.subject_id END AS unified_id
        FROM jsonb_to_recordset(coalesce(nullif(snapshot->'cluster_grants','null'),'[]')) AS g(
            id bigint, cluster_id bigint, namespace text, subject_type text, subject_id text, role_code text,
            reason text, granted_by text, expires_at timestamptz, created_at timestamptz)
        LEFT JOIN iam_users u ON g.subject_type='member' AND u.username=g.subject_id
        WHERE g.subject_type='team' OR u.id IS NOT NULL
    ), fresh AS (
        INSERT INTO iam_legacy_import(key) SELECT 'grant:' || id FROM grants
        ON CONFLICT DO NOTHING RETURNING key
    )
    INSERT INTO iam_bindings(subject_type, subject_id, role_id, scope_type, scope_ref, expires_at, reason, created_by, created_at, legacy_key)
    SELECT CASE WHEN g.subject_type='member' THEN 'user' ELSE 'team' END, unified_id, role_code,
           CASE WHEN coalesce(namespace,'') IN ('','*') THEN 'cluster' ELSE 'namespace' END,
           cluster_id::text || CASE WHEN coalesce(namespace,'') IN ('','*') THEN '' ELSE '/' || namespace END,
           expires_at, coalesce(reason,''), coalesce(granted_by,''), coalesce(created_at,now()), fresh.key
    FROM grants g JOIN fresh ON fresh.key='grant:' || g.id;
END;
$$;

SELECT iam_import_legacy((SELECT payload FROM kubedock_state WHERE key='control-plane-v1'));


CREATE OR REPLACE FUNCTION iam_import_initial_snapshot() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM iam_import_legacy(NEW.payload);
    RETURN NEW;
END;
$$;

CREATE OR REPLACE TRIGGER iam_initial_snapshot AFTER INSERT ON kubedock_state FOR EACH ROW
    WHEN (NEW.key='control-plane-v1') EXECUTE FUNCTION iam_import_initial_snapshot();

UPDATE auth_sessions s SET iam_user_id=u.id FROM iam_users u WHERE s.iam_user_id IS NULL AND s.username=u.username;
DROP TABLE IF EXISTS local_users;
