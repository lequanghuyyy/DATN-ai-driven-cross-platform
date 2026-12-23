-- +goose Up
-- A matching quantity alone does not prove that a person reviewed a channel reading.
-- Legacy plans use the conservative background checks.
ALTER TABLE allocation_plans ADD COLUMN preview_source text NOT NULL DEFAULT 'system'
    CHECK (preview_source IN ('system', 'manual', 'ai_seller', 'ai_auto'));

-- +goose Down
ALTER TABLE allocation_plans DROP COLUMN preview_source;
