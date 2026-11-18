-- +goose Up
-- Manual inventory resync is an explicit, idempotent request to the existing stock outbox.
-- It is addressed to one verified listing so a user action cannot fan out to every marketplace
-- that happens to carry the same Core SKU.
ALTER TABLE sync_events
    DROP CONSTRAINT sync_events_operation_check,
    ADD COLUMN target_listing_id uuid REFERENCES channel_listings(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    ADD COLUMN idempotency_key varchar(128),
    ADD COLUMN requested_by uuid REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    ADD CONSTRAINT sync_events_operation_check CHECK (operation IN (
        'reserved','sold','released','cancelled','expired','adjusted','restored','listed','delisted','received','resync')),
    ADD CONSTRAINT sync_events_resync_identity CHECK (
        (operation = 'resync' AND channel_id IS NOT NULL AND target_listing_id IS NOT NULL
            AND idempotency_key IS NOT NULL AND requested_by IS NOT NULL)
        OR (operation <> 'resync' AND target_listing_id IS NULL
            AND idempotency_key IS NULL AND requested_by IS NULL)
    );

CREATE UNIQUE INDEX sync_events_resync_idempotency
    ON sync_events(channel_id, idempotency_key) WHERE operation = 'resync';
CREATE UNIQUE INDEX sync_events_one_active_resync_per_listing
    ON sync_events(target_listing_id) WHERE operation = 'resync' AND state IN ('pending','failed');
CREATE INDEX sync_events_resync_recent
    ON sync_events(target_listing_id, occurred_at DESC) WHERE operation = 'resync';

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM sync_events WHERE operation = 'resync') THEN
        RAISE EXCEPTION 'Cannot remove channel inventory resync while its audit events exist';
    END IF;
END $$;
-- +goose StatementEnd

DROP INDEX sync_events_resync_recent;
DROP INDEX sync_events_one_active_resync_per_listing;
DROP INDEX sync_events_resync_idempotency;
ALTER TABLE sync_events
    DROP CONSTRAINT sync_events_resync_identity,
    DROP COLUMN requested_by,
    DROP COLUMN idempotency_key,
    DROP COLUMN target_listing_id,
    DROP CONSTRAINT sync_events_operation_check,
    ADD CONSTRAINT sync_events_operation_check CHECK (operation IN (
        'reserved','sold','released','cancelled','expired','adjusted','restored','listed','delisted','received'));
