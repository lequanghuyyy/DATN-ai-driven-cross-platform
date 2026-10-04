-- name: InsertOrder :one
INSERT INTO orders(reference, external_id, channel_code, status, payment_status,
                   fulfillment_status, customer_name, customer_phone, currency)
VALUES (sqlc.arg(reference)::text, sqlc.narg(external_id)::text, sqlc.arg(channel_code)::text,
        'placed', 'pending', 'pending', sqlc.narg(customer_name)::text,
        sqlc.narg(customer_phone)::text, sqlc.arg(currency)::text)
RETURNING id::text, reference, external_id, channel_code, status, payment_status,
    fulfillment_status, customer_name, customer_phone, currency, item_count,
    total_minor, placed_at, updated_at;

-- name: FinalizeOrder :one
-- item_count and total_minor come from the items actually written, not from the request.
-- A client-supplied total is never trusted.
WITH totals AS (
    SELECT count(*)::integer AS item_count, COALESCE(sum(line_total_minor), 0)::bigint AS total_minor
    FROM order_items WHERE order_id = sqlc.arg(order_id)::text::uuid
)
UPDATE orders o
SET item_count = totals.item_count, total_minor = totals.total_minor,
    updated_at = clock_timestamp()
FROM totals WHERE o.id = sqlc.arg(order_id)::text::uuid
RETURNING o.id::text, o.reference, o.external_id, o.channel_code, o.status, o.payment_status,
    o.fulfillment_status, o.customer_name, o.customer_phone, o.currency, o.item_count,
    o.total_minor, o.placed_at, o.updated_at;

-- name: InsertOrderItem :one
INSERT INTO order_items(order_id, variant_id, reservation_id, sku, name, quantity, unit_price_minor)
VALUES (sqlc.arg(order_id)::text::uuid, sqlc.arg(variant_id)::text::uuid,
        sqlc.arg(reservation_id)::text::uuid, sqlc.arg(sku)::text, sqlc.arg(name)::text,
        sqlc.arg(quantity)::integer, sqlc.arg(unit_price_minor)::bigint)
RETURNING id::text, order_id::text, variant_id::text, reservation_id::text, sku, name,
    quantity, unit_price_minor, line_total_minor;

-- name: GetOrder :one
SELECT o.id::text, o.reference, o.external_id, o.channel_code, o.status, o.payment_status,
       o.fulfillment_status, o.customer_name, o.customer_phone, o.currency, o.item_count,
       o.total_minor, o.placed_at, o.updated_at,
       COALESCE(
           (SELECT jsonb_agg(jsonb_build_object(
               'variant_id', i.variant_id, 'reservation_id', i.reservation_id, 'sku', i.sku,
               'name', i.name, 'quantity', i.quantity,
               'unit_price_minor', i.unit_price_minor, 'line_total_minor', i.line_total_minor)
            ORDER BY i.id)
            FROM order_items i WHERE i.order_id = o.id), '[]'::jsonb
       ) AS items
FROM orders o
WHERE o.id = sqlc.arg(order_id)::text::uuid;

-- name: ListOrders :many
-- Keyset on the total order (placed_at, id). Rows sharing a placed_at are broken by id, so
-- the walk is total and stable even when a batch lands on the same timestamp.
SELECT o.id::text, o.reference, o.external_id, o.channel_code, o.status, o.payment_status,
       o.fulfillment_status, o.customer_name, o.customer_phone, o.currency, o.item_count,
       o.total_minor, o.placed_at, o.updated_at
FROM orders o
WHERE (o.placed_at, o.id) < (sqlc.arg(cursor_placed_at)::timestamptz, sqlc.arg(cursor_id)::text::uuid)
  AND (sqlc.narg(status_filter)::text IS NULL OR o.status = sqlc.narg(status_filter)::text)
  AND (sqlc.narg(channel_filter)::text IS NULL OR o.channel_code = sqlc.narg(channel_filter)::text)
ORDER BY o.placed_at DESC, o.id DESC
LIMIT sqlc.arg(page_limit)::integer;