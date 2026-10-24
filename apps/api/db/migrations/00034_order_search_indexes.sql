-- +goose Up
-- Orders search matches text anywhere in a reference, external id, customer name or phone.
-- Trigram indexes support the leading-wildcard contains search without loading rows into the
-- Seller App. Queries shorter than three useful characters may still use a sequential scan.
CREATE EXTENSION IF NOT EXISTS pg_trgm WITH SCHEMA public;

CREATE INDEX orders_reference_search_trgm
    ON orders USING gin (lower(reference) public.gin_trgm_ops);
CREATE INDEX orders_external_id_search_trgm
    ON orders USING gin (lower(coalesce(external_id, '')) public.gin_trgm_ops);
CREATE INDEX orders_customer_name_search_trgm
    ON orders USING gin (lower(coalesce(customer_name, '')) public.gin_trgm_ops);
CREATE INDEX orders_customer_phone_search_trgm
    ON orders USING gin (lower(coalesce(customer_phone, '')) public.gin_trgm_ops);
CREATE INDEX orders_fulfillment_listing
    ON orders(fulfillment_status, placed_at DESC, id DESC);

-- +goose Down
DROP INDEX orders_customer_phone_search_trgm;
DROP INDEX orders_customer_name_search_trgm;
DROP INDEX orders_external_id_search_trgm;
DROP INDEX orders_reference_search_trgm;
DROP INDEX orders_fulfillment_listing;
-- pg_trgm may have existed before this migration and may serve other indexes, so the
-- extension itself is intentionally retained on rollback.
