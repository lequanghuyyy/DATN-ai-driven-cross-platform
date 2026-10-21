-- +goose Up
-- A direct add-variant action has its own replay scope and append-only record.
ALTER TABLE inventory_commands DROP CONSTRAINT inventory_commands_operation_check;
ALTER TABLE inventory_commands ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN (
        'reserve','sell','release','cancel','expire','adjust','order','order_cancel','product_status',
        'variant_update','receipt_create','receipt_receive','receipt_cancel','product_create','product_import',
        'variant_create'
    ));

CREATE TABLE product_variant_create_audit (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id uuid NOT NULL REFERENCES products(id) ON DELETE RESTRICT,
    variant_id uuid NOT NULL UNIQUE REFERENCES product_variants(id) ON DELETE RESTRICT,
    request_key varchar(128) NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

COMMENT ON TABLE product_variant_create_audit IS
    'Append-only history of variants added to existing products. Written atomically with the new variant and its zero balance.';

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM inventory_commands WHERE operation = 'variant_create') THEN
        RAISE EXCEPTION 'Cannot downgrade while variant_create replay rows exist';
    END IF;
    IF EXISTS (SELECT 1 FROM product_variant_create_audit) THEN
        RAISE EXCEPTION 'Cannot downgrade while product variant create audit rows exist';
    END IF;
END $$;
-- +goose StatementEnd

DROP TABLE product_variant_create_audit;
ALTER TABLE inventory_commands DROP CONSTRAINT inventory_commands_operation_check;
ALTER TABLE inventory_commands ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN (
        'reserve','sell','release','cancel','expire','adjust','order','order_cancel','product_status',
        'variant_update','receipt_create','receipt_receive','receipt_cancel','product_create','product_import'
    ));
