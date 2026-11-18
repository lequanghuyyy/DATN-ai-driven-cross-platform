-- +goose Up
-- Keep a timestamp for mappings verified against a complete Shopify listing snapshot.
ALTER TABLE channel_listings
    ADD COLUMN external_verified_at timestamptz;

ALTER TABLE shopify_mapping_issues
    DROP CONSTRAINT shopify_mapping_issues_reason_check,
    ADD CONSTRAINT shopify_mapping_issues_reason_check CHECK (reason IN (
        'missing_sku','invalid_external_id','duplicate_shopify_sku','duplicate_shopify_variant_id',
        'core_sku_missing','core_sku_duplicate','inventory_item_missing','inventory_not_tracked',
        'location_missing','mapping_conflict','product_not_active','core_product_not_active',
        'stale_shopify_listing'
    ));

-- Product ID is evidence, not a relation key. Preserve malformed Shopify rows with an empty
-- product ID as reviewable issues instead of aborting the entire verified snapshot.
ALTER TABLE shopify_mapping_issues
    DROP CONSTRAINT shopify_mapping_issues_external_product_id_check,
    ADD CONSTRAINT shopify_mapping_issues_external_product_id_check CHECK (length(external_product_id) <= 255);

-- Shopify variant identity must be unique within its registered shop/channel even when an
-- existing Core SKU has since changed. Keep old conflicting rows visible and fail migration
-- rather than silently selecting one if historic data already violates this invariant.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM channel_listings
        WHERE external_variant_id IS NOT NULL
        GROUP BY channel_id, external_variant_id
        HAVING count(*) > 1
    ) THEN
        RAISE EXCEPTION 'Resolve duplicate Shopify external variant mappings before migration 00041';
    END IF;
END $$;
-- +goose StatementEnd

CREATE UNIQUE INDEX channel_listings_shopify_variant_unique
    ON channel_listings(channel_id, external_variant_id)
    WHERE external_variant_id IS NOT NULL;

-- A remote SKU is untrusted input and may exceed the historical API SKU column width. Store
-- the full value in the issue ledger so an invalid row can be reviewed without truncation.
ALTER TABLE shopify_mapping_issues ALTER COLUMN sku TYPE text;

CREATE INDEX shopify_mapping_issues_channel_seen
    ON shopify_mapping_issues(channel_id, last_seen_at DESC, external_variant_id);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM shopify_mapping_issues
        WHERE reason IN ('duplicate_shopify_variant_id','stale_shopify_listing')
    ) THEN
        RAISE EXCEPTION 'Resolve Shopify mapping issues before rolling back migration 00041';
    END IF;
    IF EXISTS (SELECT 1 FROM shopify_mapping_issues WHERE length(sku) > 128) THEN
        RAISE EXCEPTION 'Resolve Shopify issue SKUs longer than 128 characters before rolling back migration 00041';
    END IF;
    IF EXISTS (SELECT 1 FROM shopify_mapping_issues WHERE external_product_id = '') THEN
        RAISE EXCEPTION 'Resolve Shopify issues with empty product IDs before rolling back migration 00041';
    END IF;
END $$;
-- +goose StatementEnd

DROP INDEX shopify_mapping_issues_channel_seen;
DROP INDEX channel_listings_shopify_variant_unique;
ALTER TABLE shopify_mapping_issues ALTER COLUMN sku TYPE varchar(128);
ALTER TABLE shopify_mapping_issues
    DROP CONSTRAINT shopify_mapping_issues_reason_check,
    ADD CONSTRAINT shopify_mapping_issues_reason_check CHECK (reason IN (
        'missing_sku','invalid_external_id','duplicate_shopify_sku','core_sku_missing','core_sku_duplicate',
        'inventory_item_missing','inventory_not_tracked','location_missing','mapping_conflict','product_not_active',
        'core_product_not_active'
    ));
ALTER TABLE shopify_mapping_issues
    DROP CONSTRAINT shopify_mapping_issues_external_product_id_check,
    ADD CONSTRAINT shopify_mapping_issues_external_product_id_check CHECK (length(external_product_id) BETWEEN 1 AND 255);
ALTER TABLE channel_listings DROP COLUMN external_verified_at;
