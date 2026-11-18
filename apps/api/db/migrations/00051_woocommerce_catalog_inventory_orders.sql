-- +goose Up
-- WooCommerce product identity/issues, outbox read-back state, and durable order recovery.
-- The only persisted remote order details are minimized identifiers, totals, and SKU/quantity
-- evidence. Raw webhook payloads and customer addresses are never stored by this integration.

CREATE TABLE woocommerce_mapping_issues (
    channel_id uuid NOT NULL,
    shop_id uuid NOT NULL,
    external_identity varchar(128) NOT NULL CHECK (length(btrim(external_identity)) BETWEEN 1 AND 128),
    external_product_id varchar(64) NOT NULL CHECK (external_product_id ~ '^[1-9][0-9]*$'),
    external_variant_id varchar(128) NOT NULL CHECK (length(btrim(external_variant_id)) BETWEEN 1 AND 128),
    external_sku text,
    product_title text NOT NULL DEFAULT '',
    reason varchar(48) NOT NULL CHECK (reason IN (
        'invalid_external_id','missing_sku','sku_too_long','duplicate_woocommerce_sku','core_sku_missing',
        'core_sku_duplicate','core_product_not_active','product_not_active','variation_not_active',
        'stock_not_managed','variation_uses_parent_stock','stock_quantity_missing',
        'backorders_enabled','mapping_conflict','external_sku_changed','stale_remote_product',
        'remote_product_missing','price_mismatch','attributes_mismatch'
    )),
    first_seen_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    last_seen_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (channel_id, external_identity),
    CONSTRAINT woocommerce_mapping_issue_channel_shop_fk FOREIGN KEY (channel_id, shop_id)
        REFERENCES channels(id, shop_id) ON DELETE CASCADE ON UPDATE RESTRICT
);
CREATE INDEX woocommerce_mapping_issues_recent ON woocommerce_mapping_issues(channel_id, last_seen_at DESC, external_identity);
CREATE UNIQUE INDEX channel_listings_woocommerce_external_identity_unique
    ON channel_listings(channel_id, external_variant_id)
    WHERE external_variant_id LIKE 'wc:%';
ALTER TABLE channel_listings ADD COLUMN woocommerce_stock_managed boolean;
ALTER TABLE channel_listings ADD CONSTRAINT channel_listings_woocommerce_stock_identity_check
    CHECK (woocommerce_stock_managed IS NULL OR external_variant_id LIKE 'wc:%');

CREATE TABLE woocommerce_webhook_receipts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id uuid NOT NULL,
    shop_id uuid NOT NULL,
    external_order_id varchar(128) NOT NULL CHECK (external_order_id ~ '^[1-9][0-9]*$'),
    delivery_id varchar(128),
    topic varchar(32) NOT NULL CHECK (topic IN ('order.created','order.updated')),
    payload_sha256 char(64) NOT NULL CHECK (payload_sha256 ~ '^[0-9a-f]{64}$'),
    state varchar(16) NOT NULL DEFAULT 'received'
        CHECK (state IN ('received','processing','processed','quarantined','failed','dead')),
    attempt_count integer NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    next_attempt_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    lease_until timestamptz,
    safe_error_code varchar(48),
    received_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    verified_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    processed_at timestamptz,
    CONSTRAINT woocommerce_webhook_channel_shop_fk FOREIGN KEY (channel_id, shop_id)
        REFERENCES channels(id, shop_id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    CONSTRAINT woocommerce_webhook_lease_check CHECK ((state = 'processing') = (lease_until IS NOT NULL)),
    CONSTRAINT woocommerce_webhook_processed_stamp CHECK ((state = 'processed') = (processed_at IS NOT NULL))
);
CREATE UNIQUE INDEX woocommerce_webhook_delivery_unique ON woocommerce_webhook_receipts(channel_id, delivery_id)
    WHERE delivery_id IS NOT NULL;
CREATE UNIQUE INDEX woocommerce_webhook_fingerprint_unique ON woocommerce_webhook_receipts(channel_id, payload_sha256);
CREATE INDEX woocommerce_webhook_work ON woocommerce_webhook_receipts(state, next_attempt_at, received_at)
    WHERE state IN ('received','failed');
CREATE INDEX woocommerce_webhook_order_history ON woocommerce_webhook_receipts(channel_id, external_order_id, received_at DESC);

CREATE TABLE woocommerce_order_poll_cursors (
    channel_id uuid PRIMARY KEY REFERENCES channels(id) ON DELETE CASCADE ON UPDATE RESTRICT,
    last_modified_at timestamptz,
    last_successful_poll_at timestamptz,
    last_error_code varchar(48),
    last_error_at timestamptz,
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE TABLE woocommerce_order_poll_receipts (
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE CASCADE ON UPDATE RESTRICT,
    external_order_id varchar(128) NOT NULL CHECK (external_order_id ~ '^[1-9][0-9]*$'),
    last_modified_at timestamptz NOT NULL,
    external_status varchar(32) NOT NULL,
    currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    external_total numeric(20,4) NOT NULL CHECK (external_total >= 0),
    line_items_sha256 char(64) NOT NULL CHECK (line_items_sha256 ~ '^[0-9a-f]{64}$'),
    ingestion_status varchar(16) NOT NULL CHECK (ingestion_status IN (
        'processing','imported','quarantined','failed','dead','observed','ignored'
    )),
    attempt_count integer NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    safe_error_code varchar(48),
    core_order_id uuid REFERENCES orders(id) ON DELETE SET NULL ON UPDATE RESTRICT,
    processing_started_at timestamptz,
    next_retry_at timestamptz,
    last_seen_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (channel_id, external_order_id),
    CHECK ((ingestion_status = 'processing') = (processing_started_at IS NOT NULL))
);
CREATE INDEX woocommerce_order_receipts_retry ON woocommerce_order_poll_receipts(channel_id, next_retry_at, last_modified_at)
    WHERE ingestion_status IN ('quarantined','failed') AND next_retry_at IS NOT NULL;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM woocommerce_order_poll_receipts WHERE ingestion_status='imported') THEN
        RAISE EXCEPTION 'Cannot remove imported WooCommerce order receipts';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE woocommerce_order_poll_receipts;
DROP TABLE woocommerce_order_poll_cursors;
DROP TABLE woocommerce_webhook_receipts;
DROP TABLE woocommerce_mapping_issues;
DROP INDEX channel_listings_woocommerce_external_identity_unique;
ALTER TABLE channel_listings DROP CONSTRAINT channel_listings_woocommerce_stock_identity_check;
ALTER TABLE channel_listings DROP COLUMN woocommerce_stock_managed;
