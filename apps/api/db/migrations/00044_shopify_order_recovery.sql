-- +goose Up
-- Keep a bounded updated_at checkpoint and a deduplicated processing receipt for Shopify order
-- recovery. The cursor is committed only after a complete page walk; a short overlapping window
-- makes a restart or delayed index update safe without scanning the shop's full history.
CREATE TABLE shopify_order_poll_cursors (
    channel_id uuid PRIMARY KEY REFERENCES channels(id) ON DELETE CASCADE ON UPDATE RESTRICT,
    last_updated_at timestamptz,
    last_successful_poll_at timestamptz,
    last_error_code varchar(48),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE TABLE shopify_order_poll_receipts (
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE CASCADE ON UPDATE RESTRICT,
    external_order_id varchar(128) NOT NULL
        CHECK (external_order_id ~ '^gid://shopify/Order/[1-9][0-9]*$'),
    last_modified_at timestamptz NOT NULL,
    payment_status varchar(32) NOT NULL DEFAULT 'UNKNOWN',
    fulfillment_status varchar(32) NOT NULL DEFAULT 'UNKNOWN',
    cancelled_at timestamptz,
    ingestion_status varchar(16) NOT NULL
        CHECK (ingestion_status IN ('processing','imported','quarantined','failed','dead')),
    safe_error_code varchar(48),
    core_order_id uuid REFERENCES orders(id) ON DELETE SET NULL ON UPDATE RESTRICT,
    processing_started_at timestamptz,
    next_retry_at timestamptz,
    last_seen_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (channel_id, external_order_id),
    CHECK ((ingestion_status = 'processing') = (processing_started_at IS NOT NULL))
);

CREATE INDEX shopify_order_poll_receipts_retry
    ON shopify_order_poll_receipts(channel_id, next_retry_at, last_modified_at)
    WHERE ingestion_status IN ('quarantined','failed') AND next_retry_at IS NOT NULL;

-- +goose Down
DROP TABLE shopify_order_poll_receipts;
DROP TABLE shopify_order_poll_cursors;
