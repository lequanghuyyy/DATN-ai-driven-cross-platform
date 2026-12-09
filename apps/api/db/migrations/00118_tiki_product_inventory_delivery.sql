-- +goose Up
-- Remote delivery evidence; Core balances and shared allocation remain authoritative.
CREATE TABLE tiki_publication_deliveries (
    request_id uuid PRIMARY KEY REFERENCES channel_publication_requests(id) ON DELETE RESTRICT,
    channel_id uuid NOT NULL REFERENCES tiki_connections(channel_id) ON DELETE RESTRICT,
    product_id uuid NOT NULL REFERENCES products(id) ON DELETE RESTRICT,
    generation bigint NOT NULL,
    credential_fingerprint text NOT NULL,
    payload jsonb NOT NULL CHECK (jsonb_typeof(payload)='object'),
    state text NOT NULL DEFAULT 'queued' CHECK (state IN ('queued','sending','tracking','verified','failed','unknown','superseded')),
    track_id text,
    remote_request_id text,
    remote_product_id text,
    sent_at timestamptz,
    safe_error_code text,
    next_poll_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX tiki_publication_work ON tiki_publication_deliveries(next_poll_at) WHERE state IN ('queued','sending','tracking','unknown');
CREATE UNIQUE INDEX tiki_one_create_per_product ON tiki_publication_deliveries(channel_id,product_id)
    WHERE payload->>'operation'='draft' AND (sent_at IS NOT NULL OR state NOT IN ('failed','superseded'));

ALTER TABLE tiki_listing_metadata ADD COLUMN warehouse_id text,
    ADD COLUMN scope_generation bigint, ADD COLUMN scope_verified_at timestamptz,
    ADD COLUMN stock_baseline bigint, ADD COLUMN stock_baseline_at timestamptz;

CREATE TABLE tiki_inventory_write_intents (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    listing_id uuid NOT NULL REFERENCES channel_listings(id) ON DELETE RESTRICT,
    command_key text NOT NULL,
    generation bigint NOT NULL,
    remote_product_id text NOT NULL,
    seller_sku text NOT NULL,
    remote_sku text NOT NULL,
    warehouse_id text NOT NULL,
    target bigint NOT NULL CHECK (target>=0),
    state text NOT NULL DEFAULT 'prepared' CHECK (state IN ('prepared','sending','verified','blocked','unknown')),
    safe_error_code text,
    observed_quantity bigint,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE(listing_id,command_key)
);
CREATE INDEX tiki_inventory_unresolved ON tiki_inventory_write_intents(listing_id) WHERE state IN ('sending','unknown');

ALTER TABLE tiki_audit DROP CONSTRAINT tiki_audit_action_check;
ALTER TABLE tiki_audit ADD CONSTRAINT tiki_audit_action_check CHECK
 (action IN ('connect','verify','verify_failed','disconnect','mapping_import','mapping_preview','queue_configure','order_retry','order_backfill','inventory_scope_verify'));

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM tiki_publication_deliveries) OR EXISTS (SELECT 1 FROM tiki_inventory_write_intents)
       OR EXISTS (SELECT 1 FROM tiki_listing_metadata WHERE scope_verified_at IS NOT NULL) THEN
        RAISE EXCEPTION 'Cannot discard Tiki delivery and warehouse evidence';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE tiki_inventory_write_intents;
ALTER TABLE tiki_audit DROP CONSTRAINT tiki_audit_action_check;
ALTER TABLE tiki_audit ADD CONSTRAINT tiki_audit_action_check CHECK
 (action IN ('connect','verify','verify_failed','disconnect','mapping_import','mapping_preview','queue_configure','order_retry','order_backfill'));
ALTER TABLE tiki_listing_metadata DROP COLUMN warehouse_id, DROP COLUMN scope_generation, DROP COLUMN scope_verified_at, DROP COLUMN stock_baseline, DROP COLUMN stock_baseline_at;
DROP TABLE tiki_publication_deliveries;
