-- Durable, versioned WooCommerce product writes and independent publication/mapping state.
-- +goose Up
CREATE TABLE woocommerce_product_sync_jobs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    product_id uuid NOT NULL REFERENCES products(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    product_version bigint NOT NULL CHECK (product_version > 0),
    operation varchar(24) NOT NULL CHECK (operation IN ('sync','draft','publish','inventory_activate')),
    idempotency_key varchar(128) NOT NULL CHECK (idempotency_key ~ '^[A-Za-z0-9._:-]{1,128}$'),
    request_sha256 char(64) NOT NULL CHECK (request_sha256 ~ '^[0-9a-f]{64}$'),
    actor_user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    state varchar(16) NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','processing','retrying','succeeded','failed','conflict','blocked','superseded')),
    attempt_count integer NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    safe_error_code varchar(48),
    remote_product_id bigint CHECK (remote_product_id IS NULL OR remote_product_id > 0),
    lease_until timestamptz,
    next_attempt_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    started_at timestamptz,
    finished_at timestamptz,
    verified_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT woocommerce_product_job_lease_check CHECK ((state='processing')=(lease_until IS NOT NULL)),
    CONSTRAINT woocommerce_product_job_verified_check CHECK ((state='succeeded')=(verified_at IS NOT NULL)),
    CONSTRAINT woocommerce_product_job_finished_check CHECK ((state IN ('processing','pending','retrying'))=(finished_at IS NULL)),
    CONSTRAINT woocommerce_product_job_idempotency_unique UNIQUE(channel_id,idempotency_key)
);
CREATE INDEX woocommerce_product_jobs_work ON woocommerce_product_sync_jobs(state,next_attempt_at,created_at)
    WHERE state IN ('pending','retrying','processing');
CREATE INDEX woocommerce_product_jobs_product_history ON woocommerce_product_sync_jobs(channel_id,product_id,created_at DESC);

CREATE TABLE woocommerce_product_publications (
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    product_id uuid NOT NULL REFERENCES products(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    remote_product_id bigint CHECK (remote_product_id IS NULL OR remote_product_id > 0),
    product_version bigint NOT NULL DEFAULT 0 CHECK (product_version >= 0),
    publication_state varchar(24) NOT NULL DEFAULT 'not_exported'
        CHECK (publication_state IN ('not_exported','draft','published','private','pending','sync_pending','sync_failed','conflict','blocked')),
    mapping_state varchar(24) NOT NULL DEFAULT 'unmapped'
        CHECK (mapping_state IN ('unmapped','mapped','verification_pending','conflict')),
    catalog_sync_state varchar(24) NOT NULL DEFAULT 'not_synced'
        CHECK (catalog_sync_state IN ('not_synced','sync_pending','syncing','verified','sync_failed','conflict','blocked')),
    inventory_activation_state varchar(24) NOT NULL DEFAULT 'inactive'
        CHECK (inventory_activation_state IN ('inactive','activation_pending','active','activation_failed','conflict')),
    last_error_code varchar(48),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(channel_id,product_id)
);
CREATE UNIQUE INDEX woocommerce_product_remote_identity_unique ON woocommerce_product_publications(channel_id,remote_product_id)
    WHERE remote_product_id IS NOT NULL;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM woocommerce_product_sync_jobs) OR EXISTS (SELECT 1 FROM woocommerce_product_publications) THEN
        RAISE EXCEPTION 'Cannot drop WooCommerce product lifecycle state after remote product work has been recorded';
    END IF;
END $$;
-- +goose StatementEnd
DROP INDEX woocommerce_product_remote_identity_unique;
DROP TABLE woocommerce_product_publications;
DROP INDEX woocommerce_product_jobs_product_history;
DROP INDEX woocommerce_product_jobs_work;
DROP TABLE woocommerce_product_sync_jobs;
