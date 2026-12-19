-- +goose Up
-- Supporting indexes for the bounded sync scans: the realtime change feed reads a recent
-- window (change_feed.go), the reconciler rotates by last check, and the poller backs off failures.
CREATE INDEX IF NOT EXISTS sync_events_occurred_at ON sync_events (occurred_at);
CREATE INDEX IF NOT EXISTS sync_events_delivered_at ON sync_events (delivered_at) WHERE delivered_at IS NOT NULL;

CREATE INDEX IF NOT EXISTS reconciliation_attempts_variant_recent ON reconciliation_attempts (variant_id, started_at DESC);
CREATE INDEX IF NOT EXISTS inventory_poll_attempts_listing_version ON inventory_poll_attempts (listing_id, snapshot_version, started_at DESC);

-- +goose Down
DROP INDEX IF EXISTS inventory_poll_attempts_listing_version;
DROP INDEX IF EXISTS reconciliation_attempts_variant_recent;
DROP INDEX IF EXISTS sync_events_delivered_at;
DROP INDEX IF EXISTS sync_events_occurred_at;
