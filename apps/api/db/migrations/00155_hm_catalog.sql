-- +goose Up
-- Never infer the identity of a variant from its colour name or a marketplace SKU.
CREATE TABLE hm_catalog_items (
    article_id varchar(10) PRIMARY KEY CHECK (article_id ~ '^[0-9]{10}$'),
    product_id uuid NOT NULL,
    variant_id uuid UNIQUE NOT NULL,
    master_sku text NOT NULL,
    sku text UNIQUE NOT NULL,
    catalog_price_vnd bigint NOT NULL CHECK(catalog_price_vnd > 0),
    image_expected boolean NOT NULL,
    FOREIGN KEY (product_id,variant_id) REFERENCES product_variants(product_id,id) ON DELETE RESTRICT
);
-- An empty table means normal operation. The marker follows a database backup.
CREATE TABLE hm_demo_scope (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    batch_id uuid NOT NULL DEFAULT gen_random_uuid(),
    started_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    ready boolean NOT NULL DEFAULT false
);
CREATE TABLE hm_demo_batches (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    variant_id uuid NOT NULL REFERENCES hm_catalog_items(variant_id),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    settings jsonb NOT NULL,
    active boolean NOT NULL DEFAULT true
);
CREATE UNIQUE INDEX hm_active_batch ON hm_demo_batches(variant_id) WHERE active;
CREATE TABLE hm_demo_order_batches (
    order_id uuid PRIMARY KEY REFERENCES orders(id) ON DELETE CASCADE,
    batch_id uuid NOT NULL REFERENCES hm_demo_batches(id)
);
-- References survive the old 60/40 reassignment of imported sales to channel codes.
CREATE VIEW order_data_origin AS
SELECT o.id AS order_id,
       CASE WHEN o.reference LIKE 'hmhist:%' OR o.channel_code = 'hm-history' THEN 'HM_HISTORICAL'
            WHEN d.singleton OR o.reference LIKE 'hmsim:%' OR o.channel_code IN ('hm-demo-a','hm-demo-b') THEN 'SIMULATED'
            ELSE 'LIVE' END::text AS source,
       COALESCE(link.batch_id::text,d.batch_id::text,
           CASE WHEN o.reference LIKE 'hmhist:%' OR o.channel_code IN ('hm-history','hm-demo-a','hm-demo-b') OR o.reference LIKE 'hmsim:%' THEN 'legacy' END) AS batch_id
FROM orders o LEFT JOIN hm_demo_scope d ON true LEFT JOIN hm_demo_order_batches link ON link.order_id=o.id;

-- +goose StatementBegin
CREATE FUNCTION hm_protect_channels() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF EXISTS(SELECT FROM hm_demo_scope) AND (NEW.environment <> 'simulated' OR NEW.code NOT IN ('hm-demo-a','hm-demo-b')) THEN
    RAISE EXCEPTION 'Only the two local H&M simulators are permitted';
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER hm_protect_channels BEFORE INSERT OR UPDATE ON channels
FOR EACH ROW EXECUTE FUNCTION hm_protect_channels();

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
  IF EXISTS(SELECT FROM hm_demo_scope) OR EXISTS(SELECT FROM hm_demo_batches) THEN
    RAISE EXCEPTION 'Restore the pre-demo backup instead of discarding demo provenance';
  END IF;
END $$;
-- +goose StatementEnd
DROP TRIGGER hm_protect_channels ON channels;
DROP FUNCTION hm_protect_channels();
DROP VIEW order_data_origin;
DROP TABLE hm_demo_order_batches, hm_demo_batches, hm_demo_scope, hm_catalog_items;
