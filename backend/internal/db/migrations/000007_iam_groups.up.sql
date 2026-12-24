CREATE TABLE IF NOT EXISTS iam_groups (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    description text NOT NULL DEFAULT '',
    source_type text NOT NULL CHECK (source_type IN ('local','ldap','oa_sync','oidc')),
    external_id text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS iam_group_members (
    group_id bigint NOT NULL REFERENCES iam_groups(id) ON DELETE CASCADE,
    user_id bigint NOT NULL REFERENCES iam_users(id) ON DELETE CASCADE,
    added_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (group_id, user_id)
);
CREATE INDEX IF NOT EXISTS iam_group_members_user_idx ON iam_group_members(user_id);
ALTER TABLE iam_bindings DROP CONSTRAINT IF EXISTS iam_bindings_subject_type_check;
ALTER TABLE iam_bindings ADD CONSTRAINT iam_bindings_subject_type_check
    CHECK (subject_type IN ('user','group','team','service_account'));
ALTER TABLE iam_bindings ADD COLUMN IF NOT EXISTS group_id bigint
    GENERATED ALWAYS AS (CASE WHEN subject_type='group' THEN subject_id::bigint END) STORED
    REFERENCES iam_groups(id) ON DELETE CASCADE;
CREATE INDEX IF NOT EXISTS iam_bindings_group_idx ON iam_bindings(group_id) WHERE group_id IS NOT NULL;
