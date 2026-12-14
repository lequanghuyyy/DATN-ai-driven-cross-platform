-- +goose Up
-- No grants, jobs, adapter calls or business writes are bootstrapped by migration.
-- Tiki already has a generation fence; preserve it and its single-shop guard.
ALTER TABLE shopify_connections ADD COLUMN generation bigint NOT NULL DEFAULT 1 CHECK (generation > 0);
ALTER TABLE woocommerce_connections ADD COLUMN generation bigint NOT NULL DEFAULT 1 CHECK (generation > 0);
ALTER TABLE lazada_connections ADD COLUMN generation bigint NOT NULL DEFAULT 1 CHECK (generation > 0);

-- +goose StatementBegin
CREATE FUNCTION onboarding_fence_connection() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE keys text[];
BEGIN
    IF TG_TABLE_NAME='shopify_connections' THEN
        keys := ARRAY['shop_id','channel_id','shop_domain','shop_gid','api_version'];
    ELSIF TG_TABLE_NAME='woocommerce_connections' THEN
        keys := ARRAY['shop_id','channel_id','store_origin','site_url','home_url','connection_status'];
    ELSE
        keys := ARRAY['shop_id','channel_id','seller_id','country','status','access_token_ciphertext','refresh_token_ciphertext'];
    END IF;
    IF NEW.generation <> OLD.generation OR EXISTS (
        SELECT 1 FROM unnest(keys) k WHERE to_jsonb(NEW)->k IS DISTINCT FROM to_jsonb(OLD)->k
    ) THEN
        NEW.generation := OLD.generation+1;
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER onboarding_shopify_generation BEFORE UPDATE ON shopify_connections FOR EACH ROW EXECUTE FUNCTION onboarding_fence_connection();
CREATE TRIGGER onboarding_woo_generation BEFORE UPDATE ON woocommerce_connections FOR EACH ROW EXECUTE FUNCTION onboarding_fence_connection();
CREATE TRIGGER onboarding_lazada_generation BEFORE UPDATE ON lazada_connections FOR EACH ROW EXECUTE FUNCTION onboarding_fence_connection();

CREATE TABLE onboarding_shop_memberships (
    shop_id uuid NOT NULL REFERENCES shops(id) ON DELETE RESTRICT,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    can_manage boolean NOT NULL DEFAULT false,
    revoked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(shop_id,user_id)
);

CREATE TABLE onboarding_sessions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    shop_id uuid NOT NULL REFERENCES shops(id) ON DELETE RESTRICT,
    created_by uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    run_actor_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    status text NOT NULL CHECK(status IN ('CREATED','SCANNING','PAUSED','BLOCKED','REVIEW_READY','CANCELLED')),
    phase text NOT NULL DEFAULT 'SCANNING' CHECK(phase='SCANNING'),
    revision bigint NOT NULL DEFAULT 1 CHECK(revision>0),
    orders_from timestamptz NOT NULL,
    orders_to timestamptz NOT NULL CHECK(orders_to>orders_from),
    safe_error_code text CHECK(safe_error_code ~ '^[A-Z][A-Z0-9_]{0,63}$'),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    expires_at timestamptz NOT NULL DEFAULT clock_timestamp()+interval '7 days',
    UNIQUE(id,shop_id)
);
CREATE INDEX onboarding_sessions_shop_recent ON onboarding_sessions(shop_id,created_at DESC,id DESC);
CREATE INDEX onboarding_sessions_expiry ON onboarding_sessions(expires_at) WHERE status<>'CANCELLED';

CREATE TABLE onboarding_scopes (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id uuid NOT NULL,
    shop_id uuid NOT NULL,
    channel_id uuid NOT NULL,
    platform text NOT NULL CHECK(platform IN ('shopify','woocommerce','lazada','tiki')),
    environment text NOT NULL,
    connection_generation bigint NOT NULL CHECK(connection_generation>0),
    identity_hash text NOT NULL CHECK(identity_hash ~ '^[0-9a-f]{64}$'),
    shop_identity text NOT NULL CHECK(length(shop_identity) BETWEEN 1 AND 1024),
    released_at timestamptz,
    UNIQUE(session_id,channel_id),
    UNIQUE(id,session_id),
    FOREIGN KEY(session_id,shop_id) REFERENCES onboarding_sessions(id,shop_id) ON DELETE RESTRICT,
    FOREIGN KEY(channel_id,shop_id) REFERENCES channels(id,shop_id) ON DELETE RESTRICT
);
CREATE UNIQUE INDEX onboarding_scope_active_channel ON onboarding_scopes(channel_id) WHERE released_at IS NULL;

CREATE TABLE onboarding_jobs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id uuid NOT NULL REFERENCES onboarding_sessions(id) ON DELETE RESTRICT,
    scope_id uuid NOT NULL UNIQUE,
    session_revision bigint NOT NULL CHECK(session_revision>0),
    status text NOT NULL DEFAULT 'QUEUED' CHECK(status IN ('QUEUED','RUNNING','DONE','PAUSED','BLOCKED','CANCELLED')),
    cursor_value text NOT NULL DEFAULT '' CHECK(length(cursor_value)<=2048),
    processed_count bigint NOT NULL DEFAULT 0 CHECK(processed_count>=0),
    page_count bigint NOT NULL DEFAULT 0 CHECK(page_count>=0),
    attempt_count integer NOT NULL DEFAULT 0 CHECK(attempt_count>=0),
    retry_count integer NOT NULL DEFAULT 0 CHECK(retry_count BETWEEN 0 AND 3),
    lease_owner uuid,
    lease_token uuid,
    lease_until timestamptz,
    heartbeat_at timestamptz,
    available_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    safe_error_code text CHECK(safe_error_code ~ '^[A-Z][A-Z0-9_]{0,63}$'),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY(scope_id,session_id) REFERENCES onboarding_scopes(id,session_id) ON DELETE RESTRICT,
    CHECK((status='RUNNING')=(lease_owner IS NOT NULL AND lease_token IS NOT NULL AND lease_until IS NOT NULL)),
    CHECK(status='RUNNING' OR (lease_owner IS NULL AND lease_token IS NULL AND lease_until IS NULL))
);
CREATE INDEX onboarding_jobs_due ON onboarding_jobs(available_at,id) WHERE status='QUEUED';
CREATE INDEX onboarding_jobs_lease ON onboarding_jobs(lease_until,id) WHERE status='RUNNING';
CREATE INDEX onboarding_jobs_session ON onboarding_jobs(session_id,id);

CREATE TABLE onboarding_commands (
    shop_id uuid NOT NULL REFERENCES shops(id) ON DELETE RESTRICT,
    actor_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    idempotency_key text NOT NULL CHECK(length(idempotency_key) BETWEEN 1 AND 128),
    payload_hash text NOT NULL CHECK(payload_hash ~ '^[0-9a-f]{64}$'),
    operation text NOT NULL CHECK(operation IN ('create','resume','retry','cancel')),
    session_id uuid NOT NULL REFERENCES onboarding_sessions(id) ON DELETE RESTRICT,
    response jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    expires_at timestamptz NOT NULL DEFAULT clock_timestamp()+interval '30 days',
    PRIMARY KEY(shop_id,actor_id,idempotency_key)
);
CREATE INDEX onboarding_commands_expiry ON onboarding_commands(expires_at);

CREATE TABLE onboarding_staged_pages (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    session_id uuid NOT NULL REFERENCES onboarding_sessions(id) ON DELETE RESTRICT,
    scope_id uuid NOT NULL,
    cursor_hash text NOT NULL CHECK(cursor_hash ~ '^[0-9a-f]{64}$'),
    content_digest text NOT NULL CHECK(content_digest ~ '^[0-9a-f]{64}$'),
    item_count integer NOT NULL CHECK(item_count BETWEEN 0 AND 10000),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    expires_at timestamptz NOT NULL DEFAULT clock_timestamp()+interval '7 days',
    UNIQUE(scope_id,cursor_hash),
    FOREIGN KEY(scope_id,session_id) REFERENCES onboarding_scopes(id,session_id) ON DELETE RESTRICT
);
CREATE INDEX onboarding_pages_expiry ON onboarding_staged_pages(expires_at);

CREATE TABLE onboarding_session_events (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    session_id uuid NOT NULL REFERENCES onboarding_sessions(id) ON DELETE RESTRICT,
    scope_id uuid,
    actor_id uuid REFERENCES users(id) ON DELETE RESTRICT,
    action text NOT NULL CHECK(action ~ '^[A-Z][A-Z0-9_]{0,63}$'),
    session_revision bigint NOT NULL CHECK(session_revision>0),
    safe_error_code text CHECK(safe_error_code ~ '^[A-Z][A-Z0-9_]{0,63}$'),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY(scope_id,session_id) REFERENCES onboarding_scopes(id,session_id) ON DELETE RESTRICT
);
CREATE INDEX onboarding_events_session ON onboarding_session_events(session_id,id);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS(SELECT 1 FROM onboarding_sessions) OR EXISTS(SELECT 1 FROM onboarding_shop_memberships) THEN
        RAISE EXCEPTION 'Onboarding state or permission grants exist; use a forward migration';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE onboarding_session_events,onboarding_staged_pages,onboarding_commands,onboarding_jobs,onboarding_scopes,onboarding_sessions,onboarding_shop_memberships;
DROP TRIGGER onboarding_shopify_generation ON shopify_connections;
DROP TRIGGER onboarding_woo_generation ON woocommerce_connections;
DROP TRIGGER onboarding_lazada_generation ON lazada_connections;
DROP FUNCTION onboarding_fence_connection();
ALTER TABLE shopify_connections DROP COLUMN generation;
ALTER TABLE woocommerce_connections DROP COLUMN generation;
ALTER TABLE lazada_connections DROP COLUMN generation;
