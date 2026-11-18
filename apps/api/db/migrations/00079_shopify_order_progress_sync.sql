-- Distinguish a Shopify order update from its creation in the durable inbound ledger.
-- A pending update is retried only after the corresponding Core order is present.
-- +goose Up
ALTER TABLE inbound_order_events
    DROP CONSTRAINT inbound_order_events_event_type_check,
    ADD CONSTRAINT inbound_order_events_event_type_check
        CHECK (event_type IN ('created','updated','cancelled'));

ALTER TABLE inbound_order_events
    DROP CONSTRAINT inbound_order_events_reason_code_check,
    ADD CONSTRAINT inbound_order_events_reason_code_check
        CHECK (reason_code IS NULL OR reason_code IN (
            'mapping_missing',
            'channel_unavailable',
            'channel_ownership',
            'cancellation_before_creation',
            'cancellation_state_conflict',
            'external_order_conflict',
            'cancellation_replay',
            'order_update_before_creation',
            'order_progress_conflict'
        ));

-- +goose Down
-- Refuse to erase the distinction while updated-event ledger rows still depend on it.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM inbound_order_events WHERE event_type = 'updated') THEN
        RAISE EXCEPTION 'Cannot downgrade while Shopify order-update receipts exist';
    END IF;
END $$;
-- +goose StatementEnd

ALTER TABLE inbound_order_events
    DROP CONSTRAINT inbound_order_events_event_type_check,
    ADD CONSTRAINT inbound_order_events_event_type_check
        CHECK (event_type IN ('created','cancelled'));

ALTER TABLE inbound_order_events
    DROP CONSTRAINT inbound_order_events_reason_code_check,
    ADD CONSTRAINT inbound_order_events_reason_code_check
        CHECK (reason_code IS NULL OR reason_code IN (
            'mapping_missing',
            'channel_unavailable',
            'channel_ownership',
            'cancellation_before_creation',
            'cancellation_state_conflict',
            'external_order_conflict',
            'cancellation_replay'
        ));
