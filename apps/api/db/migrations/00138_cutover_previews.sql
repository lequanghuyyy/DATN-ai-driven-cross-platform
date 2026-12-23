-- +goose Up
CREATE TABLE onboarding_cutover_previews (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 session_id uuid NOT NULL REFERENCES onboarding_sessions(id),
 shop_id uuid NOT NULL REFERENCES shops(id), actor_id uuid NOT NULL REFERENCES users(id),
 idempotency_key text NOT NULL, request_digest text NOT NULL,
 proof_digest text NOT NULL, digest text NOT NULL,
 input jsonb NOT NULL, preview jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(), expires_at timestamptz NOT NULL,
 UNIQUE(session_id,actor_id,idempotency_key), CHECK(expires_at>created_at)
);
-- +goose StatementBegin
CREATE FUNCTION immutable_cutover_preview() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'Cutover previews are immutable'; END $$;
-- +goose StatementEnd
CREATE TRIGGER immutable_cutover_preview BEFORE UPDATE OR DELETE OR TRUNCATE ON onboarding_cutover_previews FOR EACH STATEMENT EXECUTE FUNCTION immutable_cutover_preview();
-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN IF EXISTS(SELECT 1 FROM onboarding_cutover_previews) THEN RAISE EXCEPTION 'Preview audit exists; use forward migration'; END IF; END $$;
-- +goose StatementEnd
DROP TABLE onboarding_cutover_previews;
DROP FUNCTION immutable_cutover_preview();
