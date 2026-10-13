-- name: ListChannels :many
-- Every channel of the shop, in code order. Keyset on (code, id) so the walk is total even
-- when two channels were created in the same instant.
SELECT c.id::text AS id, c.code, c.name, c.type, c.environment, c.status,
       c.last_sync_at, c.last_error,
       (SELECT count(*) FROM channel_listings l WHERE l.channel_id = c.id)::bigint AS mapping_count
FROM channels c
WHERE (sqlc.narg(cursor_code)::text IS NULL OR (c.code, c.id) > (sqlc.narg(cursor_code)::text, sqlc.narg(cursor_id)::text::uuid))
ORDER BY c.code, c.id
LIMIT sqlc.arg(page_limit)::integer;

-- name: GetChannel :one
SELECT c.id::text AS id, c.code, c.name, c.type, c.environment, c.status,
       c.last_sync_at, c.last_error,
       (SELECT count(*) FROM channel_listings l WHERE l.channel_id = c.id)::bigint AS mapping_count
FROM channels c
WHERE c.id = sqlc.arg(channel_id)::text::uuid;

-- name: GetChannelByCode :one
SELECT c.id::text AS id, c.code, c.name, c.type, c.environment, c.status,
       c.last_sync_at, c.last_error,
       (SELECT count(*) FROM channel_listings l WHERE l.channel_id = c.id)::bigint AS mapping_count
FROM channels c
WHERE c.shop_id = sqlc.arg(shop_id)::text::uuid AND c.code = sqlc.arg(channel_code)::text;

-- name: ListChannelMappings :many
-- The mapping ledger plus BOTH sides of the comparison it exists to make. The core numbers
-- come from a LEFT JOIN on the balance and are reported as they are; a listing whose variant
-- has no balance row reports NULL core stock rather than zero, because zero would read as
-- "sold out" and the truth is "this row is broken".
SELECT l.id::text AS id, l.channel_id::text AS channel_id,
       l.variant_id::text AS variant_id,
       l.external_sku, l.external_product_id,
       l.external_variant_id, l.listed, l.pushed_version, l.pushed_on_hand, l.pushed_at,
       l.reported_on_hand, l.reported_at,
       b.on_hand AS core_on_hand, b.reserved AS core_reserved,
       b.safety_buffer AS core_safety_buffer, b.version AS core_version,
       v.sku AS canonical_sku, v.is_active
FROM channel_listings l
JOIN product_variants v ON v.id = l.variant_id
LEFT JOIN inventory_balances b ON b.variant_id = l.variant_id
WHERE (sqlc.narg(cursor_id)::text::uuid IS NULL OR (l.external_sku, l.id) > (sqlc.narg(cursor_external_sku)::text, sqlc.narg(cursor_id)::text::uuid))
ORDER BY l.external_sku, l.id
LIMIT sqlc.arg(page_limit)::integer;

-- name: UpsertChannelListing :one
-- Importing a listing is idempotent by (channel, variant): a second import of the same shop
-- listing updates the external identifiers instead of creating a duplicate mapping. The
-- UNIQUE on (channel_id, external_sku) is what makes a second import that reassigns a SKU to
-- a different variant an error rather than a silent move of someone's catalogue.
INSERT INTO channel_listings (channel_id, variant_id, external_sku, external_product_id,
                               external_variant_id, listed)
VALUES (sqlc.arg(channel_id)::text::uuid, sqlc.arg(variant_id)::text::uuid,
        sqlc.arg(external_sku)::text, sqlc.narg(external_product_id)::text,
        sqlc.narg(external_variant_id)::text, sqlc.narg(listed)::boolean)
ON CONFLICT (channel_id, variant_id) DO UPDATE
SET external_sku = EXCLUDED.external_sku,
    external_product_id = EXCLUDED.external_product_id,
    external_variant_id = EXCLUDED.external_variant_id,
    listed = EXCLUDED.listed,
    updated_at = clock_timestamp()
RETURNING id::text AS id, channel_id::text AS channel_id, variant_id::text AS variant_id,
    external_sku;

-- name: RecordListingPush :one
-- Only forward. The WHERE clause is the whole anti-stale-write guard: a push computed from a
-- read that has since been overtaken updates nothing and returns no rows, and the worker
-- treats that as "already superseded" rather than as a failure. Timestamps cannot decide this
-- — two pushes can leave the database in either order.
UPDATE channel_listings
SET pushed_version = sqlc.arg(pushed_version)::bigint,
    pushed_on_hand = sqlc.arg(pushed_on_hand)::bigint,
    pushed_at = clock_timestamp(),
    updated_at = clock_timestamp()
WHERE id = sqlc.arg(listing_id)::text::uuid
  AND pushed_version < sqlc.arg(pushed_version)::bigint
RETURNING id::text AS id, channel_id::text AS channel_id, variant_id::text AS variant_id,
    pushed_version, pushed_on_hand;

-- name: RecordListingReport :one
-- What the channel says it has. Distinct from RecordListingPush on purpose: a channel that
-- has not answered yet and a channel that answered with a different number are different
-- states, and only the second one is drift.
UPDATE channel_listings
SET reported_on_hand = sqlc.arg(reported_on_hand)::bigint,
    reported_at = clock_timestamp(),
    updated_at = clock_timestamp()
WHERE id = sqlc.arg(listing_id)::text::uuid
RETURNING id::text AS id, channel_id::text AS channel_id, variant_id::text AS variant_id,
    reported_on_hand, reported_at;

-- name: ListDriftedListings :many
-- The reconciliation scan: every listed mapping where the channel's last answer, what we last
-- sent it, and what the core holds now are not all the same number.
SELECT l.id::text AS id, l.channel_id::text AS channel_id, l.variant_id::text AS variant_id,
       l.external_sku, v.sku AS canonical_sku,
       l.pushed_on_hand, l.reported_on_hand, b.on_hand AS core_on_hand, l.pushed_version,
       b.version AS core_version
FROM channel_listings l
JOIN product_variants v ON v.id = l.variant_id
JOIN inventory_balances b ON b.variant_id = l.variant_id
WHERE l.listed
  AND (l.reported_on_hand IS NULL
       OR l.reported_on_hand IS DISTINCT FROM l.pushed_on_hand
       OR l.reported_on_hand IS DISTINCT FROM b.on_hand)
ORDER BY v.sku, l.id;

-- name: TouchChannelSync :one
UPDATE channels
SET status = sqlc.arg(status)::text,
    last_sync_at = clock_timestamp(),
    last_error = sqlc.narg(last_error)::text,
    updated_at = clock_timestamp()
WHERE id = sqlc.arg(channel_id)::text::uuid
RETURNING id::text AS id, code, status, last_sync_at, last_error;
