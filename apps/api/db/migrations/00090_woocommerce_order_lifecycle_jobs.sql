-- Durable write/read-back ledger for Core fulfillment progress sent to WooCommerce.
-- One coalesced job per order prevents an older Core step from being retried after a newer one.
-- +goose Up
CREATE TABLE woocommerce_order_lifecycle_jobs (
    order_id uuid PRIMARY KEY REFERENCES orders(id) ON DELETE RESTRICT,
    channel_id uuid NOT NULL,
    shop_id uuid NOT NULL,
    external_order_id varchar(128) CHECK (external_order_id IS NULL OR external_order_id ~ '^[1-9][0-9]*$'),
    operation_id uuid NOT NULL DEFAULT gen_random_uuid(),
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    target_status varchar(16) NOT NULL CHECK (target_status IN ('confirmed','packed','shipped','delivered')),
    state varchar(16) NOT NULL DEFAULT 'pending'
        CHECK (state IN ('pending','processing','verified','failed','blocked','conflict','not_eligible','superseded')),
    attempt_count integer NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    next_attempt_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    lease_token uuid,
    lease_until timestamptz,
    safe_error_code varchar(64),
    observed_status varchar(32),
    observed_fulfillment_status varchar(16),
    attempted_at timestamptz,
    verified_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT woocommerce_order_lifecycle_channel_shop_fk FOREIGN KEY (channel_id, shop_id)
        REFERENCES channels(id, shop_id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    CONSTRAINT woocommerce_order_lifecycle_lease_check
        CHECK (
            (state = 'processing' AND lease_token IS NOT NULL AND lease_until IS NOT NULL)
            OR (state <> 'processing' AND lease_token IS NULL AND lease_until IS NULL)
        ),
    CONSTRAINT woocommerce_order_lifecycle_verified_stamp
        CHECK (state <> 'verified' OR verified_at IS NOT NULL)
);
CREATE INDEX woocommerce_order_lifecycle_due
    ON woocommerce_order_lifecycle_jobs(next_attempt_at, created_at)
    WHERE state IN ('pending','failed','processing');

-- +goose Down
DROP TABLE woocommerce_order_lifecycle_jobs;
