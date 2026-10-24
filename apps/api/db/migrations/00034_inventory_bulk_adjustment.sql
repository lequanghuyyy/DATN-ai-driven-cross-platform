-- +goose Up
ALTER TABLE inventory_commands DROP CONSTRAINT inventory_commands_operation_check;
ALTER TABLE inventory_commands ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN (
        'reserve','sell','release','cancel','expire','adjust','adjust_bulk','order','order_cancel','product_status',
        'variant_update','receipt_create','receipt_receive','receipt_cancel','product_create','product_import',
        'variant_create'
    ));

ALTER TABLE inventory_adjustments ADD COLUMN batch_id uuid;
CREATE INDEX inventory_adjustments_batch_id_idx ON inventory_adjustments(batch_id) WHERE batch_id IS NOT NULL;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM inventory_commands WHERE operation = 'adjust_bulk') THEN
        RAISE EXCEPTION 'Cannot downgrade while adjust_bulk replay rows exist';
    END IF;
    IF EXISTS (SELECT 1 FROM inventory_adjustments WHERE batch_id IS NOT NULL) THEN
        RAISE EXCEPTION 'Cannot downgrade while bulk adjustment audit rows exist';
    END IF;
END $$;
-- +goose StatementEnd

DROP INDEX inventory_adjustments_batch_id_idx;
ALTER TABLE inventory_adjustments DROP COLUMN batch_id;
ALTER TABLE inventory_commands DROP CONSTRAINT inventory_commands_operation_check;
ALTER TABLE inventory_commands ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN (
        'reserve','sell','release','cancel','expire','adjust','order','order_cancel','product_status',
        'variant_update','receipt_create','receipt_receive','receipt_cancel','product_create','product_import',
        'variant_create'
    ));
