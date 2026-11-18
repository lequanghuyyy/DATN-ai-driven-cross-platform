-- Shopify product and variant IDs are verified independently from inventory tracking
-- and location readiness. Repair existing records that were left pending for stock reasons.
-- +goose Up
UPDATE channel_product_publications p
SET mapping_state='mapped',updated_at=clock_timestamp()
FROM channels c
WHERE c.id=p.channel_id AND c.code='shopify'
  AND p.mapping_state='verification_pending'
  AND p.remote_product_id IS NOT NULL
  AND EXISTS (SELECT 1 FROM product_variants v WHERE v.product_id=p.product_id)
  AND NOT EXISTS (
      SELECT 1 FROM product_variants v
      LEFT JOIN channel_listings l ON l.channel_id=p.channel_id AND l.variant_id=v.id
      WHERE v.product_id=p.product_id
        AND (l.id IS NULL OR l.external_sku IS DISTINCT FROM v.sku
          OR l.external_product_id IS DISTINCT FROM p.remote_product_id
          OR NULLIF(l.external_variant_id,'') IS NULL OR l.external_verified_at IS NULL)
  );

-- +goose Down
-- This correction is monotonic: verified product and variant IDs remain valid when
-- inventory tracking or Shopify location setup changes.
SELECT 1;
