-- +goose Up
-- Catalogue edits continue to enqueue updates only after a Shopify product has been
-- created through the explicit draft flow. In particular, uploading the first image
-- must not create a remote product.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION shopify_enqueue_product_sync_job() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND NEW.shopify_sync_version IS NOT DISTINCT FROM OLD.shopify_sync_version THEN
        RETURN NEW;
    END IF;

    INSERT INTO shopify_product_sync_jobs(channel_id, product_id, product_version)
    SELECT c.id, NEW.id, NEW.shopify_sync_version
    FROM shopify_connections s
    JOIN channels c ON c.id = s.channel_id
    JOIN channel_product_publications pub ON pub.channel_id = c.id AND pub.product_id = NEW.id
    WHERE s.partner_development = true
      AND c.code = 'shopify'
      AND c.environment = 'sandbox'
      AND c.status = 'connected'
      AND pub.remote_product_id IS NOT NULL
    ON CONFLICT(channel_id, product_id, product_version) DO NOTHING;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- Retire jobs created by the old trigger before any explicit draft request. They have
-- no verified remote identity and must never be claimed after this migration.
UPDATE shopify_product_sync_jobs j
SET state='superseded',safe_error_code='DRAFT_CONFIRMATION_REQUIRED',
    lease_until=NULL,finished_at=clock_timestamp(),updated_at=clock_timestamp()
WHERE j.state IN ('pending','retrying')
  AND NOT EXISTS (
      SELECT 1 FROM channel_product_publications pub
      WHERE pub.channel_id=j.channel_id AND pub.product_id=j.product_id
        AND pub.remote_product_id IS NOT NULL
  )
  AND NOT EXISTS (
      SELECT 1 FROM channel_publication_requests req
      WHERE req.shopify_product_sync_job_id=j.id AND req.operation='draft'
  );

-- +goose Down
-- Preserve the explicit first-draft safety rule when rolling back this migration.
SELECT 1;
