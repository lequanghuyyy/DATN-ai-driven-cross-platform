-- Lazada image mappings are derived from their Core media row. Deleting the source image
-- must also discard its cached Lazada mapping so the product media delete can complete.
-- +goose Up
ALTER TABLE lazada_image_mappings
    DROP CONSTRAINT lazada_image_mappings_product_id_core_media_id_fkey;

ALTER TABLE lazada_image_mappings
    ADD CONSTRAINT lazada_image_mappings_product_media_fkey
    FOREIGN KEY (product_id, core_media_id)
    REFERENCES product_media(product_id, id)
    ON DELETE CASCADE ON UPDATE RESTRICT;

-- +goose Down
ALTER TABLE lazada_image_mappings
    DROP CONSTRAINT lazada_image_mappings_product_media_fkey;

ALTER TABLE lazada_image_mappings
    ADD CONSTRAINT lazada_image_mappings_product_id_core_media_id_fkey
    FOREIGN KEY (product_id, core_media_id)
    REFERENCES product_media(product_id, id)
    ON DELETE RESTRICT ON UPDATE RESTRICT;
