-- +goose Up
-- No business orders, stock, grants or external calls are created by this migration.
ALTER TABLE inbound_order_events DROP CONSTRAINT inbound_order_events_reason_code_check;
ALTER TABLE inbound_order_events ADD CONSTRAINT inbound_order_events_reason_code_check CHECK(reason_code IS NULL OR reason_code IN (
 'mapping_missing','channel_unavailable','channel_ownership','cancellation_before_creation','cancellation_state_conflict','external_order_conflict','cancellation_replay','order_update_before_creation','order_progress_conflict',
 'LINES_UNVERIFIED','MIXED_SCOPE_ORDER','UNADOPTED_SCOPE','STALE_OBSERVATION','DELIVERY_CONFLICT','AMBIGUOUS_REVISION','UNRESOLVED_CONFLICT','LINE_REVISION_CONFLICT'
));
CREATE TABLE external_order_accounts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    shop_id uuid NOT NULL REFERENCES shops(id),
    channel_id uuid NOT NULL,
    platform text NOT NULL CHECK(platform IN ('shopify','woocommerce','lazada','tiki')),
    environment text NOT NULL,
    account_key text NOT NULL CHECK(length(account_key) BETWEEN 1 AND 1024),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE(shop_id,channel_id,environment),
    UNIQUE(channel_id),
    UNIQUE(id,shop_id,channel_id),
    FOREIGN KEY(channel_id,shop_id) REFERENCES channels(id,shop_id)
);
CREATE TABLE external_order_registry (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL REFERENCES external_order_accounts(id),
    external_order_id text NOT NULL CHECK(length(external_order_id) BETWEEN 1 AND 128),
    core_order_id uuid UNIQUE REFERENCES orders(id),
    latest_observation_id uuid,
    disposition text NOT NULL DEFAULT 'STAGED' CHECK(disposition IN ('STAGED','LIVE','RECONCILE')),
    safe_reason text,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE(account_id,external_order_id),
    UNIQUE(id,account_id)
);
CREATE TABLE external_order_observations (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    registry_id uuid NOT NULL REFERENCES external_order_registry(id),
    fingerprint text NOT NULL CHECK(fingerprint ~ '^[0-9a-f]{64}$'),
    external_revision text NOT NULL DEFAULT '',
    source_at timestamptz NOT NULL,
    received_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    connection_generation bigint NOT NULL CHECK(connection_generation>0),
    complete boolean NOT NULL,
    payload jsonb NOT NULL,
    UNIQUE(registry_id,fingerprint),
    UNIQUE(id,registry_id)
);
ALTER TABLE external_order_registry ADD CONSTRAINT registry_latest_same_identity
    FOREIGN KEY(latest_observation_id,id) REFERENCES external_order_observations(id,registry_id);
CREATE TABLE external_order_history_lines (
    observation_id uuid NOT NULL REFERENCES external_order_observations(id),
    line_key text NOT NULL CHECK(length(line_key) BETWEEN 1 AND 150),
    external_line_id text CHECK(length(external_line_id) BETWEEN 1 AND 128),
    external_revision text NOT NULL DEFAULT '',
    fingerprint text NOT NULL CHECK(fingerprint ~ '^[0-9a-f]{64}$'),
    source_at timestamptz NOT NULL,
    received_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    scope_state text NOT NULL CHECK(scope_state IN ('OLD','NEW','UNKNOWN')),
    mapped_variant_id uuid REFERENCES product_variants(id),
    payload jsonb NOT NULL,
    PRIMARY KEY(observation_id,line_key)
);
CREATE TABLE external_order_deliveries (
    sequence bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    id uuid NOT NULL UNIQUE DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL REFERENCES external_order_accounts(id),
    registry_id uuid NOT NULL,
    observation_id uuid NOT NULL,
    source text NOT NULL CHECK(source IN ('backfill','webhook','polling','queue')),
    delivery_key text NOT NULL CHECK(length(delivery_key) BETWEEN 1 AND 128),
    connection_generation bigint NOT NULL CHECK(connection_generation>0),
    fingerprint text NOT NULL CHECK(fingerprint ~ '^[0-9a-f]{64}$'),
    received_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE(account_id,source,delivery_key),
    FOREIGN KEY(registry_id,account_id) REFERENCES external_order_registry(id,account_id),
    FOREIGN KEY(observation_id,registry_id) REFERENCES external_order_observations(id,registry_id)
);
CREATE INDEX external_order_delivery_account_sequence ON external_order_deliveries(account_id,sequence);
CREATE TABLE external_order_intake_conflicts (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    registry_id uuid NOT NULL REFERENCES external_order_registry(id),
    observation_id uuid NOT NULL REFERENCES external_order_observations(id),
    reason text NOT NULL CHECK(reason IN ('DELIVERY_CONFLICT','AMBIGUOUS_REVISION','CORE_IDENTITY_CONFLICT','LINE_REVISION_CONFLICT')),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE(registry_id,observation_id,reason)
);
CREATE TABLE onboarding_order_captures (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id uuid NOT NULL,
    scope_id uuid NOT NULL UNIQUE,
    account_id uuid NOT NULL REFERENCES external_order_accounts(id),
    connection_generation bigint NOT NULL CHECK(connection_generation>0),
    identity_hash text NOT NULL,
    revision bigint NOT NULL DEFAULT 1,
    enabled_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    low_sequence bigint NOT NULL,
    high_sequence bigint,
    overlap_from timestamptz NOT NULL,
    caught_up_to timestamptz,
    cursor_value text NOT NULL DEFAULT '' CHECK(length(cursor_value)<=2048),
    pages_complete boolean NOT NULL DEFAULT false,
    latest_refetched boolean NOT NULL DEFAULT false,
    safe_reason text NOT NULL DEFAULT 'COVERAGE_INCOMPLETE',
    FOREIGN KEY(scope_id,session_id) REFERENCES onboarding_scopes(id,session_id)
);
CREATE INDEX external_order_observations_source ON external_order_observations(registry_id,source_at DESC);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS(SELECT 1 FROM external_order_accounts) THEN
        RAISE EXCEPTION 'Order identity/inbox history exists; use a forward migration';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE onboarding_order_captures,external_order_intake_conflicts,external_order_deliveries,external_order_history_lines;
ALTER TABLE external_order_registry DROP CONSTRAINT registry_latest_same_identity;
DROP TABLE external_order_observations,external_order_registry,external_order_accounts;
ALTER TABLE inbound_order_events DROP CONSTRAINT inbound_order_events_reason_code_check;
ALTER TABLE inbound_order_events ADD CONSTRAINT inbound_order_events_reason_code_check CHECK(reason_code IS NULL OR reason_code IN (
 'mapping_missing','channel_unavailable','channel_ownership','cancellation_before_creation','cancellation_state_conflict','external_order_conflict','cancellation_replay','order_update_before_creation','order_progress_conflict'
));
