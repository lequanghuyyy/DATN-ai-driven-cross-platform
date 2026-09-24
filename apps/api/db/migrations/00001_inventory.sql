-- +goose Up
-- Single-shop, single-warehouse V1. ATS is derived, never an independent column.
CREATE TABLE products (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 200),
    category text NOT NULL DEFAULT '',
    is_active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE product_variants (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id uuid NOT NULL REFERENCES products(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    sku varchar(64) NOT NULL,
    color varchar(64) NOT NULL,
    size varchar(32) NOT NULL,
    is_active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT product_variants_sku_unique UNIQUE (sku),
    CONSTRAINT product_variants_attributes_unique UNIQUE (product_id, color, size),
    CONSTRAINT product_variants_sku_format CHECK (sku ~ '^[A-Z0-9][A-Z0-9._-]{0,63}$'),
    CONSTRAINT product_variants_color_format CHECK (color ~ '^[A-Z0-9][A-Z0-9._-]{0,63}$'),
    CONSTRAINT product_variants_size_format CHECK (size ~ '^[A-Z0-9][A-Z0-9._-]{0,31}$')
);
CREATE TABLE inventory_balances (
    variant_id uuid PRIMARY KEY REFERENCES product_variants(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    on_hand integer NOT NULL DEFAULT 0 CHECK (on_hand >= 0),
    reserved integer NOT NULL DEFAULT 0 CHECK (reserved >= 0),
    safety_buffer integer NOT NULL DEFAULT 0 CHECK (safety_buffer >= 0),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT inventory_balances_budget CHECK (
        reserved::bigint + safety_buffer::bigint <= on_hand::bigint
    )
);

-- +goose Down
-- Destructive: only on disposable DBs or after a verified backup/restore plan.
DROP TABLE inventory_balances;
DROP TABLE product_variants;
DROP TABLE products;
