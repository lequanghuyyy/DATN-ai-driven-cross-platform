-- +goose Up
-- A successful automatic product sync has the same independent Shopify readback as
-- a catalog request. Recover its publication summary for the current Core revision.
WITH latest AS (
    SELECT DISTINCT ON (j.channel_id,j.product_id)
        j.channel_id,j.product_id,j.product_version,j.state,j.remote_product_id
    FROM shopify_product_sync_jobs j
    ORDER BY j.channel_id,j.product_id,j.product_version DESC,j.created_at DESC
)
INSERT INTO channel_product_publications(
    channel_id,product_id,publication_state,mapping_state,catalog_sync_state,
    inventory_sync_state,product_version,remote_product_id,last_error_code)
SELECT j.channel_id,j.product_id,'draft',
    CASE WHEN EXISTS (SELECT 1 FROM product_variants v WHERE v.product_id=j.product_id)
        AND NOT EXISTS (
            SELECT 1 FROM product_variants v
            LEFT JOIN channel_listings l ON l.channel_id=j.channel_id AND l.variant_id=v.id
            WHERE v.product_id=j.product_id AND (
                l.id IS NULL OR l.external_sku IS DISTINCT FROM v.sku
                OR l.external_product_id IS DISTINCT FROM j.remote_product_id
                OR l.external_variant_id IS NULL OR l.external_inventory_item_id IS NULL
                OR l.external_location_id IS NULL OR l.inventory_tracking_enabled IS DISTINCT FROM true
            )
        ) THEN 'mapped' ELSE 'verification_pending' END,
    'verified','not_synced',j.product_version,j.remote_product_id,NULL
FROM latest j JOIN products p ON p.id=j.product_id
WHERE j.state='succeeded' AND j.product_version=p.shopify_sync_version
    AND j.remote_product_id IS NOT NULL
ON CONFLICT(channel_id,product_id) DO UPDATE SET
    publication_state=CASE WHEN channel_product_publications.publication_state IN ('published','unpublished')
        THEN channel_product_publications.publication_state ELSE 'draft' END,
    mapping_state=EXCLUDED.mapping_state,
    catalog_sync_state='verified',
    product_version=EXCLUDED.product_version,
    remote_product_id=EXCLUDED.remote_product_id,
    last_error_code=NULL,
    updated_at=clock_timestamp()
WHERE channel_product_publications.product_version<=EXCLUDED.product_version
    AND (channel_product_publications.publication_state NOT IN ('published','unpublished')
        OR channel_product_publications.remote_product_id IS NULL
        OR channel_product_publications.remote_product_id=EXCLUDED.remote_product_id);

-- +goose Down
-- Historical remote verification cannot be safely undone.
SELECT 1;
