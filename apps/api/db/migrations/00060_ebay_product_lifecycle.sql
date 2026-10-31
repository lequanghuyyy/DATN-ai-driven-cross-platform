-- Durable eBay Inventory Item / Offer lifecycle actions and marketplace-specific configuration.
-- eBay writes are queued only in the explicitly enabled non-production Sandbox connector.
-- +goose Up
ALTER TABLE channel_listings
    ADD COLUMN ebay_price_value numeric(18,3),
    ADD COLUMN ebay_price_currency varchar(3),
    ADD CONSTRAINT channel_listings_ebay_price_pair_check CHECK (
        (ebay_price_value IS NULL) = (ebay_price_currency IS NULL)
    ),
    ADD CONSTRAINT channel_listings_ebay_currency_check CHECK (
        ebay_price_currency IS NULL OR ebay_price_currency ~ '^[A-Z]{3}$'
    );

CREATE TABLE ebay_product_publications (
    channel_id uuid NOT NULL REFERENCES ebay_connections(channel_id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    product_id uuid NOT NULL REFERENCES products(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    product_version bigint NOT NULL DEFAULT 0 CHECK (product_version >= 0),
    publication_state varchar(24) NOT NULL DEFAULT 'not_exported'
        CHECK (publication_state IN ('not_exported','draft','published','unpublished','sync_pending','sync_failed','conflict','blocked')),
    mapping_state varchar(24) NOT NULL DEFAULT 'unmapped'
        CHECK (mapping_state IN ('unmapped','mapped','verification_pending','verified','conflict')),
    catalog_sync_state varchar(24) NOT NULL DEFAULT 'not_synced'
        CHECK (catalog_sync_state IN ('not_synced','sync_pending','verified','sync_failed','conflict','blocked')),
    inventory_item_group_key varchar(50),
    group_write_attempted_at timestamptz,
    remote_listing_id varchar(128),
    marketplace_id varchar(32) NOT NULL CHECK (marketplace_id ~ '^EBAY_[A-Z0-9_]{2,24}$'),
    category_id varchar(64),
    merchant_location_key varchar(50),
    price_currency varchar(3) CHECK (price_currency IS NULL OR price_currency ~ '^[A-Z]{3}$'),
    configuration jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(configuration)='object'),
    last_error_code varchar(48),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(channel_id,product_id)
);
CREATE UNIQUE INDEX ebay_product_publications_group_unique
    ON ebay_product_publications(channel_id,inventory_item_group_key)
    WHERE inventory_item_group_key IS NOT NULL;

CREATE TABLE ebay_product_sync_jobs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id uuid NOT NULL REFERENCES ebay_connections(channel_id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    product_id uuid NOT NULL REFERENCES products(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    product_version bigint NOT NULL CHECK (product_version > 0),
    operation varchar(24) NOT NULL CHECK (operation IN ('draft','sync','publish','withdraw','price_sync')),
    payload jsonb NOT NULL CHECK (jsonb_typeof(payload)='object'),
    idempotency_key varchar(128) NOT NULL CHECK (idempotency_key ~ '^[A-Za-z0-9._:-]{1,128}$'),
    request_sha256 char(64) NOT NULL CHECK (request_sha256 ~ '^[0-9a-f]{64}$'),
    actor_user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    state varchar(16) NOT NULL DEFAULT 'pending'
        CHECK (state IN ('pending','processing','retrying','succeeded','failed','conflict','blocked','superseded')),
    attempt_count integer NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    safe_error_code varchar(48),
    remote_listing_id varchar(128),
    lease_until timestamptz,
    next_attempt_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    started_at timestamptz,
    finished_at timestamptz,
    verified_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT ebay_product_job_lease_check CHECK ((state='processing')=(lease_until IS NOT NULL)),
    CONSTRAINT ebay_product_job_verified_check CHECK ((state='succeeded')=(verified_at IS NOT NULL)),
    CONSTRAINT ebay_product_job_finished_check CHECK ((state IN ('processing','pending','retrying'))=(finished_at IS NULL)),
    CONSTRAINT ebay_product_job_idempotency_unique UNIQUE(channel_id,idempotency_key)
);
CREATE INDEX ebay_product_jobs_work ON ebay_product_sync_jobs(state,next_attempt_at,created_at)
    WHERE state IN ('pending','retrying','processing');
CREATE INDEX ebay_product_jobs_product_history ON ebay_product_sync_jobs(channel_id,product_id,created_at DESC);

-- A SKU reservation makes an ambiguous Inventory Item PUT reconcilable after a worker restart.
-- A remote SKU discovered before this job's first write is still a conflict; the reservation
-- alone never grants ownership of an existing seller item.
CREATE TABLE ebay_product_sku_claims (
    channel_id uuid NOT NULL REFERENCES ebay_connections(channel_id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    external_sku varchar(128) NOT NULL,
    product_id uuid NOT NULL REFERENCES products(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    variant_id uuid NOT NULL REFERENCES product_variants(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    job_id uuid NOT NULL REFERENCES ebay_product_sync_jobs(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    write_attempted_at timestamptz,
    remote_verified_at timestamptz,
    payload_sha256 char(64),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(channel_id,external_sku),
    UNIQUE(channel_id,variant_id),
    CHECK ((remote_verified_at IS NULL) OR write_attempted_at IS NOT NULL),
    CHECK ((payload_sha256 IS NULL) OR payload_sha256 ~ '^[0-9a-f]{64}$')
);
CREATE INDEX ebay_product_sku_claims_product ON ebay_product_sku_claims(channel_id,product_id);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM ebay_product_sku_claims) OR EXISTS (SELECT 1 FROM ebay_product_sync_jobs) OR EXISTS (SELECT 1 FROM ebay_product_publications) OR
       EXISTS (SELECT 1 FROM channel_listings WHERE ebay_price_value IS NOT NULL OR ebay_price_currency IS NOT NULL) THEN
        RAISE EXCEPTION 'Cannot remove eBay lifecycle state after product or price work has been recorded';
    END IF;
END $$;
-- +goose StatementEnd
DROP INDEX ebay_product_sku_claims_product;
DROP TABLE ebay_product_sku_claims;
DROP INDEX ebay_product_jobs_product_history;
DROP INDEX ebay_product_jobs_work;
DROP TABLE ebay_product_sync_jobs;
DROP INDEX ebay_product_publications_group_unique;
DROP TABLE ebay_product_publications;
ALTER TABLE channel_listings
    DROP CONSTRAINT channel_listings_ebay_currency_check,
    DROP CONSTRAINT channel_listings_ebay_price_pair_check,
    DROP COLUMN ebay_price_currency,
    DROP COLUMN ebay_price_value;
