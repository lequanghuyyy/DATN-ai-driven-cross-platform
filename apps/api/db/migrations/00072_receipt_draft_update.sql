-- Goods receiving draft update, preview, and audit.
-- +goose Up
ALTER TABLE receipts ADD COLUMN IF NOT EXISTS version bigint NOT NULL DEFAULT 1;

CREATE TABLE IF NOT EXISTS receipt_audit (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    receipt_id uuid NOT NULL REFERENCES receipts(id) ON DELETE CASCADE ON UPDATE RESTRICT,
    action text NOT NULL,
    actor_user_id uuid REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    actor_email text NOT NULL DEFAULT '',
    changes jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS receipt_audit_receipt ON receipt_audit(receipt_id, created_at DESC);

ALTER TABLE inventory_commands DROP CONSTRAINT IF EXISTS inventory_commands_operation_check;
ALTER TABLE inventory_commands ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN (
        'reserve','sell','release','cancel','expire','adjust','adjust_bulk','order','order_cancel','product_status',
        'variant_update','receipt_create','receipt_receive','receipt_cancel','product_create','product_import',
        'variant_create','order_payment','order_bulk','order_return_create','order_return_receive','order_return_inspect',
        'order_return_cancel','order_return_reject','product_catalog_update','product_media_update',
        'receipt_update'
    ));

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM receipt_audit) THEN
        RAISE EXCEPTION 'Cannot downgrade while receipt audit rows exist';
    END IF;
    IF EXISTS (SELECT 1 FROM inventory_commands WHERE operation = 'receipt_update') THEN
        RAISE EXCEPTION 'Cannot downgrade while receipt update commands exist';
    END IF;
END $$;
-- +goose StatementEnd

ALTER TABLE inventory_commands DROP CONSTRAINT IF EXISTS inventory_commands_operation_check;
ALTER TABLE inventory_commands ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN (
        'reserve','sell','release','cancel','expire','adjust','adjust_bulk','order','order_cancel','product_status',
        'variant_update','receipt_create','receipt_receive','receipt_cancel','product_create','product_import',
        'variant_create','order_payment','order_bulk','order_return_create','order_return_receive','order_return_inspect',
        'order_return_cancel','order_return_reject','product_catalog_update','product_media_update'
    ));

DROP INDEX IF EXISTS receipt_audit_receipt;
DROP TABLE IF EXISTS receipt_audit;
ALTER TABLE receipts DROP COLUMN IF EXISTS version;
