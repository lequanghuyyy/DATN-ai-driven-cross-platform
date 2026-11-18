-- name: ReportOrderTotals :one
-- Headline numbers for a period. Written as one row so the report cannot show a unit count
-- that disagrees with the order count beside it: both come from the same aggregate over the
-- same WHERE, not from two round trips that raced.
--
-- The two money figures are ORDER VALUE, not revenue. gross_order_value_minor uses the
-- pre-discount subtotal for every order in scope; non_cancelled_order_value_minor uses the
-- payable total (after any authorized POS discount) and drops cancelled orders.
-- Neither is cash received, net revenue after a refund, or money that settled: this schema has
-- no payment ledger, so a figure that claimed to be "revenue" would be a number nobody could
-- reconcile. payment_status is deliberately NOT part of either sum — a pending order is still
-- an order, and treating 'pending' as unpaid would silently reclassify a real placement.
--
-- The cancellation split is deliberate and visible. "Units sold" counts only orders whose
-- status is not cancelled, because a cancelled order released its holds and moved no goods.
-- Counting them and then subtracting would leave the reader dividing two different
-- populations, and a report that needs its own footnote to explain a number is a report
-- nobody trusts.
--
-- channel_filter and category_filter apply HERE, to the headline, exactly as they apply to the
-- daily series, the SKU rows and the channel shares. A filter that narrowed the table but not
-- the KPI beside it would show a shop one number and its own total.
--
-- Category is an ITEM-level dimension: an order belongs to a category when any of its lines
-- does. EXISTS keeps the result one row per order, so order_count stays a count of ORDERS and
-- total_minor is summed once rather than once per matching line — the fan-out that would
-- double a two-category order's value is the bug this shape avoids.
WITH scoped AS (
    SELECT o.status, o.payment_status, o.item_count, o.subtotal_minor, o.total_minor
    FROM orders o
    WHERE o.placed_at >= sqlc.arg(from_at)::timestamptz
      AND o.placed_at < sqlc.arg(to_at)::timestamptz
      AND (sqlc.narg(channel_filter)::text IS NULL OR o.channel_code = sqlc.narg(channel_filter)::text)
      AND (sqlc.narg(category_filter)::text IS NULL OR EXISTS (
            SELECT 1
            FROM order_items oi
            JOIN product_variants v ON v.id = oi.variant_id
            LEFT JOIN products p ON p.id = v.product_id
            WHERE oi.order_id = o.id
              AND COALESCE(p.category, '') = sqlc.narg(category_filter)::text))
)
SELECT
    count(*)::bigint AS order_count,
    count(*) FILTER (WHERE status = 'cancelled')::bigint AS cancelled_orders,
    count(*) FILTER (WHERE payment_status = 'refunded')::bigint AS refunded_orders,
    COALESCE(sum(item_count), 0)::bigint AS units_gross,
    COALESCE(sum(item_count) FILTER (WHERE status <> 'cancelled'), 0)::bigint AS units_sold,
    COALESCE(sum(item_count) FILTER (WHERE status = 'cancelled'), 0)::bigint AS units_cancelled,
    COALESCE(sum(subtotal_minor), 0)::bigint AS gross_order_value_minor,
    COALESCE(sum(total_minor) FILTER (WHERE status <> 'cancelled'), 0)::bigint AS non_cancelled_order_value_minor
FROM scoped;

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
--
-- The same channel/category filters as the headline apply, through the same EXISTS shape, so
-- the buckets sum to the KPI rather than to a slightly larger set the KPI never saw.
WITH bounds AS (
    SELECT sqlc.arg(from_at)::timestamptz AS from_at, sqlc.arg(to_at)::timestamptz AS to_at
),
days AS (
    SELECT b.from_at + (n * interval '1 day') AS day
    FROM bounds b,
         generate_series(0::bigint, GREATEST(0::bigint,
             (EXTRACT(epoch FROM (b.to_at - b.from_at)) / 86400)::bigint - 1)) AS n
),
scoped AS (
    SELECT o.id, o.status, o.item_count, o.total_minor, o.placed_at
    FROM orders o
    WHERE o.placed_at >= sqlc.arg(from_at)::timestamptz
      AND o.placed_at < sqlc.arg(to_at)::timestamptz
      AND (sqlc.narg(channel_filter)::text IS NULL OR o.channel_code = sqlc.narg(channel_filter)::text)
      AND (sqlc.narg(category_filter)::text IS NULL OR EXISTS (
            SELECT 1
            FROM order_items oi
            JOIN product_variants v ON v.id = oi.variant_id
            LEFT JOIN products p ON p.id = v.product_id
            WHERE oi.order_id = o.id
              AND COALESCE(p.category, '') = sqlc.narg(category_filter)::text))
)
SELECT d.day::timestamptz AS bucket,
       count(s.id)::bigint AS order_count,
       COALESCE(sum(s.item_count) FILTER (WHERE s.status <> 'cancelled'), 0)::bigint AS units_sold,
       COALESCE(sum(s.total_minor) FILTER (WHERE s.status <> 'cancelled'), 0)::bigint AS non_cancelled_order_value_minor
FROM days d
LEFT JOIN scoped s
       ON s.placed_at >= d.day
      AND s.placed_at < d.day + interval '1 day'
GROUP BY d.day
ORDER BY d.day;

-- name: ReportTopSkus :many
-- Ranked by units moved, then money, then SKU for a stable tie-break: a report that reshuffles
-- equal rows between two reads looks like the catalogue changed when it did not.
-- category comes from products.category, a real column. No predicate here inspects the SKU
-- string, because "this SKU is footwear" is an inference the core has no business making.
--
-- The sums are COALESCE'd to zero. A SKU whose only orders in range were cancelled has no
-- non-cancelled quantity to sum, and SUM over an empty FILTER is NULL, not 0 — a NULL would
-- render as a blank or a dash and read as "unknown" when the truthful answer is "none sold".
SELECT oi.sku,
       max(oi.name)::text AS name,
       COALESCE(max(p.category), '')::text AS category,
       count(DISTINCT oi.order_id)::bigint AS order_count,
       COALESCE(sum(oi.quantity) FILTER (WHERE o.status <> 'cancelled'), 0)::bigint AS units_sold,
       COALESCE(sum(oi.line_total_minor) FILTER (WHERE o.status <> 'cancelled'), 0)::bigint AS non_cancelled_order_value_minor
FROM order_items oi
JOIN orders o ON o.id = oi.order_id
LEFT JOIN product_variants v ON v.id = oi.variant_id
LEFT JOIN products p ON p.id = v.product_id
WHERE o.placed_at >= sqlc.arg(from_at)::timestamptz
  AND o.placed_at < sqlc.arg(to_at)::timestamptz
  AND (sqlc.narg(channel_filter)::text IS NULL OR o.channel_code = sqlc.narg(channel_filter)::text)
  AND (sqlc.narg(category_filter)::text IS NULL OR COALESCE(p.category, '') = sqlc.narg(category_filter)::text)
GROUP BY oi.sku
ORDER BY units_sold DESC, non_cancelled_order_value_minor DESC, oi.sku
LIMIT sqlc.arg(row_limit)::int;

-- name: ReportChannelShares :many
-- channel_code is the value the order was actually written with, including 'pos'. Keeping it
-- means a shop that sells across two channels and its own till sees three rows, not two, and
-- the POS row cannot be quietly folded into "online".
--
-- The category filter applies here too, through the same item-level EXISTS as the headline, so
-- a category view's channel split adds up to the category's own totals.
SELECT o.channel_code,
       count(*)::bigint AS order_count,
       COALESCE(sum(o.item_count) FILTER (WHERE o.status <> 'cancelled'), 0)::bigint AS units_sold,
       COALESCE(sum(o.total_minor) FILTER (WHERE o.status <> 'cancelled'), 0)::bigint AS non_cancelled_order_value_minor
FROM orders o
WHERE o.placed_at >= sqlc.arg(from_at)::timestamptz
  AND o.placed_at < sqlc.arg(to_at)::timestamptz
  AND (sqlc.narg(channel_filter)::text IS NULL OR o.channel_code = sqlc.narg(channel_filter)::text)
  AND (sqlc.narg(category_filter)::text IS NULL OR EXISTS (
        SELECT 1
        FROM order_items oi
        JOIN product_variants v ON v.id = oi.variant_id
        LEFT JOIN products p ON p.id = v.product_id
        WHERE oi.order_id = o.id
          AND COALESCE(p.category, '') = sqlc.narg(category_filter)::text))
GROUP BY o.channel_code
ORDER BY non_cancelled_order_value_minor DESC, o.channel_code;

-- name: ReportInventoryHealth :one
-- Read straight off inventory_balances, which is the same row the reservation budget checks.
-- A report computed from anywhere else could disagree with the system that refuses the sale.
--
-- Only the category filter reaches this query: inventory is a property of a variant, not of an
-- order, so a channel filter has no meaning here. The handler passes the same Filter through,
-- and this query reads only the half of it that applies.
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
--
-- This is a GLOBAL figure: it is never narrowed by channel or category. A sync event belongs
-- to a channel and a variant, but the queue's health — how much is stuck, how much died — is a
-- property of the deployment, and filtering it to one category would hide the dead events a
-- person actually has to clear. The screen labels it as unfiltered so a reader comparing it to
-- a filtered KPI knows why the two do not move together.
--
-- The before-period count cannot be read from inside the window it is supposed to sit outside
-- of. `dead_before_period` means dead events whose occurrence predates `from_at`; a FILTER over
-- rows already restricted to `occurred_at >= from_at` could never match one, so the old form was
-- structurally always zero. The scan therefore runs up to `to_at` and every in-window figure
-- narrows itself with `occurred_at >= from_at`.
SELECT
    count(*) FILTER (WHERE e.occurred_at >= sqlc.arg(from_at)::timestamptz)::bigint AS event_count,
    count(*) FILTER (WHERE e.occurred_at >= sqlc.arg(from_at)::timestamptz AND e.state = 'delivered')::bigint AS delivered,
    count(*) FILTER (WHERE e.occurred_at >= sqlc.arg(from_at)::timestamptz AND e.state = 'pending')::bigint AS pending,
    count(*) FILTER (WHERE e.occurred_at >= sqlc.arg(from_at)::timestamptz AND e.state = 'failed')::bigint AS failed,
    count(*) FILTER (WHERE e.occurred_at >= sqlc.arg(from_at)::timestamptz AND e.state = 'dead')::bigint AS dead,
    count(*) FILTER (WHERE e.occurred_at < sqlc.arg(from_at)::timestamptz AND e.state = 'dead')::bigint AS dead_before_period
FROM sync_events e
WHERE e.occurred_at < sqlc.arg(to_at)::timestamptz;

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
--
-- Like the sync figures, this is GLOBAL: drift is a reconciliation of every listing against
-- the core, and narrowing it to one channel or category would hide the row that is wrong.
SELECT
    count(*)::bigint AS listing_count,
    count(*) FILTER (
        WHERE l.listed AND (
            (l.quantity_basis = 'ats' AND (
                 l.reported_quantity IS NULL
                 OR l.reported_quantity IS DISTINCT FROM l.pushed_quantity
                 OR l.reported_quantity IS DISTINCT FROM
                    COALESCE(l.target_quantity, (b.on_hand - b.reserved - b.safety_buffer))))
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
