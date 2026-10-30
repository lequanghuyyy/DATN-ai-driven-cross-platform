-- +goose Up
-- Keep Shopify product revisions independent from inventory_balances.version. Product writes
-- create a transactional delivery job; inventory writers continue using sync_events.
ALTER TABLE products
    ADD COLUMN shopify_sync_version bigint NOT NULL DEFAULT 1 CHECK (shopify_sync_version > 0);

CREATE TABLE shopify_product_sync_jobs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE CASCADE ON UPDATE RESTRICT,
    product_id uuid NOT NULL REFERENCES products(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    product_version bigint NOT NULL CHECK (product_version > 0),
    state varchar(16) NOT NULL DEFAULT 'pending'
        CHECK (state IN ('pending','processing','retrying','succeeded','failed','conflict','blocked','superseded')),
    attempt_count integer NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    safe_error_code varchar(48),
    remote_product_id text CHECK (remote_product_id IS NULL OR remote_product_id ~ '^gid://shopify/Product/[1-9][0-9]*$'),
    next_attempt_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    lease_until timestamptz,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    started_at timestamptz,
    finished_at timestamptz,
    verified_at timestamptz,
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE(channel_id, product_id, product_version),
    CHECK ((state = 'processing') = (lease_until IS NOT NULL))
);

CREATE INDEX shopify_product_sync_jobs_work
    ON shopify_product_sync_jobs(next_attempt_at, created_at)
    WHERE state IN ('pending','retrying','processing');
CREATE INDEX shopify_product_sync_jobs_product_history
    ON shopify_product_sync_jobs(channel_id, product_id, product_version DESC);

-- +goose StatementBegin
CREATE FUNCTION shopify_bump_product_sync_version() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF ROW(NEW.name, NEW.category, NEW.brand, NEW.description, NEW.master_sku, NEW.currency, NEW.status, NEW.is_active)
       IS DISTINCT FROM
       ROW(OLD.name, OLD.category, OLD.brand, OLD.description, OLD.master_sku, OLD.currency, OLD.status, OLD.is_active) THEN
        NEW.shopify_sync_version := OLD.shopify_sync_version + 1;
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION shopify_enqueue_product_sync_job() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    -- UPDATE OF observes only columns named in the original SET list. The version is
    -- advanced by a BEFORE trigger, so subscribe to every row update and enqueue only
    -- when the managed revision actually changed.
    IF TG_OP = 'UPDATE' AND NEW.shopify_sync_version IS NOT DISTINCT FROM OLD.shopify_sync_version THEN
        RETURN NEW;
    END IF;

    INSERT INTO shopify_product_sync_jobs(channel_id, product_id, product_version)
    SELECT c.id, NEW.id, NEW.shopify_sync_version
    FROM shopify_connections s
    JOIN channels c ON c.id = s.channel_id
    WHERE s.partner_development = true
      AND c.code = 'shopify'
      AND c.environment = 'sandbox'
      AND c.status = 'connected'
    ON CONFLICT(channel_id, product_id, product_version) DO NOTHING;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION shopify_bump_product_version_from_variant() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    old_product_id uuid;
    new_product_id uuid;
BEGIN
    IF TG_OP <> 'INSERT' THEN
        old_product_id := OLD.product_id;
    END IF;
    IF TG_OP <> 'DELETE' THEN
        new_product_id := NEW.product_id;
    END IF;

    IF TG_OP = 'UPDATE' AND ROW(NEW.product_id, NEW.sku, NEW.color, NEW.size, NEW.price_minor, NEW.barcode, NEW.is_active)
       IS NOT DISTINCT FROM
       ROW(OLD.product_id, OLD.sku, OLD.color, OLD.size, OLD.price_minor, OLD.barcode, OLD.is_active) THEN
        RETURN NEW;
    END IF;

    IF old_product_id IS NOT NULL THEN
        UPDATE products SET shopify_sync_version = shopify_sync_version + 1
        WHERE id = old_product_id;
    END IF;
    IF new_product_id IS NOT NULL AND new_product_id IS DISTINCT FROM old_product_id THEN
        UPDATE products SET shopify_sync_version = shopify_sync_version + 1
        WHERE id = new_product_id;
    END IF;
    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER products_shopify_sync_version
    BEFORE UPDATE OF name, category, brand, description, master_sku, currency, status, is_active ON products
    FOR EACH ROW EXECUTE FUNCTION shopify_bump_product_sync_version();
CREATE TRIGGER products_shopify_sync_enqueue
    AFTER INSERT OR UPDATE ON products
    FOR EACH ROW EXECUTE FUNCTION shopify_enqueue_product_sync_job();
CREATE TRIGGER product_variants_shopify_sync_version
    AFTER INSERT OR UPDATE OR DELETE ON product_variants
    FOR EACH ROW EXECUTE FUNCTION shopify_bump_product_version_from_variant();

-- Preserve only the order state fields needed for receipts and external status audit. Webhook
-- payload remains private to the worker and is never included by the receipt list API.
ALTER TABLE shopify_webhook_receipts
    DROP CONSTRAINT shopify_webhook_receipts_topic_check,
    ADD CONSTRAINT shopify_webhook_receipts_topic_check CHECK (topic IN (
        'orders/create','orders/cancelled','orders/updated','app/uninstalled',
        'products/create','products/update','products/delete',
        'inventory_levels/update','inventory_items/update'
    )),
    ADD COLUMN external_order_id varchar(128)
        CHECK (external_order_id IS NULL OR external_order_id ~ '^gid://shopify/Order/[1-9][0-9]*$'),
    ADD COLUMN payment_status varchar(32) NOT NULL DEFAULT 'UNKNOWN',
    ADD COLUMN fulfillment_status varchar(32) NOT NULL DEFAULT 'UNKNOWN',
    ADD COLUMN safe_error_code varchar(48),
    ADD COLUMN processing_started_at timestamptz,
    ADD COLUMN processing_duration_ms bigint CHECK (processing_duration_ms IS NULL OR processing_duration_ms >= 0);

CREATE INDEX shopify_webhook_receipts_order_history
    ON shopify_webhook_receipts(channel_id, external_order_id, received_at DESC)
    WHERE external_order_id IS NOT NULL;

ALTER TABLE shopify_order_poll_receipts
    ADD COLUMN id uuid NOT NULL DEFAULT gen_random_uuid(),
    ADD COLUMN attempt_count integer NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    ADD COLUMN created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    ADD COLUMN processed_at timestamptz,
    ADD COLUMN processing_duration_ms bigint CHECK (processing_duration_ms IS NULL OR processing_duration_ms >= 0);
CREATE UNIQUE INDEX shopify_order_poll_receipts_id_unique ON shopify_order_poll_receipts(id);

CREATE TABLE shopify_order_external_status (
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE CASCADE ON UPDATE RESTRICT,
    external_order_id varchar(128) NOT NULL CHECK (external_order_id ~ '^gid://shopify/Order/[1-9][0-9]*$'),
    payment_status varchar(32) NOT NULL DEFAULT 'UNKNOWN',
    fulfillment_status varchar(32) NOT NULL DEFAULT 'UNKNOWN',
    cancelled_at timestamptz,
    source varchar(16) NOT NULL CHECK (source IN ('webhook','polling')),
    topic varchar(64) NOT NULL,
    event_id varchar(128) NOT NULL,
    event_timestamp timestamptz NOT NULL,
    observed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(channel_id, external_order_id)
);

CREATE TABLE shopify_webhook_reconciliation_evidence (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    webhook_receipt_id uuid NOT NULL REFERENCES shopify_webhook_receipts(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE CASCADE ON UPDATE RESTRICT,
    topic varchar(64) NOT NULL CHECK (topic IN ('products/create','products/update','products/delete','inventory_levels/update','inventory_items/update')),
    event_id varchar(128) NOT NULL,
    external_resource_id varchar(128) NOT NULL,
    state varchar(16) NOT NULL CHECK (state IN ('observed','verified','conflict','unmapped','failed')),
    safe_error_code varchar(48),
    evidence jsonb NOT NULL DEFAULT '{}'::jsonb,
    checked_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE(channel_id, topic, event_id, external_resource_id)
);
CREATE INDEX shopify_webhook_reconciliation_history
    ON shopify_webhook_reconciliation_evidence(channel_id, checked_at DESC);

-- +goose Down
DROP TABLE shopify_webhook_reconciliation_evidence;
DROP TABLE shopify_order_external_status;
DROP INDEX shopify_order_poll_receipts_id_unique;
ALTER TABLE shopify_order_poll_receipts
    DROP COLUMN processed_at,
    DROP COLUMN processing_duration_ms,
    DROP COLUMN created_at,
    DROP COLUMN attempt_count,
    DROP COLUMN id;
DROP INDEX shopify_webhook_receipts_order_history;
ALTER TABLE shopify_webhook_receipts
    DROP CONSTRAINT shopify_webhook_receipts_topic_check,
    DROP COLUMN processing_started_at,
    DROP COLUMN processing_duration_ms,
    DROP COLUMN safe_error_code,
    DROP COLUMN fulfillment_status,
    DROP COLUMN payment_status,
    DROP COLUMN external_order_id,
    ADD CONSTRAINT shopify_webhook_receipts_topic_check
        CHECK (topic IN ('orders/create','orders/cancelled','orders/updated','app/uninstalled'));
DROP TRIGGER product_variants_shopify_sync_version ON product_variants;
DROP TRIGGER products_shopify_sync_enqueue ON products;
DROP TRIGGER products_shopify_sync_version ON products;
DROP FUNCTION shopify_bump_product_version_from_variant();
DROP FUNCTION shopify_enqueue_product_sync_job();
DROP FUNCTION shopify_bump_product_sync_version();
DROP INDEX shopify_product_sync_jobs_product_history;
DROP INDEX shopify_product_sync_jobs_work;
DROP TABLE shopify_product_sync_jobs;
ALTER TABLE products DROP COLUMN shopify_sync_version;
