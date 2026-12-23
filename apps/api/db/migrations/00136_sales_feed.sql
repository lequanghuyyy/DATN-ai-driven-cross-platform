-- +goose Up
CREATE TABLE sales_mapping_versions (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), listing_id uuid NOT NULL,
 shop_id uuid NOT NULL, channel_id uuid NOT NULL, variant_id uuid NOT NULL,
 account_key text NOT NULL, environment text NOT NULL, generation bigint NOT NULL,
 external_product_id text NOT NULL, external_variant_id text NOT NULL, external_sku text NOT NULL,
 eligible boolean NOT NULL, recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX sales_mapping_asof ON sales_mapping_versions(listing_id,recorded_at,id);
-- +goose StatementBegin
CREATE FUNCTION sales_mapping_capture() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE l channel_listings; c channels; account text;
BEGIN
 IF TG_OP='UPDATE' THEN
  IF (OLD.channel_id,OLD.variant_id,OLD.external_product_id,OLD.external_variant_id,OLD.external_sku,OLD.listed) IS NOT DISTINCT FROM (NEW.channel_id,NEW.variant_id,NEW.external_product_id,NEW.external_variant_id,NEW.external_sku,NEW.listed) THEN RETURN NULL; END IF;
 END IF;
 IF TG_OP='DELETE' THEN l:=OLD; ELSE l:=NEW; END IF;
 SELECT * INTO c FROM channels WHERE id=l.channel_id;
 account:=CASE c.code
 WHEN 'shopify' THEN (SELECT shop_gid FROM shopify_connections WHERE channel_id=c.id)
 WHEN 'woocommerce' THEN (SELECT store_origin FROM woocommerce_connections WHERE channel_id=c.id)
 WHEN 'lazada' THEN (SELECT seller_id||'|'||country FROM lazada_connections WHERE channel_id=c.id)
 WHEN 'tiki' THEN (SELECT seller_id FROM tiki_connections WHERE channel_id=c.id) END;
 INSERT INTO sales_mapping_versions(listing_id,shop_id,channel_id,variant_id,account_key,environment,generation,external_product_id,external_variant_id,external_sku,eligible)
 VALUES(l.id,c.shop_id,c.id,l.variant_id,COALESCE(account,''),c.environment,COALESCE(onboarding_current_generation(c.id),0),COALESCE(l.external_product_id,''),COALESCE(l.external_variant_id,''),l.external_sku,
 TG_OP<>'DELETE' AND l.listed AND listing_identity_verified(l.id));
 RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER sales_mapping_capture AFTER INSERT OR UPDATE OR DELETE ON channel_listings FOR EACH ROW EXECUTE FUNCTION sales_mapping_capture();
-- Existing mappings have no historical version proof. Do not mutate or backdate them.
CREATE TABLE sales_observation_windows (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), mapping_key uuid NOT NULL REFERENCES sales_mapping_versions(id),
 covered_from timestamptz NOT NULL, covered_to timestamptz NOT NULL,
 quota_state text NOT NULL CHECK(quota_state IN ('available','exhausted','unknown')),
 orders_complete boolean NOT NULL, source_separated boolean NOT NULL,
 evidence_digest text NOT NULL CHECK(evidence_digest ~ '^[0-9a-f]{64}$'),
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CHECK(covered_to>covered_from AND covered_to-covered_from<=interval '2 hours'),
 CHECK(covered_to<=recorded_at AND recorded_at-covered_to<=interval '2 hours')
);
CREATE TABLE sales_frozen_labels (
 shop_id uuid NOT NULL, period_start timestamptz NOT NULL, scope_digest text NOT NULL,
 payload jsonb NOT NULL, digest text NOT NULL, processed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(shop_id,period_start,scope_digest)
);
-- +goose StatementBegin
CREATE FUNCTION sales_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'Sales evidence is append-only'; END $$;
-- +goose StatementEnd
CREATE TRIGGER sales_mapping_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON sales_mapping_versions FOR EACH STATEMENT EXECUTE FUNCTION sales_append_only();
CREATE TRIGGER sales_window_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON sales_observation_windows FOR EACH STATEMENT EXECUTE FUNCTION sales_append_only();
CREATE TRIGGER sales_label_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON sales_frozen_labels FOR EACH STATEMENT EXECUTE FUNCTION sales_append_only();
-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN IF EXISTS(SELECT 1 FROM sales_mapping_versions) OR EXISTS(SELECT 1 FROM sales_frozen_labels) OR EXISTS(SELECT 1 FROM sales_observation_windows) THEN RAISE EXCEPTION 'Sales evidence exists; use forward migration'; END IF; END $$;
-- +goose StatementEnd
DROP TRIGGER sales_mapping_capture ON channel_listings;
DROP FUNCTION sales_mapping_capture();
DROP TABLE sales_frozen_labels,sales_observation_windows,sales_mapping_versions;
DROP FUNCTION sales_append_only();
