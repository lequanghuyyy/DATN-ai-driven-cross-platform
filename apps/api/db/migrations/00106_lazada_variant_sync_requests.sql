-- +goose Up
CREATE TABLE lazada_variant_sync_requests (
    channel_id uuid NOT NULL REFERENCES lazada_connections(channel_id) ON DELETE RESTRICT,
    product_id uuid NOT NULL REFERENCES products(id) ON DELETE RESTRICT,
    variant_id uuid NOT NULL REFERENCES product_variants(id) ON DELETE RESTRICT,
    state varchar(16) NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','queued')),
    lease_until timestamptz,
    next_attempt_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    last_error_code varchar(64),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(channel_id,variant_id)
);
CREATE INDEX lazada_variant_sync_due ON lazada_variant_sync_requests(next_attempt_at,created_at) WHERE state='pending';

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM lazada_variant_sync_requests WHERE state='pending') THEN
        RAISE EXCEPTION 'Cannot discard pending Lazada variant synchronization requests';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE lazada_variant_sync_requests;
