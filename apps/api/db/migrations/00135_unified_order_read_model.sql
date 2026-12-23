-- +goose Up
-- Identity/read invalidation only: no operational order, stock or money writes.
CREATE TABLE unified_order_ids (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 core_order_id uuid UNIQUE REFERENCES orders(id),
 registry_id uuid UNIQUE REFERENCES external_order_registry(id),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CHECK(core_order_id IS NOT NULL OR registry_id IS NOT NULL)
);
CREATE TABLE unified_order_redirects (
 alias_id uuid PRIMARY KEY,
 canonical_id uuid NOT NULL REFERENCES unified_order_ids(id),
 CHECK(alias_id<>canonical_id)
);
-- Append-only committed count is the cursor epoch. No shared counter-row lock
-- is introduced into order/stock transactions; out-of-order commits cannot hide
-- behind a larger sequence value because readers compare COUNT, not MAX(id).
CREATE TABLE unified_order_changes (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 source_table text NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
-- +goose StatementBegin
CREATE FUNCTION unified_order_changes_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'Unified order revision log is append-only'; END $$;
-- +goose StatementEnd
CREATE TRIGGER unified_order_changes_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON unified_order_changes FOR EACH STATEMENT EXECUTE FUNCTION unified_order_changes_immutable();
CREATE TABLE unified_sku_aliases (
 variant_id uuid NOT NULL REFERENCES product_variants(id),
 sku text NOT NULL,
 PRIMARY KEY(variant_id,sku)
);
INSERT INTO unified_sku_aliases SELECT id,sku FROM product_variants;
INSERT INTO unified_sku_aliases SELECT DISTINCT variant_id,sku FROM order_items ON CONFLICT DO NOTHING;
INSERT INTO unified_sku_aliases SELECT variant_id,from_sku FROM variant_update_audit UNION SELECT variant_id,to_sku FROM variant_update_audit ON CONFLICT DO NOTHING;
-- +goose StatementBegin
CREATE FUNCTION unified_sku_changed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 INSERT INTO unified_sku_aliases VALUES(NEW.id,NEW.sku) ON CONFLICT DO NOTHING;
 IF TG_OP='UPDATE' THEN INSERT INTO unified_sku_aliases VALUES(OLD.id,OLD.sku) ON CONFLICT DO NOTHING; END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER unified_sku_changed AFTER INSERT OR UPDATE OF sku ON product_variants FOR EACH ROW EXECUTE FUNCTION unified_sku_changed();
-- +goose StatementBegin
CREATE FUNCTION unified_order_bind(core uuid, registry uuid) RETURNS void LANGUAGE plpgsql AS $$
DECLARE c unified_order_ids; r unified_order_ids; winner uuid; victim uuid;
BEGIN
 IF core IS NOT NULL THEN PERFORM pg_advisory_xact_lock(hashtextextended('unified-core:'||core::text,0)); END IF;
 IF registry IS NOT NULL THEN PERFORM pg_advisory_xact_lock(hashtextextended('unified-registry:'||registry::text,0)); END IF;
 IF core IS NOT NULL THEN SELECT * INTO c FROM unified_order_ids WHERE core_order_id=core FOR UPDATE; END IF;
 IF registry IS NOT NULL THEN SELECT * INTO r FROM unified_order_ids WHERE registry_id=registry FOR UPDATE; END IF;
 IF c.id IS NULL AND r.id IS NULL THEN
  INSERT INTO unified_order_ids(core_order_id,registry_id) VALUES(core,registry); RETURN;
 END IF;
 IF r.core_order_id IS NOT NULL AND core IS NOT NULL AND r.core_order_id<>core THEN RAISE EXCEPTION 'UNIFIED_IDENTITY_CONFLICT'; END IF;
 IF c.registry_id IS NOT NULL AND registry IS NOT NULL AND c.registry_id<>registry THEN RAISE EXCEPTION 'UNIFIED_IDENTITY_CONFLICT'; END IF;
 IF c.id IS NULL THEN UPDATE unified_order_ids SET core_order_id=COALESCE(core,core_order_id) WHERE id=r.id; RETURN; END IF;
 IF r.id IS NULL THEN UPDATE unified_order_ids SET registry_id=COALESCE(registry,registry_id) WHERE id=c.id; RETURN; END IF;
 IF c.id=r.id THEN RETURN; END IF;
 IF (c.created_at,c.id)<(r.created_at,r.id) THEN winner:=c.id;victim:=r.id; ELSE winner:=r.id;victim:=c.id; END IF;
 UPDATE unified_order_redirects SET canonical_id=winner WHERE canonical_id=victim;
 INSERT INTO unified_order_redirects(alias_id,canonical_id) VALUES(victim,winner) ON CONFLICT(alias_id) DO UPDATE SET canonical_id=EXCLUDED.canonical_id;
 DELETE FROM unified_order_ids WHERE id=victim;
 UPDATE unified_order_ids SET core_order_id=core,registry_id=registry WHERE id=winner;
END $$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION unified_order_identity_trigger() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE account external_order_accounts; actual orders;
BEGIN
 IF TG_TABLE_NAME='orders' THEN PERFORM unified_order_bind(NEW.id,NULL); RETURN NEW; END IF;
 IF NEW.core_order_id IS NOT NULL THEN
  SELECT * INTO account FROM external_order_accounts WHERE id=NEW.account_id;
  SELECT * INTO actual FROM orders WHERE id=NEW.core_order_id;
  IF actual.shop_id IS DISTINCT FROM account.shop_id OR actual.channel_id IS DISTINCT FROM account.channel_id OR actual.external_id IS DISTINCT FROM NEW.external_order_id THEN RAISE EXCEPTION 'UNIFIED_SCOPE_MISMATCH'; END IF;
 END IF;
 IF TG_OP='UPDATE' AND OLD.core_order_id IS NOT NULL AND NEW.core_order_id IS NULL THEN
  UPDATE unified_order_ids SET registry_id=NULL WHERE registry_id=NEW.id AND core_order_id IS NOT NULL;
 END IF;
 PERFORM unified_order_bind(NEW.core_order_id,NEW.id); RETURN NEW;
END $$;
-- +goose StatementEnd
-- Existing data has never had this API's IDs. Seed Core first, then join source
-- identities; subsequent history-first adoption keeps the older history ID.
INSERT INTO unified_order_ids(core_order_id) SELECT id FROM orders;
-- +goose StatementBegin
DO $$ DECLARE row external_order_registry; BEGIN
 FOR row IN SELECT * FROM external_order_registry ORDER BY created_at,id LOOP PERFORM unified_order_bind(row.core_order_id,row.id); END LOOP;
END $$;
-- +goose StatementEnd
CREATE TRIGGER unified_order_core_identity AFTER INSERT ON orders FOR EACH ROW EXECUTE FUNCTION unified_order_identity_trigger();
CREATE TRIGGER unified_order_source_identity AFTER INSERT OR UPDATE OF core_order_id ON external_order_registry FOR EACH ROW EXECUTE FUNCTION unified_order_identity_trigger();
-- +goose StatementBegin
CREATE FUNCTION unified_order_changed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN INSERT INTO unified_order_changes(source_table) VALUES(TG_TABLE_NAME); RETURN NULL; END $$;
-- +goose StatementEnd
-- +goose StatementBegin
DO $$ DECLARE name text; BEGIN
 FOREACH name IN ARRAY ARRAY['orders','order_items','external_order_registry','external_order_observations','external_order_deliveries','historical_order_imports','historical_order_line_links','order_external_snapshots','order_external_lines','order_payment_observations','order_refund_observations','order_returns','order_return_items','product_variants','onboarding_history_jobs','onboarding_history_pages','onboarding_history_job_orders','channel_listings','onboarding_catalog_identities','onboarding_review_decisions','onboarding_catalog_choices','onboarding_catalog_previews','onboarding_variant_snapshots','shopify_connections','woocommerce_connections','lazada_connections','tiki_connections','tiki_listing_metadata','channels'] LOOP
  EXECUTE format('CREATE TRIGGER unified_order_changed AFTER INSERT OR UPDATE OR DELETE ON %I FOR EACH STATEMENT EXECUTE FUNCTION unified_order_changed()',name);
 END LOOP;
END $$;
-- +goose StatementEnd
CREATE VIEW unified_order_rows AS
SELECT i.id,i.core_order_id,i.registry_id,
 COALESCE(a.shop_id,o.shop_id,(SELECT min(id::text)::uuid FROM shops HAVING count(*)=1)) AS shop_id,
 COALESCE(a.channel_id,o.channel_id) AS channel_id,COALESCE(a.platform,o.channel_code) AS channel_code,
 COALESCE(r.external_order_id,o.external_id,'') AS external_order_id,
 COALESCE(commercial.payload->>'external_order_number',latest.payload->>'external_order_number',o.reference,r.external_order_id,'') AS reference,
 COALESCE((commercial.payload->>'external_created_at')::timestamptz,(latest.payload->>'external_created_at')::timestamptz,o.placed_at,r.created_at) AS source_date,
 h.registry_id IS NOT NULL AS has_history,
 CASE WHEN h.registry_id IS NOT NULL OR o.id IS NULL THEN COALESCE(commercial.payload->>'currency',latest.payload->>'currency','UNKNOWN') ELSE o.currency::text END AS currency,
 CASE WHEN h.registry_id IS NOT NULL OR o.id IS NULL THEN (commercial.payload->>'total')::numeric ELSE o.total_minor::numeric END AS total_amount,
 CASE WHEN h.registry_id IS NOT NULL OR o.id IS NULL THEN 'source' ELSE 'core_snapshot' END AS amount_source,
 CASE WHEN o.id IS NOT NULL THEN o.status ELSE COALESCE(latest.payload->>'external_status','unknown') END AS status,
 COALESCE(NULLIF(latest.payload->>'payment_status',''),NULLIF(commercial.payload->>'payment_status',''),o.payment_status,'unknown') AS payment_status,
 COALESCE(o.fulfillment_status,'unknown') AS fulfillment_status,
 r.disposition,COALESCE(r.safe_reason,'') AS source_reason,
 commercial.id AS commercial_observation_id,commercial.payload AS commercial_payload,
 latest.id AS latest_observation_id,latest.payload AS latest_payload,
 o.id IS NOT NULL AS owned
FROM unified_order_ids i LEFT JOIN orders o ON o.id=i.core_order_id
 LEFT JOIN external_order_registry r ON r.id=i.registry_id LEFT JOIN external_order_accounts a ON a.id=r.account_id
 LEFT JOIN historical_order_imports h ON h.registry_id=r.id
 LEFT JOIN external_order_observations latest ON latest.id=r.latest_observation_id
 LEFT JOIN LATERAL(
  SELECT source.id,source.payload FROM external_order_observations source
  WHERE source.registry_id=r.id AND source.complete AND source.payload->>'external_created_at' IS NOT NULL
  AND EXISTS(SELECT 1 FROM external_order_deliveries d WHERE d.observation_id=source.id AND d.source='backfill')
  ORDER BY source.source_at DESC,CASE WHEN source.external_revision ~ '^[0-9]+$' THEN source.external_revision::numeric END DESC NULLS LAST,source.received_at DESC,source.id DESC LIMIT 1
 ) commercial ON true;
-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM unified_order_ids) THEN RAISE EXCEPTION 'Stable order read identities exist; use a forward migration'; END IF;
END $$;
-- +goose StatementEnd
DROP VIEW unified_order_rows;
-- +goose StatementBegin
DO $$ DECLARE name text; BEGIN
 FOREACH name IN ARRAY ARRAY['orders','order_items','external_order_registry','external_order_observations','external_order_deliveries','historical_order_imports','historical_order_line_links','order_external_snapshots','order_external_lines','order_payment_observations','order_refund_observations','order_returns','order_return_items','product_variants','onboarding_history_jobs','onboarding_history_pages','onboarding_history_job_orders','channel_listings','onboarding_catalog_identities','onboarding_review_decisions','onboarding_catalog_choices','onboarding_catalog_previews','onboarding_variant_snapshots','shopify_connections','woocommerce_connections','lazada_connections','tiki_connections','tiki_listing_metadata','channels'] LOOP
  EXECUTE format('DROP TRIGGER unified_order_changed ON %I',name);
 END LOOP;
END $$;
-- +goose StatementEnd
DROP TRIGGER unified_order_core_identity ON orders;
DROP TRIGGER unified_order_source_identity ON external_order_registry;
DROP FUNCTION unified_order_identity_trigger();
DROP FUNCTION unified_order_bind(uuid,uuid);
DROP FUNCTION unified_order_changed();
DROP TRIGGER unified_sku_changed ON product_variants;
DROP FUNCTION unified_sku_changed();
DROP TABLE unified_sku_aliases,unified_order_redirects,unified_order_ids,unified_order_changes;
DROP FUNCTION unified_order_changes_immutable();
