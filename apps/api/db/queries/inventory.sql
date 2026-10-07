-- name: GetInventory :one
-- One SELECT gives a consistent snapshot. A missing balance is an integrity error,
-- not a zero-stock record or an unknown SKU.
SELECT v.id::text AS variant_id, v.product_id::text AS product_id,
       v.sku, v.color, v.size,
       (b.variant_id IS NOT NULL)::boolean AS has_balance,
       COALESCE(b.on_hand, 0)::bigint AS on_hand,
       COALESCE(b.reserved, 0)::bigint AS reserved,
       COALESCE(b.safety_buffer, 0)::bigint AS safety_buffer,
       (COALESCE(b.on_hand, 0)::bigint - COALESCE(b.reserved, 0)::bigint
          - COALESCE(b.safety_buffer, 0)::bigint)::bigint AS available_to_sell,
       COALESCE(b.version, 0)::bigint AS version
FROM product_variants v
LEFT JOIN inventory_balances b ON b.variant_id = v.id
WHERE v.sku = $1;

-- name: InventoryVariantID :one
SELECT id::text
FROM product_variants
WHERE sku = $1;

-- name: InsertInventoryAdjustment :one
INSERT INTO inventory_adjustments(
    variant_id, request_key, delta, on_hand_before, on_hand_after,
    reserved, safety_buffer, available_to_sell, reason, actor_user_id
)
VALUES (
    sqlc.arg(variant_id)::text::uuid, sqlc.arg(request_key)::text,
    sqlc.arg(delta)::integer, sqlc.arg(on_hand_before)::bigint, sqlc.arg(on_hand_after)::bigint,
    sqlc.arg(reserved)::bigint, sqlc.arg(safety_buffer)::bigint,
    sqlc.arg(available_to_sell)::bigint, sqlc.arg(reason)::text,
    sqlc.narg(actor_user_id)::uuid
)
RETURNING id, variant_id::text, delta::bigint, on_hand_before, on_hand_after,
          reserved, safety_buffer, available_to_sell, reason, created_at;

-- name: ListInventoryAdjustments :many
SELECT id, variant_id::text, delta::bigint, on_hand_before, on_hand_after,
       reserved, safety_buffer, available_to_sell, reason, created_at
FROM inventory_adjustments
WHERE variant_id = sqlc.arg(variant_id)::text::uuid
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(page_limit)::integer;
