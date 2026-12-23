-- +goose Up
CREATE TABLE onboarding_source_runs (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 session_id uuid NOT NULL REFERENCES onboarding_sessions(id),
 scope_id uuid NOT NULL REFERENCES onboarding_scopes(id),
 session_revision bigint NOT NULL,
 connection_generation bigint NOT NULL,
 identity_hash text NOT NULL,
 capabilities jsonb NOT NULL,
 catalog_complete boolean NOT NULL DEFAULT false,
 orders_complete boolean NOT NULL DEFAULT false,
 orders_ready boolean NOT NULL DEFAULT false,
 expected_total bigint CHECK(expected_total>=0),
 expected_product_total bigint CHECK(expected_product_total>=0),
 seen_count bigint NOT NULL DEFAULT 0,
 snapshot_token text,
 status text NOT NULL DEFAULT 'SCANNING' CHECK(status IN ('SCANNING','PARTIAL','COMPLETE','BLOCKED')),
 safe_error_code text,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 finished_at timestamptz,
 UNIQUE(id,scope_id)
);
ALTER TABLE onboarding_scopes ADD COLUMN current_source_run_id uuid;
ALTER TABLE onboarding_scopes ADD CONSTRAINT onboarding_source_run_same_scope
 FOREIGN KEY(current_source_run_id,id) REFERENCES onboarding_source_runs(id,scope_id);
CREATE TABLE onboarding_variant_snapshots (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 run_id uuid NOT NULL REFERENCES onboarding_source_runs(id),
 external_product_id text NOT NULL,
 external_variant_id text NOT NULL,
 original_sku text NOT NULL,
 listing_status text NOT NULL,
 raw_allowed jsonb NOT NULL,
 normalized jsonb NOT NULL,
 images jsonb NOT NULL,
 observed_stock bigint CHECK(observed_stock>=0),
 observed_price text,
 source_at timestamptz NOT NULL,
 last_seen_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 fingerprint text NOT NULL CHECK(fingerprint ~ '^[0-9a-f]{64}$'),
 UNIQUE(run_id,external_product_id,external_variant_id)
);
CREATE UNIQUE INDEX onboarding_snapshot_native_variant_unique ON onboarding_variant_snapshots(run_id,external_variant_id);
CREATE TABLE onboarding_catalog_families (
 run_id uuid NOT NULL REFERENCES onboarding_source_runs(id),
 external_product_id text NOT NULL,
 expected_variants integer NOT NULL CHECK(expected_variants BETWEEN 0 AND 10000),
 complete boolean NOT NULL,
 PRIMARY KEY(run_id,external_product_id)
);
CREATE TABLE onboarding_catalog_pages (
 run_id uuid NOT NULL REFERENCES onboarding_source_runs(id),
 input_cursor_hash text NOT NULL,
 output_cursor_hash text NOT NULL,
 item_count integer NOT NULL,
 fingerprint text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(run_id,input_cursor_hash)
);
CREATE TABLE onboarding_source_retry_commands (
 scope_id uuid NOT NULL REFERENCES onboarding_scopes(id),
 actor_id uuid NOT NULL REFERENCES users(id),
 idempotency_key text NOT NULL CHECK(length(idempotency_key) BETWEEN 1 AND 128),
 fingerprint text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(scope_id,actor_id,idempotency_key)
);
CREATE TABLE onboarding_order_reader_pages (
 capture_id uuid NOT NULL REFERENCES onboarding_order_captures(id),
 cycle bigint NOT NULL,
 input_cursor_hash text NOT NULL,
 next_cursor_hash text NOT NULL,
 external_ids jsonb NOT NULL,
 expected_total bigint,
 snapshot_token text NOT NULL,
 covered_from timestamptz NOT NULL,
 covered_to timestamptz NOT NULL,
 terminal boolean NOT NULL,
 fingerprint text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(capture_id,cycle,input_cursor_hash)
);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM onboarding_source_runs) OR EXISTS(SELECT 1 FROM onboarding_order_reader_pages) OR EXISTS(SELECT 1 FROM onboarding_source_retry_commands) THEN RAISE EXCEPTION 'Staging evidence exists; use forward migration'; END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE onboarding_scopes DROP CONSTRAINT onboarding_source_run_same_scope;
ALTER TABLE onboarding_scopes DROP COLUMN current_source_run_id;
DROP TABLE onboarding_order_reader_pages,onboarding_source_retry_commands,onboarding_catalog_pages,onboarding_catalog_families,onboarding_variant_snapshots,onboarding_source_runs;
