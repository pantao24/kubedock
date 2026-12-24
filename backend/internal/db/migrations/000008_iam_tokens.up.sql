CREATE TABLE IF NOT EXISTS iam_service_accounts (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name text NOT NULL UNIQUE,
    display_name text NOT NULL DEFAULT '',
    description text NOT NULL DEFAULT '',
    role_id text NOT NULL,
    scope_type text NOT NULL CHECK(scope_type IN ('global','project','cluster','namespace')),
    scope_ref text NOT NULL DEFAULT '',
    owner_username text NOT NULL,
    status text NOT NULL DEFAULT 'active' CHECK(status IN ('active','disabled')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS iam_api_tokens (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    token_type text NOT NULL CHECK(token_type IN ('pat','service_account')),
    owner_type text NOT NULL CHECK(owner_type IN ('user','service_account')),
    owner_id bigint NOT NULL,
    name text NOT NULL,
    token_prefix text NOT NULL,
    token_hash text NOT NULL UNIQUE CHECK(token_hash ~ '^[0-9a-f]{64}$'),
    scopes_json jsonb NOT NULL DEFAULT '[]',
    expires_at timestamptz,
    last_used_at timestamptz,
    revoked_at timestamptz,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((token_type='pat') = (owner_type='user'))
);
CREATE INDEX IF NOT EXISTS iam_api_tokens_owner_idx ON iam_api_tokens(owner_type,owner_id);

CREATE OR REPLACE FUNCTION iam_revoke_inactive_owner_tokens() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        UPDATE iam_api_tokens SET revoked_at=now()
        WHERE owner_type=TG_ARGV[0] AND owner_id=OLD.id AND revoked_at IS NULL;
        RETURN OLD;
    END IF;
    IF NEW.status <> 'active' THEN
        UPDATE iam_api_tokens SET revoked_at=now()
        WHERE owner_type=TG_ARGV[0] AND owner_id=NEW.id AND revoked_at IS NULL;
    END IF;
    RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS iam_revoke_user_tokens ON iam_users;
CREATE TRIGGER iam_revoke_user_tokens AFTER UPDATE OF status OR DELETE ON iam_users
FOR EACH ROW EXECUTE FUNCTION iam_revoke_inactive_owner_tokens('user');
DROP TRIGGER IF EXISTS iam_revoke_service_tokens ON iam_service_accounts;
CREATE TRIGGER iam_revoke_service_tokens AFTER UPDATE OF status OR DELETE ON iam_service_accounts
FOR EACH ROW EXECUTE FUNCTION iam_revoke_inactive_owner_tokens('service_account');
