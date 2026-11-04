-- +goose Up
-- Record how many units physically arrived and platform refund evidence separately.
ALTER TABLE order_return_items
    ADD COLUMN received_quantity integer NOT NULL DEFAULT 0 CHECK (received_quantity >= 0 AND received_quantity <= requested_quantity);

UPDATE order_return_items ri
SET received_quantity = ri.requested_quantity
FROM order_returns r
WHERE r.id = ri.return_id AND r.status IN ('received', 'completed', 'rejected');

CREATE TABLE order_refund_observations (
    id bigserial PRIMARY KEY,
    order_id uuid NOT NULL REFERENCES orders(id) ON DELETE RESTRICT,
    external_refund_id varchar(128) NOT NULL,
    status varchar(32) NOT NULL,
    amount numeric(20,4) CHECK (amount IS NULL OR amount >= 0),
    currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    source varchar(16) NOT NULL CHECK (source IN ('webhook', 'polling', 'simulator')),
    observed_at timestamptz NOT NULL,
    evidence_fingerprint char(64) NOT NULL CHECK (evidence_fingerprint ~ '^[0-9a-f]{64}$'),
    UNIQUE(order_id, external_refund_id, evidence_fingerprint)
);
CREATE INDEX order_refund_observations_order_recent ON order_refund_observations(order_id, observed_at DESC, id DESC);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM order_refund_observations) THEN
        RAISE EXCEPTION 'Cannot remove marketplace refund evidence';
    END IF;
END $$;
-- +goose StatementEnd
DROP INDEX order_refund_observations_order_recent;
DROP TABLE order_refund_observations;
ALTER TABLE order_return_items DROP COLUMN received_quantity;
