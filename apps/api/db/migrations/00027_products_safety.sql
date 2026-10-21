-- +goose Up
-- Refuse duplicate business identities rather than choosing a winner during migration.
-- +goose StatementBegin
DO $$
DECLARE duplicate_sku text;
BEGIN
    SELECT master_sku INTO duplicate_sku
    FROM products
    WHERE master_sku IS NOT NULL
    GROUP BY master_sku
    HAVING count(*) > 1
    LIMIT 1;
    IF duplicate_sku IS NOT NULL THEN
        RAISE EXCEPTION 'Cannot enforce unique products.master_sku: duplicate value %', duplicate_sku;
    END IF;
END $$;
-- +goose StatementEnd

CREATE UNIQUE INDEX products_master_sku_unique
    ON products(master_sku) WHERE master_sku IS NOT NULL;

-- status is the source of truth. This repairs only catalogue visibility; stock is untouched.
UPDATE products
SET is_active = status IN ('active', 'out_of_stock')
WHERE is_active IS DISTINCT FROM (status IN ('active', 'out_of_stock'));

ALTER TABLE products
    ADD CONSTRAINT products_status_active_consistent
    CHECK (is_active = (status IN ('active', 'out_of_stock'))),
    ADD CONSTRAINT products_currency_vnd_check
    CHECK (currency = 'VND');

ALTER TABLE variant_update_audit
    ADD CONSTRAINT variant_update_audit_reason_length CHECK (length(reason) <= 500);

CREATE TABLE product_create_audit (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id uuid NOT NULL UNIQUE REFERENCES products(id) ON DELETE RESTRICT,
    request_key varchar(128) NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

ALTER TABLE inventory_commands
    DROP CONSTRAINT inventory_commands_operation_check;
ALTER TABLE inventory_commands
    ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN (
        'reserve','sell','release','cancel','expire','adjust','order','order_cancel','product_status',
        'variant_update','receipt_create','receipt_receive','receipt_cancel','product_create','product_import'
    ));

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM inventory_commands WHERE operation IN ('product_create','product_import')) THEN
        RAISE EXCEPTION 'Cannot downgrade while product create/import replay rows exist';
    END IF;
    IF EXISTS (SELECT 1 FROM product_create_audit) THEN
        RAISE EXCEPTION 'Cannot downgrade while product create audit rows exist';
    END IF;
END $$;
-- +goose StatementEnd

ALTER TABLE inventory_commands
    DROP CONSTRAINT inventory_commands_operation_check;
ALTER TABLE inventory_commands
    ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN (
        'reserve','sell','release','cancel','expire','adjust','order','order_cancel','product_status',
        'variant_update','receipt_create','receipt_receive','receipt_cancel'
    ));

DROP TABLE product_create_audit;
ALTER TABLE variant_update_audit DROP CONSTRAINT variant_update_audit_reason_length;
ALTER TABLE products DROP CONSTRAINT products_currency_vnd_check;
ALTER TABLE products DROP CONSTRAINT products_status_active_consistent;
DROP INDEX products_master_sku_unique;
