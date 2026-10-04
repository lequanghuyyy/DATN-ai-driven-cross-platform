-- +goose Up
-- Make a stock adjustment explainable after the fact.
--
-- AdjustRequest.Reason has been accepted since POST /api/v1/inventory/adjust shipped, and
-- its doc comment claims "the audit trail is the inventory_commands row written alongside".
-- That is true of the *movement* and false of the *justification*: inventory_commands stores
-- only a SHA-256 fingerprint, which proves a replay carried the same reason and nothing more.
-- The text itself was never written anywhere. "Who reduced this SKU by 40, and why?" had no
-- answer in the database.
--
-- This is the same defect 00008 fixed for order cancellations, and it was left behind when
-- that was fixed — so it is fixed the same way here.
--
-- Why a column on inventory_commands rather than a table: unlike an order, an adjustment has
-- no lifecycle. It is one movement plus one sentence, written once and never revisited, so a
-- column ON the audit row keeps the justification inseparable from the movement it explains.
-- A separate table would need its own key and its own drift problem for no query that this
-- does not already answer with a join on (operation, request_key).
--
-- Nullable on purpose. Every inventory_commands row already committed is a reserve, sell,
-- release, cancel, expire, adjust, order, order_cancel or product_status write, and the other
-- eight have no such text at all. NULL is the honest value for them and for nothing else.
--
-- Note for anyone editing ClaimInventoryCommand: Go's zero value for this column is the empty
-- STRING, not SQL NULL. An empty string would sail past a nullable column and record a
-- justification that is blank, which is the failure this migration exists to remove. The query
-- therefore wraps the argument in NULLIF(..., '') so the two are the same value on the way in.
ALTER TABLE inventory_commands ADD COLUMN reason text;

-- Length is bounded by the Go side too (inventory.maxReasonLength); the CHECK is here so a
-- future writer that bypasses the handler cannot write an unbounded justification into the one
-- table that is deliberately never pruned.
ALTER TABLE inventory_commands ADD CONSTRAINT inventory_commands_reason_length
    CHECK (reason IS NULL OR length(reason) BETWEEN 1 AND 500);

-- An empty reason is not a reason. NULLIF in the claim query already turns the eight
-- reason-less operations into NULL, so this constraint fires only if some future writer
-- bypasses that query — and a blank justification in an audit table is worse than no
-- justification, because it looks like an answer.
ALTER TABLE inventory_commands ADD CONSTRAINT inventory_commands_reason_not_blank
    CHECK (reason IS NULL OR length(btrim(reason)) > 0);

-- Index for the question an operator actually asks after a discrepancy: "show me every
-- adjustment, newest first". Partial, because it is only adjustments that carry a reason and
-- the table is never pruned (00011) — an index over eight other operations would be paying for
-- rows nobody queries this way.
CREATE INDEX inventory_commands_adjust_recent
    ON inventory_commands(operation, created_at DESC)
    WHERE operation = 'adjust';

-- +goose Down
-- The reason text is the only record of why stock moved, and no other table holds it.
-- Refuse rather than discard it: a successful downgrade here would make a past adjustment
-- unexplainable, which is the exact loss 00008 also refuses.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM inventory_commands WHERE operation = 'adjust' AND reason IS NOT NULL) THEN
        RAISE EXCEPTION 'Cannot drop stock adjustment reasons while recorded adjustments exist; the text exists nowhere else';
    END IF;
END $$;
-- +goose StatementEnd
DROP INDEX inventory_commands_adjust_recent;
ALTER TABLE inventory_commands DROP CONSTRAINT inventory_commands_reason_not_blank;
ALTER TABLE inventory_commands DROP CONSTRAINT inventory_commands_reason_length;
ALTER TABLE inventory_commands DROP COLUMN reason;