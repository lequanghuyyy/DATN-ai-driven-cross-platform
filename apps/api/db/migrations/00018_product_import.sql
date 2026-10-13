-- +goose Up
-- CSV import needs a way to say "this product already exists" without a second round trip per
-- row, and a way to say "these rows below failed" without rolling the whole file back.
--
-- Why this is NOT a staging table: a staging table would hold half-written catalogue rows
-- after a crash, and a catalogue is read by the reservation engine on every request. A half
-- imported product is worse than an unimported one.
--
-- Why there is no id column: identity is products.id, which gen_random_uuid() already mints
-- and which every order line and balance already points at. A surrogate key here would create
-- a second identity for the same entity, and the import would have to choose between them.
--
-- import_batch_id exists on the audit row so a file can be traced after the fact. It is NOT a
-- foreign key into a table of batches: the batch is the request, and the request may fail
-- before anything is written, in which case there is nothing to point at.
CREATE TABLE IF NOT EXISTS product_import_audit (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    import_batch_id uuid NOT NULL,
    row_number integer NOT NULL CHECK (row_number > 0),
    product_id uuid NOT NULL REFERENCES products(id) ON DELETE RESTRICT,
    sku varchar(64) NOT NULL,
    action text NOT NULL CHECK (action IN ('created','attached','unchanged')),
    imported_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    -- One row per (batch, line). Re-running the same file twice must not produce two audit
    -- rows for one line, or "what did this file change" stops having an answer.
    CONSTRAINT product_import_audit_line_unique UNIQUE (import_batch_id, row_number)
);

COMMENT ON TABLE product_import_audit IS
    'Per-line record of a CSV product import. Written in the same transaction as the row it created or attached.';

CREATE INDEX product_import_audit_batch_idx ON product_import_audit (import_batch_id);

-- +goose Down
-- Do not silently discard import history during a downgrade: the audit row is the only record
-- of which catalogue rows a given file produced.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM product_import_audit) THEN
        RAISE EXCEPTION 'Cannot downgrade while product import history exists';
    END IF;
    DROP TABLE IF EXISTS product_import_audit;
END $$;
-- +goose StatementEnd