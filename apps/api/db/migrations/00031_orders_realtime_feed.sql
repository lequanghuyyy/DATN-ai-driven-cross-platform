-- +goose Up
-- The realtime change feed reads orders by (updated_at, id) after its last cursor. Without
-- this index that query is a sequential scan and a sort on every tick, which turns an idle
-- shop into continuous database work. The index also gives the cursor a stable tie-breaker
-- for two orders updated in the same transaction clock tick.
CREATE INDEX orders_updated_realtime ON orders(updated_at, id);

-- +goose Down
DROP INDEX orders_updated_realtime;
