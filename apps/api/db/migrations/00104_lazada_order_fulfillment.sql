-- +goose Up
ALTER TABLE lazada_order_item_snapshots ADD COLUMN package_id text;
ALTER TABLE lazada_order_item_snapshots ADD COLUMN tracking_number text;

CREATE TABLE lazada_order_fulfillment_attempts (
    channel_id uuid NOT NULL,
    external_order_id text NOT NULL,
    action text NOT NULL CHECK (action IN ('pack', 'ready_to_ship')),
    state text NOT NULL CHECK (state IN ('submitting', 'succeeded', 'needs_reconciliation')),
    attempted_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (channel_id, external_order_id, action),
    FOREIGN KEY (channel_id, external_order_id) REFERENCES lazada_order_receipts(channel_id, external_order_id) ON DELETE RESTRICT
);

-- +goose Down
DROP TABLE lazada_order_fulfillment_attempts;
ALTER TABLE lazada_order_item_snapshots DROP COLUMN tracking_number;
ALTER TABLE lazada_order_item_snapshots DROP COLUMN package_id;
