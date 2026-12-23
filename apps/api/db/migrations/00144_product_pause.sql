-- +goose Up
ALTER TABLE products
    DROP CONSTRAINT products_status_check,
    ADD CONSTRAINT products_status_check
    CHECK (status IN ('active','draft','archived','out_of_stock','paused'));
ALTER TABLE product_status_audit
    DROP CONSTRAINT product_status_audit_from_status_check,
    ADD CONSTRAINT product_status_audit_from_status_check
    CHECK (from_status IN ('active','draft','archived','out_of_stock','paused'));
ALTER TABLE product_status_audit
    DROP CONSTRAINT product_status_audit_to_status_check,
    ADD CONSTRAINT product_status_audit_to_status_check
    CHECK (to_status IN ('active','draft','archived','out_of_stock','paused'));

-- +goose Down
-- Refuse rollback if it would invalidate existing pause history.
ALTER TABLE products
    DROP CONSTRAINT products_status_check,
    ADD CONSTRAINT products_status_check
    CHECK (status IN ('active','draft','archived','out_of_stock'));
ALTER TABLE product_status_audit
    DROP CONSTRAINT product_status_audit_from_status_check,
    ADD CONSTRAINT product_status_audit_from_status_check
    CHECK (from_status IN ('active','draft','archived','out_of_stock'));
ALTER TABLE product_status_audit
    DROP CONSTRAINT product_status_audit_to_status_check,
    ADD CONSTRAINT product_status_audit_to_status_check
    CHECK (to_status IN ('active','draft','archived','out_of_stock'));
