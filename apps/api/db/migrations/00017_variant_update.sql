-- +goose Up
-- Allow 'variant_update' in the replay ledger, and record why a variant's attributes moved.
--
-- The replay row exists for the same reason product_status's does (migration 00010): the write
-- is idempotent, so a retry after a lost acknowledgement is not merely safe but NECESSARY.
-- Without it the second attempt would answer 409 on a change that had already committed, and
-- the caller would report "could not rename this variant" about a variant that carries the new
-- name.
--
-- Its own migration for the reason 00007 gives: the primary key is (operation, request_key)
-- and this value belongs to no other command. 00010 is FROZEN — it shipped in the catalogue
-- round.
CREATE TABLE IF NOT EXISTS variant_update_audit (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    variant_id uuid NOT NULL REFERENCES product_variants(id) ON DELETE RESTRICT,
    from_sku text NOT NULL,
    to_sku text NOT NULL,
    from_color text NOT NULL,
    to_color text NOT NULL,
    from_size text NOT NULL,
    to_size text NOT NULL,
    reason text NOT NULL CHECK (length(btrim(reason)) > 0),
    changed_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

-- "Who changed this SKU and when, and can it be walked back?" is the question a till operator
-- asks when a barcode stops scanning. Not indexed on (variant_id, changed_at) for the same
-- reason product_status_audit is not: a variant is edited a handful of times ever, so an index
-- would be paid for on every insert and used by nothing. The first reader that walks history
-- is when it gets one.
COMMENT ON TABLE variant_update_audit IS
    'Append-only history of product_variants attribute changes. Written in the same transaction as the change itself.';

ALTER TABLE inventory_commands
    DROP CONSTRAINT inventory_commands_operation_check;
ALTER TABLE inventory_commands
    ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN ('reserve','sell','release','cancel','expire','adjust','order','order_cancel','product_status','variant_update'));

-- +goose Down
-- Do not silently discard catalogue history during a downgrade, for the two independent
-- reasons 00010 gives: variant_update_audit is the only record of why a SKU on the shelf was
-- renamed, and a variant_update replay row is unreadable to the older version, so a retrying
-- client would get a claim conflict about a command it cannot read.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM inventory_commands WHERE operation = 'variant_update') THEN
        RAISE EXCEPTION 'Cannot downgrade while variant_update replay rows exist';
    END IF;
    IF EXISTS (SELECT 1 FROM variant_update_audit) THEN
        RAISE EXCEPTION 'Cannot downgrade while variant update history exists';
    END IF;
    DROP TABLE IF EXISTS variant_update_audit;
    ALTER TABLE inventory_commands DROP CONSTRAINT inventory_commands_operation_check;
    ALTER TABLE inventory_commands
        ADD CONSTRAINT inventory_commands_operation_check
        CHECK (operation IN ('reserve','sell','release','cancel','expire','adjust','order','order_cancel','product_status'));
END $$;
-- +goose StatementEnd