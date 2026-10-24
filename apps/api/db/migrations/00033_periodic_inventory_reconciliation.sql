-- +goose Up
-- The simulator owns this remote state independently from the core's delivery/report columns.
ALTER TABLE channel_listings
    ADD CONSTRAINT channel_listings_remote_mapping_unique UNIQUE (id, channel_id, external_sku);

CREATE TABLE simulated_channel_inventory (
    listing_id uuid PRIMARY KEY,
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
    external_sku varchar(128) NOT NULL,
    actual_quantity bigint NOT NULL CHECK (actual_quantity >= 0),
    remote_version bigint NOT NULL DEFAULT 0 CHECK (remote_version >= 0),
    remote_revision bigint NOT NULL DEFAULT 1 CHECK (remote_revision > 0),
    observed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (channel_id, external_sku),
    FOREIGN KEY (listing_id, channel_id, external_sku)
        REFERENCES channel_listings(id, channel_id, external_sku) ON DELETE CASCADE
);

CREATE TABLE simulator_external_adjustments (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    listing_id uuid NOT NULL,
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE RESTRICT,
    external_sku varchar(128) NOT NULL,
    canonical_sku varchar(64) NOT NULL,
    quantity bigint NOT NULL CHECK (quantity >= 0),
    remote_revision bigint NOT NULL CHECK (remote_revision > 0),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY (listing_id, channel_id, external_sku)
        REFERENCES channel_listings(id, channel_id, external_sku) ON DELETE RESTRICT
);

CREATE TABLE reconciliation_runs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    status varchar(16) NOT NULL DEFAULT 'running'
        CHECK (status IN ('running','succeeded','partial','failed')),
    started_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    finished_at timestamptz,
    scanned_count integer NOT NULL DEFAULT 0 CHECK (scanned_count >= 0),
    repaired_count integer NOT NULL DEFAULT 0 CHECK (repaired_count >= 0),
    error text,
    CHECK ((status = 'running') = (finished_at IS NULL))
);

CREATE TABLE reconciliation_attempts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    run_id uuid NOT NULL REFERENCES reconciliation_runs(id) ON DELETE CASCADE,
    listing_id uuid NOT NULL REFERENCES channel_listings(id) ON DELETE RESTRICT,
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE RESTRICT,
    variant_id uuid NOT NULL REFERENCES product_variants(id) ON DELETE RESTRICT,
    canonical_sku varchar(64) NOT NULL,
    external_sku varchar(128) NOT NULL,
    environment varchar(16) NOT NULL,
    quantity_basis varchar(16) NOT NULL CHECK (quantity_basis IN ('ats','legacy')),
    reason varchar(32) NOT NULL,
    action varchar(32) NOT NULL,
    core_version_before bigint NOT NULL CHECK (core_version_before >= 0),
    core_version_after bigint,
    expected_target bigint NOT NULL CHECK (expected_target >= 0),
    pushed_before bigint,
    reported_before bigint,
    observed_before bigint,
    observed_after bigint,
    pushed_version_before bigint NOT NULL CHECK (pushed_version_before >= 0),
    pushed_version_after bigint,
    status varchar(32) NOT NULL CHECK (status IN (
        'in_sync','channel_drift','behind_core','unverified','stale_snapshot',
        'delivery_failed','repairing','recovered','invalid_mapping',
        'channel_unavailable','deferred'
    )),
    attempt_count integer NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    last_error text,
    correlation_id text,
    started_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    finished_at timestamptz
);

CREATE INDEX reconciliation_attempts_run ON reconciliation_attempts(run_id, started_at);
CREATE INDEX reconciliation_attempts_listing ON reconciliation_attempts(listing_id, started_at DESC);
CREATE INDEX simulated_inventory_channel ON simulated_channel_inventory(channel_id, external_sku);

-- +goose Down
DROP TABLE reconciliation_attempts;
DROP TABLE reconciliation_runs;
DROP TABLE simulator_external_adjustments;
DROP TABLE simulated_channel_inventory;
ALTER TABLE channel_listings DROP CONSTRAINT channel_listings_remote_mapping_unique;
