-- +goose Up
-- Marketplace commercial values are evidence separate from Core catalogue pricing.
-- Nullable amounts preserve the difference between an observed zero and an unknown value.
CREATE TABLE order_external_snapshots (
    order_id uuid PRIMARY KEY REFERENCES orders(id) ON DELETE RESTRICT,
    external_order_number varchar(128),
    external_created_at timestamptz,
    external_updated_at timestamptz,
    last_observed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    source varchar(16) NOT NULL CHECK (source IN ('webhook','polling','simulator')),
    external_revision varchar(128),
    fingerprint char(64) NOT NULL CHECK (fingerprint ~ '^[0-9a-f]{64}$'),
    external_status varchar(64) NOT NULL,
    currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    core_currency char(3) NOT NULL CHECK (core_currency ~ '^[A-Z]{3}$'),
    core_catalogue_total_minor bigint NOT NULL CHECK (core_catalogue_total_minor >= 0),
    amount_observation varchar(16) NOT NULL DEFAULT 'unknown'
        CHECK (amount_observation IN ('unknown','partial','observed')),
    items_subtotal numeric(20,4) CHECK (items_subtotal IS NULL OR items_subtotal >= 0),
    discount_total numeric(20,4) CHECK (discount_total IS NULL OR discount_total >= 0),
    shipping_total numeric(20,4) CHECK (shipping_total IS NULL OR shipping_total >= 0),
    tax_total numeric(20,4) CHECK (tax_total IS NULL OR tax_total >= 0),
    extra_charges numeric(20,4) CHECK (extra_charges IS NULL OR extra_charges >= 0),
    marketplace_total numeric(20,4) CHECK (marketplace_total IS NULL OR marketplace_total >= 0),
    payment_status varchar(32),
    payment_method varchar(64),
    payment_provider varchar(64),
    amount_paid numeric(20,4) CHECK (amount_paid IS NULL OR amount_paid >= 0),
    amount_due numeric(20,4) CHECK (amount_due IS NULL OR amount_due >= 0),
    payment_observed_at timestamptz,
    payment_observation_source varchar(32),
    settlement_status varchar(32),
    CHECK (amount_observation <> 'observed' OR marketplace_total IS NOT NULL)
);

CREATE TABLE order_external_lines (
    id bigserial PRIMARY KEY,
    order_id uuid NOT NULL REFERENCES orders(id) ON DELETE RESTRICT,
    external_line_id varchar(128) NOT NULL,
    external_product_id varchar(128),
    external_variant_id varchar(128),
    sku varchar(128),
    product_name text,
    quantity integer NOT NULL CHECK (quantity > 0),
    currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    original_unit_price numeric(20,4) CHECK (original_unit_price IS NULL OR original_unit_price >= 0),
    discount_total numeric(20,4) CHECK (discount_total IS NULL OR discount_total >= 0),
    final_line_total numeric(20,4) CHECK (final_line_total IS NULL OR final_line_total >= 0),
    tax_total numeric(20,4) CHECK (tax_total IS NULL OR tax_total >= 0),
    source varchar(16) NOT NULL CHECK (source IN ('webhook','polling','simulator')),
    revision varchar(128),
    observed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    fingerprint char(64) NOT NULL CHECK (fingerprint ~ '^[0-9a-f]{64}$'),
    UNIQUE(order_id, external_line_id, fingerprint)
);
CREATE INDEX order_external_lines_order ON order_external_lines(order_id, observed_at DESC);

-- Payment observations are append-only evidence. A marketplace's PAID state is not settlement.
CREATE TABLE order_payment_observations (
    id bigserial PRIMARY KEY,
    order_id uuid NOT NULL REFERENCES orders(id) ON DELETE RESTRICT,
    source varchar(16) NOT NULL CHECK (source IN ('webhook','polling','manual')),
    external_status varchar(32),
    payment_method varchar(64),
    provider varchar(64),
    currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    amount_paid numeric(20,4) CHECK (amount_paid IS NULL OR amount_paid >= 0),
    amount_due numeric(20,4) CHECK (amount_due IS NULL OR amount_due >= 0),
    transaction_reference varchar(128),
    observed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    actor_user_id uuid REFERENCES users(id) ON DELETE RESTRICT,
    evidence_fingerprint char(64) NOT NULL CHECK (evidence_fingerprint ~ '^[0-9a-f]{64}$'),
    UNIQUE(order_id, evidence_fingerprint)
);

ALTER TABLE order_returns
    ADD COLUMN external_return_id varchar(128),
    ADD COLUMN external_status varchar(64),
    ADD COLUMN source_platform varchar(32),
    ADD COLUMN external_reason text,
    ADD COLUMN external_observed_at timestamptz,
    ADD COLUMN external_fingerprint char(64)
        CHECK (external_fingerprint IS NULL OR external_fingerprint ~ '^[0-9a-f]{64}$');

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM order_external_snapshots) OR EXISTS (SELECT 1 FROM order_external_lines)
       OR EXISTS (SELECT 1 FROM order_payment_observations)
       OR EXISTS (SELECT 1 FROM order_returns WHERE external_return_id IS NOT NULL OR external_fingerprint IS NOT NULL) THEN
        RAISE EXCEPTION 'Cannot remove external order, payment, or return evidence';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE order_returns
    DROP COLUMN external_fingerprint, DROP COLUMN external_observed_at,
    DROP COLUMN external_reason, DROP COLUMN source_platform,
    DROP COLUMN external_status, DROP COLUMN external_return_id;
DROP TABLE order_payment_observations;
DROP TABLE order_external_lines;
DROP TABLE order_external_snapshots;
