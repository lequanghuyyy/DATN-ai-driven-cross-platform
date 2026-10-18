-- name: ReportOrderTotals :one
-- Headline numbers for a period. Written as one row so the report cannot show a unit count
-- that disagrees with the order count beside it: both come from the same aggregate over the
-- same WHERE, not from two round trips that raced.
--
-- The cancellation split is deliberate and visible. "Units sold" counts only orders whose
-- status is not cancelled, because a cancelled order released its holds and moved no goods.
-- Counting them and then subtracting would leave the reader dividing two different
-- populations, and a report that needs its own footnote to explain a number is a report
-- nobody trusts.
SELECT
    count(*)::bigint AS order_count,
    count(*) FILTER (WHERE o.status = 'cancelled')::bigint AS cancelled_orders,
    count(*) FILTER (WHERE o.payment_status = 'refunded')::bigint AS refunded_orders,
    COALESCE(sum(o.item_count), 0)::bigint AS units_gross,
    COALESCE(sum(o.item_count) FILTER (WHERE o.status <> 'cancelled'), 0)::bigint AS units_sold,
    COALESCE(sum(o.item_count) FILTER (WHERE o.status = 'cancelled'), 0)::bigint AS units_cancelled,
    COALESCE(sum(o.total_minor), 0)::bigint AS gross_minor,
    COALESCE(sum(o.total_minor) FILTER (WHERE o.status <> 'cancelled'), 0)::bigint AS net_minor
FROM orders o
WHERE o.placed_at >= sqlc.arg(from_at)::timestamptz
  AND o.placed_at < sqlc.arg(to_at)::timestamptz;

-- name: ReportSalesByDay :many
-- One bucket per day in the window, INCLUDING days with no sales. A velocity chart that drops
-- the empty days draws a straight line through the gap as if nothing happened, which reads as
-- growth.
--
-- The series steps by whole days from `from_at` rather than from date_trunc(from_at). That
-- looks redundant — from_at is already midnight UTC by construction — but date_trunc on a
-- timestamptz truncates in the SESSION timezone, so on a +08 connection it would cut the
-- series at 00:00 +08 and label every bucket with the previous day in UTC. Stepping from the
-- exact boundary makes the buckets independent of whatever timezone the connection happens to
-- carry, which is the only reason this query can be trusted to agree with its own labels.
WITH bounds AS (
    SELECT sqlc.arg(from_at)::timestamptz AS from_at, sqlc.arg(to_at)::timestamptz AS to_at
),
days AS (
    SELECT b.from_at + (n * interval '1 day') AS day
    FROM bounds b,
         generate_series(0::bigint, GREATEST(0::bigint,
             (EXTRACT(epoch FROM (b.to_at - b.from_at)) / 86400)::bigint - 1)) AS n
)
SELECT d.day::timestamptz AS bucket,
       count(o.id)::bigint AS order_count,
       COALESCE(sum(o.item_count) FILTER (WHERE o.status <> 'cancelled'), 0)::bigint AS units_sold,
       COALESCE(sum(o.total_minor) FILTER (WHERE o.status <> 'cancelled'), 0)::bigint AS net_minor
FROM days d
LEFT JOIN orders o
       ON o.placed_at >= d.day
      AND o.placed_at < d.day + interval '1 day'
GROUP BY d.day
ORDER BY d.day;

-- name: ReportTopSkus :many
-- Ranked by units moved, then money, then SKU for a stable tie-break: a report that reshuffles
-- equal rows between two reads looks like the catalogue changed when it did not.
-- category comes from products.category, a real column. No predicate here inspects the SKU
-- string, because "this SKU is footwear" is an inference the core has no business making.
SELECT oi.sku,
       max(oi.name)::text AS name,
       COALESCE(max(p.category), '')::text AS category,
       count(DISTINCT oi.order_id)::bigint AS order_count,
       sum(oi.quantity) FILTER (WHERE o.status <> 'cancelled')::bigint AS units_sold,
       sum(oi.line_total_minor) FILTER (WHERE o.status <> 'cancelled')::bigint AS net_minor
FROM order_items oi
JOIN orders o ON o.id = oi.order_id
LEFT JOIN product_variants v ON v.id = oi.variant_id
LEFT JOIN products p ON p.id = v.product_id
WHERE o.placed_at >= sqlc.arg(from_at)::timestamptz
  AND o.placed_at < sqlc.arg(to_at)::timestamptz
  AND (sqlc.narg(channel_filter)::text IS NULL OR o.channel_code = sqlc.narg(channel_filter)::text)
  AND (sqlc.narg(category_filter)::text IS NULL OR COALESCE(p.category, '') = sqlc.narg(category_filter)::text)
GROUP BY oi.sku
ORDER BY units_sold DESC, net_minor DESC, oi.sku
LIMIT sqlc.arg(row_limit)::int;

-- name: ReportChannelShares :many
-- channel_code is the value the order was actually written with, including 'pos'. Keeping it
-- means a shop that sells across two channels and its own till sees three rows, not two, and
-- the POS row cannot be quietly folded into "online".
SELECT o.channel_code,
       count(*)::bigint AS order_count,
       COALESCE(sum(o.item_count) FILTER (WHERE o.status <> 'cancelled'), 0)::bigint AS units_sold,
       COALESCE(sum(o.total_minor) FILTER (WHERE o.status <> 'cancelled'), 0)::bigint AS net_minor
FROM orders o
WHERE o.placed_at >= sqlc.arg(from_at)::timestamptz
  AND o.placed_at < sqlc.arg(to_at)::timestamptz
  AND (sqlc.narg(channel_filter)::text IS NULL OR o.channel_code = sqlc.narg(channel_filter)::text)
GROUP BY o.channel_code
ORDER BY net_minor DESC, o.channel_code;

-- name: ReportInventoryHealth :one
-- Read straight off inventory_balances, which is the same row the reservation budget checks.
-- A report computed from anywhere else could disagree with the system that refuses the sale.
SELECT
    count(*)::bigint AS variant_count,
    COALESCE(sum(b.on_hand), 0)::bigint AS on_hand,
    COALESCE(sum(b.reserved), 0)::bigint AS reserved,
    count(*) FILTER (WHERE b.on_hand = 0)::bigint AS out_of_stock,
    -- "Low" means the buffer the seller set is eating more than half of what is sellable:
    -- available_to_sell is below safety_buffer. It compares two stored numbers rather than a
    -- hardcoded threshold, so a shop that sets its buffer to 10 and one that sets it to 0 are
    -- each judged on their own terms.
    --
    -- A variant with stock on hand but available_to_sell of 0 is deliberately NOT excluded the
    -- way an empty variant is: it is stocked, it just cannot be sold past the buffer, and that
    -- is the row a buyer needs. The `on_hand > 0` guard is what keeps an empty SKU from being
    -- counted twice, once here and once in out_of_stock.
    count(*) FILTER (WHERE b.on_hand > 0
                        AND b.on_hand - b.reserved - b.safety_buffer < b.safety_buffer)::bigint AS low_stock,
    count(*) FILTER (WHERE b.reserved > 0)::bigint AS with_open_holds
FROM inventory_balances b
JOIN product_variants v ON v.id = b.variant_id
WHERE v.is_active
  AND (sqlc.narg(category_filter)::text IS NULL OR COALESCE(
        (SELECT p.category FROM products p WHERE p.id = v.product_id), '') = sqlc.narg(category_filter)::text);

-- name: ReportSyncHealth :one
-- Delivery evidence for the period. Drift is counted from channel_listings because that is
-- where the channel's own answer lives; it cannot be derived from sync_events.
SELECT
    count(*)::bigint AS event_count,
    count(*) FILTER (WHERE e.state = 'delivered')::bigint AS delivered,
    count(*) FILTER (WHERE e.state = 'pending')::bigint AS pending,
    count(*) FILTER (WHERE e.state = 'failed')::bigint AS failed,
    count(*) FILTER (WHERE e.state = 'dead')::bigint AS dead,
    count(*) FILTER (WHERE e.state = 'dead' AND e.occurred_at < sqlc.arg(from_at)::timestamptz)::bigint AS dead_before_period
FROM sync_events e
WHERE e.occurred_at >= sqlc.arg(from_at)::timestamptz
  AND e.occurred_at < sqlc.arg(to_at)::timestamptz;

-- name: ReportListingDrift :one
-- Drift is derived, not stored: a listing is drifted when what the channel last answered,
-- what we last pushed, and what the core holds now are not all the same number. Storing a
-- boolean would be a fourth copy of a fact that changes whenever any of the three moves.
--
-- The comparison is on the listing's own BASIS. An 'ats' row is judged on available-to-sell;
-- a 'legacy' row on gross on_hand, exactly as before this change. Comparing an old on_hand
-- number against the core's ATS would flag every historical row as drifted, which is the one
-- outcome a reconciliation must never produce.
--
-- A listed mapping the channel has never answered is counted as drifted, not ignored. Silence
-- and disagreement are different states, but an operator who has not heard from a channel has
-- the same problem either way, and the single `drifted` count is the one figure that should
-- include both.
SELECT
    count(*)::bigint AS listing_count,
    count(*) FILTER (
        WHERE l.listed AND (
            (l.quantity_basis = 'ats' AND (
                 l.reported_quantity IS NULL
                 OR l.reported_quantity IS DISTINCT FROM l.pushed_quantity
                 OR l.reported_quantity IS DISTINCT FROM (b.on_hand - b.reserved - b.safety_buffer)))
            OR
            (l.quantity_basis = 'legacy' AND (
                 l.reported_on_hand IS NULL
                 OR l.reported_on_hand IS DISTINCT FROM l.pushed_on_hand
                 OR l.reported_on_hand IS DISTINCT FROM b.on_hand))
        ))::bigint AS drifted,
    count(*) FILTER (WHERE l.listed AND (
        (l.quantity_basis = 'ats' AND l.reported_quantity IS NULL)
        OR (l.quantity_basis = 'legacy' AND l.reported_on_hand IS NULL)))::bigint AS awaiting_report,
    count(*) FILTER (WHERE NOT l.listed)::bigint AS unlisted,
    count(*) FILTER (WHERE l.listed AND l.pushed_version < b.version)::bigint AS behind_core,
    count(*) FILTER (WHERE l.listed AND l.quantity_basis = 'ats')::bigint AS ats_basis,
    count(*) FILTER (WHERE l.listed AND l.quantity_basis = 'legacy')::bigint AS legacy_basis
FROM channel_listings l
JOIN inventory_balances b ON b.variant_id = l.variant_id
-- No filter on the channel's own status here. A listing that drifted because the channel went
-- to 'error' is the most important row in this report, and excluding disconnected or failing
-- channels would remove precisely the listings a person has to chase.
JOIN channels c ON c.id = l.channel_id;

-- name: ReportDistinctChannels :many
-- Powers the channel filter with the values the database actually holds. Deriving options from
-- the rows under them keeps a channel from vanishing the moment it has no orders in range.
SELECT DISTINCT o.channel_code AS channel_code FROM orders o ORDER BY o.channel_code;

-- name: ReportDistinctCategories :many
SELECT DISTINCT p.category AS category
FROM products p
WHERE p.is_active AND p.category <> ''
ORDER BY p.category;