-- +goose Up
-- Intake evidence only. Business orders, reservations and stock remain in shared tables.
CREATE TABLE tiki_order_queues (
    channel_id uuid PRIMARY KEY REFERENCES tiki_connections(channel_id) ON DELETE RESTRICT,
    queue_code uuid NOT NULL UNIQUE,
    generation bigint NOT NULL,
    credential_fingerprint text NOT NULL,
    seller_sid text NOT NULL CHECK (length(seller_sid) BETWEEN 1 AND 128),
    enabled boolean NOT NULL DEFAULT false,
    consume_events boolean NOT NULL DEFAULT false,
    approved_by uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    verified_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    last_pull_at timestamptz,
    orders_read_verified_at timestamptz,
    safe_error_code text,
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE TABLE tiki_order_batches (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id uuid NOT NULL REFERENCES tiki_order_queues(channel_id) ON DELETE RESTRICT,
    generation bigint NOT NULL,
    queue_code uuid NOT NULL,
    payload_hash text NOT NULL,
    ack_hash text NOT NULL,
    response_ciphertext bytea NOT NULL,
    event_count integer NOT NULL CHECK (event_count BETWEEN 0 AND 100),
    ack_state text NOT NULL DEFAULT 'durable' CHECK (ack_state IN ('durable','unknown','acknowledged')),
    received_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    acknowledged_at timestamptz,
    UNIQUE(channel_id,queue_code,ack_hash,payload_hash)
);

CREATE TABLE tiki_order_receipts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id uuid NOT NULL REFERENCES tiki_order_queues(channel_id) ON DELETE RESTRICT,
    origin_generation bigint NOT NULL,
    event_identity text NOT NULL,
    payload_hash text NOT NULL,
    payload_ciphertext bytea NOT NULL,
    kind text NOT NULL CHECK (kind IN ('queue','backfill')),
    external_order_id text NOT NULL DEFAULT '',
    state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','running','quarantined','processed')),
    safe_error_code text,
    attempts integer NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    lease_id uuid,
    lease_until timestamptz,
    detail_ciphertext bytea,
    detail_generation bigint,
    inbound_event_id uuid REFERENCES inbound_order_events(id) ON DELETE RESTRICT,
    core_order_id uuid REFERENCES orders(id) ON DELETE RESTRICT,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE(channel_id,event_identity,payload_hash),
    CHECK ((state='running')=(lease_until IS NOT NULL AND lease_id IS NOT NULL))
);
CREATE INDEX tiki_order_receipts_work ON tiki_order_receipts(channel_id,next_attempt_at,created_at)
    WHERE state IN ('pending','quarantined','running');

CREATE TABLE tiki_order_batch_events (
    batch_id uuid NOT NULL REFERENCES tiki_order_batches(id) ON DELETE RESTRICT,
    position integer NOT NULL CHECK (position BETWEEN 0 AND 99),
    receipt_id uuid NOT NULL REFERENCES tiki_order_receipts(id) ON DELETE RESTRICT,
    PRIMARY KEY(batch_id,position)
);

CREATE TABLE tiki_order_backfills (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id uuid NOT NULL REFERENCES tiki_order_queues(channel_id) ON DELETE RESTRICT,
    request_key text NOT NULL CHECK (length(request_key) BETWEEN 1 AND 128),
    generation bigint NOT NULL,
    created_from timestamptz NOT NULL,
    created_to timestamptz NOT NULL,
    next_page integer NOT NULL DEFAULT 1 CHECK (next_page BETWEEN 1 AND 51),
    expected_total integer,
    last_page integer,
    state text NOT NULL DEFAULT 'queued' CHECK (state IN ('queued','completed','needs_review')),
    safe_error_code text,
    requested_by uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE(channel_id,request_key),
    CHECK (created_to>created_from AND created_to-created_from<=interval '7 days')
);
CREATE UNIQUE INDEX tiki_one_active_backfill ON tiki_order_backfills(channel_id) WHERE state='queued';
CREATE TABLE tiki_order_backfill_items (
    backfill_id uuid NOT NULL REFERENCES tiki_order_backfills(id) ON DELETE RESTRICT,
    order_code text NOT NULL,
    PRIMARY KEY(backfill_id,order_code)
);

CREATE TABLE order_shipping_observations (
    order_id uuid PRIMARY KEY REFERENCES orders(id) ON DELETE RESTRICT,
    source text NOT NULL,
    observed_at timestamptz NOT NULL,
    details jsonb NOT NULL CHECK (jsonb_typeof(details)='object')
);
ALTER TABLE tiki_audit DROP CONSTRAINT tiki_audit_action_check;
ALTER TABLE tiki_audit ADD CONSTRAINT tiki_audit_action_check CHECK
    (action IN ('connect','verify','verify_failed','disconnect','mapping_import','mapping_preview','queue_configure','order_retry','order_backfill'));

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM tiki_order_queues) OR EXISTS (SELECT 1 FROM order_shipping_observations) THEN
        RAISE EXCEPTION 'Cannot discard durable Tiki order intake or shipping evidence';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE tiki_audit DROP CONSTRAINT tiki_audit_action_check;
ALTER TABLE tiki_audit ADD CONSTRAINT tiki_audit_action_check CHECK
    (action IN ('connect','verify','verify_failed','disconnect','mapping_import','mapping_preview'));
DROP TABLE order_shipping_observations;
DROP TABLE tiki_order_backfill_items;
DROP TABLE tiki_order_backfills;
DROP TABLE tiki_order_batch_events;
DROP TABLE tiki_order_receipts;
DROP TABLE tiki_order_batches;
DROP TABLE tiki_order_queues;
