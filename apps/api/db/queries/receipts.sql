-- name: InsertReceipt :one
INSERT INTO receipts (
    receipt_number, supplier_name, reference_number, note,
    created_by_user_id, created_by_email
)
VALUES (
    sqlc.arg(receipt_number)::text,
    sqlc.arg(supplier_name)::text,
    sqlc.arg(reference_number)::text,
    sqlc.arg(note)::text,
    sqlc.narg(created_by_user_id)::uuid,
    sqlc.arg(created_by_email)::text
)
RETURNING id::text, receipt_number, supplier_name, reference_number, status, note,
    created_by_user_id::text, created_by_email, cancelled_reason, version,
    created_at, updated_at, received_at;

-- name: InsertReceiptItem :one
INSERT INTO receipt_items (
    receipt_id, variant_id, sku, product_name, expected_quantity, unit_cost_minor
)
VALUES (
    sqlc.arg(receipt_id)::text::uuid,
    sqlc.arg(variant_id)::text::uuid,
    sqlc.arg(sku)::text,
    sqlc.arg(product_name)::text,
    sqlc.arg(expected_quantity)::integer,
    sqlc.narg(unit_cost_minor)::bigint
)
RETURNING id::text, receipt_id::text, variant_id::text, sku, product_name,
    expected_quantity, received_quantity, accepted_quantity, rejected_quantity,
    unit_cost_minor, created_at;

-- name: GetReceipt :one
SELECT r.id::text AS id, r.receipt_number, r.supplier_name, r.reference_number, r.status, r.note,
       r.created_by_user_id::text AS created_by_user_id, r.created_by_email, r.cancelled_reason,
       r.version,
       r.created_at, r.updated_at, r.received_at,
       COALESCE(
           (SELECT jsonb_agg(jsonb_build_object(
               'id', i.id, 'receipt_id', i.receipt_id, 'variant_id', i.variant_id,
               'sku', i.sku, 'product_name', i.product_name,
               'expected_quantity', i.expected_quantity,
               'unit_cost_minor', i.unit_cost_minor,
               'received_quantity', i.received_quantity,
               'accepted_quantity', i.accepted_quantity,
               'rejected_quantity', i.rejected_quantity,
               'created_at', i.created_at)
            ORDER BY i.sku)
            FROM receipt_items i WHERE i.receipt_id = r.id), '[]'::jsonb
       ) AS items,
       COALESCE(
           (SELECT jsonb_agg(jsonb_build_object(
               'id', e.id, 'receipt_id', e.receipt_id, 'batch_number', e.batch_number,
               'actor_user_id', e.actor_user_id, 'actor_email', e.actor_email,
               'note', e.note, 'created_at', e.created_at,
               'items', COALESCE(
                   (SELECT jsonb_agg(jsonb_build_object(
                       'id', ei.id, 'receipt_item_id', ei.receipt_item_id,
                       'variant_id', ei.variant_id, 'sku', ei.sku,
                       'accepted_quantity', ei.accepted_quantity,
                       'rejected_quantity', ei.rejected_quantity,
                       'rejection_reason', ei.rejection_reason,
                       'on_hand_before', ei.on_hand_before,
                       'on_hand_after', ei.on_hand_after)
                    ORDER BY ei.sku)
                    FROM receipt_event_items ei WHERE ei.event_id = e.id), '[]'::jsonb
               ))
            ORDER BY e.batch_number DESC)
            FROM receipt_events e WHERE e.receipt_id = r.id), '[]'::jsonb
       ) AS events
FROM receipts r
WHERE r.id = sqlc.arg(receipt_id)::text::uuid;

-- name: GetReceiptForUpdate :one
SELECT r.id::text AS id, r.receipt_number, r.supplier_name, r.reference_number, r.status, r.note,
       r.created_by_user_id::text AS created_by_user_id, r.created_by_email, r.cancelled_reason,
       r.version,
       r.created_at, r.updated_at, r.received_at
FROM receipts r
WHERE r.id = sqlc.arg(receipt_id)::text::uuid
FOR UPDATE;

-- name: ListReceipts :many
SELECT r.id::text AS id, r.receipt_number, r.supplier_name, r.reference_number, r.status, r.note,
       r.created_by_user_id::text AS created_by_user_id, r.created_by_email, r.cancelled_reason,
       r.version,
       r.created_at, r.updated_at, r.received_at,
       (SELECT count(*)::integer FROM receipt_items i WHERE i.receipt_id = r.id) AS item_count,
       (SELECT COALESCE(sum(expected_quantity), 0)::integer FROM receipt_items i WHERE i.receipt_id = r.id) AS total_expected,
       (SELECT COALESCE(sum(received_quantity), 0)::integer FROM receipt_items i WHERE i.receipt_id = r.id) AS total_received
FROM receipts r
WHERE (r.created_at, r.id) < (sqlc.arg(cursor_created_at)::timestamptz, sqlc.arg(cursor_id)::text::uuid)
  AND (sqlc.narg(status_filter)::text IS NULL OR r.status = sqlc.narg(status_filter)::text)
  AND (sqlc.narg(query)::text IS NULL OR r.receipt_number ILIKE '%' || sqlc.narg(query)::text || '%' OR r.supplier_name ILIKE '%' || sqlc.narg(query)::text || '%')
ORDER BY r.created_at DESC, r.id DESC
LIMIT sqlc.arg(page_limit)::integer;

-- name: ListReceiptItems :many
SELECT id::text, receipt_id::text, variant_id::text, sku, product_name,
       expected_quantity, received_quantity, accepted_quantity, rejected_quantity,
       unit_cost_minor, created_at
FROM receipt_items
WHERE receipt_id = sqlc.arg(receipt_id)::text::uuid
ORDER BY sku, id;

-- name: ListReceiptItemsForUpdate :many
SELECT id::text, receipt_id::text, variant_id::text, sku, product_name,
       expected_quantity, received_quantity, accepted_quantity, rejected_quantity,
       unit_cost_minor, created_at
FROM receipt_items
WHERE receipt_id = sqlc.arg(receipt_id)::text::uuid
ORDER BY variant_id
FOR UPDATE;

-- name: UpdateReceiptItemQuantities :one
UPDATE receipt_items
SET received_quantity = received_quantity + sqlc.arg(received_delta)::integer,
    accepted_quantity = accepted_quantity + sqlc.arg(accepted_delta)::integer,
    rejected_quantity = rejected_quantity + sqlc.arg(rejected_delta)::integer
WHERE id = sqlc.arg(item_id)::text::uuid
  AND received_quantity + sqlc.arg(received_delta)::integer <= expected_quantity
RETURNING id::text, receipt_id::text, variant_id::text, sku, product_name,
    expected_quantity, received_quantity, accepted_quantity, rejected_quantity,
    unit_cost_minor;

-- name: UpdateReceiptStatus :one
UPDATE receipts
SET status = sqlc.arg(status)::text,
    version = version + 1,
    updated_at = clock_timestamp(),
    received_at = COALESCE(sqlc.narg(received_at)::timestamptz, received_at),
    cancelled_reason = COALESCE(sqlc.narg(cancelled_reason)::text, cancelled_reason)
WHERE id = sqlc.arg(receipt_id)::text::uuid
RETURNING id::text, receipt_number, supplier_name, reference_number, status, note,
    created_by_user_id::text, created_by_email, cancelled_reason, version,
    created_at, updated_at, received_at;

-- name: UpdateReceiptDraft :one
UPDATE receipts
SET supplier_name = sqlc.arg(supplier_name)::text,
    reference_number = sqlc.arg(reference_number)::text,
    note = sqlc.arg(note)::text,
    version = version + 1,
    updated_at = clock_timestamp()
WHERE id = sqlc.arg(receipt_id)::text::uuid
  AND status = 'DRAFT'
  AND (sqlc.narg(expected_version)::bigint IS NULL OR version = sqlc.narg(expected_version)::bigint)
RETURNING id::text, receipt_number, supplier_name, reference_number, status, note,
    created_by_user_id::text, created_by_email, cancelled_reason, version,
    created_at, updated_at, received_at;

-- name: DeleteReceiptItem :execrows
DELETE FROM receipt_items
WHERE id = sqlc.arg(item_id)::text::uuid AND receipt_id = sqlc.arg(receipt_id)::text::uuid;

-- name: DeleteReceiptItems :execrows
DELETE FROM receipt_items
WHERE receipt_id = sqlc.arg(receipt_id)::text::uuid;

-- name: InsertReceiptAudit :one
INSERT INTO receipt_audit (
    receipt_id, action, actor_user_id, actor_email, changes
)
VALUES (
    sqlc.arg(receipt_id)::text::uuid,
    sqlc.arg(action)::text,
    sqlc.narg(actor_user_id)::uuid,
    sqlc.arg(actor_email)::text,
    sqlc.arg(changes)::jsonb
)
RETURNING id::text, receipt_id::text, action, actor_user_id::text, actor_email, changes, created_at;

-- name: ListReceiptAudit :many
SELECT id::text, receipt_id::text, action, actor_user_id::text, actor_email, changes, created_at
FROM receipt_audit
WHERE receipt_id = sqlc.arg(receipt_id)::text::uuid
ORDER BY created_at DESC, id DESC;

-- name: GetNextReceiptBatchNumber :one
SELECT COALESCE(max(batch_number), 0)::integer + 1 AS next_batch
FROM receipt_events
WHERE receipt_id = sqlc.arg(receipt_id)::text::uuid;

-- name: InsertReceiptEvent :one
INSERT INTO receipt_events (
    receipt_id, batch_number, actor_user_id, actor_email, note
)
VALUES (
    sqlc.arg(receipt_id)::text::uuid,
    sqlc.arg(batch_number)::integer,
    sqlc.narg(actor_user_id)::uuid,
    sqlc.arg(actor_email)::text,
    sqlc.arg(note)::text
)
RETURNING id::text, receipt_id::text, batch_number, actor_user_id::text, actor_email, note, created_at;

-- name: InsertReceiptEventItem :one
INSERT INTO receipt_event_items (
    event_id, receipt_item_id, variant_id, sku,
    accepted_quantity, rejected_quantity, rejection_reason,
    on_hand_before, on_hand_after
)
VALUES (
    sqlc.arg(event_id)::text::uuid,
    sqlc.arg(receipt_item_id)::text::uuid,
    sqlc.arg(variant_id)::text::uuid,
    sqlc.arg(sku)::text,
    sqlc.arg(accepted_quantity)::integer,
    sqlc.arg(rejected_quantity)::integer,
    sqlc.arg(rejection_reason)::text,
    sqlc.arg(on_hand_before)::bigint,
    sqlc.arg(on_hand_after)::bigint
)
RETURNING id::text, event_id::text, receipt_item_id::text, variant_id::text, sku,
    accepted_quantity, rejected_quantity, rejection_reason, on_hand_before, on_hand_after;

-- name: IncreaseOnHand :one
UPDATE inventory_balances
SET on_hand = on_hand + sqlc.arg(accepted_quantity)::bigint,
    version = version + 1,
    updated_at = clock_timestamp()
WHERE variant_id = sqlc.arg(variant_id)::text::uuid
RETURNING on_hand, reserved, safety_buffer, version,
    (on_hand::bigint - reserved::bigint - safety_buffer::bigint)::bigint AS available_to_sell;
