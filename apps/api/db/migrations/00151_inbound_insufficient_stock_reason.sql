-- +goose Up
-- A marketplace order the Core cannot cover (the channel already sold the units) used to be
-- rolled back and retried forever with nothing recorded. It is now kept as a quarantined
-- receipt with this reason so an operator can see it, add stock, and let the next delivery or
-- poll of the same order finish it.
-- Retain the onboarding, account and payment reasons introduced through 00140 in both directions.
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
            'order_progress_conflict',
            'LINES_UNVERIFIED',
            'MIXED_SCOPE_ORDER',
            'UNADOPTED_SCOPE',
            'STALE_OBSERVATION',
            'DELIVERY_CONFLICT',
            'AMBIGUOUS_REVISION',
            'UNRESOLVED_CONFLICT',
            'LINE_REVISION_CONFLICT',
            'CORE_ACCOUNT_UNVERIFIED',
            'CORE_ACCOUNT_MISMATCH',
            'payment_order_missing',
            'insufficient_stock'
        ));

-- +goose Down
-- Refuse to erase the distinction while receipts that depend on it exist.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM inbound_order_events WHERE reason_code = 'insufficient_stock') THEN
        RAISE EXCEPTION 'Cannot downgrade while insufficient-stock inbound receipts exist';
    END IF;
END $$;
-- +goose StatementEnd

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
            'order_progress_conflict',
            'LINES_UNVERIFIED',
            'MIXED_SCOPE_ORDER',
            'UNADOPTED_SCOPE',
            'STALE_OBSERVATION',
            'DELIVERY_CONFLICT',
            'AMBIGUOUS_REVISION',
            'UNRESOLVED_CONFLICT',
            'LINE_REVISION_CONFLICT',
            'CORE_ACCOUNT_UNVERIFIED',
            'CORE_ACCOUNT_MISMATCH',
            'payment_order_missing'
        ));
