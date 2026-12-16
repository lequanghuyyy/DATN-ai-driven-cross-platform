-- +goose Up
CREATE TABLE onboarding_cutover_executions (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), session_id uuid NOT NULL REFERENCES onboarding_sessions(id),
 shop_id uuid NOT NULL REFERENCES shops(id), actor_id uuid NOT NULL REFERENCES users(id),
 preview_id uuid NOT NULL REFERENCES onboarding_cutover_previews(id), request_key text NOT NULL,
 request_digest text NOT NULL, request jsonb NOT NULL, data jsonb NOT NULL,
 phase text NOT NULL DEFAULT 'QUIESCE' CHECK(phase IN ('QUIESCE','REFRESH','DECREASE','CORE','INCREASE','VERIFY','ACTIVATE','RELEASE','DONE')),
 status text NOT NULL DEFAULT 'QUEUED' CHECK(status IN ('QUEUED','RUNNING','PARTIAL','BLOCKED','VERIFIED')),
 revision bigint NOT NULL DEFAULT 1, safe_reason text NOT NULL DEFAULT '',
 expected_rows_hash text NOT NULL, core_applied_at timestamptz,
 lease_token uuid, lease_until timestamptz, available_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 window_from timestamptz NOT NULL, window_to timestamptz NOT NULL CHECK(window_to>window_from), refresh_to timestamptz,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(), updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(session_id,actor_id,request_key), UNIQUE(preview_id)
);
CREATE TABLE onboarding_cutover_variant_claims (
 variant_id uuid PRIMARY KEY REFERENCES product_variants(id), execution_id uuid NOT NULL REFERENCES onboarding_cutover_executions(id)
);
CREATE TABLE onboarding_cutover_write_fences (
 channel_id uuid NOT NULL REFERENCES channels(id), variant_id uuid NOT NULL REFERENCES product_variants(id),
 execution_id uuid NOT NULL REFERENCES onboarding_cutover_executions(id), PRIMARY KEY(channel_id,variant_id)
);
CREATE TABLE onboarding_order_scope_ownership (
 channel_id uuid NOT NULL REFERENCES channels(id), variant_id uuid NOT NULL REFERENCES product_variants(id),
 listing_id uuid NOT NULL REFERENCES channel_listings(id), execution_id uuid NOT NULL REFERENCES onboarding_cutover_executions(id),
 account_key text NOT NULL, environment text NOT NULL, connection_generation bigint NOT NULL,
 external_product_id text NOT NULL, external_variant_id text NOT NULL, external_sku text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(), PRIMARY KEY(channel_id,variant_id)
);
CREATE TABLE onboarding_cutover_steps (
 execution_id uuid NOT NULL REFERENCES onboarding_cutover_executions(id), listing_id uuid NOT NULL REFERENCES channel_listings(id),
 phase text NOT NULL CHECK(phase IN ('DECREASE','INCREASE')), target_quantity bigint NOT NULL CHECK(target_quantity>=0),
 expected_before bigint NOT NULL CHECK(expected_before>=0), observed_quantity bigint,
 status text NOT NULL DEFAULT 'PREPARED' CHECK(status IN ('PREPARED','SENDING','UNKNOWN','VERIFIED')),
 attempts integer NOT NULL DEFAULT 0, receipt jsonb, updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(execution_id,listing_id,phase)
);
CREATE TABLE onboarding_cutover_order_receipts (
 registry_id uuid PRIMARY KEY REFERENCES external_order_registry(id), execution_id uuid NOT NULL REFERENCES onboarding_cutover_executions(id),
 observation_id uuid NOT NULL REFERENCES external_order_observations(id), core_order_id uuid NOT NULL REFERENCES orders(id),
 kind text NOT NULL CHECK(kind IN ('CREATED','ALREADY_ACCOUNTED')), recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TABLE onboarding_cutover_audit (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, execution_id uuid NOT NULL REFERENCES onboarding_cutover_executions(id),
 actor_id uuid NOT NULL REFERENCES users(id), action text NOT NULL, detail jsonb NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
-- +goose StatementBegin
CREATE FUNCTION immutable_cutover_execution_audit() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'Cutover receipts/audit are immutable'; END $$;
-- +goose StatementEnd
CREATE TRIGGER cutover_order_receipt_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON onboarding_cutover_order_receipts FOR EACH STATEMENT EXECUTE FUNCTION immutable_cutover_execution_audit();
CREATE TRIGGER cutover_audit_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON onboarding_cutover_audit FOR EACH STATEMENT EXECUTE FUNCTION immutable_cutover_execution_audit();
ALTER TABLE sync_events ADD COLUMN cutover_execution_id uuid REFERENCES onboarding_cutover_executions(id);
CREATE INDEX onboarding_cutover_work ON onboarding_cutover_executions(available_at) WHERE status='QUEUED';
-- Preserve the original function OID so existing trigger/function dependencies
-- also pass through the new fence after migration.
-- +goose StatementBegin
DO $$ BEGIN EXECUTE replace(pg_get_functiondef('onboarding_variant_write_allowed(uuid,uuid)'::regprocedure),'onboarding_variant_write_allowed(', 'onboarding_variant_write_allowed_before_cutover('); END $$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION onboarding_variant_write_allowed(channel uuid, variant uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT NOT EXISTS(SELECT 1 FROM onboarding_cutover_write_fences f WHERE f.channel_id=channel AND f.variant_id=variant)
 AND onboarding_variant_write_allowed_before_cutover(channel,variant)
$$;
-- +goose StatementEnd
-- Core obligation ownership is independent of outbound publication authority.
-- +goose StatementBegin
CREATE FUNCTION onboarding_order_effect_allowed(channel uuid, variant uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT 1 FROM channel_listings l JOIN channels c ON c.id=l.channel_id
 WHERE l.channel_id=channel AND l.variant_id=variant AND listing_identity_verified(l.id)
 AND (l.listed AND onboarding_variant_write_allowed(channel,variant) OR EXISTS(
 SELECT 1 FROM onboarding_order_scope_ownership o JOIN onboarding_cutover_executions e ON e.id=o.execution_id
 WHERE o.channel_id=channel AND o.variant_id=variant AND o.listing_id=l.id AND e.core_applied_at IS NOT NULL
 AND o.external_product_id=COALESCE(l.external_product_id,'') AND o.external_variant_id=l.external_variant_id AND o.external_sku=l.external_sku
 AND o.account_key=onboarding_current_account(channel) AND o.environment=c.environment AND c.status='connected'
 AND o.connection_generation=onboarding_current_generation(channel))))
$$;
-- +goose StatementEnd
-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN IF EXISTS(SELECT 1 FROM onboarding_cutover_executions) THEN RAISE EXCEPTION 'Cutover execution audit exists; use a forward migration'; END IF; END $$;
-- +goose StatementEnd
-- +goose StatementBegin
DO $$ BEGIN EXECUTE replace(pg_get_functiondef('onboarding_variant_write_allowed_before_cutover(uuid,uuid)'::regprocedure),'onboarding_variant_write_allowed_before_cutover(', 'onboarding_variant_write_allowed('); END $$;
-- +goose StatementEnd
DROP FUNCTION onboarding_order_effect_allowed(uuid,uuid);
DROP FUNCTION onboarding_variant_write_allowed_before_cutover(uuid,uuid);
ALTER TABLE sync_events DROP COLUMN cutover_execution_id;
DROP TABLE onboarding_cutover_audit,onboarding_cutover_order_receipts,onboarding_cutover_steps,onboarding_order_scope_ownership,onboarding_cutover_write_fences,onboarding_cutover_variant_claims,onboarding_cutover_executions;
DROP FUNCTION immutable_cutover_execution_audit();
