-- +goose Up
ALTER TABLE orders
    ADD COLUMN subtotal_minor bigint NOT NULL DEFAULT 0 CHECK (subtotal_minor >= 0),
    ADD COLUMN discount_minor bigint NOT NULL DEFAULT 0 CHECK (discount_minor >= 0);
UPDATE orders SET subtotal_minor=total_minor;
ALTER TABLE orders
    ADD CONSTRAINT orders_discount_within_subtotal CHECK (discount_minor <= subtotal_minor);

CREATE TABLE order_discount_audit (
    id bigserial PRIMARY KEY,
    order_id uuid NOT NULL REFERENCES orders(id) ON DELETE RESTRICT,
    actor_user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    amount_minor bigint NOT NULL CHECK (amount_minor > 0),
    currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    reason varchar(500) NOT NULL CHECK (length(btrim(reason)) BETWEEN 1 AND 500),
    request_key varchar(128) NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE(order_id)
);

CREATE TABLE pos_payment_details (
    order_id uuid PRIMARY KEY REFERENCES orders(id) ON DELETE RESTRICT,
    method varchar(24) NOT NULL CHECK (method IN ('cash','bank_transfer','cod')),
    currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    amount_due_minor bigint NOT NULL CHECK (amount_due_minor >= 0),
    cash_received_minor bigint CHECK (cash_received_minor IS NULL OR cash_received_minor >= amount_due_minor),
    change_minor bigint CHECK (change_minor IS NULL OR change_minor >= 0),
    actor_user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK ((method='cash' AND cash_received_minor IS NOT NULL AND change_minor=cash_received_minor-amount_due_minor)
        OR (method<>'cash' AND cash_received_minor IS NULL AND change_minor IS NULL))
);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM order_discount_audit) OR EXISTS (SELECT 1 FROM pos_payment_details)
       OR EXISTS (SELECT 1 FROM orders WHERE discount_minor<>0 OR subtotal_minor<>total_minor) THEN
        RAISE EXCEPTION 'Cannot remove POS discount or payment audit history';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE pos_payment_details;
DROP TABLE order_discount_audit;
ALTER TABLE orders DROP CONSTRAINT orders_discount_within_subtotal,
    DROP COLUMN discount_minor, DROP COLUMN subtotal_minor;
