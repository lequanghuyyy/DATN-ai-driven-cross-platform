-- +goose Up
-- Persist operation-level Shopify permission evidence without storing credentials or payloads.
-- Evidence intentionally contains only identifiers, sanitized error codes and rate-limit metadata.

ALTER TABLE shopify_connections
    ADD COLUMN partner_development boolean NOT NULL DEFAULT false,
    ADD COLUMN shop_plan_name text NOT NULL DEFAULT '';

UPDATE channels c SET status='disconnected',last_error=NULL
FROM shopify_connections s WHERE s.channel_id=c.id;

CREATE TABLE shopify_api_verification_runs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE CASCADE ON UPDATE RESTRICT,
    shop_domain varchar(253) NOT NULL
        CHECK (shop_domain ~ '^[a-z0-9][a-z0-9-]*[.]myshopify[.]com$'),
    shop_gid text,
    shop_currency varchar(3) CHECK (shop_currency IS NULL OR shop_currency ~ '^[A-Z]{3}$'),
    environment varchar(16) NOT NULL CHECK (environment IN ('sandbox','production','simulated','unknown')),
    api_version varchar(16) NOT NULL CHECK (api_version ~ '^20[0-9]{2}-(01|04|07|10)$'),
    shop_plan_name text,
    is_partner_development boolean,
    requested_scopes text[] NOT NULL DEFAULT '{}',
    granted_scopes text[] NOT NULL DEFAULT '{}',
    status varchar(16) NOT NULL CHECK (status IN ('success','partial','failed')),
    verified_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX shopify_api_verification_runs_latest
    ON shopify_api_verification_runs(channel_id, verified_at DESC);

CREATE TABLE shopify_api_capabilities (
    run_id uuid NOT NULL REFERENCES shopify_api_verification_runs(id) ON DELETE CASCADE,
    capability_key varchar(64) NOT NULL,
    provider varchar(32) NOT NULL DEFAULT 'shopify' CHECK (provider = 'shopify'),
    shop_domain varchar(253) NOT NULL
        CHECK (shop_domain ~ '^[a-z0-9][a-z0-9-]*[.]myshopify[.]com$'),
    environment varchar(16) NOT NULL CHECK (environment IN ('sandbox','production','simulated','unknown')),
    api_version varchar(16) NOT NULL CHECK (api_version ~ '^20[0-9]{2}-(01|04|07|10)$'),
    endpoint text NOT NULL,
    operation text NOT NULL,
    required_scopes text[] NOT NULL DEFAULT '{}',
    requested_scopes text[] NOT NULL DEFAULT '{}',
    granted_scopes text[] NOT NULL DEFAULT '{}',
    verification_status varchar(24) NOT NULL CHECK (verification_status IN (
        'NOT_CONFIGURED','NOT_REQUESTED','NOT_GRANTED','GRANTED_UNTESTED','VERIFIED',
        'DENIED','FAILED','NOT_SUPPORTED'
    )),
    http_status integer CHECK (http_status IS NULL OR http_status BETWEEN 100 AND 599),
    graphql_errors jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(graphql_errors) = 'array'),
    request_id varchar(128),
    verified_at timestamptz,
    rate_limit jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(rate_limit) = 'object'),
    evidence_reference text NOT NULL,
    reason text,
    PRIMARY KEY (run_id, capability_key)
);

CREATE TABLE shopify_sandbox_sku_evidence (
    run_id uuid NOT NULL REFERENCES shopify_api_verification_runs(id) ON DELETE CASCADE,
    canonical_sku varchar(128) NOT NULL,
    core_variant_id uuid REFERENCES product_variants(id) ON DELETE SET NULL,
    external_product_id text,
    external_variant_id text,
    external_inventory_item_id text,
    verification_status varchar(24) NOT NULL CHECK (verification_status IN (
        'NOT_CONFIGURED','NOT_REQUESTED','NOT_GRANTED','GRANTED_UNTESTED','VERIFIED',
        'DENIED','FAILED','NOT_SUPPORTED','MISSING','DUPLICATE','CONFLICT'
    )),
    reason text,
    PRIMARY KEY (run_id, canonical_sku),
    CHECK (external_product_id IS NULL OR external_product_id ~ '^gid://shopify/Product/[1-9][0-9]*$'),
    CHECK (external_variant_id IS NULL OR external_variant_id ~ '^gid://shopify/ProductVariant/[1-9][0-9]*$'),
    CHECK (external_inventory_item_id IS NULL OR external_inventory_item_id ~ '^gid://shopify/InventoryItem/[1-9][0-9]*$'),
    CHECK (verification_status <> 'VERIFIED' OR
        (external_product_id IS NOT NULL AND external_variant_id IS NOT NULL))
);

-- +goose Down
DROP TABLE shopify_sandbox_sku_evidence;
DROP TABLE shopify_api_capabilities;
DROP TABLE shopify_api_verification_runs;
ALTER TABLE shopify_connections DROP COLUMN shop_plan_name, DROP COLUMN partner_development;
