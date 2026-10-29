-- +goose Up
-- Preserve polling failure timestamps so a later successful pass cannot hide a newer error.
ALTER TABLE ebay_order_poll_cursors
    ADD COLUMN last_error_at timestamptz;

UPDATE ebay_order_poll_cursors
SET last_error_at = updated_at
WHERE last_error_code IS NOT NULL;

ALTER TABLE ebay_order_poll_failures
    ADD COLUMN recovery_status varchar(16) NOT NULL DEFAULT 'open'
        CHECK (recovery_status IN ('open','retrying','resolved','blocked')),
    ADD COLUMN retry_count integer NOT NULL DEFAULT 0 CHECK (retry_count >= 0),
    ADD COLUMN last_retry_at timestamptz,
    ADD COLUMN latest_result_code varchar(48),
    ADD COLUMN resolved_at timestamptz,
    ADD COLUMN resolved_by uuid REFERENCES users(id) ON DELETE SET NULL ON UPDATE RESTRICT;

CREATE INDEX ebay_order_poll_failures_open
    ON ebay_order_poll_failures(channel_id, last_seen_at DESC)
    WHERE recovery_status <> 'resolved';

CREATE TABLE ebay_order_failure_attempts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    failure_id uuid NOT NULL REFERENCES ebay_order_poll_failures(id) ON DELETE CASCADE ON UPDATE RESTRICT,
    attempted_by uuid REFERENCES users(id) ON DELETE SET NULL ON UPDATE RESTRICT,
    result_code varchar(48) NOT NULL,
    result_status varchar(16) NOT NULL CHECK (result_status IN ('retrying','recovered','retryable','blocked')),
    core_order_id uuid REFERENCES orders(id) ON DELETE SET NULL ON UPDATE RESTRICT,
    attempted_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX ebay_order_failure_attempts_latest
    ON ebay_order_failure_attempts(failure_id, attempted_at DESC);

-- +goose Down
DROP TABLE ebay_order_failure_attempts;
DROP INDEX ebay_order_poll_failures_open;
ALTER TABLE ebay_order_poll_failures
    DROP COLUMN resolved_by,
    DROP COLUMN resolved_at,
    DROP COLUMN latest_result_code,
    DROP COLUMN last_retry_at,
    DROP COLUMN retry_count,
    DROP COLUMN recovery_status;
ALTER TABLE ebay_order_poll_cursors DROP COLUMN last_error_at;
