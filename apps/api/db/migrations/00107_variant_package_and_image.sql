-- +goose Up
ALTER TABLE product_variants ADD COLUMN package_metadata jsonb NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN awaiting_image boolean NOT NULL DEFAULT false;

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM product_variants WHERE package_metadata <> '{}'::jsonb OR awaiting_image) THEN
        RAISE EXCEPTION 'Cannot discard variant package or pending image data';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE product_variants DROP COLUMN package_metadata, DROP COLUMN awaiting_image;
