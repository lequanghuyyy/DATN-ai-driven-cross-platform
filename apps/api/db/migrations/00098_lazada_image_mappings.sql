-- +goose Up
-- Lazada product images must be Lazada-hosted URLs. Core media is private bytea, so the
-- connector uploads it with UploadImage and stores the resulting public mapping here.
-- Mapping rows are keyed by the private media row and its checksum so a repeated prepare
-- reuses the remote image instead of uploading the same bytes again.
ALTER TABLE product_media
    ADD CONSTRAINT product_media_product_id_id_key UNIQUE (product_id, id);

CREATE TABLE lazada_image_mappings (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id uuid NOT NULL REFERENCES lazada_connections(channel_id) ON DELETE RESTRICT,
    product_id uuid NOT NULL REFERENCES products(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    variant_id uuid,
    core_media_id uuid NOT NULL,
    core_checksum char(64) NOT NULL CHECK (core_checksum ~ '^[0-9a-f]{64}$'),
    media_scope varchar(16) NOT NULL CHECK (media_scope IN ('product','variant')),
    position integer NOT NULL CHECK (position >= 0),
    is_primary boolean NOT NULL DEFAULT false,
    lazada_url text NOT NULL DEFAULT '',
    lazada_hash_code varchar(64) NOT NULL DEFAULT '',
    status varchar(16) NOT NULL CHECK (status IN ('ready','failed','invalid')),
    error_code varchar(48),
    attempt_count integer NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    last_attempt_at timestamptz,
    verified_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT lazada_image_mappings_media_unique UNIQUE (channel_id, core_media_id),
    CONSTRAINT lazada_image_mappings_scope_check CHECK (
        (media_scope = 'product' AND variant_id IS NULL) OR
        (media_scope = 'variant' AND variant_id IS NOT NULL)
    ),
    CONSTRAINT lazada_image_mappings_url_check CHECK (
        lazada_url = '' OR lazada_url ~ '^https://[^[:space:]]+$'
    ),
    CONSTRAINT lazada_image_mappings_ready_check CHECK (
        status <> 'ready' OR (lazada_url <> '' AND verified_at IS NOT NULL)
    ),
    FOREIGN KEY (product_id, variant_id)
        REFERENCES product_variants(product_id, id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    FOREIGN KEY (product_id, core_media_id)
        REFERENCES product_media(product_id, id) ON DELETE RESTRICT ON UPDATE RESTRICT
);

CREATE INDEX lazada_image_mappings_product
    ON lazada_image_mappings(channel_id, product_id, variant_id, position, id);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM lazada_image_mappings) THEN
        RAISE EXCEPTION 'Cannot discard Lazada image mappings while they exist';
    END IF;
END $$;
-- +goose StatementEnd
DROP INDEX lazada_image_mappings_product;
DROP TABLE lazada_image_mappings;
ALTER TABLE product_media DROP CONSTRAINT product_media_product_id_id_key;
