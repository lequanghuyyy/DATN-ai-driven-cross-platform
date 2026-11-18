-- +goose Up
CREATE TABLE lazada_oauth_states (
    state_hash text PRIMARY KEY,
    initiated_by uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    expires_at timestamptz NOT NULL,
    consumed_at timestamptz,
    outcome text NOT NULL DEFAULT 'pending' CHECK (outcome IN ('pending','failed','denied','connected'))
);
CREATE INDEX lazada_oauth_states_expiry ON lazada_oauth_states(expires_at);

CREATE TABLE lazada_connections (
    channel_id uuid PRIMARY KEY REFERENCES channels(id) ON DELETE RESTRICT,
    shop_id uuid NOT NULL REFERENCES shops(id) ON DELETE RESTRICT,
    seller_id text NOT NULL CHECK (length(btrim(seller_id)) > 0),
    country char(2) NOT NULL CHECK (country='vn'),
    status text NOT NULL CHECK (status IN ('connected','disconnected','reauthorization_required','error')),
    access_token_ciphertext bytea,
    access_token_expires_at timestamptz,
    refresh_token_ciphertext bytea,
    refresh_token_expires_at timestamptz,
    capabilities jsonb NOT NULL DEFAULT '{}'::jsonb,
    last_verified_at timestamptz,
    last_error_code text,
    connected_at timestamptz,
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (shop_id,seller_id,country)
);
CREATE TABLE lazada_mapping_issues (
    channel_id uuid NOT NULL REFERENCES lazada_connections(channel_id) ON DELETE CASCADE,
    sku_id text NOT NULL,
    product_id text NOT NULL,
    seller_sku text NOT NULL,
    reason text NOT NULL,
    observed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(channel_id,sku_id)
);
CREATE INDEX lazada_mapping_issues_seller_sku ON lazada_mapping_issues(channel_id,seller_sku);

CREATE TABLE lazada_listing_metadata (
    listing_id uuid PRIMARY KEY REFERENCES channel_listings(id) ON DELETE CASCADE,
    channel_id uuid NOT NULL REFERENCES lazada_connections(channel_id) ON DELETE RESTRICT,
    country char(2) NOT NULL CHECK (country='vn'),
    remote_product_status text NOT NULL,
    remote_sku_status text NOT NULL,
    last_synced_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

-- +goose Down
DROP TABLE lazada_listing_metadata;
DROP TABLE lazada_mapping_issues;
DROP TABLE lazada_connections;
DROP TABLE lazada_oauth_states;
