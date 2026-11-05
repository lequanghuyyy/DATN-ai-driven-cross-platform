-- +goose Up
-- Only complete, validated polling snapshots may narrow an unresolved order's
-- inventory guard. Legacy receipts remain NULL and therefore guard the channel.
ALTER TABLE shopify_order_poll_receipts ADD COLUMN line_scope jsonb
    CHECK (line_scope IS NULL OR jsonb_typeof(line_scope) = 'array');
ALTER TABLE channel_sync_evidence ADD COLUMN blocking_order_reference varchar(128);

-- +goose Down
ALTER TABLE channel_sync_evidence DROP COLUMN blocking_order_reference;
ALTER TABLE shopify_order_poll_receipts DROP COLUMN line_scope;
