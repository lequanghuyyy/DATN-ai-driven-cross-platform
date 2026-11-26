-- +goose Up
-- Which method each AI feature uses, chosen by an administrator (supervisor's requirement of 26/09: the user
-- picks the model per feature). One row per feature; the catalogue of valid options lives in the Go code
-- (modules/ai/settings.go), so a row naming an option the code does not know is treated as "default" rather
-- than trusted. Nothing here can change stock: settings only decide which advisory method is asked.
CREATE TABLE ai_feature_settings (
    feature varchar(32) PRIMARY KEY CHECK (feature ~ '^[a-z_]{1,32}$'),
    selected varchar(32) NOT NULL CHECK (selected ~ '^[a-z0-9_]{1,32}$'),
    params jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(params) = 'object'),
    updated_by uuid REFERENCES users(id) ON DELETE SET NULL,
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

-- Append-only history: every change is a row, including who made it and what it replaced.
CREATE TABLE ai_feature_setting_events (
    id bigserial PRIMARY KEY,
    feature varchar(32) NOT NULL CHECK (feature ~ '^[a-z_]{1,32}$'),
    previous varchar(32) NOT NULL,
    selected varchar(32) NOT NULL,
    params jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(params) = 'object'),
    changed_by uuid REFERENCES users(id) ON DELETE SET NULL,
    changed_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX ai_feature_setting_events_feature ON ai_feature_setting_events(feature, changed_at DESC);

-- What the seller asked for versus what actually ran. `requested_option` is the setting at call time; the
-- existing provider/model/fallback_from columns say what answered.
ALTER TABLE ai_forecast_runs ADD COLUMN requested_option varchar(32) NOT NULL DEFAULT 'auto';

-- Every allocation proposal the AI produced. Proposals are advice: this table has no foreign key into
-- inventory or allocation plans and nothing reads it to move stock. `weights` is exactly what a seller can
-- send to POST /api/v1/inventory/allocations/preview.
CREATE TABLE ai_allocation_proposals (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    variant_id uuid NOT NULL REFERENCES product_variants(id) ON DELETE CASCADE,
    strategy varchar(32) NOT NULL CHECK (strategy ~ '^[a-z0-9_]{1,32}$'),
    requested_strategy varchar(32) NOT NULL CHECK (requested_strategy ~ '^[a-z0-9_]{1,32}$'),
    available_to_sell bigint NOT NULL CHECK (available_to_sell >= 0),
    weights jsonb NOT NULL CHECK (jsonb_typeof(weights) = 'object'),
    detail jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(detail) = 'object'),
    created_by uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX ai_allocation_proposals_variant ON ai_allocation_proposals(variant_id, created_at DESC);

-- +goose Down
DROP TABLE ai_allocation_proposals;
ALTER TABLE ai_forecast_runs DROP COLUMN requested_option;
DROP TABLE ai_feature_setting_events;
DROP TABLE ai_feature_settings;
