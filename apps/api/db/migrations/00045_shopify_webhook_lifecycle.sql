-- +goose Up
ALTER TABLE shopify_connections
    ADD COLUMN uninstalled_at timestamptz;

ALTER TABLE shopify_webhook_receipts
    DROP CONSTRAINT shopify_webhook_receipts_topic_check,
    ADD CONSTRAINT shopify_webhook_receipts_topic_check
        CHECK (topic IN ('orders/create','orders/cancelled','orders/updated','app/uninstalled'));

-- +goose Down
ALTER TABLE shopify_webhook_receipts
    DROP CONSTRAINT shopify_webhook_receipts_topic_check,
    ADD CONSTRAINT shopify_webhook_receipts_topic_check
        CHECK (topic IN ('orders/create','orders/cancelled'));

ALTER TABLE shopify_connections DROP COLUMN uninstalled_at;
