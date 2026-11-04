-- +goose Up
-- Shopify blocks order webhook topics until the app is approved for protected
-- customer data. Keep that state separate from a missing OAuth scope so the
-- operator gets the correct next action.
ALTER TABLE shopify_connections
    DROP CONSTRAINT IF EXISTS shopify_connections_webhook_status_check;
ALTER TABLE shopify_connections
    ADD CONSTRAINT shopify_connections_webhook_status_check
    CHECK (webhook_status IN ('unconfigured','configured','scope_missing','pcd_required','error'));

-- +goose Down
UPDATE shopify_connections SET webhook_status='error' WHERE webhook_status='pcd_required';
ALTER TABLE shopify_connections
    DROP CONSTRAINT IF EXISTS shopify_connections_webhook_status_check;
ALTER TABLE shopify_connections
    ADD CONSTRAINT shopify_connections_webhook_status_check
    CHECK (webhook_status IN ('unconfigured','configured','scope_missing','error'));
