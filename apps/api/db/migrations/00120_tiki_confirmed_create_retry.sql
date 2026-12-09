-- +goose Up
-- Explicit manual retries link to a new audited request; never erase the original send fence.
ALTER TABLE tiki_publication_deliveries ADD COLUMN superseded_by_request_id uuid
    REFERENCES channel_publication_requests(id) ON DELETE RESTRICT;
ALTER TABLE channel_publication_requests DROP CONSTRAINT channel_publication_requests_confirmation_check;
ALTER TABLE channel_publication_requests ADD CONSTRAINT channel_publication_requests_confirmation_check CHECK (
    operation='retry'
    OR (operation IN ('publish','unpublish','inventory_activate','catalog_sync') AND confirmed_at IS NOT NULL)
    OR (operation NOT IN ('publish','unpublish','inventory_activate','catalog_sync','retry') AND confirmed_at IS NULL)
);
DROP INDEX tiki_one_create_per_product;
CREATE UNIQUE INDEX tiki_one_create_per_product ON tiki_publication_deliveries(channel_id,product_id)
    WHERE payload->>'operation'='draft' AND superseded_by_request_id IS NULL
      AND (sent_at IS NOT NULL OR state NOT IN ('failed','superseded'))
      AND NOT (state='failed' AND COALESCE(payload->>'create_outcome','')='rejected');

-- +goose Down
ALTER TABLE channel_publication_requests DROP CONSTRAINT channel_publication_requests_confirmation_check;
ALTER TABLE channel_publication_requests ADD CONSTRAINT channel_publication_requests_confirmation_check CHECK (
    (operation IN ('publish','unpublish','inventory_activate','catalog_sync') AND confirmed_at IS NOT NULL)
    OR (operation NOT IN ('publish','unpublish','inventory_activate','catalog_sync') AND confirmed_at IS NULL)
);
DROP INDEX tiki_one_create_per_product;
CREATE UNIQUE INDEX tiki_one_create_per_product ON tiki_publication_deliveries(channel_id,product_id)
    WHERE payload->>'operation'='draft'
      AND (sent_at IS NOT NULL OR state NOT IN ('failed','superseded'))
      AND NOT (state='failed' AND COALESCE(payload->>'create_outcome','')='rejected');
ALTER TABLE tiki_publication_deliveries DROP COLUMN superseded_by_request_id;
