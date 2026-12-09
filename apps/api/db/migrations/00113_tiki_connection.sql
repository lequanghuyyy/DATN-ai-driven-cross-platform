-- +goose Up
-- No channel is marked connected by migration: seller identity must first be verified live.
CREATE TABLE tiki_connections (
    channel_id uuid PRIMARY KEY REFERENCES channels(id) ON DELETE RESTRICT,
    shop_id uuid NOT NULL UNIQUE REFERENCES shops(id) ON DELETE RESTRICT,
    seller_id text NOT NULL UNIQUE CHECK (seller_id ~ '^[1-9][0-9]{0,31}$'),
    sid text NOT NULL,
    seller_name text NOT NULL,
    operation_models jsonb NOT NULL DEFAULT '[]',
    status text NOT NULL CHECK (status IN ('connected','disconnected','error')),
    access_token_ciphertext bytea,
    access_token_expires_at timestamptz,
    credential_fingerprint text NOT NULL,
    products_read_verified_at timestamptz,
    last_verified_at timestamptz,
    last_error_code text,
    connected_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (channel_id,shop_id),
    CHECK ((access_token_ciphertext IS NULL) = (access_token_expires_at IS NULL))
);

-- Tenant equality is enforced in the database as well as in repository queries.
-- +goose StatementBegin
CREATE FUNCTION tiki_check_channel() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM channels WHERE id=NEW.channel_id AND shop_id=NEW.shop_id
        AND code='tiki' AND type='marketplace' AND environment='production') THEN
        RAISE EXCEPTION 'Tiki channel identity mismatch';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER tiki_connection_identity BEFORE INSERT OR UPDATE ON tiki_connections
    FOR EACH ROW EXECUTE FUNCTION tiki_check_channel();

CREATE TABLE tiki_listing_metadata (
    listing_id uuid PRIMARY KEY REFERENCES channel_listings(id) ON DELETE RESTRICT,
    channel_id uuid NOT NULL REFERENCES tiki_connections(channel_id) ON DELETE RESTRICT,
    remote_product_id text NOT NULL,
    tiki_sku text NOT NULL,
    seller_sku text NOT NULL,
    active integer,
    inventory_type text NOT NULL DEFAULT '',
    remote_inventory jsonb,
    observed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (channel_id,remote_product_id)
);
-- +goose StatementBegin
CREATE FUNCTION tiki_check_listing() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM channel_listings WHERE id=NEW.listing_id AND channel_id=NEW.channel_id
        AND external_product_id=NEW.remote_product_id AND external_variant_id=NEW.remote_product_id
        AND external_sku=NEW.seller_sku) THEN
        RAISE EXCEPTION 'Tiki listing identity mismatch';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER tiki_listing_identity BEFORE INSERT OR UPDATE ON tiki_listing_metadata
    FOR EACH ROW EXECUTE FUNCTION tiki_check_listing();

CREATE TABLE tiki_audit (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    channel_id uuid NOT NULL REFERENCES tiki_connections(channel_id) ON DELETE RESTRICT,
    actor_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    action text NOT NULL CHECK (action IN ('connect','verify','verify_failed','disconnect','mapping_import')),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX tiki_audit_channel_time ON tiki_audit(channel_id,created_at DESC,id DESC);

-- +goose Down
-- Never silently discard connection, mapping or audit evidence.
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM tiki_connections) THEN
        RAISE EXCEPTION 'Cannot downgrade while Tiki connection evidence exists';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE tiki_audit;
DROP TABLE tiki_listing_metadata;
DROP FUNCTION tiki_check_listing();
DROP TABLE tiki_connections;
DROP FUNCTION tiki_check_channel();
