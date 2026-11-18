-- Channel prices are independent from the Core catalogue and inventory revisions.
-- Amounts are decimal major units because marketplaces use different currency scales.
-- +goose Up
CREATE TABLE channel_variant_prices (
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    product_id uuid NOT NULL REFERENCES products(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    variant_id uuid NOT NULL REFERENCES product_variants(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    override_amount numeric(18,4) CHECK (override_amount IS NULL OR override_amount >= 0),
    desired_amount numeric(18,4) NOT NULL CHECK (desired_amount >= 0),
    last_pushed_amount numeric(18,4) CHECK (last_pushed_amount IS NULL OR last_pushed_amount >= 0),
    last_verified_amount numeric(18,4) CHECK (last_verified_amount IS NULL OR last_verified_amount >= 0),
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    sync_state varchar(20) NOT NULL DEFAULT 'pending'
        CHECK (sync_state IN ('pending','syncing','verified','drifted','failed','blocked')),
    last_error_code varchar(48),
    last_pushed_at timestamptz,
    last_verified_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(channel_id, variant_id),
    UNIQUE(channel_id, product_id, variant_id),
    CHECK (last_verified_amount IS NULL OR last_verified_at IS NOT NULL)
);

CREATE INDEX channel_variant_prices_product ON channel_variant_prices(product_id, channel_id, variant_id);
CREATE INDEX channel_variant_prices_attention ON channel_variant_prices(channel_id, updated_at DESC)
    WHERE sync_state IN ('pending','drifted','failed','blocked');

CREATE TABLE channel_variant_price_audit (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    product_id uuid NOT NULL REFERENCES products(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    variant_id uuid NOT NULL REFERENCES product_variants(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    revision bigint NOT NULL CHECK (revision > 0),
    currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    previous_amount numeric(18,4) CHECK (previous_amount IS NULL OR previous_amount >= 0),
    desired_amount numeric(18,4) NOT NULL CHECK (desired_amount >= 0),
    actor_user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    request_key varchar(128) NOT NULL UNIQUE CHECK (request_key ~ '^[A-Za-z0-9._:-]{1,128}$'),
    reason varchar(500) NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE(channel_id, variant_id, revision)
);

-- +goose Down
-- Preserve commercial price decisions and their audit trail once written.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM channel_variant_price_audit) OR EXISTS (SELECT 1 FROM channel_variant_prices) THEN
        RAISE EXCEPTION 'Cannot remove channel price overrides or their audit history';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE channel_variant_price_audit;
DROP INDEX channel_variant_prices_attention;
DROP INDEX channel_variant_prices_product;
DROP TABLE channel_variant_prices;
