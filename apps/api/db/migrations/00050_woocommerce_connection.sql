-- A WooCommerce row represents one self-hosted development store for one OctoFlow shop.
-- Consumer credentials and webhook signing secrets are supplied by the server environment;
-- this table contains only verified identity, read capabilities, and connection evidence.

-- +goose Up
ALTER TABLE channels DROP CONSTRAINT channels_environment_check;
ALTER TABLE channels ADD CONSTRAINT channels_environment_check
    CHECK (environment IN ('sandbox','production','simulated','development'));
ALTER TABLE channels ADD CONSTRAINT channels_woocommerce_identity_unique
    UNIQUE (id, shop_id, code, type, environment);

CREATE TABLE woocommerce_connections (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    shop_id uuid NOT NULL UNIQUE REFERENCES shops(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    channel_id uuid NOT NULL UNIQUE,
    channel_code varchar(32) NOT NULL DEFAULT 'woocommerce' CHECK (channel_code = 'woocommerce'),
    channel_type varchar(16) NOT NULL DEFAULT 'website' CHECK (channel_type = 'website'),
    environment varchar(16) NOT NULL DEFAULT 'development' CHECK (environment = 'development'),
    store_origin text NOT NULL UNIQUE CHECK (store_origin ~ '^https?://[^/]+$'),
    store_name text NOT NULL CHECK (length(btrim(store_name)) BETWEEN 1 AND 200),
    home_url text NOT NULL CHECK (home_url ~ '^https?://[^[:space:]]+$'),
    site_url text NOT NULL CHECK (site_url ~ '^https?://[^[:space:]]+$'),
    currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    wp_version varchar(40) NOT NULL DEFAULT '',
    wc_version varchar(40) NOT NULL CHECK (length(btrim(wc_version)) > 0),
    capabilities jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(capabilities) = 'object'),
    connection_status varchar(16) NOT NULL DEFAULT 'disconnected'
        CHECK (connection_status IN ('connected','disconnected','error')),
    last_error_code varchar(48),
    connected_at timestamptz,
    last_verified_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT woocommerce_connections_channel_shop_fk FOREIGN KEY (channel_id, shop_id, channel_code, channel_type, environment)
        REFERENCES channels(id, shop_id, code, type, environment) ON DELETE RESTRICT ON UPDATE RESTRICT,
    CONSTRAINT woocommerce_connections_error_code_check CHECK (
        (connection_status = 'error') = (last_error_code IS NOT NULL)
    ),
    CONSTRAINT woocommerce_connections_updated_after_creation CHECK (updated_at >= created_at)
);

CREATE INDEX woocommerce_connections_status ON woocommerce_connections(connection_status, last_verified_at DESC);

-- +goose Down
-- Refuse to erase the only durable record of a development channel when rolling back.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM channels WHERE environment='development' AND code='woocommerce') THEN
        RAISE EXCEPTION 'Cannot remove WooCommerce development channels while they exist';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE woocommerce_connections;
ALTER TABLE channels DROP CONSTRAINT channels_woocommerce_identity_unique;
ALTER TABLE channels DROP CONSTRAINT channels_environment_check;
ALTER TABLE channels ADD CONSTRAINT channels_environment_check
    CHECK (environment IN ('sandbox','production','simulated'));
