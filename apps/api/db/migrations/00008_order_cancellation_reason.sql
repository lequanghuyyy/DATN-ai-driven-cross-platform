-- +goose Up
-- Make a cancellation explainable after the fact.
--
-- TransitionRequest.Reason has been required for every cancellation since the endpoint
-- shipped, and its doc comment claims the reason "rides in the idempotency fingerprint and in
-- inventory_commands alongside the order". Only the first half was true. The fingerprint is a
-- SHA-256 digest, so it proves a replay carried the SAME reason and nothing more — the text
-- itself was never stored anywhere. "Why was this order cancelled?" had no answer in the
-- database.
--
-- Two tables rather than one. orders.cancelled_reason is the CURRENT reason on the order, which
-- is what someone reading the order screen needs. order_status_history is the append-only
-- record of every move, so a cancellation stays answerable after the order has moved on.
-- Either alone would be wrong: history alone cannot answer the question the order screen asks,
-- and a column alone is overwritten by the next transition.
ALTER TABLE orders ADD COLUMN cancelled_reason text;

-- Backfill BEFORE the constraint, not after. A CHECK is validated against existing rows the
-- moment it is added, so adding it first would fail the whole upgrade on any database that has
-- ever cancelled an order — precisely the databases this migration exists to serve. The text is
-- genuinely unrecoverable for these rows, so it is recorded as unknown rather than invented.
UPDATE orders
   SET cancelled_reason = 'unknown (cancelled before 00008 recorded reasons)'
 WHERE status = 'cancelled'
   AND cancelled_reason IS NULL;

-- Both directions of the implication, not just one. A cancelled order with no reason is the
-- bug being fixed; a NON-cancelled order carrying a reason means a fulfilment step cleared the
-- status but left the text, which is the same class of silent data loss.
ALTER TABLE orders ADD CONSTRAINT orders_cancelled_reason_matches_status
    CHECK ((status = 'cancelled') = (cancelled_reason IS NOT NULL));

CREATE TABLE order_status_history (
    id bigserial PRIMARY KEY,
    order_id uuid NOT NULL REFERENCES orders(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    from_status text NOT NULL
        CHECK (from_status IN ('placed','confirmed','packed','shipped','delivered','cancelled')),
    to_status text NOT NULL
        CHECK (to_status IN ('placed','confirmed','packed','shipped','delivered','cancelled')),
    reason text,
    changed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT order_status_history_reason_matches_move
        CHECK ((to_status = 'cancelled') = (reason IS NOT NULL)),
    CONSTRAINT order_status_history_moved CHECK (from_status <> to_status)
);

-- Keyset for "what happened to this order, newest first", plus the reverse lookup "which
-- orders were cancelled, and why".
CREATE INDEX order_status_history_order ON order_status_history(order_id, changed_at DESC);
CREATE INDEX order_status_history_cancelled ON order_status_history(to_status, changed_at DESC)
    WHERE to_status = 'cancelled';

-- +goose Down
-- Refuse to drop history that cannot be reconstructed. These rows are the only record of why
-- an order was cancelled, and no other table holds that text.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM order_status_history) THEN
        RAISE EXCEPTION 'Cannot drop order cancellation history while rows exist; the reason text exists nowhere else';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE order_status_history;
ALTER TABLE orders DROP CONSTRAINT orders_cancelled_reason_matches_status;
ALTER TABLE orders DROP COLUMN cancelled_reason;