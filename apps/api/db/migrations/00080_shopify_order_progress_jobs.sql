-- +goose Up
-- One durable confirmation request per Core order. The Core transition inserts this
-- row in the same transaction; inbound observations never insert it.
CREATE TABLE shopify_order_progress_jobs (
    order_id uuid PRIMARY KEY REFERENCES orders(id) ON DELETE RESTRICT,
    state varchar(16) NOT NULL DEFAULT 'pending'
        CHECK (state IN ('pending','processing','verified','failed','blocked','conflict')),
    attempt_count integer NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    next_attempt_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    lease_until timestamptz,
    safe_error_code varchar(64),
    shopify_order_id varchar(128),
    fulfillment_order_ids jsonb NOT NULL DEFAULT '[]'::jsonb,
    observed_status varchar(64),
    verified_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK ((state = 'processing') = (lease_until IS NOT NULL)),
    CHECK (state <> 'verified' OR verified_at IS NOT NULL)
);
CREATE INDEX shopify_order_progress_due ON shopify_order_progress_jobs(next_attempt_at, created_at)
    WHERE state IN ('pending','failed','processing');

-- +goose Down
DROP TABLE shopify_order_progress_jobs;
