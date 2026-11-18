-- +goose Up
CREATE TABLE lazada_order_poll_checkpoints (
    channel_id uuid PRIMARY KEY REFERENCES lazada_connections(channel_id) ON DELETE RESTRICT,
    cursor_at timestamptz NOT NULL,
    last_success_at timestamptz,
    last_error_code text
);
CREATE TABLE lazada_order_receipts (
    channel_id uuid NOT NULL REFERENCES lazada_connections(channel_id) ON DELETE RESTRICT,
    external_order_id text NOT NULL,
    core_order_id uuid REFERENCES orders(id) ON DELETE SET NULL,
    native_status text NOT NULL DEFAULT '',
    ingestion_status text NOT NULL DEFAULT 'received',
    safe_error_code text,
    last_remote_updated_at timestamptz,
    last_seen_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    attempt_count integer NOT NULL DEFAULT 0,
    PRIMARY KEY(channel_id,external_order_id)
);
CREATE INDEX lazada_order_receipts_recent ON lazada_order_receipts(channel_id,last_seen_at DESC);
CREATE TABLE lazada_order_item_snapshots (
    channel_id uuid NOT NULL,
    external_order_id text NOT NULL,
    external_order_item_id text NOT NULL,
    sku_id text NOT NULL,
    seller_sku text NOT NULL,
    native_status text NOT NULL,
    observed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(channel_id,external_order_item_id),
    FOREIGN KEY(channel_id,external_order_id) REFERENCES lazada_order_receipts(channel_id,external_order_id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE lazada_order_item_snapshots;
DROP TABLE lazada_order_receipts;
DROP TABLE lazada_order_poll_checkpoints;
