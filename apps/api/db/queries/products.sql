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
-- name: WriteProductStatus :one
-- The lifecycle move. The whole guard lives in the WHERE clause so the decision and the
-- write are ONE statement. A service that read the product, decided in Go, then wrote would
-- leave a gap where a second caller moves the status in between and this writer's decision
-- was already stale.
--
-- The allowed moves are an explicit edge list, not "any status that is not terminal". Both
-- readings would eventually disagree with an operator's mental model, and the edge list is
-- the one they can hold in their head. It is mirrored in Go by productTransitions; the test
-- TestSQLProductStatusGuardMatchesTheGoTable fails if the two drift apart.
--
-- is_active is derived from status IN THE SAME UPDATE, and this is the entire reason the
-- writer exists rather than leaving the column for an administrator to keep in step by hand.
-- Two columns that must agree, written by two writers, agree until the day someone forgets:
-- a product reads as sellable to LookupReservableVariant (which requires
-- v.is_active AND p.is_active) while the catalogue shows it archived, or the reverse. Deriving
-- it in one statement makes that state unreachable rather than merely unlikely.
--
--   active, out_of_stock  -> is_active = true  (the product is on sale; 'out_of_stock' is
--                                                   about the stock, not about the listing)
--   draft, archived       -> is_active = false
--
-- 'out_of_stock' is not a free choice. It is a claim that every variant is at zero
-- available-to-sell, so this statement verifies that claim against the same expression the
-- catalogue shows (on_hand - reserved - safety_buffer) and refuses to record it otherwise.
-- Otherwise a person could mark a well-stocked product out of stock and the catalogue would
-- disagree with itself on the next read.
--
-- updated_at is the transaction clock, never the request's.
UPDATE products p SET
    status = sqlc.arg(to_status)::text,
    is_active = sqlc.arg(to_status)::text IN ('active', 'out_of_stock'),
    updated_at = clock_timestamp()
WHERE p.id = sqlc.arg(product_id)::text::uuid
  AND (p.status, sqlc.arg(to_status)::text) IN (
        ('draft', 'active'),
        ('active', 'archived'), ('active', 'out_of_stock'),
        ('out_of_stock', 'active'))
  AND (
        sqlc.arg(to_status)::text <> 'out_of_stock'
        OR NOT EXISTS (
            SELECT 1 FROM product_variants v
            JOIN inventory_balances b ON b.variant_id = v.id
            WHERE v.product_id = p.id
              AND b.on_hand::bigint - b.reserved::bigint - b.safety_buffer::bigint > 0))
RETURNING p.id::text AS id, p.status, p.is_active;

-- name: ProductWithheld :one
-- Whether a status move is withheld because the product's stock disagrees with it.
--
-- It exists so the caller can tell "that move is not in the lifecycle" from "that move is in
-- the lifecycle but the stock says otherwise" — 400 against 409. Without it, refusing to mark
-- a stocked product out_of_stock is a 409 whose body says nothing about why, and the only way
-- to find out is to go and count the variants.
SELECT EXISTS (
    SELECT 1 FROM product_variants v
    JOIN inventory_balances b ON b.variant_id = v.id
    WHERE v.product_id = sqlc.arg(product_id)::text::uuid
      AND b.on_hand::bigint - b.reserved::bigint - b.safety_buffer::bigint > 0
) AS has_stock;

-- name: GetProductStatus :one
-- Read the product's status under the same transaction that will move it, so the Go
-- lifecycle check decides against the real current value rather than one it inferred.
SELECT status, is_active::boolean AS is_active FROM products
WHERE id = sqlc.arg(product_id)::text::uuid;

-- name: RecordProductStatusChange :one
-- The append-only history, written in this transaction rather than after the commit.
--
-- A history row recorded outside the transaction that changed the status could outlive a
-- rollback and describe a move that never happened — an audit trail that lies about the one
-- thing it exists to record. The PRIMARY KEY default supplies the id; the CHECK on the table
-- refuses from_status = to_status, so a history row can never claim a no-op was a change.
INSERT INTO product_status_audit(product_id, from_status, to_status)
VALUES(sqlc.arg(product_id)::text::uuid, sqlc.arg(from_status)::text, sqlc.arg(to_status)::text)
RETURNING changed_at;
