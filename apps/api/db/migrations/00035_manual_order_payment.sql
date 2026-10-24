-- +goose Up
ALTER TABLE inventory_commands DROP CONSTRAINT inventory_commands_operation_check;
ALTER TABLE inventory_commands ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN (
        'reserve','sell','release','cancel','expire','adjust','order','order_cancel','product_status',
        'variant_update','receipt_create','receipt_receive','receipt_cancel','product_create','product_import',
        'variant_create','order_payment'
    ));

CREATE TABLE order_payment_confirmations (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id uuid NOT NULL UNIQUE REFERENCES orders(id) ON DELETE RESTRICT,
    actor_user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    method text NOT NULL DEFAULT 'manual' CHECK (method = 'manual'),
    note text NOT NULL DEFAULT '' CHECK (length(note) <= 500),
    confirmed_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM order_payment_confirmations) OR
       EXISTS (SELECT 1 FROM inventory_commands WHERE operation = 'order_payment') THEN
        RAISE EXCEPTION 'Cannot remove manual payment audit or replay history';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE order_payment_confirmations;
ALTER TABLE inventory_commands DROP CONSTRAINT inventory_commands_operation_check;
ALTER TABLE inventory_commands ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN (
        'reserve','sell','release','cancel','expire','adjust','order','order_cancel','product_status',
        'variant_update','receipt_create','receipt_receive','receipt_cancel','product_create','product_import',
        'variant_create'
    ));
