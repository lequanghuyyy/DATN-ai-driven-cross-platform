-- Price is catalog data, independent of physical stock. Keep price evidence append-only and
-- require an authenticated actor for every real price change.
-- +goose Up
CREATE TABLE IF NOT EXISTS product_price_audit (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id uuid NOT NULL REFERENCES products(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    variant_id uuid NOT NULL REFERENCES product_variants(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    request_key varchar(128) NOT NULL UNIQUE
        CHECK (request_key ~ '^[A-Za-z0-9._:-]{1,128}$'),
    from_price_minor bigint CHECK (from_price_minor IS NULL OR from_price_minor >= 0),
    to_price_minor bigint CHECK (to_price_minor IS NULL OR to_price_minor >= 0),
    product_version_before bigint NOT NULL CHECK (product_version_before > 0),
    product_version_after bigint NOT NULL CHECK (product_version_after > product_version_before),
    actor_user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    changed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK (from_price_minor IS DISTINCT FROM to_price_minor)
);

CREATE INDEX IF NOT EXISTS product_price_audit_history
    ON product_price_audit(product_id, changed_at DESC, id DESC);

-- +goose Down
-- Price history is business evidence; do not discard it during a downgrade.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM product_price_audit) THEN
        RAISE EXCEPTION 'Cannot downgrade while product price audit rows exist';
    END IF;
END $$;
-- +goose StatementEnd
DROP INDEX IF EXISTS product_price_audit_history;
DROP TABLE IF EXISTS product_price_audit;
