-- +goose Up
-- Widen sync_events operation and source for goods receiving.
-- Ensure rejected items require an explicit reason in receipt_event_items.

ALTER TABLE sync_events
    DROP CONSTRAINT IF EXISTS sync_events_operation_check;
ALTER TABLE sync_events
    ADD CONSTRAINT sync_events_operation_check
    CHECK (operation IN (
        'reserved','sold','released','cancelled','expired','adjusted','restored','listed','delisted',
        'received'
    ));

ALTER TABLE sync_events
    DROP CONSTRAINT IF EXISTS sync_events_source_check;
ALTER TABLE sync_events
    ADD CONSTRAINT sync_events_source_check
    CHECK (source IN (
        'pos','orders','adjust','reservation','channel','sweeper','admin',
        'receiving'
    ));

ALTER TABLE receipt_event_items
    ADD CONSTRAINT receipt_event_items_rejection_reason_required
    CHECK (rejected_quantity = 0 OR length(btrim(rejection_reason)) > 0);

-- +goose Down
-- Refuse downgrade if receiving outbox events exist to prevent breaking audit/delivery integrity.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM sync_events WHERE operation = 'received' OR source = 'receiving'
    ) THEN
        RAISE EXCEPTION 'Cannot downgrade migration 00021 while receiving outbox events exist';
    END IF;
END $$;
-- +goose StatementEnd

ALTER TABLE receipt_event_items
    DROP CONSTRAINT IF EXISTS receipt_event_items_rejection_reason_required;

ALTER TABLE sync_events
    DROP CONSTRAINT IF EXISTS sync_events_operation_check;
ALTER TABLE sync_events
    ADD CONSTRAINT sync_events_operation_check
    CHECK (operation IN (
        'reserved','sold','released','cancelled','expired','adjusted','restored','listed','delisted'
    ));

ALTER TABLE sync_events
    DROP CONSTRAINT IF EXISTS sync_events_source_check;
ALTER TABLE sync_events
    ADD CONSTRAINT sync_events_source_check
    CHECK (source IN (
        'pos','orders','adjust','reservation','channel','sweeper','admin'
    ));
