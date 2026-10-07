-- +goose Up
CREATE TABLE users (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email text NOT NULL,
    password_hash text NOT NULL CHECK (length(password_hash) BETWEEN 32 AND 512),
    role text NOT NULL CHECK (role IN ('ADMIN', 'STAFF')),
    is_active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT users_email_normalized CHECK (
        email = lower(btrim(email)) AND
        email ~ '^[^[:space:]@]+@[^[:space:]@]+\.[^[:space:]@]+$'
    ),
    CONSTRAINT users_email_unique UNIQUE (email)
);

CREATE TABLE auth_sessions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE ON UPDATE RESTRICT,
    token_hash bytea NOT NULL CHECK (octet_length(token_hash) = 32),
    client_type text NOT NULL CHECK (client_type IN ('WEB', 'MOBILE')),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    CONSTRAINT auth_sessions_token_hash_unique UNIQUE (token_hash),
    CONSTRAINT auth_sessions_expiry_after_creation CHECK (expires_at > created_at),
    CONSTRAINT auth_sessions_revocation_after_creation CHECK (revoked_at IS NULL OR revoked_at >= created_at)
);

CREATE INDEX auth_sessions_user_active
    ON auth_sessions (user_id, expires_at DESC)
    WHERE revoked_at IS NULL;

CREATE INDEX auth_sessions_expiry
    ON auth_sessions (expires_at)
    WHERE revoked_at IS NULL;

-- Existing adjustment history remains valid; new authenticated HTTP adjustments derive the
-- actor from the server principal rather than accepting an identity from the request body.
ALTER TABLE inventory_adjustments
    ADD COLUMN actor_user_id uuid REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT;

CREATE INDEX inventory_adjustments_actor_recent
    ON inventory_adjustments (actor_user_id, created_at DESC)
    WHERE actor_user_id IS NOT NULL;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM auth_sessions) OR EXISTS (SELECT 1 FROM users) THEN
        RAISE EXCEPTION 'Cannot drop authentication data while users or sessions exist';
    END IF;
END $$;
-- +goose StatementEnd
DROP INDEX inventory_adjustments_actor_recent;
ALTER TABLE inventory_adjustments DROP COLUMN actor_user_id;
DROP INDEX auth_sessions_expiry;
DROP INDEX auth_sessions_user_active;
DROP TABLE auth_sessions;
DROP TABLE users;
