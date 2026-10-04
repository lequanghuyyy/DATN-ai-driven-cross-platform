-- +goose Up
-- Listing columns for the catalog screen and for real POS pricing.
-- master_sku is NOT backfilled: deriving it from 'SHOE-001-BLK-41' would be exactly the
-- attribute-parsing-from-a-code that docs/specs/inventory-schema.md forbids. Pre-existing
-- dev rows legitimately read null. The demo seed supplies the value.
ALTER TABLE products ADD COLUMN brand text NOT NULL DEFAULT '';
ALTER TABLE products ADD COLUMN description text NOT NULL DEFAULT '';
ALTER TABLE products ADD COLUMN master_sku varchar(64)
    CHECK (master_sku IS NULL OR master_sku ~ '^[A-Z0-9][A-Z0-9._-]{0,63}$');
ALTER TABLE products ADD COLUMN currency char(3) NOT NULL DEFAULT 'VND'
    CHECK (currency ~ '^[A-Z]{3}$');
-- Four lifecycle states, matching the ProductStatus type the Seller App already ships.
ALTER TABLE products ADD COLUMN status text NOT NULL DEFAULT 'active'
    CHECK (status IN ('active','draft','archived','out_of_stock'));

ALTER TABLE product_variants ADD COLUMN price_minor bigint
    CHECK (price_minor IS NULL OR price_minor >= 0);
ALTER TABLE product_variants ADD COLUMN barcode varchar(14)
    CHECK (barcode IS NULL OR barcode ~ '^[0-9]{8,14}$');
ALTER TABLE product_variants ADD COLUMN color_description text NOT NULL DEFAULT '';

-- PostgreSQL UNIQUE treats NULLs as distinct, so unscanned variants keep a null barcode
-- instead of colliding on a shared sentinel.
CREATE UNIQUE INDEX product_variants_barcode_unique
    ON product_variants(barcode) WHERE barcode IS NOT NULL;

-- Keyset pagination support. No OFFSET anywhere: stable ordering is what makes cursors safe.
CREATE INDEX products_listing_order ON products(name, id);
CREATE INDEX product_variants_listing_order ON product_variants(sku, id);
CREATE INDEX product_variants_product_order ON product_variants(product_id, sku);

-- +goose Down
-- Refuse while order history still references these rows.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM information_schema.tables
               WHERE table_name = 'order_items' AND table_schema = current_schema()) THEN
        RAISE EXCEPTION 'Cannot drop catalog listing columns while order_items exists; downgrade order support first';
    END IF;
END $$;
-- +goose StatementEnd
DROP INDEX product_variants_product_order;
DROP INDEX product_variants_listing_order;
DROP INDEX products_listing_order;
DROP INDEX product_variants_barcode_unique;
ALTER TABLE product_variants DROP COLUMN color_description;
ALTER TABLE product_variants DROP COLUMN barcode;
ALTER TABLE product_variants DROP COLUMN price_minor;
ALTER TABLE products DROP COLUMN status;
ALTER TABLE products DROP COLUMN currency;
ALTER TABLE products DROP COLUMN master_sku;
ALTER TABLE products DROP COLUMN description;
ALTER TABLE products DROP COLUMN brand;