-- name: ClaimInventoryCommand :execrows
INSERT INTO inventory_commands(operation, request_key, fingerprint, reason)
VALUES(sqlc.arg(operation)::text, sqlc.arg(request_key)::text, sqlc.arg(fingerprint)::text,
       NULLIF(sqlc.arg(reason)::text, ''))
ON CONFLICT (operation, request_key) DO NOTHING;

-- name: GetInventoryCommand :one
SELECT fingerprint, http_status, response, reason FROM inventory_commands
WHERE operation = sqlc.arg(operation)::text AND request_key = sqlc.arg(request_key)::text;

-- name: CompleteInventoryCommand :execrows
UPDATE inventory_commands SET http_status = sqlc.arg(http_status)::smallint, response = sqlc.arg(response)::jsonb
WHERE operation = sqlc.arg(operation)::text AND request_key = sqlc.arg(request_key)::text AND http_status = 0;

-- Retention. Deletes a BOUNDED batch of completed replay rows and reports how many went.
--
-- Bounded because an unbounded DELETE on the table a hot path writes to would hold locks long
-- enough to stall the writes it is meant to be protecting the performance of. The caller
-- loops until it stops getting a full batch back, so a backlog drains without one statement
-- ever holding more than `limit` rows.
--
-- The http_status <> 0 predicate is repeated here even though the partial index already
-- encodes it. That is deliberate: the index is a performance hint and this is the rule. A
-- future migration that rebuilt the index without the predicate must not silently widen what
-- gets deleted, and the one thing this statement must never do is remove a claim row that
-- belongs to a transaction which has not committed its result yet.
--
-- cutoff comes from clock_timestamp() inside the database, never from process time, for the
-- same reason every deadline in this repo does: a prune whose notion of "old" comes from a
-- machine's clock would disagree with created_at, which is written by the database.
-- name: PruneInventoryCommands :execrows
DELETE FROM inventory_commands
WHERE (operation, request_key) IN (
    SELECT operation, request_key FROM inventory_commands
    WHERE http_status <> 0
      AND created_at < clock_timestamp() - sqlc.arg(cutoff)::interval
    ORDER BY created_at
    LIMIT sqlc.arg(batch_limit)::bigint
);

-- name: CountPrunableInventoryCommands :one
SELECT count(*)::bigint FROM inventory_commands
WHERE http_status <> 0 AND created_at < clock_timestamp() - sqlc.arg(cutoff)::interval;

-- name: LookupReservableVariant :one
SELECT v.id::text AS variant_id, (v.is_active AND p.is_active)::boolean AS is_active
FROM product_variants v JOIN products p ON p.id = v.product_id
WHERE v.sku = sqlc.arg(sku)::text
FOR SHARE OF v, p;

-- name: LockReservationBalance :one
SELECT on_hand, reserved, safety_buffer, version FROM inventory_balances
WHERE variant_id = sqlc.arg(variant_id)::text::uuid FOR UPDATE;

-- The audit read: one hold, with everything a reader would otherwise need a second and third
-- query for.
--
-- The derived flags are statements about the CLOCK, not about what has been done to the row.
-- is_due is true for an ACTIVE hold whose deadline has passed even though the row still says
-- ACTIVE, because nothing writes EXPIRED until the sweeper or a lazy expiry runs. Collapsing
-- the two would tell a client that stock has been released while the balance row still counts
-- the hold — the ledger would be wrong in the direction that loses units.
--
-- The orders join is a LEFT JOIN on purpose. reservations.order_id is a correlation UUID with
-- no referential guarantee (decision D1): a hold made through POST /api/v1/inventory/reserve
-- names an order this API never created, and an inner join would silently drop every one of
-- them from the audit page — which is most of them.
-- name: GetReservation :one
SELECT r.id::text AS id, r.variant_id::text, v.sku, r.order_id::text, r.quantity, r.status,
       r.created_at, r.expires_at, r.updated_at, r.confirmed_at,
       (r.status = 'ACTIVE' AND r.expires_at <= clock_timestamp())::boolean AS is_due,
       (r.status = 'ACTIVE' AND r.expires_at > clock_timestamp())::boolean AS is_held,
       (o.id IS NOT NULL)::boolean AS has_order,
       o.reference AS order_reference
FROM reservations r
JOIN product_variants v ON v.id = r.variant_id
LEFT JOIN orders o ON o.id = r.order_id
WHERE r.id = sqlc.arg(reservation_id)::text::uuid;

-- The audit walk, newest first. Keyset on (created_at DESC, id DESC), never OFFSET: the
-- sweeper rewrites status and updated_at while a walk is in progress, and an OFFSET walk
-- counts the rows it skips past — so a hold would repeat or vanish depending on how many
-- rows the sweeper touched mid-walk. Neither derived flag depends on the filter, so the
-- cursor remains valid across any of them.
-- name: ListReservations :many
SELECT r.id::text AS id, r.variant_id::text, v.sku, r.order_id::text, r.quantity, r.status,
       r.created_at, r.expires_at, r.updated_at, r.confirmed_at,
       (r.status = 'ACTIVE' AND r.expires_at <= clock_timestamp())::boolean AS is_due,
       (r.status = 'ACTIVE' AND r.expires_at > clock_timestamp())::boolean AS is_held,
       (o.id IS NOT NULL)::boolean AS has_order,
       o.reference AS order_reference
FROM reservations r
JOIN product_variants v ON v.id = r.variant_id
LEFT JOIN orders o ON o.id = r.order_id
WHERE (r.created_at, r.id) < (sqlc.arg(cursor_created_at)::timestamptz, sqlc.arg(cursor_id)::text::uuid)
  AND (sqlc.narg(status_filter)::text[] IS NULL OR r.status = ANY(sqlc.narg(status_filter)::text[]))
  AND (sqlc.narg(variant_filter)::text::uuid IS NULL OR r.variant_id = sqlc.narg(variant_filter)::text::uuid)
  AND (sqlc.narg(order_filter)::text::uuid IS NULL OR r.order_id = sqlc.narg(order_filter)::text::uuid)
ORDER BY r.created_at DESC, r.id DESC
LIMIT sqlc.arg(page_limit)::integer;

-- name: CountActiveReservationsByVariant :one
SELECT count(*)::bigint
FROM reservations
WHERE variant_id = sqlc.arg(variant_id)::text::uuid AND status = 'ACTIVE';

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
