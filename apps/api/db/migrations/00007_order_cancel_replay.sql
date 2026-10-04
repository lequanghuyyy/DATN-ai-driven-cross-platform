-- +goose Up
-- Add 'order_cancel' to the replay ledger's allowed operations.
--
-- This exists as its own migration on purpose. 00006 shipped in 83bfb9b WITHOUT this value,
-- and was later edited in place to add it. Editing a migration that has already run is a no-op
-- on every database that applied it: goose records version 6 as applied and skips the file, so
-- those databases keep the old constraint forever while every fresh schema gets the new one.
-- That divergence is invisible to the test suite — testdb.New migrates from zero each time —
-- and surfaced only against a database that had genuinely run 00006. The symptom was
-- SQLSTATE 23514 on every order transition, reported to the client as a bare 503.
--
-- The rule this file exists to honour: a migration, once committed, is frozen. Schema changes
-- are additive migrations. See docs/DEVELOPMENT.md.
--
-- 'order_cancel' is spelled out rather than reusing 'cancel' for the same reason 00006 gives:
-- the primary key is (operation, request_key), and 'cancel' already belongs to the reservation
-- lifecycle's own cancel route. Sharing it would make a reservation cancel and an order cancel
-- collide on one key.
ALTER TABLE inventory_commands
    DROP CONSTRAINT inventory_commands_operation_check;
ALTER TABLE inventory_commands
    ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN ('reserve','sell','release','cancel','expire','adjust','order','order_cancel'));

-- +goose Down
-- Do not silently discard replay history during a downgrade.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM inventory_commands
        WHERE operation = 'order_cancel'
    ) THEN
        RAISE EXCEPTION 'Cannot downgrade while order_cancel replay rows exist';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE inventory_commands
    DROP CONSTRAINT inventory_commands_operation_check;
ALTER TABLE inventory_commands
    ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN ('reserve','sell','release','cancel','expire','adjust','order'));
