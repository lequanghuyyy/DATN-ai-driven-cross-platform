-- name: ListProducts :many
-- Keyset pagination on the total order (name, id). Never OFFSET: rows inserted mid-walk
-- would otherwise shift the window and silently duplicate or skip results.
SELECT p.id::text AS id, p.name, p.category, p.brand, p.description, p.master_sku,
       p.currency, p.status,
       count(v.id)::bigint AS variant_count,
       COALESCE(sum(b.on_hand), 0)::bigint AS total_on_hand,
       COALESCE(sum(b.reserved), 0)::bigint AS total_reserved,
       COALESCE(sum(b.safety_buffer), 0)::bigint AS total_safety_buffer,
       -- Totals are summed in SQL. A client must never re-derive ATS from partial data.
       (COALESCE(sum(b.on_hand), 0)::bigint - COALESCE(sum(b.reserved), 0)::bigint
          - COALESCE(sum(b.safety_buffer), 0)::bigint)::bigint AS total_available_to_sell
FROM products p
LEFT JOIN product_variants v ON v.product_id = p.id
LEFT JOIN inventory_balances b ON b.variant_id = v.id
WHERE (p.name, p.id) > (sqlc.arg(cursor_name)::text, sqlc.arg(cursor_id)::text::uuid)
  AND (sqlc.narg(status_filter)::text IS NULL OR p.status = sqlc.narg(status_filter)::text)
  AND (sqlc.narg(query)::text IS NULL OR p.name ILIKE '%' || sqlc.narg(query)::text || '%')
GROUP BY p.id
ORDER BY p.name, p.id
LIMIT sqlc.arg(page_limit)::integer;

-- name: ListProductVariants :many
SELECT v.id::text AS id, v.sku, v.color, v.color_description, v.size,
       v.price_minor, v.barcode, (v.is_active AND p.is_active)::boolean AS is_active,
       (b.variant_id IS NOT NULL)::boolean AS has_balance,
       COALESCE(b.on_hand, 0)::bigint AS on_hand,
       COALESCE(b.reserved, 0)::bigint AS reserved,
       COALESCE(b.safety_buffer, 0)::bigint AS safety_buffer,
       (COALESCE(b.on_hand, 0)::bigint - COALESCE(b.reserved, 0)::bigint
          - COALESCE(b.safety_buffer, 0)::bigint)::bigint AS available_to_sell
FROM product_variants v
JOIN products p ON p.id = v.product_id
LEFT JOIN inventory_balances b ON b.variant_id = v.id
WHERE v.product_id = sqlc.arg(product_id)::text::uuid
ORDER BY v.sku, v.id;

-- name: GetProduct :one
SELECT p.id::text AS id, p.name, p.category, p.brand, p.description, p.master_sku,
       p.currency, p.status,
       count(v.id)::bigint AS variant_count,
       COALESCE(sum(b.on_hand), 0)::bigint AS total_on_hand,
       COALESCE(sum(b.reserved), 0)::bigint AS total_reserved,
       COALESCE(sum(b.safety_buffer), 0)::bigint AS total_safety_buffer,
       (COALESCE(sum(b.on_hand), 0)::bigint - COALESCE(sum(b.reserved), 0)::bigint
          - COALESCE(sum(b.safety_buffer), 0)::bigint)::bigint AS total_available_to_sell
FROM products p
LEFT JOIN product_variants v ON v.product_id = p.id
LEFT JOIN inventory_balances b ON b.variant_id = v.id
WHERE p.id = sqlc.arg(product_id)::text::uuid
GROUP BY p.id;

-- name: ResolveOrderVariant :one
-- Read-only lookup for order line resolution. It deliberately takes no lock: balances are
-- locked later, in ascending variant_id order, by reservations.TxEngine.
SELECT v.id::text AS variant_id, v.product_id::text AS product_id, v.sku, p.name AS product_name,
       v.price_minor, p.currency, (v.is_active AND p.is_active)::boolean AS is_active
FROM product_variants v
JOIN products p ON p.id = v.product_id
WHERE v.sku = sqlc.arg(sku)::text;

-- name: ListInventoryRows :many
-- Every variant gets a row. A missing balance is reported via has_balance so the caller
-- can refuse the whole page (see the plan, D9) rather than inventing a zero-stock record.
SELECT v.id::text AS variant_id, v.product_id::text AS product_id, v.sku, v.color, v.size,
       p.name AS product_name, p.category, v.price_minor, p.currency,
       (b.variant_id IS NOT NULL)::boolean AS has_balance,
       COALESCE(b.on_hand, 0)::bigint AS on_hand,
       COALESCE(b.reserved, 0)::bigint AS reserved,
       COALESCE(b.safety_buffer, 0)::bigint AS safety_buffer,
       (COALESCE(b.on_hand, 0)::bigint - COALESCE(b.reserved, 0)::bigint
          - COALESCE(b.safety_buffer, 0)::bigint)::bigint AS available_to_sell,
       COALESCE(b.version, 0)::bigint AS version
FROM product_variants v
JOIN products p ON p.id = v.product_id
LEFT JOIN inventory_balances b ON b.variant_id = v.id
WHERE (v.sku, v.id) > (sqlc.arg(cursor_sku)::text, sqlc.arg(cursor_id)::text::uuid)
  AND (sqlc.narg(query)::text IS NULL OR v.sku ILIKE '%' || sqlc.narg(query)::text || '%')
ORDER BY v.sku, v.id
LIMIT sqlc.arg(page_limit)::integer;

-- name: AdjustOnHand :one
-- The condition is the whole point: an issue (negative delta) may never push on_hand below
-- reserved + safety_buffer, because that would strand other customers' holds. Failing the
-- WHERE clause surfaces as a clean 409 instead of the DB's 23514 CHECK blowing up.
UPDATE inventory_balances
SET on_hand = on_hand + sqlc.arg(delta)::integer,
    version = version + 1,
    updated_at = clock_timestamp()
WHERE variant_id = sqlc.arg(variant_id)::text::uuid
  AND on_hand::bigint + sqlc.arg(delta)::integer >= reserved::bigint + safety_buffer::bigint
  AND on_hand::bigint + sqlc.arg(delta)::integer >= 0
RETURNING on_hand, reserved, safety_buffer, version,
    (on_hand::bigint - reserved::bigint - safety_buffer::bigint)::bigint AS available_to_sell;