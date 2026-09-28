-- +goose Up
-- Extend operation-scoped replay protection for the Sep 28 lifecycle commands.
ALTER TABLE inventory_commands
    DROP CONSTRAINT inventory_commands_operation_check;
ALTER TABLE inventory_commands
    ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN ('reserve','sell','release','cancel','expire'));

-- +goose Down
-- Do not silently discard replay history during a downgrade.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM inventory_commands
        WHERE operation IN ('release','cancel','expire')
    ) THEN
        RAISE EXCEPTION 'Cannot downgrade lifecycle command support while lifecycle replay rows exist';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE inventory_commands
    DROP CONSTRAINT inventory_commands_operation_check;
ALTER TABLE inventory_commands
    ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN ('reserve','sell'));
