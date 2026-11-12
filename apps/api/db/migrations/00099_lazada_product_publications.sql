-- +goose Up
-- A Lazada product write is a remote side effect, not a publication flag. These tables keep
-- the CreateProduct request durable, serialize it per Core product, and record independent
-- remote identity, QC and price evidence. Inventory allocation remains a separate fact.
ALTER TABLE lazada_connections
    ADD COLUMN seller_model varchar(16) NOT NULL DEFAULT 'standard'
        CHECK (seller_model IN ('standard','market_ease'));

ALTER TABLE lazada_listing_metadata
    ADD COLUMN shop_sku text NOT NULL DEFAULT '',
    ADD COLUMN origin varchar(16) NOT NULL DEFAULT 'imported'
        CHECK (origin IN ('imported','octoflow')),
    ADD COLUMN last_qc_status varchar(24),
    ADD COLUMN last_qc_reason_code varchar(64),
    ADD COLUMN last_qc_reason text;

-- Lazada assigns a SkuId per seller SKU. Two Core variants must never point at one remote SKU;
-- the mapping importer and the product publisher both rely on the database to reject that.
CREATE UNIQUE INDEX channel_listings_channel_remote_sku_unique
    ON channel_listings(channel_id, external_variant_id)
    WHERE external_variant_id IS NOT NULL AND btrim(external_variant_id) <> '';

CREATE TABLE lazada_product_publications (
    channel_id uuid NOT NULL REFERENCES lazada_connections(channel_id) ON DELETE RESTRICT,
    product_id uuid NOT NULL REFERENCES products(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    product_version bigint NOT NULL CHECK (product_version > 0),
    spec_fingerprint char(64) NOT NULL CHECK (spec_fingerprint ~ '^[0-9a-f]{64}$'),
    state varchar(32) NOT NULL DEFAULT 'not_exported'
        CHECK (state IN ('not_exported','queued','creating','create_submitted',
            'mapping_verification_pending','qc_pending','qc_approved','qc_rejected',
            'live','inactive','blocked','failed','needs_reconciliation','superseded')),
    remote_item_id text CHECK (remote_item_id IS NULL OR remote_item_id ~ '^[1-9][0-9]{0,19}$'),
    remote_product_status varchar(32) NOT NULL DEFAULT '',
    remote_skus jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(remote_skus)='array'),
    expected_sku_count integer NOT NULL DEFAULT 0 CHECK (expected_sku_count >= 0),
    verified_sku_count integer NOT NULL DEFAULT 0 CHECK (verified_sku_count >= 0),
    mapping_state varchar(24) NOT NULL DEFAULT 'unmapped'
        CHECK (mapping_state IN ('unmapped','verification_pending','mapped','conflict')),
    price_state varchar(24) NOT NULL DEFAULT 'pending'
        CHECK (price_state IN ('pending','verified','drift','blocked')),
    qc_status varchar(24) CHECK (qc_status IS NULL OR qc_status IN ('pending','approved','rejected','unknown')),
    qc_reason_code varchar(64),
    qc_reason text,
    last_error_code varchar(64),
    latest_job_id uuid,
    verified_at timestamptz,
    qc_checked_at timestamptz,
    live_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (channel_id, product_id),
    CHECK (verified_sku_count <= expected_sku_count),
    CHECK (state NOT IN ('mapping_verification_pending','qc_pending','qc_approved','qc_rejected','live','inactive')
        OR remote_item_id IS NOT NULL)
);

CREATE UNIQUE INDEX lazada_product_remote_identity_unique
    ON lazada_product_publications(channel_id, remote_item_id)
    WHERE remote_item_id IS NOT NULL;

CREATE TABLE lazada_product_publish_jobs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id uuid NOT NULL REFERENCES lazada_connections(channel_id) ON DELETE RESTRICT,
    product_id uuid NOT NULL REFERENCES products(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    request_key varchar(128) NOT NULL CHECK (request_key ~ '^[A-Za-z0-9._:-]{1,128}$'),
    request_sha256 char(64) NOT NULL CHECK (request_sha256 ~ '^[0-9a-f]{64}$'),
    product_version bigint NOT NULL CHECK (product_version > 0),
    spec_fingerprint char(64) NOT NULL CHECK (spec_fingerprint ~ '^[0-9a-f]{64}$'),
    operation varchar(16) NOT NULL DEFAULT 'create'
        CHECK (operation IN ('create','update','reconcile')),
    state varchar(32) NOT NULL DEFAULT 'queued'
        CHECK (state IN ('queued','creating','create_submitted','mapping_verification_pending',
            'qc_pending','qc_approved','qc_rejected','live','inactive','blocked','failed',
            'needs_reconciliation','superseded')),
    attempt_count integer NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    lease_until timestamptz,
    retry_after timestamptz NOT NULL DEFAULT clock_timestamp(),
    last_error_code varchar(64),
    remote_item_id text CHECK (remote_item_id IS NULL OR remote_item_id ~ '^[1-9][0-9]{0,19}$'),
    correlation_id uuid NOT NULL DEFAULT gen_random_uuid(),
    actor_user_id uuid REFERENCES users(id) ON DELETE RESTRICT,
    submitted_at timestamptz,
    verified_at timestamptz,
    qc_checked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT lazada_product_publish_request_unique UNIQUE (channel_id, request_key),
    CHECK (state <> 'creating' OR submitted_at IS NULL OR lease_until IS NOT NULL)
);

-- A single active remote action per Core product is the database-level duplicate guard. The
-- partial index also makes a concurrent double confirmation lose the race before any POST.
CREATE UNIQUE INDEX lazada_product_publish_one_active
    ON lazada_product_publish_jobs(channel_id, product_id)
    WHERE state IN ('queued','creating','create_submitted','mapping_verification_pending',
        'qc_pending','qc_approved','needs_reconciliation');

CREATE INDEX lazada_product_publish_due
    ON lazada_product_publish_jobs(retry_after, created_at)
    WHERE state IN ('queued','creating','create_submitted','mapping_verification_pending',
        'qc_pending','qc_approved','needs_reconciliation');

CREATE INDEX lazada_product_publish_product_history
    ON lazada_product_publish_jobs(channel_id, product_id, created_at DESC);

CREATE TABLE lazada_product_publish_events (
    id bigserial PRIMARY KEY,
    job_id uuid NOT NULL REFERENCES lazada_product_publish_jobs(id) ON DELETE RESTRICT,
    channel_id uuid NOT NULL REFERENCES lazada_connections(channel_id) ON DELETE RESTRICT,
    product_id uuid NOT NULL REFERENCES products(id) ON DELETE RESTRICT,
    correlation_id uuid NOT NULL,
    state varchar(32) NOT NULL,
    event_code varchar(64) NOT NULL,
    detail jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(detail)='object'),
    actor_user_id uuid REFERENCES users(id) ON DELETE RESTRICT,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX lazada_product_publish_events_history
    ON lazada_product_publish_events(channel_id, product_id, created_at DESC, id DESC);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM lazada_product_publish_jobs)
        OR EXISTS (SELECT 1 FROM lazada_product_publications) THEN
        RAISE EXCEPTION 'Cannot discard Lazada product publication history while remote work is recorded';
    END IF;
END $$;
-- +goose StatementEnd
DROP INDEX lazada_product_publish_events_history;
DROP TABLE lazada_product_publish_events;
DROP INDEX lazada_product_publish_product_history;
DROP INDEX lazada_product_publish_due;
DROP INDEX lazada_product_publish_one_active;
DROP TABLE lazada_product_publish_jobs;
DROP INDEX lazada_product_remote_identity_unique;
DROP TABLE lazada_product_publications;
DROP INDEX channel_listings_channel_remote_sku_unique;
ALTER TABLE lazada_listing_metadata
    DROP COLUMN last_qc_reason,
    DROP COLUMN last_qc_reason_code,
    DROP COLUMN last_qc_status,
    DROP COLUMN origin,
    DROP COLUMN shop_sku;
ALTER TABLE lazada_connections DROP COLUMN seller_model;
