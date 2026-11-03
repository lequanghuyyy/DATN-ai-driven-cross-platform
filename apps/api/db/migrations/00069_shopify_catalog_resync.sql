-- +goose Up
-- Catalog refreshes are repeatable for the same Core revision.
DROP INDEX channel_publication_requests_operation_version_unique;
CREATE UNIQUE INDEX channel_publication_requests_operation_version_unique
    ON channel_publication_requests(channel_id, product_id, operation, product_version)
    WHERE operation NOT IN ('retry','catalog_sync') AND state <> 'preflight_failed';
ALTER TABLE channel_publication_requests DROP CONSTRAINT channel_publication_requests_confirmation_check;
ALTER TABLE channel_publication_requests ADD CONSTRAINT channel_publication_requests_confirmation_check CHECK (
    (operation IN ('publish','unpublish','inventory_activate','catalog_sync') AND confirmed_at IS NOT NULL)
    OR (operation NOT IN ('publish','unpublish','inventory_activate','catalog_sync') AND confirmed_at IS NULL)
);

-- +goose Down
ALTER TABLE channel_publication_requests DROP CONSTRAINT channel_publication_requests_confirmation_check;
ALTER TABLE channel_publication_requests ADD CONSTRAINT channel_publication_requests_confirmation_check CHECK (
    (operation IN ('publish','unpublish','inventory_activate') AND confirmed_at IS NOT NULL)
    OR (operation NOT IN ('publish','unpublish','inventory_activate') AND confirmed_at IS NULL)
);
DROP INDEX channel_publication_requests_operation_version_unique;
CREATE UNIQUE INDEX channel_publication_requests_operation_version_unique
    ON channel_publication_requests(channel_id, product_id, operation, product_version)
    WHERE operation <> 'retry' AND state <> 'preflight_failed';
