-- +goose Up
ALTER TABLE channel_order_poll_requests
    ADD COLUMN scheduled boolean NOT NULL DEFAULT false;

CREATE INDEX channel_order_poll_recent_manual
    ON channel_order_poll_requests(channel_id, created_at DESC) WHERE NOT scheduled;

-- +goose Down
DROP INDEX channel_order_poll_recent_manual;
ALTER TABLE channel_order_poll_requests DROP COLUMN scheduled;
