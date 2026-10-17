-- +goose Up
-- Goods Receiving / Nhập hàng.
-- Records supplier receipts and increases on_hand in a durable, audited transaction.

CREATE TABLE receipts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    receipt_number varchar(64) NOT NULL CHECK (receipt_number ~ '^[A-Za-z0-9._:-]{1,64}$'),
    supplier_name text NOT NULL CHECK (length(btrim(supplier_name)) BETWEEN 1 AND 200),
    reference_number text NOT NULL DEFAULT '',
    status text NOT NULL DEFAULT 'DRAFT'
        CHECK (status IN ('DRAFT', 'PARTIALLY_RECEIVED', 'RECEIVED', 'CANCELLED')),
    note text NOT NULL DEFAULT '',
    created_by_user_id uuid REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    created_by_email text NOT NULL DEFAULT '',
    cancelled_reason text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    received_at timestamptz,
    CONSTRAINT receipts_number_unique UNIQUE (receipt_number),
    CONSTRAINT receipts_updated_after_creation CHECK (updated_at >= created_at),
    CONSTRAINT receipts_cancel_requires_reason CHECK (
        (status = 'CANCELLED' AND length(btrim(cancelled_reason)) > 0)
        OR (status <> 'CANCELLED' AND cancelled_reason = '')
    ),
    CONSTRAINT receipts_received_at_check CHECK (
        (status IN ('PARTIALLY_RECEIVED', 'RECEIVED') AND received_at IS NOT NULL)
        OR (status IN ('DRAFT', 'CANCELLED') AND received_at IS NULL)
    )
);

CREATE INDEX receipts_listing_order ON receipts(created_at DESC, id DESC);
CREATE INDEX receipts_status_listing ON receipts(status, created_at DESC, id DESC);

CREATE TABLE receipt_items (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    receipt_id uuid NOT NULL REFERENCES receipts(id) ON DELETE CASCADE ON UPDATE RESTRICT,
    variant_id uuid NOT NULL REFERENCES product_variants(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    sku varchar(64) NOT NULL,
    product_name text NOT NULL DEFAULT '',
    expected_quantity integer NOT NULL CHECK (expected_quantity > 0),
    received_quantity integer NOT NULL DEFAULT 0 CHECK (received_quantity >= 0),
    accepted_quantity integer NOT NULL DEFAULT 0 CHECK (accepted_quantity >= 0),
    rejected_quantity integer NOT NULL DEFAULT 0 CHECK (rejected_quantity >= 0),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT receipt_items_variant_unique UNIQUE (receipt_id, variant_id),
    CONSTRAINT receipt_items_quantity_sum CHECK (accepted_quantity + rejected_quantity = received_quantity),
    CONSTRAINT receipt_items_quantity_ceiling CHECK (received_quantity <= expected_quantity)
);

CREATE INDEX receipt_items_receipt ON receipt_items(receipt_id);
CREATE INDEX receipt_items_variant ON receipt_items(variant_id);

CREATE TABLE receipt_events (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    receipt_id uuid NOT NULL REFERENCES receipts(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    batch_number integer NOT NULL CHECK (batch_number > 0),
    actor_user_id uuid REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    actor_email text NOT NULL DEFAULT '',
    note text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT receipt_events_batch_unique UNIQUE (receipt_id, batch_number)
);

CREATE INDEX receipt_events_receipt ON receipt_events(receipt_id, created_at DESC);

CREATE TABLE receipt_event_items (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    event_id uuid NOT NULL REFERENCES receipt_events(id) ON DELETE CASCADE ON UPDATE RESTRICT,
    receipt_item_id uuid NOT NULL REFERENCES receipt_items(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    variant_id uuid NOT NULL REFERENCES product_variants(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    sku varchar(64) NOT NULL,
    accepted_quantity integer NOT NULL CHECK (accepted_quantity >= 0),
    rejected_quantity integer NOT NULL CHECK (rejected_quantity >= 0),
    rejection_reason text NOT NULL DEFAULT '',
    on_hand_before bigint NOT NULL CHECK (on_hand_before >= 0),
    on_hand_after bigint NOT NULL CHECK (on_hand_after >= 0),
    CONSTRAINT receipt_event_items_quantities CHECK (accepted_quantity + rejected_quantity > 0),
    CONSTRAINT receipt_event_items_stock_delta CHECK (on_hand_after = on_hand_before + accepted_quantity)
);

CREATE INDEX receipt_event_items_event ON receipt_event_items(event_id);
CREATE INDEX receipt_event_items_variant ON receipt_event_items(variant_id);

-- Widen inventory_commands for receiving operations.
--
-- The list is a UNION, not a replacement. 00018 rewrites this same constraint to admit
-- 'variant_update'; a receiving file that re-added only its own values would silently delete
-- that one on a database migrated in file order, and the reverse already happened once when
-- this file was numbered 00016 and ran before 00018. Every later rewriter of this constraint
-- must carry the union forward.
ALTER TABLE inventory_commands
    DROP CONSTRAINT inventory_commands_operation_check;
ALTER TABLE inventory_commands
    ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN (
        'reserve','sell','release','cancel','expire','adjust','order','order_cancel','product_status',
        'variant_update',
        'receipt_create','receipt_receive','receipt_cancel'
    ));

-- +goose Down
-- Refuse downgrade while receipts exist to prevent silent data loss.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM receipts) THEN
        RAISE EXCEPTION 'Cannot drop goods receiving while receipts exist';
    END IF;
    IF EXISTS (
        SELECT 1 FROM inventory_commands
        WHERE operation IN ('receipt_create','receipt_receive','receipt_cancel')
    ) THEN
        RAISE EXCEPTION 'Cannot downgrade while receiving replay rows exist';
    END IF;
END $$;
-- +goose StatementEnd

ALTER TABLE inventory_commands
    DROP CONSTRAINT inventory_commands_operation_check;
ALTER TABLE inventory_commands
    ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN (
        'reserve','sell','release','cancel','expire','adjust','order','order_cancel','product_status',
        'variant_update'
    ));

DROP TABLE receipt_event_items;
DROP TABLE receipt_events;
DROP TABLE receipt_items;
DROP TABLE receipts;
