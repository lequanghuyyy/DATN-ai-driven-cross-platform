-- Publication state and allocation readiness are separate facts for each connector.
-- +goose Up
ALTER TABLE ebay_product_publications
    ADD COLUMN inventory_sync_state varchar(24) NOT NULL DEFAULT 'not_synced'
        CHECK (inventory_sync_state IN ('not_synced','sync_pending','syncing','sync_failed','conflict','verification_pending','verified','blocked'));

ALTER TABLE woocommerce_product_publications
    ADD COLUMN inventory_sync_state varchar(24) NOT NULL DEFAULT 'not_synced'
        CHECK (inventory_sync_state IN ('not_synced','sync_pending','syncing','sync_failed','conflict','verification_pending','verified','blocked'));

-- Existing published products are only marked ready when their current channel
-- observations already match the latest Core and allocation snapshots.
UPDATE ebay_product_publications SET inventory_sync_state='sync_pending' WHERE publication_state='published';
UPDATE ebay_product_publications pub SET inventory_sync_state='verified'
WHERE pub.publication_state='published'
  AND NOT EXISTS (SELECT 1 FROM product_variants v WHERE v.product_id=pub.product_id AND v.is_active
      AND NOT EXISTS (SELECT 1 FROM channel_listings l WHERE l.channel_id=pub.channel_id AND l.variant_id=v.id AND l.listed))
  AND NOT EXISTS (SELECT 1 FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id
      LEFT JOIN inventory_balances b ON b.variant_id=l.variant_id
      LEFT JOIN variant_allocation_state s ON s.variant_id=l.variant_id
      WHERE l.channel_id=pub.channel_id AND v.product_id=pub.product_id AND l.listed AND (
          l.allocation_state<>'participating' OR b.variant_id IS NULL OR s.variant_id IS NULL OR
          l.target_quantity IS NULL OR l.target_version IS DISTINCT FROM b.version OR
          l.target_allocation_revision IS DISTINCT FROM s.current_revision OR s.core_version IS DISTINCT FROM b.version OR
          l.pushed_quantity IS DISTINCT FROM l.target_quantity OR l.reported_quantity IS DISTINCT FROM l.target_quantity OR
          l.pushed_version IS DISTINCT FROM b.version OR l.pushed_allocation_revision IS DISTINCT FROM s.current_revision OR
          l.reported_at IS NULL));

UPDATE woocommerce_product_publications SET inventory_sync_state='sync_pending' WHERE publication_state='published';
UPDATE woocommerce_product_publications pub SET inventory_sync_state='verified'
WHERE pub.publication_state='published' AND pub.inventory_activation_state='active'
  AND NOT EXISTS (SELECT 1 FROM product_variants v WHERE v.product_id=pub.product_id AND v.is_active
      AND NOT EXISTS (SELECT 1 FROM channel_listings l WHERE l.channel_id=pub.channel_id AND l.variant_id=v.id AND l.listed))
  AND NOT EXISTS (SELECT 1 FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id
      LEFT JOIN inventory_balances b ON b.variant_id=l.variant_id
      LEFT JOIN variant_allocation_state s ON s.variant_id=l.variant_id
      WHERE l.channel_id=pub.channel_id AND v.product_id=pub.product_id AND l.listed AND (
          l.allocation_state<>'participating' OR b.variant_id IS NULL OR s.variant_id IS NULL OR
          l.target_quantity IS NULL OR l.target_version IS DISTINCT FROM b.version OR
          l.target_allocation_revision IS DISTINCT FROM s.current_revision OR s.core_version IS DISTINCT FROM b.version OR
          l.pushed_quantity IS DISTINCT FROM l.target_quantity OR l.reported_quantity IS DISTINCT FROM l.target_quantity OR
          l.pushed_version IS DISTINCT FROM b.version OR l.pushed_allocation_revision IS DISTINCT FROM s.current_revision OR
          l.reported_at IS NULL));

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM ebay_product_publications WHERE inventory_sync_state <> 'not_synced') OR
       EXISTS (SELECT 1 FROM woocommerce_product_publications WHERE inventory_sync_state <> 'not_synced') THEN
        RAISE EXCEPTION 'Cannot downgrade after publication allocation state has been recorded';
    END IF;
END $$;
-- +goose StatementEnd

ALTER TABLE woocommerce_product_publications DROP COLUMN inventory_sync_state;
ALTER TABLE ebay_product_publications DROP COLUMN inventory_sync_state;
