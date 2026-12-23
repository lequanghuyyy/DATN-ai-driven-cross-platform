-- name: InsertOrder :one
INSERT INTO orders(reference, external_id, channel_code, status, payment_status,
                   fulfillment_status, customer_name, customer_phone, currency, shop_id, channel_id)
VALUES (sqlc.arg(reference)::text, sqlc.narg(external_id)::text, sqlc.arg(channel_code)::text,
        'placed', 'pending', 'pending', sqlc.narg(customer_name)::text,
        sqlc.narg(customer_phone)::text, sqlc.arg(currency)::text,
        sqlc.narg(shop_id)::text::uuid, sqlc.narg(channel_id)::text::uuid)
RETURNING id::text, reference, external_id, channel_code, status, payment_status,
    shop_id, channel_id,
    fulfillment_status, customer_name, customer_phone, currency, item_count,
    total_minor, placed_at, updated_at;

-- name: FinalizeOrder :one
-- item_count and total_minor come from the items actually written, not from the request.
-- A client-supplied total is never trusted.
--
-- item_count counts UNITS, not lines: sum(quantity), not count(*). The orders.smoke
-- assertion compares it against the cart the client sent, and a POS screen shows "3 items"
-- for three pairs of shoes however they were split across lines. Two lines for one SKU are
-- merged before they reach here, so the sum can never double-count a single unit.
WITH totals AS (
    SELECT COALESCE(sum(quantity), 0)::integer AS item_count,
           COALESCE(sum(line_total_minor), 0)::bigint AS total_minor
    FROM order_items WHERE order_id = sqlc.arg(order_id)::text::uuid
)
UPDATE orders o
SET item_count = totals.item_count, total_minor = totals.total_minor,
    updated_at = clock_timestamp()
FROM totals WHERE o.id = sqlc.arg(order_id)::text::uuid
RETURNING o.id::text, o.reference, o.external_id, o.channel_code, o.status, o.payment_status,
    o.shop_id, o.channel_id,
    o.fulfillment_status, o.customer_name, o.customer_phone, o.currency, o.item_count,
    o.total_minor, o.placed_at, o.updated_at, o.cancelled_reason;

-- name: InsertOrderItem :one

INSERT INTO order_items(order_id, variant_id, reservation_id, sku, name, quantity, unit_price_minor)
VALUES (sqlc.arg(order_id)::text::uuid,
        sqlc.arg(variant_id)::text::uuid,
        sqlc.arg(reservation_id)::text::uuid, sqlc.arg(sku)::text, sqlc.arg(name)::text,
        sqlc.arg(quantity)::integer, sqlc.arg(unit_price_minor)::bigint)
RETURNING id::text, order_id::text, variant_id::text, reservation_id::text, sku, name,
    quantity, unit_price_minor, line_total_minor;

-- name: GetOrder :one
SELECT o.id::text, o.reference, o.external_id, o.channel_code, o.status, o.payment_status,
       o.shop_id, o.channel_id,
       o.fulfillment_status, o.customer_name, o.customer_phone, o.currency, o.item_count,
       o.total_minor, o.placed_at, o.updated_at, o.cancelled_reason,
       COALESCE(
           (SELECT jsonb_agg(jsonb_build_object(
               'variant_id', i.variant_id, 'reservation_id', i.reservation_id, 'sku', i.sku,
               'name', i.name, 'quantity', i.quantity,
               'unit_price_minor', i.unit_price_minor, 'line_total_minor', i.line_total_minor)
            ORDER BY i.sku)
            FROM order_items i WHERE i.order_id = o.id), '[]'::jsonb
       ) AS items, origin.source::text AS data_origin, COALESCE(origin.batch_id,'')::text AS data_batch
FROM orders o JOIN order_data_origin origin ON origin.order_id=o.id
WHERE o.id = sqlc.arg(order_id)::text::uuid;

-- name: ListOrders :many
-- Keyset on the total order (placed_at, id). Rows sharing a placed_at are broken by id, so
-- the walk is total and stable even when a batch lands on the same timestamp.
SELECT o.id::text, o.reference, o.external_id, o.channel_code, o.status, o.payment_status,
       o.shop_id, o.channel_id,
       o.fulfillment_status, o.customer_name, o.customer_phone, o.currency, o.item_count,
       o.total_minor, o.placed_at, o.updated_at, o.cancelled_reason
FROM orders o
WHERE (o.placed_at, o.id) < (sqlc.arg(cursor_placed_at)::timestamptz, sqlc.arg(cursor_id)::text::uuid)
  AND (sqlc.narg(status_filter)::text IS NULL OR o.status = sqlc.narg(status_filter)::text)
  AND (sqlc.narg(channel_filter)::text IS NULL OR o.channel_code = sqlc.narg(channel_filter)::text)
ORDER BY o.placed_at DESC, o.id DESC
LIMIT sqlc.arg(page_limit)::integer;

-- name: GetOrderStatus :one
-- Just the current status. TransitionOrderStatus re-checks it in its own WHERE clause, so
-- this read is only for building a message the operator can act on; it is never the thing
-- the decision rests on.
SELECT status FROM orders WHERE id = sqlc.arg(order_id)::text::uuid;

-- name: GetOrderStatusForUpdate :one
-- Cancellation must serialize with an external fulfillment claim so an order cannot be
-- cancelled after a carrier shipment has started remotely.
SELECT status FROM orders WHERE id = sqlc.arg(order_id)::text::uuid FOR UPDATE;

-- name: HasUnresolvedEbayFulfillment :one
SELECT EXISTS (
    SELECT 1 FROM ebay_fulfillment_records
    WHERE core_order_id = sqlc.arg(order_id)::text::uuid
      AND state IN ('processing','blocked','conflict')
);

-- name: TransitionOrderStatus :one
-- The whole transition guard lives in the WHERE clause so the decision and the write are
-- ONE statement. A service that read the row, decided in Go, then wrote would leave a gap
-- where a second caller moves the status in between and the first writer's decision was
-- already stale.
--
-- The allowed moves are an explicit edge list, not "any status that is not terminal". Both
-- readings would eventually disagree, and the edge list is the one an operator can hold in
-- their head: fulfil in order, or cancel, and only before the goods leave.
--
-- fulfilment_status moves with status on purpose. It is a second column describing the same
-- physical progress; leaving it at 'pending' on a delivered order would report a shipped
-- parcel as not yet picked. Cancel sets it to 'returned' because the units come back.
-- payment_status is untouched: this API has no payment provider and must not imply it does.
-- updated_at is the transaction clock, never the request's.
--
-- cancelled_reason is set in the SAME UPDATE as the status, not by a second statement after
-- it. Two statements would leave a window where the order reads as cancelled with no reason —
-- and orders_cancelled_reason_matches_status rejects exactly that state, so the window would
-- either be caught by the constraint as a spurious error or need the constraint dropped, and
-- both outcomes are worse than one statement. A fulfilment step writes NULL here, which is
-- what makes the reason disappear with the cancellation rather than linger on a shipped order.
WITH allowed AS (
    SELECT sqlc.arg(from_status)::text AS from_status, sqlc.arg(to_status)::text AS to_status,
           sqlc.arg(to_fulfillment)::text AS to_fulfillment
)
UPDATE orders o
SET status = allowed.to_status, fulfillment_status = allowed.to_fulfillment,
    cancelled_reason = CASE WHEN allowed.to_status = 'cancelled'
                            THEN sqlc.narg(cancel_reason)::text
                            ELSE NULL END,
    updated_at = clock_timestamp()
FROM allowed
WHERE o.id = sqlc.arg(order_id)::text::uuid AND o.status = allowed.from_status
  AND (allowed.from_status, allowed.to_status) IN (
        ('placed','confirmed'), ('confirmed','packed'), ('packed','shipped'),
        ('shipped','delivered'), ('placed','cancelled'), ('confirmed','cancelled'),
        ('packed','cancelled')
      )
RETURNING o.id::text, o.reference, o.external_id, o.channel_code, o.status, o.payment_status,
    o.shop_id, o.channel_id,
    o.fulfillment_status, o.customer_name, o.customer_phone, o.currency, o.item_count,
    o.total_minor, o.placed_at, o.updated_at, o.cancelled_reason;

-- name: RecordOrderStatusChange :one
-- The append-only half of the audit trail: what the order looked like before this move, what
-- it looks like now, and — for a cancellation — why.
--
-- Written in the caller's transaction immediately after TransitionOrderStatus, so the history
-- and the status it describes commit together or neither does. A reason recorded outside the
-- transaction that changed the status could outlive a rollback and describe a move that never
-- happened.
INSERT INTO order_status_history (order_id, from_status, to_status, reason, actor_user_id)
VALUES (sqlc.arg(order_id)::text::uuid, sqlc.arg(from_status)::text,
        sqlc.arg(to_status)::text, sqlc.narg(reason)::text, sqlc.narg(actor_user_id)::text::uuid)
RETURNING id, order_id::text, from_status, to_status, reason, changed_at;

-- name: ListOrderStatusHistory :many
-- Keyset, never OFFSET: the history grows with every move, and a page that shifts under the
-- reader turns "what happened next" into a different question on each page.
SELECT id, order_id::text, from_status, to_status, reason, changed_at, actor_user_id
FROM order_status_history
WHERE order_id = sqlc.arg(order_id)::text::uuid
  AND (id, changed_at) < (sqlc.arg(cursor_id)::bigint, sqlc.arg(cursor_changed_at)::timestamptz)
ORDER BY changed_at DESC, id DESC
LIMIT sqlc.arg(page_limit)::integer;

-- name: ReturnCancelledOrderStock :many
-- Gives the units of a cancelled order back to physical stock, per variant.
--
-- No floor check, unlike AdjustOnHand: the quantity being returned is stock this order
-- already took out of on_hand, so adding it back cannot strand anybody's hold. The
-- safety_buffer column is untouched on purpose — a buffer is a policy setting, not
-- something a cancellation should quietly change.
--
-- UPDATE rather than INSERT ... ON CONFLICT, because an INSERT would have to invent the
-- other columns. A variant with no balance row is one this order should never have sold
-- from, and an UPSERT would quietly create it — invented stock for a variant nobody ever
-- stocked, which is what TestMissingBalanceIsNotFakeZeroStock exists to forbid. The row it
-- does not move instead surfaces as an inconsistent order in the caller.
--
-- Aggregate by variant rather than issuing one statement per item: two lines for the same
-- SKU must move the balance once, and a per-item loop would bump `version` twice for a
-- single decision. The sweeper aggregates for the same reason.
UPDATE inventory_balances b
SET on_hand = b.on_hand + s.returned, version = b.version + 1,
    updated_at = clock_timestamp()
FROM (
    SELECT variant_id, sum(quantity)::integer AS returned
    FROM order_items
    WHERE order_id = sqlc.arg(order_id)::text::uuid
    GROUP BY variant_id
) s
WHERE b.variant_id = s.variant_id
RETURNING b.variant_id::text AS variant_id, b.on_hand, b.reserved, b.safety_buffer, b.version;

-- name: ListOrderItemVariants :many
-- Which variants this order touched. Cancel compares this against the rows the stock
-- return actually moved: a cancel that released SOME of an order's variants has silently
-- half-restored it, and half-restored is worse than not restored at all, because the next
-- sale of that SKU double-counts the units.
--
-- Aggregation keeps this comparable with ReturnCancelledOrderStock, which also returns one
-- row per variant rather than one per item.
SELECT variant_id::text AS variant_id, sum(quantity)::integer AS quantity
FROM order_items
WHERE order_id = sqlc.arg(order_id)::text::uuid
GROUP BY variant_id;
