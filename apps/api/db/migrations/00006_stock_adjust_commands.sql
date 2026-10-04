-- +goose Up
-- Widen replay protection for the new write operations. Safe because the primary key
-- is (operation, request_key): reservations.Service only ever reads http_status for its
-- own operation, so old replay rows are untouched.
--
-- FROZEN. This migration shipped in 83bfb9b and has been applied by real databases. Do not
-- edit it — goose skips a version it has recorded as applied, so a change here reaches only
-- the databases that have never run it, and the two silently diverge. 'order_cancel' was
-- added here by mistake in 7afcfd6; 00007 does it properly. See 00007 and
-- docs/DEVELOPMENT.md.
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
        WHERE operation IN ('adjust','order')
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