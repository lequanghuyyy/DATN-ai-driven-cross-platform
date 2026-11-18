-- An optional supplier unit cost is evidence on the receipt line. It never affects stock.
-- +goose Up
ALTER TABLE receipt_items
    ADD COLUMN unit_cost_minor bigint CHECK (unit_cost_minor IS NULL OR unit_cost_minor >= 0);

-- +goose Down
-- Keep entered supplier cost evidence intact during downgrade.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM receipt_items WHERE unit_cost_minor IS NOT NULL) THEN
        RAISE EXCEPTION 'Cannot downgrade while receipt unit-cost evidence exists';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE receipt_items DROP COLUMN unit_cost_minor;
