-- Store small, validated product images privately with catalogue metadata. A future object
-- store can replace the bytea payload without changing the seller-facing media contract.
-- +goose Up
ALTER TABLE product_variants
    ADD CONSTRAINT product_variants_product_id_id_key UNIQUE (product_id, id);

CREATE TABLE product_media (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id uuid NOT NULL REFERENCES products(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    variant_id uuid,
    position integer NOT NULL CHECK (position >= 0),
    is_primary boolean NOT NULL DEFAULT false,
    mime_type varchar(32) NOT NULL CHECK (mime_type IN ('image/jpeg','image/png')),
    byte_size integer NOT NULL CHECK (byte_size BETWEEN 1 AND 5242880),
    sha256 char(64) NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    image_data bytea NOT NULL CHECK (octet_length(image_data) BETWEEN 1 AND 5242880),
    source varchar(16) NOT NULL DEFAULT 'upload' CHECK (source = 'upload'),
    created_by uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY (product_id, variant_id)
        REFERENCES product_variants(product_id, id) ON DELETE RESTRICT ON UPDATE RESTRICT
);

CREATE INDEX product_media_scope_order
    ON product_media(product_id, variant_id, position, id);
CREATE UNIQUE INDEX product_media_one_primary_per_scope
    ON product_media(product_id, COALESCE(variant_id, '00000000-0000-0000-0000-000000000000'::uuid))
    WHERE is_primary;

CREATE TABLE product_media_audit (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    request_key varchar(128) NOT NULL UNIQUE
        CHECK (request_key ~ '^[A-Za-z0-9._:-]{1,128}$'),
    fingerprint char(64) NOT NULL CHECK (fingerprint ~ '^[0-9a-f]{64}$'),
    product_id uuid NOT NULL REFERENCES products(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    action varchar(16) NOT NULL CHECK (action IN ('upload','delete','reorder')),
    product_version_before bigint NOT NULL CHECK (product_version_before > 0),
    product_version_after bigint NOT NULL CHECK (product_version_after > product_version_before),
    before_state jsonb NOT NULL CHECK (jsonb_typeof(before_state) = 'object'),
    after_state jsonb NOT NULL CHECK (jsonb_typeof(after_state) = 'object'),
    actor_user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    reason text NOT NULL DEFAULT '' CHECK (length(reason) <= 500),
    changed_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX product_media_audit_history
    ON product_media_audit(product_id, changed_at DESC, id DESC);

ALTER TABLE inventory_commands DROP CONSTRAINT inventory_commands_operation_check;
ALTER TABLE inventory_commands ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN (
        'reserve','sell','release','cancel','expire','adjust','adjust_bulk','order','order_cancel','product_status',
        'variant_update','receipt_create','receipt_receive','receipt_cancel','product_create','product_import',
        'variant_create','order_payment','order_bulk','order_return_create','order_return_receive','order_return_inspect',
        'order_return_cancel','order_return_reject','product_catalog_update','product_media_update'
    ));

-- +goose Down
-- Image bytes and the audit trail are product data; require an explicit export before removal.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM product_media_audit) THEN
        RAISE EXCEPTION 'Cannot downgrade while product media audit rows exist';
    END IF;
    IF EXISTS (SELECT 1 FROM product_media) THEN
        RAISE EXCEPTION 'Cannot downgrade while product media exists';
    END IF;
    IF EXISTS (SELECT 1 FROM inventory_commands WHERE operation = 'product_media_update') THEN
        RAISE EXCEPTION 'Cannot downgrade while product media replay rows exist';
    END IF;
END $$;
-- +goose StatementEnd

ALTER TABLE inventory_commands DROP CONSTRAINT inventory_commands_operation_check;
ALTER TABLE inventory_commands ADD CONSTRAINT inventory_commands_operation_check
    CHECK (operation IN (
        'reserve','sell','release','cancel','expire','adjust','adjust_bulk','order','order_cancel','product_status',
        'variant_update','receipt_create','receipt_receive','receipt_cancel','product_create','product_import',
        'variant_create','order_payment','order_bulk','order_return_create','order_return_receive','order_return_inspect',
        'order_return_cancel','order_return_reject','product_catalog_update'
    ));

DROP INDEX product_media_audit_history;
DROP TABLE product_media_audit;
DROP INDEX product_media_one_primary_per_scope;
DROP INDEX product_media_scope_order;
DROP TABLE product_media;
ALTER TABLE product_variants DROP CONSTRAINT product_variants_product_id_id_key;
