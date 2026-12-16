-- name: InsertInboundEvent :one
INSERT INTO inbound_order_events (
    shop_id, channel_id, external_order_id, external_event_id, event_type,
    external_status, event_timestamp, currency, payload, payload_fingerprint
)
VALUES (sqlc.arg(shop_id)::text::uuid, sqlc.arg(channel_id)::text::uuid,
        sqlc.arg(external_order_id)::text, sqlc.arg(external_event_id)::text,
        sqlc.arg(event_type)::text, sqlc.arg(external_status)::text,
        sqlc.arg(event_timestamp)::timestamptz, sqlc.arg(currency)::text,
        sqlc.arg(payload)::jsonb, sqlc.arg(payload_fingerprint)::text)
ON CONFLICT (shop_id, channel_id, external_event_id) DO NOTHING
RETURNING id::text, shop_id::text, channel_id::text, external_order_id, external_event_id,
    event_type, external_status, event_timestamp, currency, payload, payload_fingerprint,
    status, COALESCE(internal_order_id::text, '')::text AS internal_order_id, missing_listings,
    rejection_reason, reason_code, created_at, processed_at;

-- name: GetInboundEventForUpdate :one
SELECT id::text, shop_id::text, channel_id::text, external_order_id, external_event_id,
       event_type, external_status, event_timestamp, currency, payload, payload_fingerprint,
       status, COALESCE(internal_order_id::text, '')::text AS internal_order_id, missing_listings,
       rejection_reason, reason_code, created_at, processed_at
FROM inbound_order_events
WHERE shop_id = sqlc.arg(shop_id)::text::uuid
  AND channel_id = sqlc.arg(channel_id)::text::uuid
  AND external_event_id = sqlc.arg(external_event_id)::text
FOR UPDATE;

-- name: GetInboundEventByID :one
SELECT id::text, shop_id::text, channel_id::text, external_order_id, external_event_id,
       event_type, external_status, event_timestamp, currency, payload, payload_fingerprint,
       status, COALESCE(internal_order_id::text, '')::text AS internal_order_id, missing_listings,
       rejection_reason, reason_code, created_at, processed_at
FROM inbound_order_events
WHERE id = sqlc.arg(id)::text::uuid;

-- name: GetInboundEventByIDForUpdate :one
SELECT id::text, shop_id::text, channel_id::text, external_order_id, external_event_id,
       event_type, external_status, event_timestamp, currency, payload, payload_fingerprint,
        status, COALESCE(internal_order_id::text, '')::text AS internal_order_id, missing_listings,
        rejection_reason, reason_code, created_at, processed_at
FROM inbound_order_events
WHERE id = sqlc.arg(id)::text::uuid
FOR UPDATE;

-- name: UpdateInboundEvent :one
UPDATE inbound_order_events
SET status = sqlc.arg(status)::text,
    internal_order_id = sqlc.narg(internal_order_id)::text::uuid,
    missing_listings = sqlc.arg(missing_listings)::jsonb,
    rejection_reason = sqlc.narg(rejection_reason)::text,
    reason_code = sqlc.narg(reason_code)::text,
    processed_at = CASE WHEN sqlc.arg(status)::text = 'processed' THEN clock_timestamp() ELSE NULL END
WHERE id = sqlc.arg(id)::text::uuid
RETURNING id::text, shop_id::text, channel_id::text, external_order_id, external_event_id,
    event_type, external_status, event_timestamp, currency, payload, payload_fingerprint,
    status, COALESCE(internal_order_id::text, '')::text AS internal_order_id, missing_listings,
    rejection_reason, reason_code, created_at, processed_at;

-- name: ResolveInboundListing :one
SELECT l.id::text AS listing_id, l.channel_id::text AS channel_id,
       l.variant_id::text AS variant_id, l.external_sku, l.external_variant_id,
       l.listed, c.shop_id::text AS shop_id, c.code AS channel_code, c.status AS channel_status,
       v.sku, v.is_active, v.price_minor, p.name AS product_name, p.currency, p.status AS product_status
FROM channel_listings l
JOIN channels c ON c.id = l.channel_id
JOIN product_variants v ON v.id = l.variant_id
JOIN products p ON p.id = v.product_id
WHERE c.id = sqlc.arg(channel_id)::text::uuid
  AND c.shop_id = sqlc.arg(shop_id)::text::uuid
  AND listing_inbound_identity_verified(l.id)
  AND (l.external_sku=v.sku OR onboarding_variant_write_allowed(l.channel_id,l.variant_id))
  AND (sqlc.narg(external_product_id)::text IS NULL OR l.external_product_id=sqlc.narg(external_product_id)::text)
  AND (l.external_sku=v.sku OR (sqlc.narg(external_product_id)::text IS NOT NULL AND sqlc.narg(external_variant_id)::text IS NOT NULL))
  AND (sqlc.narg(external_listing_id)::text IS NULL
       OR l.external_sku = sqlc.narg(external_listing_id)::text)
  AND (sqlc.narg(external_variant_id)::text IS NULL
       OR l.external_variant_id = sqlc.narg(external_variant_id)::text);

-- name: ResolveReviewedInboundListing :one
SELECT l.id::text AS listing_id, l.channel_id::text AS channel_id,
       l.variant_id::text AS variant_id, l.external_sku, l.external_variant_id,
       l.listed, c.shop_id::text AS shop_id, c.code AS channel_code, c.status AS channel_status,
       v.sku, v.is_active, v.price_minor, p.name AS product_name, p.currency, p.status AS product_status
FROM channel_listings l
JOIN channels c ON c.id = l.channel_id
JOIN product_variants v ON v.id = l.variant_id
JOIN products p ON p.id = v.product_id
WHERE c.id = sqlc.arg(channel_id)::text::uuid
  AND c.shop_id = sqlc.arg(shop_id)::text::uuid
  AND listing_identity_verified(l.id)
  AND (sqlc.narg(external_product_id)::text IS NULL OR l.external_product_id=sqlc.narg(external_product_id)::text)
  AND (l.external_sku=v.sku OR (sqlc.narg(external_product_id)::text IS NOT NULL AND sqlc.narg(external_variant_id)::text IS NOT NULL))
  AND (sqlc.narg(external_listing_id)::text IS NULL
       OR l.external_sku = sqlc.narg(external_listing_id)::text)
  AND (sqlc.narg(external_variant_id)::text IS NULL
       OR l.external_variant_id = sqlc.narg(external_variant_id)::text);

-- name: GetInboundChannel :one
SELECT id::text, shop_id::text, code, status
FROM channels
WHERE id = sqlc.arg(channel_id)::text::uuid
  AND shop_id = sqlc.arg(shop_id)::text::uuid
FOR UPDATE;

-- name: LockInboundOrderIdentity :exec
SELECT pg_advisory_xact_lock(hashtextextended(
    jsonb_build_array(
        sqlc.arg(shop_id)::text,
        sqlc.arg(channel_id)::text,
        sqlc.arg(external_order_id)::text
    )::text, 0));

-- name: GetInboundOrder :one
SELECT o.id::text, o.reference, o.external_id, o.channel_code, o.status, o.payment_status,
       o.shop_id::text AS shop_id, o.channel_id::text AS channel_id,
       o.fulfillment_status, o.customer_name, o.customer_phone, o.currency, o.item_count,
       o.total_minor, o.placed_at, o.updated_at, o.cancelled_reason
FROM orders o
WHERE o.shop_id = sqlc.arg(shop_id)::text::uuid
  AND o.channel_id = sqlc.arg(channel_id)::text::uuid
  AND o.external_id = sqlc.arg(external_order_id)::text;

-- name: ListInboundOrderItems :many
SELECT variant_id::text AS variant_id, sku, quantity
FROM order_items
WHERE order_id = sqlc.arg(order_id)::text::uuid
ORDER BY sku;

-- name: ListPendingInboundCancellations :many
SELECT id::text, shop_id::text, channel_id::text, external_order_id, external_event_id,
       event_type, external_status, event_timestamp, currency, payload, payload_fingerprint,
        status, COALESCE(internal_order_id::text, '')::text AS internal_order_id, missing_listings,
        rejection_reason, reason_code, created_at, processed_at
FROM inbound_order_events
WHERE shop_id = sqlc.arg(shop_id)::text::uuid
  AND channel_id = sqlc.arg(channel_id)::text::uuid
  AND external_order_id = sqlc.arg(external_order_id)::text
  AND event_type = 'cancelled'
   AND status = 'quarantined'
   AND reason_code = 'cancellation_before_creation'
ORDER BY created_at, id
FOR UPDATE;
