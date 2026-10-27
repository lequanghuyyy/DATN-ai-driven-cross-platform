-- +goose Up
-- Shopify GraphQL calls share a per-app/store cost bucket. Persist runtime observations and
-- learned per-operation costs so API instances coordinate from the same measured state.
-- No documented or plan-derived limit is guessed before Shopify returns its own values.
CREATE TABLE shopify_graphql_rate_state (
    shop_domain varchar(255) NOT NULL,
    app_id varchar(255) NOT NULL,
    maximum_available double precision,
    currently_available double precision,
    restore_rate double precision,
    observed_at timestamptz,
    throttle_until timestamptz,
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (shop_domain, app_id),
    CHECK (maximum_available IS NULL OR maximum_available >= 0),
    CHECK (currently_available IS NULL OR currently_available >= 0),
    CHECK (restore_rate IS NULL OR restore_rate > 0)
);

CREATE TABLE shopify_graphql_query_costs (
    shop_domain varchar(255) NOT NULL,
    app_id varchar(255) NOT NULL,
    operation_hash char(64) NOT NULL,
    requested_cost double precision NOT NULL CHECK (requested_cost >= 0),
    actual_cost double precision CHECK (actual_cost IS NULL OR actual_cost >= 0),
    observed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (shop_domain, app_id, operation_hash),
    FOREIGN KEY (shop_domain, app_id) REFERENCES shopify_graphql_rate_state(shop_domain, app_id) ON DELETE CASCADE
);

-- Safe, low-cardinality operational measurements. Query text, variables, tokens and response
-- bodies are intentionally excluded; operation_hash is a SHA-256 of the static GraphQL text.
CREATE TABLE shopify_graphql_call_metrics (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    shop_domain varchar(255) NOT NULL,
    operation_name varchar(64) NOT NULL,
    operation_hash char(64) NOT NULL,
    http_status integer,
    outcome varchar(16) NOT NULL CHECK (outcome IN ('succeeded','failed','deferred','throttled')),
    retry_count integer NOT NULL DEFAULT 0 CHECK (retry_count >= 0),
    requested_cost double precision,
    actual_cost double precision,
    maximum_available double precision,
    currently_available double precision,
    restore_rate double precision,
    retry_after_ms bigint NOT NULL DEFAULT 0 CHECK (retry_after_ms >= 0),
    api_latency_ms bigint NOT NULL DEFAULT 0 CHECK (api_latency_ms >= 0),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX shopify_graphql_call_metrics_recent ON shopify_graphql_call_metrics(created_at DESC);

-- A separate attempt ledger makes remote confirmation auditable without interpreting an HTTP
-- acknowledgement as a successful inventory sync. Writes of VERIFIED evidence are committed
-- atomically with channel_listings.pushed_version/reported_quantity by the dispatcher.
CREATE TABLE channel_sync_evidence (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    shop_id uuid NOT NULL REFERENCES shops(id) ON DELETE CASCADE,
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
    listing_id uuid NOT NULL REFERENCES channel_listings(id) ON DELETE CASCADE,
    variant_id uuid NOT NULL REFERENCES product_variants(id) ON DELETE RESTRICT,
    channel_code varchar(32) NOT NULL,
    canonical_sku varchar(64) NOT NULL,
    core_version bigint NOT NULL CHECK (core_version >= 0),
    target_version bigint NOT NULL CHECK (target_version >= 0),
    requested_available bigint NOT NULL CHECK (requested_available >= 0),
    remote_before bigint CHECK (remote_before IS NULL OR remote_before >= 0),
    mutation_acknowledged boolean NOT NULL DEFAULT false,
    remote_after bigint CHECK (remote_after IS NULL OR remote_after >= 0),
    remote_states_before jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(remote_states_before) = 'object'),
    remote_states_after jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(remote_states_after) = 'object'),
    verification_status varchar(16) NOT NULL CHECK (verification_status IN ('VERIFIED','MISMATCH','UNVERIFIED','DEFERRED','SUPERSEDED','BLOCKED')),
    verified_at timestamptz,
    attempt_count integer NOT NULL CHECK (attempt_count >= 1),
    error_code varchar(64),
    event_id varchar(128),
    job_id uuid REFERENCES sync_jobs(id) ON DELETE SET NULL,
    correlation_id varchar(128),
    idempotency_reference char(32),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK ((verification_status = 'VERIFIED') = (verified_at IS NOT NULL))
);
CREATE INDEX channel_sync_evidence_listing_recent ON channel_sync_evidence(listing_id, created_at DESC);
CREATE INDEX channel_sync_evidence_status_recent ON channel_sync_evidence(verification_status, created_at DESC);

-- A rate defer is a durable outcome rather than a failed network attempt. Polling still retries
-- on its next configured cycle, and EDA persists the requested retry time.
ALTER TABLE inventory_poll_attempts DROP CONSTRAINT inventory_poll_attempts_status_check;
ALTER TABLE inventory_poll_attempts ADD CONSTRAINT inventory_poll_attempts_status_check
    CHECK (status IN ('running','succeeded','failed','skipped','deferred'));

-- +goose Down
ALTER TABLE inventory_poll_attempts DROP CONSTRAINT inventory_poll_attempts_status_check;
ALTER TABLE inventory_poll_attempts ADD CONSTRAINT inventory_poll_attempts_status_check
    CHECK (status IN ('running','succeeded','failed','skipped'));
DROP TABLE channel_sync_evidence;
DROP TABLE shopify_graphql_call_metrics;
DROP TABLE shopify_graphql_query_costs;
DROP TABLE shopify_graphql_rate_state;
