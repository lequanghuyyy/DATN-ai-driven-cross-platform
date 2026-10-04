-- +goose Up
-- Widen replay protection for the new write operations. Safe because the primary key
-- is (operation, request_key): reservations.Service only ever reads http_status for its
-- own operation, so old replay rows are untouched.
--
-- 'order_cancel' is spelled out rather than reusing 'cancel' on purpose: the primary key
-- is (operation, request_key), so 'cancel' is ALREADY TAKEN by the reservation lifecycle's
-- own cancel route. Reusing it would make a reservation cancel and an order cancel collide
-- on the same key — one customer's request replaying as another's.
ALTER TABLE inventory_commands
    DROP CONSTRAINT inventory_commands_operation_check;
ALTER TABLE inventory_commands
    ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN ('reserve','sell','release','cancel','expire','adjust','order','order_cancel'));

ALTER TABLE inventory_commands
    DROP CONSTRAINT inventory_commands_http_status_check;
ALTER TABLE inventory_commands
    ADD CONSTRAINT inventory_commands_http_status_check
    CHECK (http_status IN (0,200,201,409,410));

-- +goose Down
-- Do not silently discard replay history during a downgrade.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM inventory_commands
        WHERE operation IN ('adjust','order','order_cancel')
    ) THEN
        RAISE EXCEPTION 'Cannot downgrade while adjust/order replay rows exist';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE inventory_commands
    DROP CONSTRAINT inventory_commands_http_status_check;
ALTER TABLE inventory_commands
    ADD CONSTRAINT inventory_commands_http_status_check
    CHECK (http_status IN (0,200,410));
ALTER TABLE inventory_commands
    DROP CONSTRAINT inventory_commands_operation_check;
ALTER TABLE inventory_commands
    ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN ('reserve','sell','release','cancel','expire'));