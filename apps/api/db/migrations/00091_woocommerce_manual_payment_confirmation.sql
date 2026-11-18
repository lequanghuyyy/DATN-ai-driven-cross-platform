-- Audited, idempotent WooCommerce bank-transfer confirmations recorded in OctoFlow.
-- +goose Up
ALTER TABLE order_payment_observations ADD COLUMN note varchar(500) NOT NULL DEFAULT '';

CREATE TABLE woocommerce_order_payment_confirmations (
    order_id uuid PRIMARY KEY REFERENCES orders(id) ON DELETE RESTRICT,
    request_key varchar(128) NOT NULL UNIQUE CHECK (request_key ~ '^[A-Za-z0-9._:-]{1,128}$'),
    request_fingerprint char(64) NOT NULL CHECK (request_fingerprint ~ '^[0-9a-f]{64}$'),
    transaction_reference varchar(128) NOT NULL CHECK (length(transaction_reference) BETWEEN 1 AND 128),
    note varchar(500) NOT NULL DEFAULT '',
    actor_user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    confirmed_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM woocommerce_order_payment_confirmations) THEN
        RAISE EXCEPTION 'Cannot remove WooCommerce bank payment confirmation history';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE woocommerce_order_payment_confirmations;
ALTER TABLE order_payment_observations DROP COLUMN note;
