-- name: ReportDemandHistory :many
-- Observed daily demand per variant. This is NOT a forecast and is never returned as one:
-- it is the core's own record of what moved, which is the only thing this database can state
-- as fact. The forecast comes from the provider; the history is what the provider is asked
-- about, and publishing it lets a reader see exactly what the model was shown.
SELECT pv.id::text AS variant_id,
       pv.sku,
       COALESCE(p.category, '') AS category,
       (SELECT COALESCE(sum(b.on_hand), 0) FROM inventory_balances b WHERE b.variant_id = pv.id)::bigint AS on_hand,
       (SELECT COALESCE(sum(b.reserved), 0) FROM inventory_balances b WHERE b.variant_id = pv.id)::bigint AS reserved,
       (SELECT COALESCE(sum(b.safety_buffer), 0) FROM inventory_balances b WHERE b.variant_id = pv.id)::bigint AS safety_buffer,
       (SELECT count(*) FROM order_items oi
         WHERE oi.variant_id = pv.id AND oi.created_at >= sqlc.arg(since)::timestamptz)::bigint AS units_sold,
       (SELECT count(*) FROM order_items oi
         WHERE oi.variant_id = pv.id AND oi.created_at >= sqlc.arg(since)::timestamptz
           AND oi.line_total_minor > 0)::bigint AS priced_lines
FROM product_variants pv
LEFT JOIN products p ON p.id = pv.product_id
WHERE pv.is_active
  AND (sqlc.narg(category_filter)::text IS NULL OR COALESCE(p.category, '') = sqlc.narg(category_filter)::text)
ORDER BY units_sold DESC, pv.sku
LIMIT sqlc.arg(row_limit)::int;