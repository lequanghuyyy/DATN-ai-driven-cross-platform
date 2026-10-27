-- +goose Up
-- Shopify credentials stay in the process environment. This schema stores only the verified
-- store identity, listing identifiers, delivery evidence, and webhook receipts.

ALTER TABLE channel_listings
    ADD COLUMN external_inventory_item_id text,
    ADD COLUMN external_location_id text,
    ADD COLUMN inventory_tracking_enabled boolean;

ALTER TABLE channel_listings
    ADD CONSTRAINT channel_listings_shopify_inventory_gid_check CHECK (
        (external_inventory_item_id IS NULL AND external_location_id IS NULL)
        OR (external_inventory_item_id IS NOT NULL AND external_location_id IS NOT NULL
            AND external_inventory_item_id ~ '^gid://shopify/InventoryItem/[1-9][0-9]*$'
            AND external_location_id ~ '^gid://shopify/Location/[1-9][0-9]*$')
    ),
    ADD CONSTRAINT channel_listings_shopify_tracking_check CHECK (
        inventory_tracking_enabled IS NULL OR external_inventory_item_id IS NOT NULL
    );

CREATE UNIQUE INDEX channel_listings_shopify_inventory_location_unique
    ON channel_listings(channel_id, external_inventory_item_id, external_location_id)
    WHERE external_inventory_item_id IS NOT NULL;

CREATE TABLE shopify_connections (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    shop_domain varchar(253) NOT NULL UNIQUE
        CHECK (shop_domain ~ '^[a-z0-9][a-z0-9-]*[.]myshopify[.]com$'),
    shop_gid text NOT NULL UNIQUE
        CHECK (shop_gid ~ '^gid://shopify/Shop/[1-9][0-9]*$'),
    shop_id uuid NOT NULL UNIQUE REFERENCES shops(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    channel_id uuid NOT NULL UNIQUE,
    shop_name text NOT NULL CHECK (length(btrim(shop_name)) BETWEEN 1 AND 200),
    currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    api_version varchar(16) NOT NULL CHECK (api_version ~ '^20[0-9]{2}-(01|04|07|10)$'),
    webhook_status varchar(24) NOT NULL DEFAULT 'unconfigured'
        CHECK (webhook_status IN ('unconfigured','configured','scope_missing','error')),
    connected_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    last_verified_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT shopify_connections_channel_shop_fk FOREIGN KEY (channel_id, shop_id)
        REFERENCES channels(id, shop_id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    CONSTRAINT shopify_connections_updated_after_creation CHECK (updated_at >= connected_at)
);

CREATE TABLE shopify_connection_attempts (
    shop_domain varchar(253) PRIMARY KEY
        CHECK (shop_domain ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?[.]myshopify[.]com$'),
    state varchar(16) NOT NULL CHECK (state IN ('connecting','error')),
    last_error text,
    attempted_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT shopify_attempt_error_state CHECK ((state = 'error') = (last_error IS NOT NULL))
);

CREATE TABLE shopify_mapping_issues (
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE CASCADE ON UPDATE RESTRICT,
    external_variant_id text NOT NULL CHECK (length(external_variant_id) BETWEEN 1 AND 255),
    external_product_id text NOT NULL CHECK (length(external_product_id) BETWEEN 1 AND 255),
    sku varchar(128),
    product_title text NOT NULL DEFAULT '',
    reason varchar(40) NOT NULL CHECK (reason IN (
        'missing_sku','invalid_external_id','duplicate_shopify_sku','core_sku_missing','core_sku_duplicate',
        'inventory_item_missing','inventory_not_tracked','location_missing','mapping_conflict','product_not_active',
        'core_product_not_active'
    )),
    last_seen_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (channel_id, external_variant_id)
);

CREATE TABLE shopify_webhook_receipts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    webhook_delivery_id varchar(128) NOT NULL UNIQUE CHECK (length(btrim(webhook_delivery_id)) > 0),
    event_id varchar(128) NOT NULL CHECK (length(btrim(event_id)) > 0),
    shop_domain varchar(253) NOT NULL REFERENCES shopify_connections(shop_domain) ON DELETE RESTRICT ON UPDATE RESTRICT,
    channel_id uuid NOT NULL,
    shop_id uuid NOT NULL,
    topic varchar(64) NOT NULL CHECK (topic IN ('orders/create','orders/cancelled')),
    payload bytea NOT NULL CHECK (octet_length(payload) BETWEEN 1 AND 262144),
    payload_sha256 char(64) NOT NULL CHECK (payload_sha256 ~ '^[0-9a-f]{64}$'),
    state varchar(16) NOT NULL DEFAULT 'received'
        CHECK (state IN ('received','processing','processed','quarantined','failed','dead')),
    attempt_count integer NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    next_attempt_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    lease_until timestamptz,
    last_error text,
    received_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    verified_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    processed_at timestamptz,
    CONSTRAINT shopify_webhook_channel_shop_fk FOREIGN KEY (channel_id, shop_id)
        REFERENCES channels(id, shop_id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    CONSTRAINT shopify_webhook_lease_check CHECK ((state = 'processing') = (lease_until IS NOT NULL)),
    CONSTRAINT shopify_webhook_processed_stamp CHECK (
        (state = 'processed') = (processed_at IS NOT NULL)
    )
);

CREATE INDEX shopify_webhook_receipts_work
    ON shopify_webhook_receipts(state, next_attempt_at, received_at)
    WHERE state IN ('received','failed');
CREATE INDEX shopify_webhook_receipts_event
    ON shopify_webhook_receipts(shop_domain, event_id, received_at);

-- +goose Down
DROP TABLE shopify_webhook_receipts;
DROP TABLE shopify_mapping_issues;
DROP TABLE shopify_connection_attempts;
DROP TABLE shopify_connections;
DROP INDEX channel_listings_shopify_inventory_location_unique;
ALTER TABLE channel_listings
    DROP CONSTRAINT channel_listings_shopify_tracking_check,
    DROP CONSTRAINT channel_listings_shopify_inventory_gid_check,
    DROP COLUMN inventory_tracking_enabled,
    DROP COLUMN external_location_id,
    DROP COLUMN external_inventory_item_id;
