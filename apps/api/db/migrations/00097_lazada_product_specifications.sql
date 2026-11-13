-- +goose Up
CREATE TABLE lazada_product_specifications (
    channel_id uuid NOT NULL REFERENCES lazada_connections(channel_id) ON DELETE RESTRICT,
    product_id uuid NOT NULL REFERENCES products(id) ON DELETE RESTRICT,
    selected_category_id text NOT NULL DEFAULT '',
    selected_category_path text NOT NULL DEFAULT '',
    brand_id text NOT NULL DEFAULT '',
    brand_name text NOT NULL DEFAULT '',
    product_attributes jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(product_attributes)='object'),
    variant_specs jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(variant_specs)='array'),
    images jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(images)='array'),
    core_snapshot jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(core_snapshot)='object'),
    expected_core_version bigint NOT NULL CHECK (expected_core_version > 0),
    metadata_version bigint NOT NULL DEFAULT 1 CHECK (metadata_version > 0),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (channel_id, product_id)
);

CREATE TABLE lazada_brand_mappings (
    channel_id uuid NOT NULL REFERENCES lazada_connections(channel_id) ON DELETE RESTRICT,
    core_brand text NOT NULL,
    lazada_brand_id text NOT NULL,
    lazada_brand_name text NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (channel_id, core_brand)
);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM lazada_product_specifications) OR EXISTS (SELECT 1 FROM lazada_brand_mappings) THEN
        RAISE EXCEPTION 'Cannot discard Lazada product specifications or brand mappings';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE lazada_brand_mappings;
DROP TABLE lazada_product_specifications;
