-- +goose Up
-- Only dedicated PA3 requests attach this provenance. Existing allocation plans
-- stay on the regular execution path, including ordinary AI advice.
ALTER TABLE allocation_plans ADD COLUMN scenario_review jsonb
  CHECK (scenario_review IS NULL OR (preview_source='ai_seller' AND
    jsonb_typeof(scenario_review)='object' AND pos_actor_user_id IS NOT NULL));

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM allocation_plans WHERE scenario_review IS NOT NULL) THEN
        RAISE EXCEPTION 'Keep the approval records. Use a forward migration.';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE allocation_plans DROP COLUMN scenario_review;
