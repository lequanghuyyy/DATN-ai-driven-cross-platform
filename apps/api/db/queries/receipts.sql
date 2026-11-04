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
    created_by_user_id::text, created_by_email, cancelled_reason,
    closed_short_reason, COALESCE(closed_short_by_user_id::text, ''::text)::text AS closed_short_by_user_id,
    closed_short_by_email, closed_short_at, version,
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
       r.closed_short_reason, COALESCE(r.closed_short_by_user_id::text, ''::text)::text AS closed_short_by_user_id,
       r.closed_short_by_email, r.closed_short_at,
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
       ) AS events,
       COALESCE(
           (SELECT jsonb_agg(jsonb_build_object(
               'id', rj.id, 'receipt_id', rj.receipt_id, 'receipt_item_id', rj.receipt_item_id,
               'event_id', rj.event_id, 'variant_id', rj.variant_id, 'sku', rj.sku,
               'product_name', rj.product_name, 'rejected_quantity', rj.rejected_quantity,
               'rejection_reason', rj.rejection_reason, 'status', rj.status,
               'replacement_requested_quantity', rj.replacement_requested_quantity,
               'replacement_accepted_quantity', rj.replacement_accepted_quantity,
               'replacement_rejected_quantity', rj.replacement_rejected_quantity,
               'returned_quantity', rj.returned_quantity, 'closed_quantity', rj.closed_quantity,
               'created_by_user_id', rj.created_by_user_id, 'created_by_email', rj.created_by_email,
               'created_at', rj.created_at, 'updated_at', rj.updated_at,
               'actions', COALESCE(
                   (SELECT jsonb_agg(jsonb_build_object(
                       'id', a.id, 'rejection_id', a.rejection_id, 'receipt_id', a.receipt_id,
                       'action_type', a.action_type, 'quantity', a.quantity,
                       'accepted_quantity', a.accepted_quantity, 'rejected_quantity', a.rejected_quantity,
                       'rejection_reason', a.rejection_reason, 'note', a.note,
                       'actor_user_id', a.actor_user_id, 'actor_email', a.actor_email,
                       'created_at', a.created_at)
                    ORDER BY a.created_at ASC)
                    FROM receipt_rejection_actions a WHERE a.rejection_id = rj.id), '[]'::jsonb
               ))
            ORDER BY rj.created_at ASC)
            FROM receipt_rejections rj WHERE rj.receipt_id = r.id), '[]'::jsonb
       ) AS rejections,
       COALESCE(
           (SELECT jsonb_agg(jsonb_build_object(
               'id', att.id, 'receipt_id', att.receipt_id, 'file_name', att.file_name,
               'mime_type', att.mime_type, 'byte_size', att.byte_size, 'sha256', att.sha256,
               'description', att.description, 'uploaded_by_user_id', att.uploaded_by_user_id,
               'uploaded_by_email', att.uploaded_by_email, 'created_at', att.created_at)
            ORDER BY att.created_at DESC)
            FROM receipt_attachments att WHERE att.receipt_id = r.id AND att.deleted_at IS NULL), '[]'::jsonb
       ) AS attachments
FROM receipts r
WHERE r.id = sqlc.arg(receipt_id)::text::uuid;

-- name: GetReceiptForUpdate :one
SELECT r.id::text AS id, r.receipt_number, r.supplier_name, r.reference_number, r.status, r.note,
       r.created_by_user_id::text AS created_by_user_id, r.created_by_email, r.cancelled_reason,
       r.closed_short_reason, COALESCE(r.closed_short_by_user_id::text, ''::text)::text AS closed_short_by_user_id,
       r.closed_short_by_email, r.closed_short_at,
       r.version,
       r.created_at, r.updated_at, r.received_at
FROM receipts r
WHERE r.id = sqlc.arg(receipt_id)::text::uuid
FOR UPDATE;

-- name: ListReceipts :many
SELECT r.id::text AS id, r.receipt_number, r.supplier_name, r.reference_number, r.status, r.note,
       r.created_by_user_id::text AS created_by_user_id, r.created_by_email, r.cancelled_reason,
       r.closed_short_reason, r.closed_short_by_email, r.closed_short_at,
       r.version,
       r.created_at, r.updated_at, r.received_at,
       (SELECT count(*)::integer FROM receipt_items i WHERE i.receipt_id = r.id) AS item_count,
       (SELECT COALESCE(sum(expected_quantity), 0)::integer FROM receipt_items i WHERE i.receipt_id = r.id) AS total_expected,
       (SELECT COALESCE(sum(received_quantity), 0)::integer FROM receipt_items i WHERE i.receipt_id = r.id) AS total_received,
       (SELECT COALESCE(sum(accepted_quantity), 0)::integer FROM receipt_items i WHERE i.receipt_id = r.id) AS total_accepted,
       (SELECT COALESCE(sum(rejected_quantity), 0)::integer FROM receipt_items i WHERE i.receipt_id = r.id) AS total_rejected,
       (SELECT COALESCE(sum(expected_quantity - received_quantity), 0)::integer FROM receipt_items i WHERE i.receipt_id = r.id) AS total_remaining,
       (SELECT count(*)::integer FROM receipt_rejections rj WHERE rj.receipt_id = r.id AND rj.status NOT IN ('RESOLVED', 'CLOSED', 'RETURNED')) AS pending_rejection_count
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
    created_by_user_id::text, created_by_email, cancelled_reason,
    closed_short_reason, COALESCE(closed_short_by_user_id::text, ''::text)::text AS closed_short_by_user_id,
    closed_short_by_email, closed_short_at, version,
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
    created_by_user_id::text, created_by_email, cancelled_reason,
    closed_short_reason, COALESCE(closed_short_by_user_id::text, ''::text)::text AS closed_short_by_user_id,
    closed_short_by_email, closed_short_at, version,
    created_at, updated_at, received_at;

-- name: CloseShortReceipt :one
UPDATE receipts
SET status = 'CLOSED_SHORT',
    closed_short_reason = sqlc.arg(closed_short_reason)::text,
    closed_short_by_user_id = sqlc.narg(closed_short_by_user_id)::uuid,
    closed_short_by_email = sqlc.arg(closed_short_by_email)::text,
    closed_short_at = clock_timestamp(),
    version = version + 1,
    updated_at = clock_timestamp()
WHERE id = sqlc.arg(receipt_id)::text::uuid
  AND status = 'PARTIALLY_RECEIVED'
  AND (sqlc.narg(expected_version)::bigint IS NULL OR version = sqlc.narg(expected_version)::bigint)
RETURNING id::text, receipt_number, supplier_name, reference_number, status, note,
    created_by_user_id::text, created_by_email, cancelled_reason,
    closed_short_reason, COALESCE(closed_short_by_user_id::text, ''::text)::text AS closed_short_by_user_id,
    closed_short_by_email, closed_short_at, version,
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

-- name: GetBalanceForUpdate :one
SELECT on_hand, reserved, safety_buffer, version,
    (on_hand::bigint - reserved::bigint - safety_buffer::bigint)::bigint AS available_to_sell
FROM inventory_balances
WHERE variant_id = sqlc.arg(variant_id)::text::uuid
FOR UPDATE;

-- name: GetBalance :one
SELECT on_hand, reserved, safety_buffer, version,
    (on_hand::bigint - reserved::bigint - safety_buffer::bigint)::bigint AS available_to_sell
FROM inventory_balances
WHERE variant_id = sqlc.arg(variant_id)::text::uuid;

-- name: IncreaseOnHand :one
UPDATE inventory_balances
SET on_hand = on_hand + sqlc.arg(accepted_quantity)::bigint,
    version = version + 1,
    updated_at = clock_timestamp()
WHERE variant_id = sqlc.arg(variant_id)::text::uuid
RETURNING on_hand, reserved, safety_buffer, version,
    (on_hand::bigint - reserved::bigint - safety_buffer::bigint)::bigint AS available_to_sell;

-- name: InsertReceiptRejection :one
INSERT INTO receipt_rejections (
    receipt_id, receipt_item_id, event_id, variant_id, sku, product_name,
    rejected_quantity, rejection_reason, status,
    created_by_user_id, created_by_email
)
VALUES (
    sqlc.arg(receipt_id)::text::uuid,
    sqlc.arg(receipt_item_id)::text::uuid,
    sqlc.arg(event_id)::text::uuid,
    sqlc.arg(variant_id)::text::uuid,
    sqlc.arg(sku)::text,
    sqlc.arg(product_name)::text,
    sqlc.arg(rejected_quantity)::integer,
    sqlc.arg(rejection_reason)::text,
    sqlc.arg(status)::text,
    sqlc.narg(created_by_user_id)::uuid,
    sqlc.arg(created_by_email)::text
)
RETURNING id::text, receipt_id::text, receipt_item_id::text, event_id::text,
    variant_id::text, sku, product_name, rejected_quantity, rejection_reason,
    status, replacement_requested_quantity, replacement_accepted_quantity,
    replacement_rejected_quantity, returned_quantity, closed_quantity,
    created_by_user_id::text, created_by_email, created_at, updated_at;

-- name: GetReceiptRejectionForUpdate :one
SELECT id::text, receipt_id::text, receipt_item_id::text, event_id::text,
    variant_id::text, sku, product_name, rejected_quantity, rejection_reason,
    status, replacement_requested_quantity, replacement_accepted_quantity,
    replacement_rejected_quantity, returned_quantity, closed_quantity,
    created_by_user_id::text, created_by_email, created_at, updated_at
FROM receipt_rejections
WHERE id = sqlc.arg(rejection_id)::text::uuid
FOR UPDATE;

-- name: UpdateReceiptRejection :one
UPDATE receipt_rejections
SET status = sqlc.arg(status)::text,
    replacement_requested_quantity = sqlc.arg(replacement_requested_quantity)::integer,
    replacement_accepted_quantity = sqlc.arg(replacement_accepted_quantity)::integer,
    replacement_rejected_quantity = sqlc.arg(replacement_rejected_quantity)::integer,
    returned_quantity = sqlc.arg(returned_quantity)::integer,
    closed_quantity = sqlc.arg(closed_quantity)::integer,
    updated_at = clock_timestamp()
WHERE id = sqlc.arg(rejection_id)::text::uuid
RETURNING id::text, receipt_id::text, receipt_item_id::text, event_id::text,
    variant_id::text, sku, product_name, rejected_quantity, rejection_reason,
    status, replacement_requested_quantity, replacement_accepted_quantity,
    replacement_rejected_quantity, returned_quantity, closed_quantity,
    created_by_user_id::text, created_by_email, created_at, updated_at;

-- name: InsertReceiptRejectionAction :one
INSERT INTO receipt_rejection_actions (
    rejection_id, receipt_id, action_type, quantity, accepted_quantity,
    rejected_quantity, rejection_reason, note, actor_user_id, actor_email
)
VALUES (
    sqlc.arg(rejection_id)::text::uuid,
    sqlc.arg(receipt_id)::text::uuid,
    sqlc.arg(action_type)::text,
    sqlc.arg(quantity)::integer,
    sqlc.arg(accepted_quantity)::integer,
    sqlc.arg(rejected_quantity)::integer,
    sqlc.arg(rejection_reason)::text,
    sqlc.arg(note)::text,
    sqlc.narg(actor_user_id)::uuid,
    sqlc.arg(actor_email)::text
)
RETURNING id::text, rejection_id::text, receipt_id::text, action_type, quantity,
    accepted_quantity, rejected_quantity, rejection_reason, note,
    actor_user_id::text, actor_email, created_at;

-- name: ListReceiptRejections :many
SELECT rj.id::text AS id, rj.receipt_id::text AS receipt_id, rj.receipt_item_id::text AS receipt_item_id,
    rj.event_id::text AS event_id, rj.variant_id::text AS variant_id, rj.sku, rj.product_name,
    rj.rejected_quantity, rj.rejection_reason, rj.status,
    rj.replacement_requested_quantity, rj.replacement_accepted_quantity,
    rj.replacement_rejected_quantity, rj.returned_quantity, rj.closed_quantity,
    COALESCE(rj.created_by_user_id::text, '')::text AS created_by_user_id,
    rj.created_by_email, rj.created_at, rj.updated_at,
    COALESCE(
        (SELECT jsonb_agg(jsonb_build_object(
            'id', a.id, 'rejection_id', a.rejection_id, 'receipt_id', a.receipt_id,
            'action_type', a.action_type, 'quantity', a.quantity,
            'accepted_quantity', a.accepted_quantity, 'rejected_quantity', a.rejected_quantity,
            'rejection_reason', a.rejection_reason, 'note', a.note,
            'actor_user_id', a.actor_user_id, 'actor_email', a.actor_email,
            'created_at', a.created_at)
         ORDER BY a.created_at ASC)
         FROM receipt_rejection_actions a WHERE a.rejection_id = rj.id), '[]'::jsonb
    ) AS actions
FROM receipt_rejections rj
WHERE rj.receipt_id = sqlc.arg(receipt_id)::text::uuid
ORDER BY rj.created_at ASC, rj.id ASC;

-- name: InsertReceiptAttachment :one
INSERT INTO receipt_attachments (
    receipt_id, file_name, mime_type, byte_size, sha256, file_data,
    description, uploaded_by_user_id, uploaded_by_email
)
VALUES (
    sqlc.arg(receipt_id)::text::uuid,
    sqlc.arg(file_name)::text,
    sqlc.arg(mime_type)::text,
    sqlc.arg(byte_size)::integer,
    sqlc.arg(sha256)::text,
    sqlc.arg(file_data)::bytea,
    sqlc.arg(description)::text,
    sqlc.narg(uploaded_by_user_id)::uuid,
    sqlc.arg(uploaded_by_email)::text
)
RETURNING id::text, receipt_id::text, file_name, mime_type, byte_size, sha256,
    description, uploaded_by_user_id::text, uploaded_by_email, created_at;

-- name: ListReceiptAttachments :many
SELECT id::text, receipt_id::text, file_name, mime_type, byte_size, sha256,
    description, uploaded_by_user_id::text, uploaded_by_email, created_at
FROM receipt_attachments
WHERE receipt_id = sqlc.arg(receipt_id)::text::uuid
  AND deleted_at IS NULL
ORDER BY created_at DESC, id DESC;

-- name: GetReceiptAttachmentContent :one
SELECT id::text, receipt_id::text, file_name, mime_type, byte_size, sha256,
    description, file_data, uploaded_by_user_id::text, uploaded_by_email, created_at
FROM receipt_attachments
WHERE id = sqlc.arg(attachment_id)::text::uuid
  AND receipt_id = sqlc.arg(receipt_id)::text::uuid
  AND deleted_at IS NULL;

-- name: SoftDeleteReceiptAttachment :one
UPDATE receipt_attachments
SET deleted_at = clock_timestamp()
WHERE id = sqlc.arg(attachment_id)::text::uuid
  AND receipt_id = sqlc.arg(receipt_id)::text::uuid
  AND deleted_at IS NULL
RETURNING id::text, receipt_id::text, file_name, mime_type, byte_size;

-- name: CountReceiptAttachments :one
SELECT count(*)::integer
FROM receipt_attachments
WHERE receipt_id = sqlc.arg(receipt_id)::text::uuid
  AND deleted_at IS NULL;
