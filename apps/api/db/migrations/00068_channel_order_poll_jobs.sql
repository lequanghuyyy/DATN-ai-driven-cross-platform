-- +goose Up
-- Manual polls are durable requests to the connector's existing checkpointed poller. The
-- queue only schedules work; it does not duplicate receipt ingestion or advance checkpoints.
CREATE TABLE channel_order_poll_requests (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    connector varchar(32) NOT NULL,
    requested_by uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    idempotency_key varchar(128) NOT NULL CHECK (idempotency_key ~ '^[A-Za-z0-9._:-]{1,128}$'),
    status varchar(16) NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','running','completed','failed')),
    attempt_count integer NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    processed_count integer NOT NULL DEFAULT 0 CHECK (processed_count >= 0),
    next_attempt_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    lease_until timestamptz,
    safe_error_code varchar(48),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    started_at timestamptz,
    finished_at timestamptz,
    CONSTRAINT channel_order_poll_idempotency_unique UNIQUE(channel_id,idempotency_key),
    CONSTRAINT channel_order_poll_lease_check CHECK ((status='running')=(lease_until IS NOT NULL)),
    CONSTRAINT channel_order_poll_finished_check CHECK ((status IN ('queued','running'))=(finished_at IS NULL))
);
CREATE UNIQUE INDEX channel_order_poll_one_active_per_channel
    ON channel_order_poll_requests(channel_id) WHERE status IN ('queued','running');
CREATE INDEX channel_order_poll_claim
    ON channel_order_poll_requests(next_attempt_at,created_at,id) WHERE status IN ('queued','running');

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM channel_order_poll_requests) THEN
        RAISE EXCEPTION 'Cannot remove manual order poll requests while their audit history exists';
    END IF;
END $$;
-- +goose StatementEnd
DROP INDEX channel_order_poll_claim;
DROP INDEX channel_order_poll_one_active_per_channel;
DROP TABLE channel_order_poll_requests;
