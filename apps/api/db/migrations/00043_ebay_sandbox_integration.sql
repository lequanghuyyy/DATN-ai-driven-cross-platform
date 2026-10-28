-- +goose Up
-- eBay connections are scoped to a seller account and marketplace. Only encrypted user tokens
-- are stored here; application credentials and the encryption key remain in the environment.
ALTER TABLE channels DROP CONSTRAINT channels_shop_code_unique;
CREATE UNIQUE INDEX channels_shop_code_unique_non_ebay ON channels(shop_id, code) WHERE code <> 'ebay';

ALTER TABLE channel_listings
    ADD COLUMN external_offer_id text,
    ADD COLUMN external_listing_id text,
    ADD COLUMN external_marketplace_id varchar(32),
    ADD COLUMN merchant_location_key varchar(128);
CREATE UNIQUE INDEX channel_listings_ebay_offer_marketplace_unique
    ON channel_listings(channel_id, external_offer_id, external_marketplace_id)
    WHERE external_offer_id IS NOT NULL;

CREATE TABLE ebay_oauth_states (
    state_hash char(64) PRIMARY KEY CHECK (state_hash ~ '^[0-9a-f]{64}$'),
    initiated_by uuid NOT NULL,
    expires_at timestamptz NOT NULL,
    consumed_at timestamptz,
    outcome varchar(24),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK (outcome IS NULL OR outcome IN ('connected','denied','failed')),
    CHECK ((consumed_at IS NULL) = (outcome IS NULL))
);
CREATE INDEX ebay_oauth_states_expiry ON ebay_oauth_states(expires_at) WHERE consumed_at IS NULL;

CREATE TABLE ebay_connections (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    shop_id uuid NOT NULL REFERENCES shops(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    channel_id uuid NOT NULL UNIQUE,
    seller_user_id varchar(128) NOT NULL CHECK (length(btrim(seller_user_id)) BETWEEN 1 AND 128),
    seller_username varchar(128) NOT NULL DEFAULT '' CHECK (length(seller_username) <= 128),
    display_name varchar(200) NOT NULL DEFAULT '' CHECK (length(display_name) <= 200),
    registration_marketplace_id varchar(32) NOT NULL DEFAULT '',
    marketplace_id varchar(32) NOT NULL CHECK (marketplace_id ~ '^EBAY_[A-Z0-9_]{2,24}$'),
    environment varchar(16) NOT NULL DEFAULT 'sandbox' CHECK (environment = 'sandbox'),
    connection_status varchar(24) NOT NULL DEFAULT 'connected'
        CHECK (connection_status IN ('connected','reauthorization_required','error')),
    access_token_ciphertext bytea NOT NULL,
    access_token_expires_at timestamptz NOT NULL,
    refresh_token_ciphertext bytea NOT NULL,
    refresh_token_expires_at timestamptz,
    granted_scopes text[] NOT NULL DEFAULT '{}',
    last_verified_at timestamptz,
    last_error_code varchar(48),
    connected_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT ebay_connections_channel_shop_fk FOREIGN KEY (channel_id, shop_id)
        REFERENCES channels(id, shop_id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    CONSTRAINT ebay_connections_seller_marketplace_unique UNIQUE (shop_id, seller_user_id, marketplace_id)
);

CREATE TABLE ebay_verification_runs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id uuid NOT NULL REFERENCES ebay_connections(channel_id) ON DELETE CASCADE ON UPDATE RESTRICT,
    seller_user_id varchar(128) NOT NULL,
    marketplace_id varchar(32) NOT NULL,
    environment varchar(16) NOT NULL DEFAULT 'sandbox' CHECK (environment = 'sandbox'),
    seller_registration_completed boolean,
    status varchar(16) NOT NULL CHECK (status IN ('VERIFIED','FAILED','DENIED')),
    safe_error_code varchar(48),
    verified_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX ebay_verification_runs_channel_time ON ebay_verification_runs(channel_id, verified_at DESC);

CREATE TABLE ebay_capability_evidence (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    run_id uuid NOT NULL REFERENCES ebay_verification_runs(id) ON DELETE CASCADE ON UPDATE RESTRICT,
    channel_id uuid NOT NULL REFERENCES ebay_connections(channel_id) ON DELETE CASCADE ON UPDATE RESTRICT,
    capability_key varchar(48) NOT NULL,
    operation varchar(120) NOT NULL,
    required_scopes text[] NOT NULL DEFAULT '{}',
    granted_scopes text[] NOT NULL DEFAULT '{}',
    verification_status varchar(24) NOT NULL CHECK (verification_status IN (
        'VERIFIED','GRANTED_UNTESTED','NOT_GRANTED','NOT_REQUESTED','NOT_CONFIGURED','NOT_SUPPORTED','FAILED','DENIED'
    )),
    http_status integer,
    request_id varchar(128),
    safe_error_code varchar(48),
    evidence_reference varchar(200) NOT NULL,
    verified_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (run_id, capability_key)
);
CREATE INDEX ebay_capability_channel_latest ON ebay_capability_evidence(channel_id, verified_at DESC);

CREATE TABLE ebay_mapping_issues (
    channel_id uuid NOT NULL REFERENCES ebay_connections(channel_id) ON DELETE CASCADE ON UPDATE RESTRICT,
    inventory_item_sku varchar(128) NOT NULL,
    marketplace_id varchar(32) NOT NULL,
    reason varchar(40) NOT NULL CHECK (reason IN (
        'core_sku_missing','core_sku_duplicate','duplicate_ebay_sku','mapping_conflict',
        'offer_missing','marketplace_mismatch','location_missing','seller_mismatch',
        'invalid_sku','core_product_not_active','remote_item_missing'
    )),
    last_seen_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (channel_id, inventory_item_sku, marketplace_id)
);

CREATE TABLE ebay_order_poll_cursors (
    channel_id uuid PRIMARY KEY REFERENCES ebay_connections(channel_id) ON DELETE CASCADE ON UPDATE RESTRICT,
    last_modified_at timestamptz,
    last_successful_poll_at timestamptz,
    last_error_code varchar(48),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

-- A minimized durable receipt ledger for order polling. It stores no buyer address or token;
-- line SKU/quantity and monetary/status metadata are sufficient for idempotency and quarantine.
CREATE TABLE ebay_order_receipts (
    channel_id uuid NOT NULL REFERENCES ebay_connections(channel_id) ON DELETE CASCADE ON UPDATE RESTRICT,
    external_order_id varchar(128) NOT NULL CHECK (length(btrim(external_order_id)) BETWEEN 1 AND 128),
    last_modified_at timestamptz NOT NULL,
    created_at timestamptz,
    payment_status varchar(32) NOT NULL DEFAULT '',
    fulfillment_status varchar(32) NOT NULL DEFAULT '',
    cancel_status varchar(48) NOT NULL DEFAULT '',
    currency char(3) NOT NULL DEFAULT 'UNK' CHECK (currency ~ '^[A-Z]{3}$'),
    total_value varchar(40) NOT NULL DEFAULT '',
    line_items jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(line_items) = 'array'),
    ingestion_status varchar(16) NOT NULL CHECK (ingestion_status IN ('processing','imported','quarantined','skipped','failed')),
    safe_error_code varchar(48),
    core_order_id uuid REFERENCES orders(id) ON DELETE SET NULL ON UPDATE RESTRICT,
    processing_started_at timestamptz,
    retry_count integer NOT NULL DEFAULT 0 CHECK (retry_count >= 0),
    next_retry_at timestamptz,
    first_seen_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    last_seen_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (channel_id, external_order_id)
);
CREATE INDEX ebay_order_receipts_channel_status_time
    ON ebay_order_receipts(channel_id, ingestion_status, last_modified_at DESC);

-- +goose Down
DROP TABLE ebay_order_receipts;
DROP TABLE ebay_order_poll_cursors;
DROP TABLE ebay_mapping_issues;
DROP TABLE ebay_capability_evidence;
DROP TABLE ebay_verification_runs;
DROP TABLE ebay_connections;
DROP TABLE ebay_oauth_states;
DROP INDEX channel_listings_ebay_offer_marketplace_unique;
ALTER TABLE channel_listings
    DROP COLUMN merchant_location_key,
    DROP COLUMN external_marketplace_id,
    DROP COLUMN external_listing_id,
    DROP COLUMN external_offer_id;
DROP INDEX channels_shop_code_unique_non_ebay;
ALTER TABLE channels ADD CONSTRAINT channels_shop_code_unique UNIQUE (shop_id, code);
