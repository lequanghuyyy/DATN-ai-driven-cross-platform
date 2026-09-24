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
