-- +goose Up
-- Core has no carrier/tracking fields or partial-shipment model. This one-record-per-order
-- table is the explicit operator-provided shipment input and durable Shopify result.
CREATE TABLE shopify_fulfillment_records (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE CASCADE ON UPDATE RESTRICT,
    order_id uuid NOT NULL UNIQUE REFERENCES orders(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    shopify_order_id varchar(128) NOT NULL CHECK (shopify_order_id ~ '^gid://shopify/Order/[1-9][0-9]*$'),
    tracking_company varchar(128) NOT NULL CHECK (length(btrim(tracking_company)) BETWEEN 1 AND 128),
    tracking_number varchar(128) NOT NULL CHECK (length(btrim(tracking_number)) BETWEEN 1 AND 128),
    tracking_url text CHECK (tracking_url IS NULL OR tracking_url ~ '^https://[^[:space:]]+$'),
    state varchar(16) NOT NULL CHECK (state IN ('processing','succeeded','failed','blocked','conflict')),
    attempt_count integer NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    safe_error_code varchar(48),
    remote_fulfillment_id varchar(128)
        CHECK (remote_fulfillment_id IS NULL OR remote_fulfillment_id ~ '^gid://shopify/Fulfillment/[1-9][0-9]*$'),
    remote_status varchar(32),
    lease_until timestamptz,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    verified_at timestamptz,
    CONSTRAINT shopify_fulfillment_lease_check CHECK ((state = 'processing') = (lease_until IS NOT NULL)),
    CONSTRAINT shopify_fulfillment_verified_stamp CHECK ((state = 'succeeded') = (verified_at IS NOT NULL))
);
CREATE UNIQUE INDEX shopify_fulfillment_remote_id_unique
    ON shopify_fulfillment_records(remote_fulfillment_id) WHERE remote_fulfillment_id IS NOT NULL;
CREATE INDEX shopify_fulfillment_channel_history ON shopify_fulfillment_records(channel_id, updated_at DESC);

-- +goose Down
DROP INDEX shopify_fulfillment_channel_history;
DROP INDEX shopify_fulfillment_remote_id_unique;
DROP TABLE shopify_fulfillment_records;
