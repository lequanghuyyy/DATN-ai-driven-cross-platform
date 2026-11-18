-- +goose Up
ALTER TABLE inventory_commands DROP CONSTRAINT inventory_commands_operation_check;
ALTER TABLE inventory_commands ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN (
        'reserve','sell','release','cancel','expire','adjust','adjust_bulk','order','order_cancel','product_status',
        'variant_update','receipt_create','receipt_receive','receipt_cancel','product_create','product_import',
        'variant_create','order_payment','order_bulk'
    ));

ALTER TABLE order_status_history
    ADD COLUMN actor_user_id uuid REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT;
CREATE INDEX order_status_history_actor_recent
    ON order_status_history(actor_user_id, changed_at DESC) WHERE actor_user_id IS NOT NULL;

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
       EXISTS (SELECT 1 FROM inventory_commands WHERE operation IN ('order_payment','order_bulk')) OR
       EXISTS (SELECT 1 FROM order_status_history WHERE actor_user_id IS NOT NULL) THEN
        RAISE EXCEPTION 'Cannot remove payment, bulk-transition, or actor audit history';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE order_payment_confirmations;
DROP INDEX order_status_history_actor_recent;
ALTER TABLE order_status_history DROP COLUMN actor_user_id;
ALTER TABLE inventory_commands DROP CONSTRAINT inventory_commands_operation_check;
ALTER TABLE inventory_commands ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN (
        'reserve','sell','release','cancel','expire','adjust','adjust_bulk','order','order_cancel','product_status',
        'variant_update','receipt_create','receipt_receive','receipt_cancel','product_create','product_import',
        'variant_create'
    ));
