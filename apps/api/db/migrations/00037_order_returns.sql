-- +goose Up
ALTER TABLE inventory_commands DROP CONSTRAINT inventory_commands_operation_check;
ALTER TABLE inventory_commands ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN (
        'reserve','sell','release','cancel','expire','adjust','adjust_bulk','order','order_cancel','product_status',
        'variant_update','receipt_create','receipt_receive','receipt_cancel','product_create','product_import',
        'variant_create','order_payment','order_bulk','order_return_create','order_return_receive','order_return_inspect','order_return_cancel','order_return_reject'
    ));

CREATE TABLE order_returns (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id uuid NOT NULL REFERENCES orders(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    status text NOT NULL DEFAULT 'requested' CHECK (status IN ('requested','received','completed','rejected','cancelled')),
    reason text NOT NULL CHECK (length(btrim(reason)) BETWEEN 1 AND 500),
    created_by uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    received_by uuid REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    inspected_by uuid REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    received_at timestamptz,
    inspected_at timestamptz,
    CONSTRAINT order_returns_received_actor_pair CHECK ((received_at IS NULL) = (received_by IS NULL)),
    CONSTRAINT order_returns_received_fields_match CHECK ((status IN ('received','completed','rejected')) = (received_at IS NOT NULL)),
    CONSTRAINT order_returns_inspected_actor_pair CHECK ((inspected_at IS NULL) = (inspected_by IS NULL)),
    CONSTRAINT order_returns_inspected_fields_match CHECK ((status = 'completed') = (inspected_at IS NOT NULL))
);
CREATE INDEX order_returns_order_recent ON order_returns(order_id,created_at DESC,id DESC);

CREATE TABLE order_return_items (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    return_id uuid NOT NULL REFERENCES order_returns(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    order_item_id uuid NOT NULL REFERENCES order_items(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    requested_quantity integer NOT NULL CHECK (requested_quantity > 0),
    sellable_quantity integer NOT NULL DEFAULT 0 CHECK (sellable_quantity >= 0 AND sellable_quantity <= requested_quantity),
    condition_note text NOT NULL DEFAULT '' CHECK (length(condition_note) <= 500),
    UNIQUE(return_id,order_item_id)
);
CREATE INDEX order_return_items_order_item ON order_return_items(order_item_id,return_id);

CREATE TABLE order_return_status_history (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    return_id uuid NOT NULL REFERENCES order_returns(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    from_status text,
    to_status text NOT NULL CHECK (to_status IN ('requested','received','completed','rejected','cancelled')),
    actor_user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    reason text,
    changed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK ((from_status IS NULL) = (to_status='requested'))
);
CREATE INDEX order_return_history_recent ON order_return_status_history(return_id,changed_at DESC,id DESC);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM order_returns) OR EXISTS (SELECT 1 FROM inventory_commands WHERE operation IN ('order_return_create','order_return_receive','order_return_inspect','order_return_cancel','order_return_reject')) THEN
        RAISE EXCEPTION 'Cannot drop order return history or replay records';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE order_return_status_history;
DROP TABLE order_return_items;
DROP TABLE order_returns;
ALTER TABLE inventory_commands DROP CONSTRAINT inventory_commands_operation_check;
ALTER TABLE inventory_commands ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN (
        'reserve','sell','release','cancel','expire','adjust','adjust_bulk','order','order_cancel','product_status',
        'variant_update','receipt_create','receipt_receive','receipt_cancel','product_create','product_import',
        'variant_create','order_payment','order_bulk'
    ));
