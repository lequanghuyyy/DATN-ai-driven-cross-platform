-- +goose Up
-- History/checkpoints only. No sale, reservation, balance, activation or stock event.
CREATE TABLE onboarding_history_jobs (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 session_id uuid NOT NULL REFERENCES onboarding_sessions(id),
 scope_id uuid NOT NULL REFERENCES onboarding_scopes(id),
 actor_id uuid NOT NULL REFERENCES users(id),
 request_key text NOT NULL,
 request_digest text NOT NULL,
 session_revision bigint NOT NULL,
 orders_from timestamptz NOT NULL,
 orders_to timestamptz NOT NULL CHECK(orders_to>=orders_from),
 revision bigint NOT NULL DEFAULT 1,
 status text NOT NULL DEFAULT 'PENDING' CHECK(status IN ('PENDING','READING','PARTIAL','COMPLETE')),
 cursor_value text NOT NULL DEFAULT '' CHECK(length(cursor_value)<=2048),
 page_count integer NOT NULL DEFAULT 0,
 safe_reason text NOT NULL DEFAULT '',
 source_capabilities jsonb NOT NULL DEFAULT '{}',
 lease_token uuid,
 lease_until timestamptz,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(session_id,request_key)
);
CREATE TABLE onboarding_history_pages (
 job_id uuid NOT NULL REFERENCES onboarding_history_jobs(id),
 input_cursor_hash text NOT NULL,
 next_cursor_hash text NOT NULL,
 covered_from timestamptz,
 covered_to timestamptz,
 source_complete boolean NOT NULL,
 order_count integer NOT NULL,
 safe_reason text NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(job_id,input_cursor_hash)
);
-- Header and every native line remain in external_order_observations/history_lines
-- (task09). This set projects imported history, sharing the live identity registry.
CREATE TABLE historical_order_imports (
 registry_id uuid PRIMARY KEY REFERENCES external_order_registry(id),
 imported_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TABLE onboarding_history_job_orders (
 job_id uuid NOT NULL REFERENCES onboarding_history_jobs(id),
 registry_id uuid NOT NULL REFERENCES historical_order_imports(registry_id),
 PRIMARY KEY(job_id,registry_id)
);
CREATE TABLE historical_order_line_links (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 registry_id uuid NOT NULL REFERENCES external_order_registry(id),
 observation_id uuid NOT NULL,
 line_key text NOT NULL,
 variant_id uuid NOT NULL REFERENCES product_variants(id),
 actor_id uuid NOT NULL REFERENCES users(id),
 reason text NOT NULL CHECK(length(reason) BETWEEN 1 AND 500),
 evidence_fingerprint text NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 FOREIGN KEY(observation_id,line_key) REFERENCES external_order_history_lines(observation_id,line_key),
 UNIQUE(observation_id,line_key)
);
-- +goose StatementBegin
CREATE FUNCTION historical_line_link_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'Historical line verification is immutable'; END $$;
-- +goose StatementEnd
CREATE TRIGGER historical_line_link_immutable BEFORE UPDATE OR DELETE ON historical_order_line_links FOR EACH ROW EXECUTE FUNCTION historical_line_link_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN IF EXISTS(SELECT 1 FROM onboarding_history_jobs) OR EXISTS(SELECT 1 FROM historical_order_imports) THEN RAISE EXCEPTION 'History exists; use a forward migration'; END IF; END $$;
-- +goose StatementEnd
DROP TABLE historical_order_line_links,onboarding_history_job_orders,historical_order_imports,onboarding_history_pages,onboarding_history_jobs;
DROP FUNCTION historical_line_link_immutable();
