-- Keep optional marketplace-facing fields together while exposing a typed API contract.
-- Missing numeric measurements stay NULL; no unit or condition is inferred from old rows.
-- +goose Up
ALTER TABLE products
    ADD COLUMN catalog_metadata jsonb NOT NULL DEFAULT '{}'::jsonb
        CHECK (jsonb_typeof(catalog_metadata) = 'object');

CREATE TABLE product_catalog_audit (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id uuid NOT NULL REFERENCES products(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    request_key varchar(128) NOT NULL UNIQUE
        CHECK (request_key ~ '^[A-Za-z0-9._:-]{1,128}$'),
    product_version_before bigint NOT NULL CHECK (product_version_before > 0),
    product_version_after bigint NOT NULL CHECK (product_version_after > product_version_before),
    before_state jsonb NOT NULL CHECK (jsonb_typeof(before_state) = 'object'),
    after_state jsonb NOT NULL CHECK (jsonb_typeof(after_state) = 'object'),
    actor_user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    reason text NOT NULL DEFAULT '' CHECK (length(reason) <= 500),
    changed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK (before_state IS DISTINCT FROM after_state)
);

CREATE INDEX product_catalog_audit_history
    ON product_catalog_audit(product_id, changed_at DESC, id DESC);

ALTER TABLE inventory_commands DROP CONSTRAINT inventory_commands_operation_check;
ALTER TABLE inventory_commands ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN (
        'reserve','sell','release','cancel','expire','adjust','adjust_bulk','order','order_cancel','product_status',
        'variant_update','receipt_create','receipt_receive','receipt_cancel','product_create','product_import',
        'variant_create','order_payment','order_bulk','order_return_create','order_return_receive','order_return_inspect',
        'order_return_cancel','order_return_reject','product_catalog_update'
    ));

-- Product metadata is catalog state: changes advance the independent product revision and
-- enqueue the existing product-sync job without changing inventory_balances.version.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION shopify_bump_product_sync_version() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF ROW(NEW.name, NEW.category, NEW.brand, NEW.description, NEW.master_sku, NEW.currency,
           NEW.status, NEW.is_active, NEW.catalog_metadata)
       IS DISTINCT FROM
       ROW(OLD.name, OLD.category, OLD.brand, OLD.description, OLD.master_sku, OLD.currency,
           OLD.status, OLD.is_active, OLD.catalog_metadata) THEN
        NEW.shopify_sync_version := OLD.shopify_sync_version + 1;
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

DROP TRIGGER products_shopify_sync_version ON products;
CREATE TRIGGER products_shopify_sync_version
    BEFORE UPDATE OF name, category, brand, description, master_sku, currency, status, is_active, catalog_metadata ON products
    FOR EACH ROW EXECUTE FUNCTION shopify_bump_product_sync_version();

-- +goose Down
-- Preserve catalog snapshots and replay evidence instead of silently deleting it.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM product_catalog_audit) THEN
        RAISE EXCEPTION 'Cannot downgrade while product catalog audit rows exist';
    END IF;
    IF EXISTS (SELECT 1 FROM inventory_commands WHERE operation = 'product_catalog_update') THEN
        RAISE EXCEPTION 'Cannot downgrade while product catalog replay rows exist';
    END IF;
    IF EXISTS (SELECT 1 FROM products WHERE catalog_metadata <> '{}'::jsonb) THEN
        RAISE EXCEPTION 'Cannot downgrade while marketplace catalog metadata exists';
    END IF;
END $$;
-- +goose StatementEnd

DROP TRIGGER products_shopify_sync_version ON products;
-- Restore the exact product revision definition from migration 00046 before dropping its field.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION shopify_bump_product_sync_version() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF ROW(NEW.name, NEW.category, NEW.brand, NEW.description, NEW.master_sku, NEW.currency, NEW.status, NEW.is_active)
       IS DISTINCT FROM
       ROW(OLD.name, OLD.category, OLD.brand, OLD.description, OLD.master_sku, OLD.currency, OLD.status, OLD.is_active) THEN
        NEW.shopify_sync_version := OLD.shopify_sync_version + 1;
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER products_shopify_sync_version
    BEFORE UPDATE OF name, category, brand, description, master_sku, currency, status, is_active ON products
    FOR EACH ROW EXECUTE FUNCTION shopify_bump_product_sync_version();

ALTER TABLE inventory_commands DROP CONSTRAINT inventory_commands_operation_check;
ALTER TABLE inventory_commands ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN (
        'reserve','sell','release','cancel','expire','adjust','adjust_bulk','order','order_cancel','product_status',
        'variant_update','receipt_create','receipt_receive','receipt_cancel','product_create','product_import',
        'variant_create','order_payment','order_bulk','order_return_create','order_return_receive','order_return_inspect',
        'order_return_cancel','order_return_reject'
    ));

DROP INDEX product_catalog_audit_history;
DROP TABLE product_catalog_audit;
ALTER TABLE products DROP COLUMN catalog_metadata;
