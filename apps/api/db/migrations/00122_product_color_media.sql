-- +goose Up
ALTER TABLE product_media ADD COLUMN color_code varchar(64)
    CHECK (color_code IS NULL OR color_code ~ '^[A-Z0-9][A-Z0-9._-]{0,63}$');
ALTER TABLE product_media ADD CONSTRAINT product_media_one_scope
    CHECK (variant_id IS NULL OR color_code IS NULL);
DROP INDEX product_media_one_primary_per_scope;
CREATE UNIQUE INDEX product_media_one_primary_per_scope ON product_media
    (product_id, COALESCE('variant:' || variant_id::text, 'color:' || color_code, 'product')) WHERE is_primary;
CREATE INDEX product_media_color_scope_order ON product_media(product_id, color_code, position, id);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM product_media WHERE color_code IS NOT NULL) THEN
        RAISE EXCEPTION 'Export or reassign color images before downgrading';
    END IF;
END $$;
-- +goose StatementEnd
DROP INDEX product_media_color_scope_order;
DROP INDEX product_media_one_primary_per_scope;
ALTER TABLE product_media DROP CONSTRAINT product_media_one_scope, DROP COLUMN color_code;
CREATE UNIQUE INDEX product_media_one_primary_per_scope ON product_media
    (product_id, COALESCE(variant_id, '00000000-0000-0000-0000-000000000000'::uuid)) WHERE is_primary;
