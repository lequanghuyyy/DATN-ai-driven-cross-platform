-- +goose Up
-- Reconcile the existing canonical payment observer with the durable ledger.
-- No replay, restock, order creation or historical-data mutation.
ALTER TABLE inbound_order_events DROP CONSTRAINT inbound_order_events_event_type_check;
ALTER TABLE inbound_order_events ADD CONSTRAINT inbound_order_events_event_type_check CHECK(event_type IN ('created','updated','cancelled','payment_observed'));
ALTER TABLE inbound_order_events DROP CONSTRAINT inbound_order_events_reason_code_check;
ALTER TABLE inbound_order_events ADD CONSTRAINT inbound_order_events_reason_code_check CHECK(reason_code IS NULL OR reason_code IN ('mapping_missing','channel_unavailable','channel_ownership','cancellation_before_creation','cancellation_state_conflict','external_order_conflict','cancellation_replay','order_update_before_creation','order_progress_conflict','LINES_UNVERIFIED','MIXED_SCOPE_ORDER','UNADOPTED_SCOPE','STALE_OBSERVATION','DELIVERY_CONFLICT','AMBIGUOUS_REVISION','UNRESOLVED_CONFLICT','LINE_REVISION_CONFLICT','CORE_ACCOUNT_UNVERIFIED','CORE_ACCOUNT_MISMATCH','payment_order_missing'));
-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM inbound_order_events WHERE event_type='payment_observed' OR reason_code='payment_order_missing') THEN
  RAISE EXCEPTION 'Payment observation receipts exist; use a forward migration';
 END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE inbound_order_events DROP CONSTRAINT inbound_order_events_event_type_check;
ALTER TABLE inbound_order_events ADD CONSTRAINT inbound_order_events_event_type_check CHECK(event_type IN ('created','updated','cancelled'));
ALTER TABLE inbound_order_events DROP CONSTRAINT inbound_order_events_reason_code_check;
ALTER TABLE inbound_order_events ADD CONSTRAINT inbound_order_events_reason_code_check CHECK(reason_code IS NULL OR reason_code IN ('mapping_missing','channel_unavailable','channel_ownership','cancellation_before_creation','cancellation_state_conflict','external_order_conflict','cancellation_replay','order_update_before_creation','order_progress_conflict','LINES_UNVERIFIED','MIXED_SCOPE_ORDER','UNADOPTED_SCOPE','STALE_OBSERVATION','DELIVERY_CONFLICT','AMBIGUOUS_REVISION','UNRESOLVED_CONFLICT','LINE_REVISION_CONFLICT','CORE_ACCOUNT_UNVERIFIED','CORE_ACCOUNT_MISMATCH'));
