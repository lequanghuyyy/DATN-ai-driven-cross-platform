-- The channel catalogue shows per-variant sales and fulfillment quantities. These lookups
-- start from a product variant and then join its orders; the existing unique index starts
-- from order_id and does not support that read path.
-- +goose Up
CREATE INDEX IF NOT EXISTS order_items_variant_order ON order_items (variant_id, order_id);

-- +goose Down
DROP INDEX order_items_variant_order;
