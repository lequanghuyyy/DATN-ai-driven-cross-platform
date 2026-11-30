-- +goose Up
-- Immutable price intent, independent from stock and publication jobs.
CREATE TABLE channel_price_sync_jobs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    audit_id uuid NOT NULL UNIQUE REFERENCES channel_variant_price_audit(id) ON DELETE RESTRICT,
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE RESTRICT,
    variant_id uuid NOT NULL REFERENCES product_variants(id) ON DELETE RESTRICT,
    revision bigint NOT NULL,
    connection_generation bigint NOT NULL,
    state text NOT NULL DEFAULT 'queued' CHECK (state IN ('queued','sending','verified','failed','unknown','superseded')),
    safe_error_code text,
    remote_product_id text NOT NULL,
    remote_sku text NOT NULL,
    seller_sku text NOT NULL,
    seller_id text NOT NULL,
    observed_amount numeric(18,4),
    recovery_count integer NOT NULL DEFAULT 0,
    attempt_count integer NOT NULL DEFAULT 0,
    recovered_by uuid REFERENCES users(id) ON DELETE RESTRICT,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE(channel_id,variant_id,revision)
);
CREATE INDEX channel_price_sync_jobs_pending ON channel_price_sync_jobs(created_at,id) WHERE state IN ('queued','sending');

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM channel_price_sync_jobs) THEN
        RAISE EXCEPTION 'Cannot discard durable price delivery evidence';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE channel_price_sync_jobs;
