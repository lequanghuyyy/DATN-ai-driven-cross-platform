-- +goose Up
-- order_items.id is gen_random_uuid(), so the read path's ORDER BY i.id sorted the lines of
-- one order by a RANDOM value. POST /api/v1/orders returned the cart in the order the cashier
-- entered it and GET /api/v1/orders/{id} could return the same order shuffled, which is the
-- contract the orders smoke test asserts and the only thing a receipt can rely on.
--
-- line_no is written explicitly from the merged cart order and is the only total order the
-- lines of one order have. Backfill uses the same per-order id ordering, so pre-existing rows
-- keep the order they have always been read in rather than being reshuffled into a new one:
-- for an order that read correctly by luck before, it stays correct; there is no version
-- whose old answer was reliably wrong and whose new answer is reliably right, because the old
-- answer was random and no client could have depended on it.
-- +goose StatementBegin
ALTER TABLE order_items ADD COLUMN line_no smallint;

WITH ranked AS (
    SELECT id, (row_number() OVER (PARTITION BY order_id ORDER BY id))::smallint AS position
    FROM order_items
)
UPDATE order_items i SET line_no = ranked.position FROM ranked WHERE ranked.id = i.id;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM order_items WHERE line_no IS NULL) THEN
        RAISE EXCEPTION 'Cannot order order_items: some rows have no position';
    END IF;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
ALTER TABLE order_items
    ALTER COLUMN line_no SET NOT NULL,
    ADD CONSTRAINT order_items_line_no_non_negative CHECK (line_no >= 0),
    ADD CONSTRAINT order_items_order_line_unique UNIQUE (order_id, line_no);

-- The listing index is on (order_id) alone; every read of one order's lines now also wants
-- line_no, and the order is at most 50 rows, so this replaces the access path it shares.
DROP INDEX order_items_order;
CREATE INDEX order_items_order ON order_items(order_id, line_no);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX order_items_order;
CREATE INDEX order_items_order ON order_items(order_id);
ALTER TABLE order_items DROP CONSTRAINT order_items_order_line_unique;
ALTER TABLE order_items DROP CONSTRAINT order_items_line_no_non_negative;
ALTER TABLE order_items DROP COLUMN line_no;
-- +goose StatementEnd
