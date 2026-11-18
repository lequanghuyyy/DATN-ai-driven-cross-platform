-- Receiving lifecycle completion: closed short status, discrepancy and replacement tracking, attachments.
-- +goose Up

-- 1. Receipts status and closed short columns
ALTER TABLE receipts DROP CONSTRAINT IF EXISTS receipts_status_check;
ALTER TABLE receipts ADD CONSTRAINT receipts_status_check
    CHECK (status IN ('DRAFT', 'PARTIALLY_RECEIVED', 'RECEIVED', 'CLOSED_SHORT', 'CANCELLED'));

ALTER TABLE receipts DROP CONSTRAINT IF EXISTS receipts_received_at_check;
ALTER TABLE receipts ADD CONSTRAINT receipts_received_at_check
    CHECK (
        (status IN ('PARTIALLY_RECEIVED', 'RECEIVED') AND received_at IS NOT NULL)
        OR (status = 'CLOSED_SHORT')
        OR (status IN ('DRAFT', 'CANCELLED') AND received_at IS NULL)
    );

ALTER TABLE receipts ADD COLUMN IF NOT EXISTS closed_short_reason text NOT NULL DEFAULT '';
ALTER TABLE receipts ADD COLUMN IF NOT EXISTS closed_short_by_user_id uuid REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT;
ALTER TABLE receipts ADD COLUMN IF NOT EXISTS closed_short_by_email text NOT NULL DEFAULT '';
ALTER TABLE receipts ADD COLUMN IF NOT EXISTS closed_short_at timestamptz;

ALTER TABLE receipts DROP CONSTRAINT IF EXISTS receipts_close_short_requires_reason;
ALTER TABLE receipts ADD CONSTRAINT receipts_close_short_requires_reason CHECK (
    (status = 'CLOSED_SHORT' AND length(btrim(closed_short_reason)) > 0)
    OR (status <> 'CLOSED_SHORT' AND closed_short_reason = '')
);

-- 2. Receipt rejections table
CREATE TABLE IF NOT EXISTS receipt_rejections (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    receipt_id uuid NOT NULL REFERENCES receipts(id) ON DELETE CASCADE ON UPDATE RESTRICT,
    receipt_item_id uuid NOT NULL REFERENCES receipt_items(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    event_id uuid NOT NULL REFERENCES receipt_events(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    variant_id uuid NOT NULL REFERENCES product_variants(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    sku varchar(64) NOT NULL,
    product_name text NOT NULL DEFAULT '',
    rejected_quantity integer NOT NULL CHECK (rejected_quantity > 0),
    rejection_reason text NOT NULL DEFAULT '',
    status text NOT NULL DEFAULT 'PENDING'
        CHECK (status IN ('PENDING', 'REPLACEMENT_REQUESTED', 'PARTIALLY_REPLACED', 'RESOLVED', 'RETURNED', 'CLOSED')),
    replacement_requested_quantity integer NOT NULL DEFAULT 0 CHECK (replacement_requested_quantity >= 0),
    replacement_accepted_quantity integer NOT NULL DEFAULT 0 CHECK (replacement_accepted_quantity >= 0),
    replacement_rejected_quantity integer NOT NULL DEFAULT 0 CHECK (replacement_rejected_quantity >= 0),
    returned_quantity integer NOT NULL DEFAULT 0 CHECK (returned_quantity >= 0),
    closed_quantity integer NOT NULL DEFAULT 0 CHECK (closed_quantity >= 0),
    created_by_user_id uuid REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    created_by_email text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT receipt_rejections_processed_ceiling CHECK (replacement_requested_quantity + returned_quantity + closed_quantity <= rejected_quantity),
    CONSTRAINT receipt_rejections_replacement_ceiling CHECK (replacement_accepted_quantity + replacement_rejected_quantity <= replacement_requested_quantity)
);

CREATE INDEX IF NOT EXISTS receipt_rejections_receipt ON receipt_rejections(receipt_id, created_at ASC);
CREATE INDEX IF NOT EXISTS receipt_rejections_variant ON receipt_rejections(variant_id);

-- 3. Receipt rejection actions log
CREATE TABLE IF NOT EXISTS receipt_rejection_actions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    rejection_id uuid NOT NULL REFERENCES receipt_rejections(id) ON DELETE CASCADE ON UPDATE RESTRICT,
    receipt_id uuid NOT NULL REFERENCES receipts(id) ON DELETE CASCADE ON UPDATE RESTRICT,
    action_type text NOT NULL CHECK (action_type IN ('REQUEST_REPLACEMENT', 'RECEIVE_REPLACEMENT', 'RETURN_SUPPLIER', 'CLOSE_WITHOUT_REPLACEMENT')),
    quantity integer NOT NULL CHECK (quantity > 0),
    accepted_quantity integer NOT NULL DEFAULT 0 CHECK (accepted_quantity >= 0),
    rejected_quantity integer NOT NULL DEFAULT 0 CHECK (rejected_quantity >= 0),
    rejection_reason text NOT NULL DEFAULT '',
    note text NOT NULL DEFAULT '',
    actor_user_id uuid REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    actor_email text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS receipt_rejection_actions_rejection ON receipt_rejection_actions(rejection_id, created_at ASC);
CREATE INDEX IF NOT EXISTS receipt_rejection_actions_receipt ON receipt_rejection_actions(receipt_id, created_at ASC);

-- Backfill rejections from existing receipt_event_items where rejected_quantity > 0
INSERT INTO receipt_rejections (
    receipt_id, receipt_item_id, event_id, variant_id, sku, product_name,
    rejected_quantity, rejection_reason, status, created_by_user_id, created_by_email, created_at
)
SELECT e.receipt_id, ei.receipt_item_id, e.id, ei.variant_id, ei.sku,
       ri.product_name, ei.rejected_quantity, ei.rejection_reason,
       'PENDING', e.actor_user_id, e.actor_email, e.created_at
FROM receipt_event_items ei
JOIN receipt_events e ON e.id = ei.event_id
JOIN receipt_items ri ON ri.id = ei.receipt_item_id
WHERE ei.rejected_quantity > 0
ON CONFLICT DO NOTHING;

-- 4. Receipt attachments table
CREATE TABLE IF NOT EXISTS receipt_attachments (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    receipt_id uuid NOT NULL REFERENCES receipts(id) ON DELETE CASCADE ON UPDATE RESTRICT,
    file_name varchar(255) NOT NULL,
    mime_type varchar(64) NOT NULL CHECK (mime_type IN ('application/pdf', 'image/jpeg', 'image/png')),
    byte_size integer NOT NULL CHECK (byte_size BETWEEN 1 AND 10485760),
    sha256 char(64) NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    file_data bytea NOT NULL CHECK (octet_length(file_data) BETWEEN 1 AND 10485760),
    description text NOT NULL DEFAULT '' CHECK (length(description) <= 500),
    uploaded_by_user_id uuid REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    uploaded_by_email text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    deleted_at timestamptz
);

CREATE INDEX IF NOT EXISTS receipt_attachments_receipt ON receipt_attachments(receipt_id, created_at DESC) WHERE deleted_at IS NULL;

-- 5. Widen inventory_commands operation check
ALTER TABLE inventory_commands DROP CONSTRAINT IF EXISTS inventory_commands_operation_check;
ALTER TABLE inventory_commands ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN (
        'reserve','sell','release','cancel','expire','adjust','adjust_bulk','order','order_cancel','product_status',
        'variant_update','receipt_create','receipt_receive','receipt_cancel','product_create','product_import',
        'variant_create','order_payment','order_bulk','order_return_create','order_return_receive','order_return_inspect',
        'order_return_cancel','order_return_reject','product_catalog_update','product_media_update',
        'receipt_update',
        'receipt_close_short','receipt_rejection_action','receipt_attachment_upload','receipt_attachment_delete'
    ));

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM receipts WHERE status = 'CLOSED_SHORT') THEN
        RAISE EXCEPTION 'Cannot downgrade while closed short receipts exist';
    END IF;
    IF EXISTS (SELECT 1 FROM receipt_rejections) THEN
        RAISE EXCEPTION 'Cannot downgrade while receipt rejections exist';
    END IF;
    IF EXISTS (SELECT 1 FROM receipt_attachments) THEN
        RAISE EXCEPTION 'Cannot downgrade while receipt attachments exist';
    END IF;
    IF EXISTS (SELECT 1 FROM inventory_commands WHERE operation IN ('receipt_close_short', 'receipt_rejection_action', 'receipt_attachment_upload', 'receipt_attachment_delete')) THEN
        RAISE EXCEPTION 'Cannot downgrade while receiving lifecycle commands exist';
    END IF;
END $$;
-- +goose StatementEnd

ALTER TABLE inventory_commands DROP CONSTRAINT IF EXISTS inventory_commands_operation_check;
ALTER TABLE inventory_commands ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN (
        'reserve','sell','release','cancel','expire','adjust','adjust_bulk','order','order_cancel','product_status',
        'variant_update','receipt_create','receipt_receive','receipt_cancel','product_create','product_import',
        'variant_create','order_payment','order_bulk','order_return_create','order_return_receive','order_return_inspect',
        'order_return_cancel','order_return_reject','product_catalog_update','product_media_update',
        'receipt_update'
    ));

DROP INDEX IF EXISTS receipt_attachments_receipt;
DROP TABLE IF EXISTS receipt_attachments;

DROP INDEX IF EXISTS receipt_rejection_actions_receipt;
DROP INDEX IF EXISTS receipt_rejection_actions_rejection;
DROP TABLE IF EXISTS receipt_rejection_actions;

DROP INDEX IF EXISTS receipt_rejections_variant;
DROP INDEX IF EXISTS receipt_rejections_receipt;
DROP TABLE IF EXISTS receipt_rejections;

ALTER TABLE receipts DROP CONSTRAINT IF EXISTS receipts_close_short_requires_reason;
ALTER TABLE receipts DROP COLUMN IF EXISTS closed_short_at;
ALTER TABLE receipts DROP COLUMN IF EXISTS closed_short_by_email;
ALTER TABLE receipts DROP COLUMN IF EXISTS closed_short_by_user_id;
ALTER TABLE receipts DROP COLUMN IF EXISTS closed_short_reason;

ALTER TABLE receipts DROP CONSTRAINT IF EXISTS receipts_received_at_check;
ALTER TABLE receipts ADD CONSTRAINT receipts_received_at_check
    CHECK (
        (status IN ('PARTIALLY_RECEIVED', 'RECEIVED') AND received_at IS NOT NULL)
        OR (status IN ('DRAFT', 'CANCELLED') AND received_at IS NULL)
    );

ALTER TABLE receipts DROP CONSTRAINT IF EXISTS receipts_status_check;
ALTER TABLE receipts ADD CONSTRAINT receipts_status_check
    CHECK (status IN ('DRAFT', 'PARTIALLY_RECEIVED', 'RECEIVED', 'CANCELLED'));
