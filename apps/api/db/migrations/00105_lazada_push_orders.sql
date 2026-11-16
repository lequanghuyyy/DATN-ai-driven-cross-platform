-- +goose Up
CREATE TABLE lazada_push_orders (
    seller_id text NOT NULL,
    external_order_id text NOT NULL,
    revision bigint NOT NULL DEFAULT 1,
    next_attempt_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    lease_until timestamptz,
    PRIMARY KEY (seller_id, external_order_id)
);
CREATE INDEX lazada_push_orders_pending ON lazada_push_orders(next_attempt_at);

-- +goose Down
DROP TABLE lazada_push_orders;
