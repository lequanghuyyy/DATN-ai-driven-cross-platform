-- name: GetInventory :one
-- One SELECT gives a consistent snapshot. A missing balance is an integrity error,
-- not a zero-stock record or an unknown SKU.
SELECT v.id::text AS variant_id, v.product_id::text AS product_id,
       v.sku, v.color, v.size, p.name AS product_name, p.category,
       p.status AS product_status, (v.is_active AND p.is_active)::boolean AS is_active,
       COALESCE((SELECT media.id::text
        FROM product_media media
        WHERE media.product_id = v.product_id
        ORDER BY (media.variant_id IS NULL) DESC, media.is_primary DESC, media.position, media.id
        LIMIT 1), '')::text AS primary_media_id,
       (b.variant_id IS NOT NULL)::boolean AS has_balance,
       COALESCE(b.on_hand, 0)::bigint AS on_hand,
       COALESCE(b.reserved, 0)::bigint AS reserved,
       COALESCE(b.safety_buffer, 0)::bigint AS safety_buffer,
       (COALESCE(b.on_hand, 0)::bigint - COALESCE(b.reserved, 0)::bigint
          - COALESCE(b.safety_buffer, 0)::bigint)::bigint AS available_to_sell,
       COALESCE(b.version, 0)::bigint AS version, b.updated_at,
       (pos.variant_id IS NOT NULL)::boolean AS has_pos_allocation,
       COALESCE(pos.mode, '')::text AS pos_mode, COALESCE(pos.desired_mode, '')::text AS desired_pos_mode,
       COALESCE(pos.desired_quota, 0)::bigint AS desired_pos_quota, COALESCE(pos.active_quota, 0)::bigint AS active_pos_quota,
       COALESCE(pos.remaining_quota, 0)::bigint AS pos_remaining, COALESCE(pos.revision, 0)::bigint AS pos_revision,
       COALESCE(pos.transition_state, '')::text AS pos_transition_state,
       CASE WHEN pos.transition_state = 'pending' THEN
              GREATEST(0::bigint,
                (COALESCE(b.on_hand, 0)::bigint - COALESCE(b.reserved, 0)::bigint - COALESCE(b.safety_buffer, 0)::bigint)
                - CASE WHEN pos.desired_mode = 'dedicated' THEN pos.desired_quota ELSE 0 END)
            WHEN pos.mode = 'dedicated' THEN
              GREATEST(0::bigint,
                (COALESCE(b.on_hand, 0)::bigint - COALESCE(b.reserved, 0)::bigint - COALESCE(b.safety_buffer, 0)::bigint)
                - pos.remaining_quota)
            ELSE (COALESCE(b.on_hand, 0)::bigint - COALESCE(b.reserved, 0)::bigint
                  - COALESCE(b.safety_buffer, 0)::bigint)
       END::bigint AS online_budget,
       CASE WHEN pos.transition_state <> 'stable' THEN 0
            WHEN pos.mode = 'dedicated' THEN LEAST(pos.remaining_quota,
              (COALESCE(b.on_hand, 0)::bigint - COALESCE(b.reserved, 0)::bigint
                - COALESCE(b.safety_buffer, 0)::bigint))
            ELSE (COALESCE(b.on_hand, 0)::bigint - COALESCE(b.reserved, 0)::bigint
                  - COALESCE(b.safety_buffer, 0)::bigint)::bigint
       END::bigint AS pos_sellable,
       -- 'shared': every listing shows the whole online budget, so their quantities must not be added up.
       COALESCE((SELECT vas.stock_mode FROM variant_allocation_state vas WHERE vas.variant_id = v.id), 'split')::text AS stock_mode
FROM product_variants v
JOIN products p ON p.id=v.product_id
LEFT JOIN inventory_balances b ON b.variant_id = v.id
LEFT JOIN variant_pos_allocations pos ON pos.variant_id = v.id
WHERE v.sku = $1;

-- name: InventoryVariantID :one
SELECT id::text
FROM product_variants
WHERE sku = $1;

-- name: InsertInventoryAdjustment :one
INSERT INTO inventory_adjustments(
    variant_id, request_key, delta, on_hand_before, on_hand_after,
    reserved, safety_buffer, available_to_sell, reason, actor_user_id, batch_id
)
VALUES (
    sqlc.arg(variant_id)::text::uuid, sqlc.arg(request_key)::text,
    sqlc.arg(delta)::integer, sqlc.arg(on_hand_before)::bigint, sqlc.arg(on_hand_after)::bigint,
    sqlc.arg(reserved)::bigint, sqlc.arg(safety_buffer)::bigint,
    sqlc.arg(available_to_sell)::bigint, sqlc.arg(reason)::text,
    sqlc.narg(actor_user_id)::uuid, sqlc.narg(batch_id)::uuid
)
RETURNING id, variant_id::text, delta::bigint, on_hand_before, on_hand_after,
          reserved, safety_buffer, available_to_sell, reason, batch_id, created_at;

-- name: ExportInventoryRows :many
-- A bounded, stable snapshot used by CSV export. `variant_ids` is NULL for all rows.
SELECT v.id::text AS variant_id, v.sku, p.name AS product_name, v.color, v.size,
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
WHERE (sqlc.narg(variant_ids)::uuid[] IS NULL OR v.id = ANY(sqlc.narg(variant_ids)::uuid[]))
ORDER BY v.sku, v.id
LIMIT sqlc.arg(row_limit)::integer;

-- name: LockInventoryBalancesByIDs :many
-- Caller supplies all variant UUIDs. Sorting before FOR UPDATE makes concurrent batches
-- that overlap acquire balance locks in the same order.
SELECT variant_id::text AS variant_id, on_hand, reserved, safety_buffer, version
FROM inventory_balances
WHERE variant_id = ANY(sqlc.arg(variant_ids)::uuid[])
ORDER BY variant_id
FOR UPDATE;

-- name: InventoryVariantsBySKUs :many
SELECT v.id::text AS variant_id, v.sku, v.is_active AND p.is_active AS is_active,
       (b.variant_id IS NOT NULL)::boolean AS has_balance,
       COALESCE(b.on_hand, 0)::bigint AS on_hand,
       COALESCE(b.reserved, 0)::bigint AS reserved,
       COALESCE(b.safety_buffer, 0)::bigint AS safety_buffer,
       COALESCE(b.version, 0)::bigint AS version
FROM product_variants v
JOIN products p ON p.id = v.product_id
LEFT JOIN inventory_balances b ON b.variant_id = v.id
WHERE v.sku = ANY(sqlc.arg(skus)::text[])
ORDER BY v.id;

-- name: ListInventoryAdjustments :many
SELECT id, variant_id::text, delta::bigint, on_hand_before, on_hand_after,
       reserved, safety_buffer, available_to_sell, reason, created_at
FROM inventory_adjustments
WHERE variant_id = sqlc.arg(variant_id)::text::uuid
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(page_limit)::integer;
