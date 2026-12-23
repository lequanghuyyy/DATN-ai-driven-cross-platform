-- +goose Up
CREATE TABLE onboarding_catalog_previews (
 id uuid PRIMARY KEY,
 session_id uuid NOT NULL REFERENCES onboarding_sessions(id),
 actor_id uuid NOT NULL REFERENCES users(id),
 session_revision bigint NOT NULL,
 review_revision bigint NOT NULL,
 digest text NOT NULL,
 evidence jsonb NOT NULL,
 document jsonb NOT NULL,
 expires_at timestamptz NOT NULL DEFAULT clock_timestamp()+interval '10 minutes',
 committed_at timestamptz,
 result jsonb
);
-- A durable, immutable receipt per approved choice, independent of browser keys.
CREATE TABLE onboarding_catalog_choices (
 decision_id uuid NOT NULL REFERENCES onboarding_review_decisions(id),
 choice_index integer NOT NULL CHECK(choice_index>=0),
 preview_id uuid NOT NULL REFERENCES onboarding_catalog_previews(id),
 result jsonb NOT NULL,
 PRIMARY KEY(decision_id,choice_index)
);
CREATE INDEX onboarding_catalog_batches_page ON onboarding_catalog_previews(session_id,id) WHERE result IS NOT NULL;
-- Account identity and native IDs survive a new scan/revision. This table is an
-- identity ledger, not stock, quota, activation or a second catalog.
CREATE TABLE onboarding_catalog_identities (
 channel_id uuid NOT NULL REFERENCES channels(id),
 account_identity text NOT NULL,
 external_product_id text NOT NULL CHECK(length(external_product_id)>0),
 external_variant_id text NOT NULL CHECK(length(external_variant_id)>0),
 external_sku varchar(128) NOT NULL CHECK(length(btrim(external_sku))>0),
 connection_generation bigint NOT NULL,
 listing_id uuid NOT NULL REFERENCES channel_listings(id),
 variant_id uuid NOT NULL REFERENCES product_variants(id),
 snapshot_id uuid NOT NULL REFERENCES onboarding_variant_snapshots(id),
 fingerprint text NOT NULL,
 preview_id uuid NOT NULL REFERENCES onboarding_catalog_previews(id),
 PRIMARY KEY(channel_id,account_identity,external_product_id,external_variant_id)
);
CREATE TABLE onboarding_catalog_identity_history (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 preview_id uuid NOT NULL REFERENCES onboarding_catalog_previews(id),
 actor_id uuid NOT NULL REFERENCES users(id),
 decision_id uuid NOT NULL REFERENCES onboarding_review_decisions(id),
 choice_index integer NOT NULL,
 old_identity jsonb,
 new_identity jsonb NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
-- +goose StatementBegin
CREATE FUNCTION onboarding_catalog_history_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'Catalog identity history is immutable'; END $$;
-- +goose StatementEnd
CREATE TRIGGER onboarding_catalog_history_immutable BEFORE UPDATE OR DELETE ON onboarding_catalog_identity_history FOR EACH ROW EXECUTE FUNCTION onboarding_catalog_history_immutable();

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM onboarding_catalog_previews) THEN RAISE EXCEPTION 'Catalog evidence exists; use a forward migration'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE onboarding_catalog_identity_history,onboarding_catalog_identities,onboarding_catalog_choices,onboarding_catalog_previews;
DROP FUNCTION onboarding_catalog_history_immutable();
