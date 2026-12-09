-- +goose Up
ALTER TABLE channel_product_publications
    ADD COLUMN configuration jsonb NOT NULL DEFAULT '{}'::jsonb
    CHECK (jsonb_typeof(configuration) = 'object');

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM channel_product_publications WHERE configuration <> '{}'::jsonb) THEN
        RAISE EXCEPTION 'Cannot discard saved channel publication configuration';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE channel_product_publications DROP COLUMN configuration;
