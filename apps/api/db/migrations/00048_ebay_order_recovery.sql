-- +goose Up
-- A malformed row from a remote order page must stop checkpoint advancement, but still needs
-- a durable, minimized trace so operators can recover the affected poll safely.
CREATE TABLE ebay_order_poll_failures (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id uuid NOT NULL REFERENCES ebay_connections(channel_id) ON DELETE CASCADE ON UPDATE RESTRICT,
    external_order_id varchar(128),
    payload_fingerprint char(64) NOT NULL CHECK (payload_fingerprint ~ '^[0-9a-f]{64}$'),
    order_metadata jsonb NOT NULL CHECK (jsonb_typeof(order_metadata) = 'object'),
    safe_error_code varchar(48) NOT NULL,
    first_seen_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    last_seen_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE(channel_id, payload_fingerprint)
);

ALTER TABLE channel_sync_evidence
    ADD COLUMN remote_request_id varchar(128),
    ADD COLUMN remote_http_status integer CHECK (remote_http_status IS NULL OR remote_http_status BETWEEN 100 AND 599);

-- +goose Down
DROP TABLE ebay_order_poll_failures;
ALTER TABLE channel_sync_evidence DROP COLUMN remote_http_status, DROP COLUMN remote_request_id;
