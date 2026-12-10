-- +goose Up
ALTER TABLE lazada_order_fulfillment_attempts
    DROP CONSTRAINT lazada_order_fulfillment_attempts_action_check;
ALTER TABLE lazada_order_fulfillment_attempts
    ADD CONSTRAINT lazada_order_fulfillment_attempts_action_check
    CHECK (action IN ('pack', 'ready_to_ship', 'confirm_delivery'));

-- +goose Down
-- Refuse rollback while delivery evidence exists rather than discard it.
ALTER TABLE lazada_order_fulfillment_attempts
    DROP CONSTRAINT lazada_order_fulfillment_attempts_action_check;
ALTER TABLE lazada_order_fulfillment_attempts
    ADD CONSTRAINT lazada_order_fulfillment_attempts_action_check
    CHECK (action IN ('pack', 'ready_to_ship'));
