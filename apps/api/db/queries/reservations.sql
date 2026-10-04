-- name: ClaimInventoryCommand :execrows
INSERT INTO inventory_commands(operation, request_key, fingerprint)
VALUES(sqlc.arg(operation)::text, sqlc.arg(request_key)::text, sqlc.arg(fingerprint)::text)
ON CONFLICT (operation, request_key) DO NOTHING;

-- name: GetInventoryCommand :one
SELECT fingerprint, http_status, response FROM inventory_commands
WHERE operation = sqlc.arg(operation)::text AND request_key = sqlc.arg(request_key)::text;

-- name: CompleteInventoryCommand :execrows
UPDATE inventory_commands SET http_status = sqlc.arg(http_status)::smallint, response = sqlc.arg(response)::jsonb
WHERE operation = sqlc.arg(operation)::text AND request_key = sqlc.arg(request_key)::text AND http_status = 0;

-- name: LookupReservableVariant :one
SELECT v.id::text AS variant_id, (v.is_active AND p.is_active)::boolean AS is_active
FROM product_variants v JOIN products p ON p.id = v.product_id
WHERE v.sku = sqlc.arg(sku)::text
FOR SHARE OF v, p;

-- name: LockReservationBalance :one
SELECT on_hand, reserved, safety_buffer, version FROM inventory_balances
WHERE variant_id = sqlc.arg(variant_id)::text::uuid FOR UPDATE;

-- name: ActiveReservedQuantity :one
SELECT COALESCE(sum(quantity),0)::bigint FROM reservations
WHERE variant_id = sqlc.arg(variant_id)::text::uuid AND status = 'ACTIVE';

-- name: IncreaseReserved :execrows
UPDATE inventory_balances SET reserved = reserved + sqlc.arg(quantity)::integer,
    version = version + 1, updated_at = clock_timestamp()
WHERE variant_id = sqlc.arg(variant_id)::text::uuid
  AND on_hand::bigint - reserved::bigint - safety_buffer::bigint >= sqlc.arg(quantity)::integer;

-- name: InsertReservation :one
WITH stamp AS MATERIALIZED (SELECT clock_timestamp() AS ts)
INSERT INTO reservations(variant_id, order_id, quantity, created_at, updated_at, expires_at)
SELECT sqlc.arg(variant_id)::text::uuid, sqlc.arg(order_id)::text::uuid, sqlc.arg(quantity)::integer,
    stamp.ts, stamp.ts, stamp.ts + sqlc.arg(ttl_seconds)::integer * INTERVAL '1 second'
FROM stamp RETURNING to_jsonb(reservations)::jsonb;

-- name: ReservationVariantID :one
SELECT variant_id::text FROM reservations WHERE id = sqlc.arg(reservation_id)::text::uuid;

-- name: LockReservation :one
SELECT to_jsonb(r)::jsonb FROM reservations r
WHERE id = sqlc.arg(reservation_id)::text::uuid FOR UPDATE;

-- name: ReservationClock :one
SELECT clock_timestamp()::timestamptz;

-- name: SellReserved :execrows
UPDATE inventory_balances SET on_hand = on_hand - sqlc.arg(quantity)::integer,
    reserved = reserved - sqlc.arg(quantity)::integer, version = version + 1, updated_at = clock_timestamp()
WHERE variant_id = sqlc.arg(variant_id)::text::uuid
  AND on_hand >= sqlc.arg(quantity)::integer AND reserved >= sqlc.arg(quantity)::integer;

-- name: ReleaseExpiredQuantity :execrows
UPDATE inventory_balances SET reserved = reserved - sqlc.arg(quantity)::integer,
    version = version + 1, updated_at = clock_timestamp()
WHERE variant_id = sqlc.arg(variant_id)::text::uuid AND reserved >= sqlc.arg(quantity)::integer;

-- name: MarkReservationConfirmed :one
UPDATE reservations SET status = 'CONFIRMED', confirmed_at = sqlc.arg(decided_at)::timestamptz,
    updated_at = sqlc.arg(decided_at)::timestamptz
WHERE id = sqlc.arg(reservation_id)::text::uuid AND status = 'ACTIVE' AND expires_at > sqlc.arg(decided_at)::timestamptz
RETURNING to_jsonb(reservations)::jsonb;

-- name: MarkReservationExpired :one
UPDATE reservations SET status = 'EXPIRED', updated_at = sqlc.arg(decided_at)::timestamptz
WHERE id = sqlc.arg(reservation_id)::text::uuid AND status = 'ACTIVE' AND expires_at <= sqlc.arg(decided_at)::timestamptz
RETURNING to_jsonb(reservations)::jsonb;

-- The sweeper's work list. It deliberately does NOT use SKIP LOCKED here: the sweeper is
-- the only automated writer of EXPIRED, so two sweeps running at once must not split the
-- same batch between them and each release only its own share. Taking the rows in one
-- statement and relying on the balance lock to serialize the stock movement is what
-- makes a concurrent sweep idempotent rather than a double release.
-- name: DueExpiredReservations :many
SELECT id::text AS reservation_id, variant_id::text AS variant_id, quantity::integer AS quantity
FROM reservations
WHERE status = 'ACTIVE' AND expires_at <= clock_timestamp()
ORDER BY expires_at, id
LIMIT sqlc.arg(batch_size)::integer;

-- The stock side of an expiry reuses ReleaseExpiredQuantity above rather than repeating
-- it: a sweeper with its own copy of that UPDATE is a sweeper that can drift from the
-- lazy-expiry path in TxEngine.Sell, and the two writing the same column is exactly the
-- kind of duplication this repository already refuses for the sell invariant.

-- name: MarkReservationExpiredBatch :execrows
UPDATE reservations SET status = 'EXPIRED', updated_at = sqlc.arg(decided_at)::timestamptz
WHERE id = sqlc.arg(reservation_id)::text::uuid AND status = 'ACTIVE'
  AND expires_at <= sqlc.arg(decided_at)::timestamptz;
