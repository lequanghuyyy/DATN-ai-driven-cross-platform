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
--
-- channel_id is a FILTER in SQL, before LIMIT. It used to be a Go-side break after the page
-- came back, which was wrong in a way that only showed with two channels: the query ordered
-- every channel's rows together by external_sku, so the page for channel #2 could be filled
-- with channel #1's rows and the walk would stop before it ever reached a mapping channel #2
-- actually had. Filtering in SQL makes the keyset walk total within one channel, which is the
-- only scope its (external_sku, id) cursor was ever valid in.
SELECT l.id::text AS id, l.channel_id::text AS channel_id,
       l.variant_id::text AS variant_id,
       l.external_sku, l.external_product_id,
       l.external_variant_id, l.listed, l.pushed_version, l.pushed_on_hand, l.pushed_at,
       l.reported_on_hand, l.reported_at,
       l.target_quantity, l.target_version, l.target_at,
       l.pushed_quantity, l.reported_quantity, l.quantity_basis, l.legacy_on_hand,
       b.on_hand AS core_on_hand, b.reserved AS core_reserved,
       b.safety_buffer AS core_safety_buffer, b.version AS core_version,
       v.sku AS canonical_sku, v.is_active,
       p.id::text AS product_id, p.name AS product_name, p.category AS product_category,
       p.brand AS product_brand, p.master_sku AS product_code, p.currency,
       (SELECT count(*) FROM product_variants product_variant
        WHERE product_variant.product_id = p.id)::bigint AS product_variant_count,
       v.color AS variant_color, v.color_description, v.size AS variant_size,
       v.barcode, v.price_minor,
       receipt_stats.total_received, receipt_stats.pending_inbound,
       order_stats.awaiting_shipment, order_stats.in_transit, order_stats.units_sold_30d,
       return_stats.pending_return,
       COALESCE(ev.verification_status, '') AS latest_sync_status,
       ev.verified_at AS latest_sync_verified_at,
       ev.created_at AS latest_sync_attempt_at,
       ev.error_code AS latest_sync_error_code,
       COALESCE(ev.requested_available, 0)::bigint AS latest_sync_requested_available,
       ev.remote_after AS latest_sync_remote_after,
       COALESCE(ev.core_version, 0)::bigint AS latest_sync_core_version,
       COALESCE(ev.target_version, 0)::bigint AS latest_sync_target_version,
       COALESCE(ev.mutation_acknowledged, false) AS latest_sync_mutation_acknowledged,
       COALESCE(ev.evidence_id, 0)::bigint AS latest_sync_evidence_id,
       EXISTS (SELECT 1 FROM sync_events pending
               WHERE pending.channel_id=l.channel_id AND pending.variant_id=l.variant_id
                 AND pending.state IN ('pending','failed')) AS sync_pending
FROM channel_listings l
JOIN product_variants v ON v.id = l.variant_id
JOIN products p ON p.id = v.product_id
JOIN channels c ON c.id = l.channel_id
LEFT JOIN inventory_balances b ON b.variant_id = l.variant_id
LEFT JOIN LATERAL (
    SELECT COALESCE(sum(i.accepted_quantity) FILTER (WHERE r.status <> 'CANCELLED'), 0)::bigint AS total_received,
           COALESCE(sum(GREATEST(i.expected_quantity - i.received_quantity, 0))
                    FILTER (WHERE r.status IN ('DRAFT','PARTIALLY_RECEIVED')), 0)::bigint AS pending_inbound
    FROM receipt_items i
    JOIN receipts r ON r.id = i.receipt_id
    WHERE i.variant_id = l.variant_id
) receipt_stats ON true
LEFT JOIN LATERAL (
    SELECT COALESCE(sum(oi.quantity) FILTER (WHERE o.status = 'packed'), 0)::bigint AS awaiting_shipment,
           COALESCE(sum(oi.quantity) FILTER (WHERE o.status = 'shipped'), 0)::bigint AS in_transit,
           COALESCE(sum(oi.quantity) FILTER (
               WHERE o.status <> 'cancelled' AND o.placed_at >= now() - interval '30 days'
           ), 0)::bigint AS units_sold_30d
    FROM order_items oi
    JOIN orders o ON o.id = oi.order_id
    WHERE oi.variant_id = l.variant_id AND o.channel_code = c.code
) order_stats ON true
LEFT JOIN LATERAL (
    SELECT COALESCE(sum(ri.requested_quantity), 0)::bigint AS pending_return
    FROM order_return_items ri
    JOIN order_items oi ON oi.id = ri.order_item_id
    JOIN orders o ON o.id = oi.order_id
    JOIN order_returns ret ON ret.id = ri.return_id
    WHERE oi.variant_id = l.variant_id AND o.channel_code = c.code
      AND ret.status IN ('requested','received')
) return_stats ON true
LEFT JOIN LATERAL (
    SELECT e.id AS evidence_id, e.verification_status, e.verified_at, e.created_at, e.error_code,
           e.requested_available, e.remote_after, e.core_version, e.target_version,
           e.attempt_count, e.mutation_acknowledged
    FROM channel_sync_evidence e
    WHERE e.listing_id = l.id
    ORDER BY e.created_at DESC, e.id DESC
    LIMIT 1
) ev ON true
WHERE l.channel_id = sqlc.arg(channel_id)::text::uuid
  AND (sqlc.narg(cursor_id)::text::uuid IS NULL OR (l.external_sku, l.id) > (sqlc.narg(cursor_external_sku)::text, sqlc.narg(cursor_id)::text::uuid))
ORDER BY l.external_sku, l.id
LIMIT sqlc.arg(page_limit)::integer;

-- name: GetChannelProductSummary :one
-- Summary values cover every mapped variant in the channel, never just the current page.
-- If any mapped variant lacks a balance row, stock totals are NULL so the UI cannot present
-- an incomplete total as the channel's real inventory.
WITH channel_variants AS (
    SELECT DISTINCT l.variant_id, v.product_id
    FROM channel_listings l JOIN product_variants v ON v.id = l.variant_id
    WHERE l.channel_id = sqlc.arg(channel_id)::text::uuid
)
SELECT count(DISTINCT cv.product_id)::bigint AS product_count,
       count(cv.variant_id)::bigint AS variant_count,
       count(cv.variant_id) FILTER (WHERE b.variant_id IS NULL)::bigint AS missing_balance_count,
       COALESCE(sum(b.on_hand), 0)::bigint AS total_on_hand,
       COALESCE(sum(b.reserved), 0)::bigint AS total_reserved,
       (COALESCE(sum(b.on_hand), 0) - COALESCE(sum(b.reserved), 0)
        - COALESCE(sum(b.safety_buffer), 0))::bigint AS total_available_to_sell,
       (SELECT COALESCE(sum(i.accepted_quantity), 0)::bigint
        FROM receipt_items i JOIN receipts r ON r.id = i.receipt_id
        WHERE i.variant_id IN (SELECT variant_id FROM channel_variants)
          AND r.status <> 'CANCELLED') AS total_received,
       (SELECT COALESCE(sum(GREATEST(i.expected_quantity - i.received_quantity, 0)), 0)::bigint
        FROM receipt_items i JOIN receipts r ON r.id = i.receipt_id
        WHERE i.variant_id IN (SELECT variant_id FROM channel_variants)
          AND r.status IN ('DRAFT','PARTIALLY_RECEIVED')) AS pending_inbound,
       (SELECT COALESCE(sum(oi.quantity), 0)::bigint
        FROM order_items oi JOIN orders o ON o.id = oi.order_id
        JOIN channels c ON c.code = o.channel_code
        WHERE c.id = sqlc.arg(channel_id)::text::uuid
          AND oi.variant_id IN (SELECT variant_id FROM channel_variants)
          AND o.status = 'packed') AS awaiting_shipment,
       (SELECT COALESCE(sum(oi.quantity), 0)::bigint
        FROM order_items oi JOIN orders o ON o.id = oi.order_id
        JOIN channels c ON c.code = o.channel_code
        WHERE c.id = sqlc.arg(channel_id)::text::uuid
          AND oi.variant_id IN (SELECT variant_id FROM channel_variants)
          AND o.status = 'shipped') AS in_transit,
       (SELECT COALESCE(sum(ri.requested_quantity), 0)::bigint
        FROM order_return_items ri JOIN order_items oi ON oi.id = ri.order_item_id
        JOIN orders o ON o.id = oi.order_id JOIN channels c ON c.code = o.channel_code
        JOIN order_returns ret ON ret.id = ri.return_id
        WHERE c.id = sqlc.arg(channel_id)::text::uuid
          AND oi.variant_id IN (SELECT variant_id FROM channel_variants)
          AND ret.status IN ('requested','received')) AS pending_return
FROM channel_variants cv
LEFT JOIN inventory_balances b ON b.variant_id = cv.variant_id;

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
--
-- pushed_quantity is the AVAILABLE-TO-SELL figure that was actually sent. pushed_on_hand is
-- dual-written with the same push's gross on_hand so a reader that only knows the old column
-- still sees the number it always did; quantity_basis='ats' marks which of the two the
-- comparison must use. Neither is the channel's answer — that is RecordListingReport.
UPDATE channel_listings l
SET pushed_version = sqlc.arg(pushed_version)::bigint,
    pushed_allocation_revision = sqlc.arg(allocation_revision)::bigint,
    pushed_quantity = sqlc.arg(pushed_quantity)::bigint,
    pushed_on_hand = sqlc.arg(pushed_on_hand)::bigint,
    quantity_basis = 'ats',
    pushed_at = clock_timestamp(),
    updated_at = clock_timestamp()
FROM inventory_balances b,variant_allocation_state s
WHERE l.id = sqlc.arg(listing_id)::text::uuid
  AND b.variant_id=l.variant_id AND b.version=sqlc.arg(pushed_version)::bigint
  AND s.variant_id=l.variant_id AND s.current_revision=sqlc.arg(allocation_revision)::bigint
  AND s.core_version=b.version
  AND l.target_allocation_revision=s.current_revision
  AND l.target_version=b.version
  AND l.target_quantity=sqlc.arg(pushed_quantity)::bigint
  AND l.pushed_version<=b.version AND l.pushed_allocation_revision<=s.current_revision
RETURNING l.id::text AS id, l.channel_id::text AS channel_id, l.variant_id::text AS variant_id,
    pushed_version, pushed_quantity, pushed_on_hand;

-- name: RecordListingReport :one
-- What the channel says it has, on the basis it was told to hold: reported_quantity is the
-- channel's own answer and is deliberately NOT written into pushed_quantity. A channel can
-- accept a write and still hold a different number, and copying the acknowledgement over the
-- pushed figure would make the drift detector mark its own homework.
UPDATE channel_listings
SET reported_quantity = sqlc.arg(reported_quantity)::bigint,
    reported_at = clock_timestamp(),
    updated_at = clock_timestamp()
WHERE id = sqlc.arg(listing_id)::text::uuid
  AND quantity_basis = 'ats'
  AND pushed_version = sqlc.arg(report_version)::bigint
  AND pushed_allocation_revision = sqlc.arg(allocation_revision)::bigint
  AND target_allocation_revision = sqlc.arg(allocation_revision)::bigint
  AND EXISTS (SELECT 1 FROM variant_allocation_state s WHERE s.variant_id=channel_listings.variant_id
      AND s.current_revision=sqlc.arg(allocation_revision)::bigint AND s.core_version=sqlc.arg(report_version)::bigint)
RETURNING id::text AS id, channel_id::text AS channel_id, variant_id::text AS variant_id,
    reported_quantity, reported_at;

-- name: ListDriftedListings :many
-- The reconciliation scan: every listed mapping where the channel's last answer, what we last
-- sent it, and what the core holds now are not all the same number — compared on the basis the
-- row was written with. An ATS row is compared against the core's available-to-sell; a legacy
-- row is compared against the core's gross on_hand, exactly as it always was. Mixing the two
-- would report every pre-migration row as drift the moment this shipped.
SELECT l.id::text AS id, l.channel_id::text AS channel_id, l.variant_id::text AS variant_id,
       l.external_sku, v.sku AS canonical_sku,
       l.pushed_on_hand, l.reported_on_hand, l.pushed_quantity, l.reported_quantity,
       l.target_quantity, l.target_version, l.quantity_basis, b.on_hand AS core_on_hand,
       (b.on_hand - b.reserved - b.safety_buffer)::bigint AS core_available_to_sell,
       l.pushed_version, b.version AS core_version
FROM channel_listings l
JOIN product_variants v ON v.id = l.variant_id
JOIN inventory_balances b ON b.variant_id = l.variant_id
WHERE l.listed AND l.allocation_state IN ('participating','leaving')
  AND (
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
  )
ORDER BY v.sku, l.id;

-- name: TouchChannelSync :one
UPDATE channels
SET status = sqlc.arg(status)::text,
    last_sync_at = clock_timestamp(),
    last_error = sqlc.narg(last_error)::text,
    updated_at = clock_timestamp()
WHERE id = sqlc.arg(channel_id)::text::uuid
RETURNING id::text AS id, code, status, last_sync_at, last_error;
