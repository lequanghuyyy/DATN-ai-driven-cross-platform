-- Cross-channel publication is a separate state machine from catalog, mapping, and stock
-- delivery. Shopify's existing versioned product jobs remain the connector worker; this
-- migration adds the shared publication summary and an auditable request/history surface.
-- +goose Up
CREATE TABLE channel_product_publications (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    product_id uuid NOT NULL REFERENCES products(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    publication_state varchar(24) NOT NULL DEFAULT 'not_exported'
        CHECK (publication_state IN ('not_exported','draft','preflight_failed','queued','publishing','published','unpublished','sync_pending','sync_failed','conflict','verification_pending','verified','blocked')),
    mapping_state varchar(24) NOT NULL DEFAULT 'unmapped'
        CHECK (mapping_state IN ('unmapped','mapped','conflict','verification_pending','verified')),
    catalog_sync_state varchar(24) NOT NULL DEFAULT 'not_synced'
        CHECK (catalog_sync_state IN ('not_synced','sync_pending','syncing','sync_failed','conflict','verification_pending','verified','blocked')),
    inventory_sync_state varchar(24) NOT NULL DEFAULT 'not_synced'
        CHECK (inventory_sync_state IN ('not_synced','sync_pending','syncing','sync_failed','conflict','verification_pending','verified','blocked')),
    product_version bigint NOT NULL CHECK (product_version > 0),
    remote_product_id text,
    remote_listing_id text,
    last_error_code varchar(48),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE(channel_id, product_id)
);

CREATE INDEX channel_product_publications_product ON channel_product_publications(product_id, channel_id);
CREATE INDEX channel_product_publications_attention ON channel_product_publications(channel_id, updated_at DESC)
    WHERE publication_state IN ('preflight_failed','sync_failed','conflict','verification_pending','blocked');

CREATE TABLE channel_publication_requests (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    product_id uuid NOT NULL REFERENCES products(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    product_version bigint NOT NULL CHECK (product_version > 0),
    operation varchar(24) NOT NULL CHECK (operation IN ('draft','publish','unpublish','catalog_sync','price_sync','inventory_sync','retry')),
    state varchar(24) NOT NULL CHECK (state IN ('preflight_failed','queued','publishing','published','unpublished','sync_pending','sync_failed','conflict','verification_pending','verified','blocked','superseded')),
    attempt_count integer NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    next_attempt_at timestamptz,
    lease_until timestamptz,
    last_error_code varchar(48),
    remote_product_id text,
    remote_listing_id text,
    correlation_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    actor_user_id uuid REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    request_key varchar(128) NOT NULL UNIQUE CHECK (request_key ~ '^[A-Za-z0-9._:-]{1,128}$'),
    fingerprint char(64) NOT NULL CHECK (fingerprint ~ '^[0-9a-f]{64}$'),
    shopify_product_sync_job_id uuid REFERENCES shopify_product_sync_jobs(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    preflight_errors jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(preflight_errors) = 'array'),
    response jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(response) = 'object'),
    started_at timestamptz,
    finished_at timestamptz,
    verified_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX channel_publication_requests_product_history
    ON channel_publication_requests(channel_id, product_id, created_at DESC, id DESC);
-- One action per version is the durable idempotency boundary. A retry is a new audited
-- operation against the same connector job and is deduplicated by its request key.
CREATE UNIQUE INDEX channel_publication_requests_operation_version_unique
    ON channel_publication_requests(channel_id, product_id, operation, product_version)
    WHERE operation <> 'retry' AND state <> 'preflight_failed';
CREATE INDEX channel_publication_requests_work
    ON channel_publication_requests(next_attempt_at, created_at)
    WHERE state IN ('queued','sync_pending','publishing');
CREATE INDEX channel_publication_requests_attention
    ON channel_publication_requests(channel_id, created_at DESC)
    WHERE state IN ('preflight_failed','sync_failed','conflict','verification_pending','blocked');

CREATE TABLE channel_publication_attempts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    request_id uuid REFERENCES channel_publication_requests(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    product_id uuid NOT NULL REFERENCES products(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    product_version bigint NOT NULL CHECK (product_version > 0),
    operation varchar(24) NOT NULL CHECK (operation IN ('draft','publish','unpublish','catalog_sync','price_sync','inventory_sync','retry')),
    attempt_number integer NOT NULL CHECK (attempt_number >= 0),
    state varchar(24) NOT NULL CHECK (state IN ('preflight_failed','queued','publishing','published','unpublished','sync_pending','sync_failed','conflict','verification_pending','verified','blocked','superseded')),
    safe_error_code varchar(48),
    correlation_id uuid NOT NULL,
    actor_user_id uuid REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    started_at timestamptz,
    finished_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE(correlation_id, attempt_number)
);

CREATE INDEX channel_publication_attempts_history
    ON channel_publication_attempts(channel_id, product_id, created_at DESC, id DESC);

CREATE TABLE channel_publication_evidence (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    attempt_id uuid NOT NULL REFERENCES channel_publication_attempts(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    evidence_type varchar(24) NOT NULL CHECK (evidence_type IN ('preflight','remote_readback','mapping','catalog_sync','inventory_sync','refusal')),
    evidence jsonb NOT NULL CHECK (jsonb_typeof(evidence) = 'object'),
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX channel_publication_evidence_history
    ON channel_publication_evidence(attempt_id, recorded_at, id);

-- +goose Down
-- Preserve request, attempt, evidence, and publication state history.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM channel_publication_evidence) THEN
        RAISE EXCEPTION 'Cannot downgrade while channel publication evidence exists';
    END IF;
    IF EXISTS (SELECT 1 FROM channel_publication_attempts) THEN
        RAISE EXCEPTION 'Cannot downgrade while channel publication attempts exist';
    END IF;
    IF EXISTS (SELECT 1 FROM channel_publication_requests) THEN
        RAISE EXCEPTION 'Cannot downgrade while channel publication requests exist';
    END IF;
    IF EXISTS (SELECT 1 FROM channel_product_publications) THEN
        RAISE EXCEPTION 'Cannot downgrade while channel publication state exists';
    END IF;
END $$;
-- +goose StatementEnd

DROP INDEX channel_publication_evidence_history;
DROP TABLE channel_publication_evidence;
DROP INDEX channel_publication_attempts_history;
DROP TABLE channel_publication_attempts;
DROP INDEX channel_publication_requests_attention;
DROP INDEX channel_publication_requests_work;
DROP INDEX channel_publication_requests_operation_version_unique;
DROP INDEX channel_publication_requests_product_history;
DROP TABLE channel_publication_requests;
DROP INDEX channel_product_publications_attention;
DROP INDEX channel_product_publications_product;
DROP TABLE channel_product_publications;
