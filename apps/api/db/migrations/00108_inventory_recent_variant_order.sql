-- +goose Up
-- GET /api/v1/inventory lists newest variants first so a product an operator has just
-- created is on the first page instead of behind every older SKU. The keyset cursor walks
-- (created_at DESC, id DESC), so this index is the one the query can actually use; without
-- it Postgres sorts the whole catalogue on every page.
CREATE INDEX product_variants_recent_order ON product_variants(created_at DESC, id DESC);

-- +goose Down
DROP INDEX product_variants_recent_order;
