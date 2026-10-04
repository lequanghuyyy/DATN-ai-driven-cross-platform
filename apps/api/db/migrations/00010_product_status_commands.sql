-- +goose Up
-- Add 'product_status' to the replay ledger's allowed operations.
--
-- A status change here is idempotent, so the question is not whether a retry is safe but
-- whether it is USEFUL. It is not, and the difference shows up on the second attempt:
--
--   PATCH /api/v1/products/{id}  {"status":"archived"}   -> 200, archived
--   ... response lost, client retries with the SAME Idempotency-Key ...
--   PATCH /api/v1/products/{id}  {"status":"archived"}   -> 409 STATE_CONFLICT
--
-- That 409 would be a lie. The client's request DID take effect; only the acknowledgement was
-- lost. A caller that treats it as a failure retries with a new key, or worse, reports "could
-- not archive this product" about a product that is archived. So this writer claims a key and
-- replays the committed response, exactly as every other write in this API does.
--
-- Its own migration, for the reason 00007 gives: the primary key is (operation, request_key)
-- and this value belongs to no other command. 00006 is FROZEN — it shipped in 83bfb9b.
CREATE TABLE IF NOT EXISTS product_status_audit (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id uuid NOT NULL REFERENCES products(id) ON DELETE RESTRICT,
    from_status text NOT NULL CHECK (from_status IN ('active','draft','archived','out_of_stock')),
    to_status text NOT NULL CHECK (to_status IN ('active','draft','archived','out_of_stock')),
    changed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT product_status_audit_moved CHECK (from_status <> to_status)
);

-- Who wants this? The question it answers is "when did this listing go live, and why did it
-- stop selling" — which is the audit an order of a status change is for, and the reason
-- order_status_history exists. product_status_audit is deliberately NOT indexed on
-- (product_id, changed_at): at V1 a product changes status a handful of times ever, so an
-- index would be paid for on every insert and used by nothing. If it ever grows a reader that
-- walks history, the index is the first thing to add.
COMMENT ON TABLE product_status_audit IS
    'Append-only history of products.status changes. Written in the same transaction as the change itself.';

ALTER TABLE inventory_commands
    DROP CONSTRAINT inventory_commands_operation_check;
ALTER TABLE inventory_commands
    ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN ('reserve','sell','release','cancel','expire','adjust','order','order_cancel','product_status'));

-- +goose Down
-- Do not silently discard catalogue history during a downgrade.
--
-- Two independent reasons to refuse, and both are checked: product_status_audit is the only
-- record of why a listing went live or stopped selling, and a product_status replay row is
-- unrecognisable to the version being downgraded to, so a client retrying an archive against
-- it would get a claim conflict about a command it cannot read.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM inventory_commands
        WHERE operation = 'product_status'
    ) THEN
        RAISE EXCEPTION 'Cannot downgrade while product_status replay rows exist';
    END IF;
    IF EXISTS (SELECT 1 FROM product_status_audit) THEN
        RAISE EXCEPTION 'Cannot downgrade while product status history exists';
    END IF;
END $$;
-- +goose StatementEnd

DROP TABLE product_status_audit;

ALTER TABLE inventory_commands
    DROP CONSTRAINT inventory_commands_operation_check;
ALTER TABLE inventory_commands
    ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN ('reserve','sell','release','cancel','expire','adjust','order','order_cancel'));
