-- +goose Up
-- A replay is separate from published forecasts and the order ledger. Keep
-- only the last preview per reviewer and one active replay per variant.
CREATE TABLE ai_restock_simulations (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    variant_id uuid NOT NULL REFERENCES product_variants(id) ON DELETE CASCADE,
    actor_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    snapshot jsonb NOT NULL CHECK (jsonb_typeof(snapshot)='object'),
    generated_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL CHECK (expires_at > generated_at),
    enabled_after_version bigint CHECK (enabled_after_version >= 0)
);
CREATE UNIQUE INDEX ai_restock_preview ON ai_restock_simulations(variant_id,actor_id)
    WHERE enabled_after_version IS NULL;
CREATE UNIQUE INDEX ai_restock_active ON ai_restock_simulations(variant_id)
    WHERE enabled_after_version IS NOT NULL;

-- Keep the exact demo decision with the executed plan, never in the real
-- daily recommendation table or the training and evaluation inputs.
ALTER TABLE allocation_plans ADD COLUMN restock_replay jsonb
    CHECK (restock_replay IS NULL OR (jsonb_typeof(restock_replay)='object'
        AND plan_kind='core_reallocation' AND preview_source='ai_auto'));

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT FROM allocation_plans WHERE restock_replay IS NOT NULL) THEN
        RAISE EXCEPTION 'Allocation plans contain replay evidence. Preserve it with a forward migration.';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE allocation_plans DROP COLUMN restock_replay;
DROP TABLE ai_restock_simulations;
