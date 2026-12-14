-- +goose Up
-- Staging permissions are independent of allocation membership. No existing
-- connection is enrolled by this migration; legacy channels keep their behavior.
ALTER TABLE lazada_variant_sync_requests DROP CONSTRAINT lazada_variant_sync_requests_state_check;
ALTER TABLE lazada_variant_sync_requests ADD CONSTRAINT lazada_variant_sync_requests_state_check CHECK(state IN ('pending','queued','blocked'));
CREATE TABLE onboarding_channel_controls (
    channel_id uuid PRIMARY KEY REFERENCES channels(id),
    scope_id uuid NOT NULL REFERENCES onboarding_scopes(id),
    shop_id uuid NOT NULL REFERENCES shops(id),
    environment text NOT NULL,
    connection_generation bigint NOT NULL CHECK(connection_generation>0),
    identity_hash text NOT NULL,
    account_key text NOT NULL CHECK(length(account_key)>0),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TABLE onboarding_legacy_write_grants (
    listing_id uuid PRIMARY KEY REFERENCES channel_listings(id),
    channel_id uuid NOT NULL REFERENCES onboarding_channel_controls(channel_id),
    variant_id uuid NOT NULL REFERENCES product_variants(id),
    external_product_id text NOT NULL,
    external_variant_id text NOT NULL,
    external_sku text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TABLE onboarding_write_approvals (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id uuid NOT NULL REFERENCES onboarding_channel_controls(channel_id),
    variant_id uuid NOT NULL REFERENCES product_variants(id),
    connection_generation bigint NOT NULL CHECK(connection_generation>0),
    scope_id uuid NOT NULL REFERENCES onboarding_scopes(id),
    actor_id uuid NOT NULL REFERENCES users(id),
    preview_sha256 text NOT NULL CHECK(preview_sha256 ~ '^[0-9a-f]{64}$'),
    approved_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE(id,channel_id,variant_id,connection_generation)
);
CREATE TABLE onboarding_write_permissions (
    channel_id uuid NOT NULL REFERENCES onboarding_channel_controls(channel_id),
    variant_id uuid NOT NULL REFERENCES product_variants(id),
    connection_generation bigint NOT NULL CHECK(connection_generation>0),
    state text NOT NULL CHECK(state IN ('READ_ONLY','IDENTITY_APPROVED','IMPORT_ONLY','BLOCKED','PARTIAL','ACTIVE')),
    identity_approved_at timestamptz,
    activation_approval_id uuid,
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(channel_id,variant_id),
    FOREIGN KEY(activation_approval_id,channel_id,variant_id,connection_generation)
        REFERENCES onboarding_write_approvals(id,channel_id,variant_id,connection_generation),
    CHECK(state<>'ACTIVE' OR identity_approved_at IS NOT NULL AND activation_approval_id IS NOT NULL)
);

-- +goose StatementBegin
CREATE FUNCTION onboarding_current_generation(channel uuid) RETURNS bigint
LANGUAGE sql STABLE AS $$
 SELECT COALESCE(CASE c.code
 WHEN 'shopify' THEN (SELECT generation FROM shopify_connections WHERE channel_id=c.id AND shop_id=c.shop_id)
 WHEN 'woocommerce' THEN (SELECT generation FROM woocommerce_connections WHERE channel_id=c.id AND shop_id=c.shop_id)
 WHEN 'lazada' THEN (SELECT generation FROM lazada_connections WHERE channel_id=c.id AND shop_id=c.shop_id)
 WHEN 'tiki' THEN (SELECT generation FROM tiki_connections WHERE channel_id=c.id AND shop_id=c.shop_id) END,0) FROM channels c WHERE c.id=channel
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION onboarding_current_account(channel uuid) RETURNS text LANGUAGE sql STABLE AS $$
 SELECT CASE c.code
 WHEN 'shopify' THEN (SELECT shop_gid FROM shopify_connections WHERE channel_id=c.id AND shop_id=c.shop_id AND uninstalled_at IS NULL)
 WHEN 'woocommerce' THEN (SELECT store_origin FROM woocommerce_connections WHERE channel_id=c.id AND shop_id=c.shop_id AND connection_status='connected')
 WHEN 'lazada' THEN (SELECT seller_id||'|'||country FROM lazada_connections WHERE channel_id=c.id AND shop_id=c.shop_id AND status='connected')
 WHEN 'tiki' THEN (SELECT seller_id FROM tiki_connections WHERE channel_id=c.id AND shop_id=c.shop_id AND status='connected') END FROM channels c WHERE c.id=channel
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION onboarding_variant_write_allowed(channel uuid, variant uuid) RETURNS boolean
LANGUAGE plpgsql STABLE AS $$
DECLARE control onboarding_channel_controls; permission onboarding_write_permissions;
BEGIN
 SELECT * INTO control FROM onboarding_channel_controls WHERE channel_id=channel;
 IF NOT FOUND THEN RETURN true; END IF;
 IF NOT EXISTS(SELECT 1 FROM channels c WHERE c.id=channel AND c.shop_id=control.shop_id
    AND c.environment=control.environment AND c.status='connected')
    OR onboarding_current_generation(channel)<control.connection_generation
    OR onboarding_current_account(channel) IS DISTINCT FROM control.account_key THEN RETURN false; END IF;
 SELECT * INTO permission FROM onboarding_write_permissions WHERE channel_id=channel AND variant_id=variant;
 IF FOUND THEN
    RETURN permission.state='ACTIVE' AND permission.connection_generation<=onboarding_current_generation(channel)
      AND permission.identity_approved_at IS NOT NULL AND permission.activation_approval_id IS NOT NULL;
 END IF;
 RETURN EXISTS(SELECT 1 FROM onboarding_legacy_write_grants g JOIN channel_listings l ON l.id=g.listing_id
    WHERE g.channel_id=channel AND g.variant_id=variant AND l.channel_id=channel AND l.variant_id=variant
    AND COALESCE(l.external_product_id,'')=g.external_product_id
    AND COALESCE(l.external_variant_id,'')=g.external_variant_id AND l.external_sku=g.external_sku
    AND l.listed AND l.allocation_state IN ('participating','leaving'));
END $$;
-- +goose StatementEnd
-- Activating is a separate, current-generation approval. Afterwards an adopted
-- account survives credential refresh, while replacement seller remains fenced.
-- +goose StatementBegin
CREATE FUNCTION onboarding_guard_permission_activation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.state='ACTIVE' AND (TG_OP='INSERT' OR OLD.state<>'ACTIVE' OR NEW.activation_approval_id IS DISTINCT FROM OLD.activation_approval_id) THEN
   IF NEW.connection_generation<>onboarding_current_generation(NEW.channel_id)
    OR NOT EXISTS(SELECT 1 FROM onboarding_channel_controls c WHERE c.channel_id=NEW.channel_id
       AND c.connection_generation=NEW.connection_generation AND c.account_key=onboarding_current_account(NEW.channel_id)) THEN
      RAISE EXCEPTION 'ONBOARDING_ACTIVATION_STALE' USING ERRCODE='P0001';
   END IF;
 END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER onboarding_guard_activation BEFORE INSERT OR UPDATE ON onboarding_write_permissions FOR EACH ROW EXECUTE FUNCTION onboarding_guard_permission_activation();
-- +goose StatementBegin
CREATE FUNCTION onboarding_approval_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'Onboarding approval history is immutable'; END $$;
-- +goose StatementEnd
CREATE TRIGGER onboarding_approval_immutable BEFORE UPDATE OR DELETE ON onboarding_write_approvals FOR EACH ROW EXECUTE FUNCTION onboarding_approval_immutable();
-- +goose StatementBegin
CREATE FUNCTION onboarding_product_write_allowed(channel uuid, product uuid) RETURNS boolean
LANGUAGE sql STABLE AS $$
 SELECT CASE WHEN NOT EXISTS(SELECT 1 FROM onboarding_channel_controls WHERE channel_id=channel) THEN true
 ELSE EXISTS(SELECT 1 FROM product_variants WHERE product_id=product)
   AND NOT EXISTS(SELECT 1 FROM product_variants v WHERE v.product_id=product
                  AND NOT onboarding_variant_write_allowed(channel,v.id)) END
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION onboarding_guard_enqueue() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE row_data jsonb:=to_jsonb(NEW); channel uuid; variant uuid; product uuid; allowed boolean:=true;
BEGIN
 IF COALESCE(row_data->>'state',row_data->>'status','') NOT IN ('queued','pending','retrying','sync_pending','sending','prepared') THEN RETURN NEW; END IF;
 -- Claim/heartbeat bookkeeping must remain possible for pre-existing jobs so
 -- workers can park them at the final gate. Payload, target, state and retry
 -- scheduling changes are still authorization-bearing enqueue operations.
 IF TG_OP='UPDATE' AND
   (to_jsonb(OLD)-ARRAY['lease_until','lease_owner','updated_at','attempts','heartbeat_at']) =
   (row_data-ARRAY['lease_until','lease_owner','updated_at','attempts','heartbeat_at']) THEN RETURN NEW; END IF;
 channel:=NULLIF(row_data->>'channel_id','')::uuid;
 variant:=NULLIF(row_data->>'variant_id','')::uuid;
 product:=NULLIF(row_data->>'product_id','')::uuid;
 IF TG_TABLE_NAME='sync_events' THEN
    IF row_data->>'operation' NOT IN ('resync','listed','delisted') THEN RETURN NEW; END IF;
 ELSIF TG_TABLE_NAME='sync_jobs' THEN
    SELECT variant_id INTO variant FROM sync_events WHERE event_id=(row_data->>'event_id')::uuid;
 ELSIF TG_TABLE_NAME='channel_publication_workflow_channels' THEN
    SELECT product_id INTO product FROM channel_publication_workflows WHERE id=(row_data->>'workflow_id')::uuid;
 ELSIF TG_TABLE_NAME IN ('tiki_inventory_write_intents','allocation_execution_steps') THEN
    SELECT channel_id,variant_id INTO channel,variant FROM channel_listings WHERE id=(row_data->>'listing_id')::uuid;
 END IF;
 IF variant IS NOT NULL THEN allowed:=onboarding_variant_write_allowed(channel,variant);
 ELSIF product IS NOT NULL THEN allowed:=onboarding_product_write_allowed(channel,product); END IF;
 IF NOT allowed THEN RAISE EXCEPTION 'ONBOARDING_WRITE_BLOCKED' USING ERRCODE='P0001'; END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER onboarding_guard_sync_events BEFORE INSERT OR UPDATE ON sync_events FOR EACH ROW EXECUTE FUNCTION onboarding_guard_enqueue();
CREATE TRIGGER onboarding_guard_sync_jobs BEFORE INSERT OR UPDATE ON sync_jobs FOR EACH ROW EXECUTE FUNCTION onboarding_guard_enqueue();
CREATE TRIGGER onboarding_guard_price_jobs BEFORE INSERT OR UPDATE ON channel_price_sync_jobs FOR EACH ROW EXECUTE FUNCTION onboarding_guard_enqueue();
CREATE TRIGGER onboarding_guard_publication BEFORE INSERT OR UPDATE ON channel_publication_requests FOR EACH ROW EXECUTE FUNCTION onboarding_guard_enqueue();
CREATE TRIGGER onboarding_guard_shopify_jobs BEFORE INSERT OR UPDATE ON shopify_product_sync_jobs FOR EACH ROW EXECUTE FUNCTION onboarding_guard_enqueue();
CREATE TRIGGER onboarding_guard_woo_jobs BEFORE INSERT OR UPDATE ON woocommerce_product_sync_jobs FOR EACH ROW EXECUTE FUNCTION onboarding_guard_enqueue();
CREATE TRIGGER onboarding_guard_lazada_jobs BEFORE INSERT OR UPDATE ON lazada_product_publish_jobs FOR EACH ROW EXECUTE FUNCTION onboarding_guard_enqueue();
CREATE TRIGGER onboarding_guard_tiki_jobs BEFORE INSERT OR UPDATE ON tiki_publication_deliveries FOR EACH ROW EXECUTE FUNCTION onboarding_guard_enqueue();
CREATE TRIGGER onboarding_guard_lazada_variants BEFORE INSERT OR UPDATE ON lazada_variant_sync_requests FOR EACH ROW EXECUTE FUNCTION onboarding_guard_enqueue();
CREATE TRIGGER onboarding_guard_workflows BEFORE INSERT OR UPDATE ON channel_publication_workflow_channels FOR EACH ROW EXECUTE FUNCTION onboarding_guard_enqueue();
CREATE TRIGGER onboarding_guard_tiki_inventory BEFORE INSERT OR UPDATE ON tiki_inventory_write_intents FOR EACH ROW EXECUTE FUNCTION onboarding_guard_enqueue();
CREATE TRIGGER onboarding_guard_allocation_steps BEFORE INSERT OR UPDATE ON allocation_execution_steps FOR EACH ROW EXECUTE FUNCTION onboarding_guard_enqueue();

-- +goose StatementBegin
CREATE FUNCTION onboarding_guard_plan_activation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.status='applying' AND EXISTS(SELECT 1 FROM allocation_plan_items i JOIN channel_listings l ON l.id=i.listing_id
   WHERE i.plan_id=NEW.id AND NOT onboarding_variant_write_allowed(l.channel_id,l.variant_id)) THEN
   RAISE EXCEPTION 'ONBOARDING_WRITE_BLOCKED' USING ERRCODE='P0001';
 END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER onboarding_guard_plan BEFORE INSERT OR UPDATE ON allocation_plans FOR EACH ROW EXECUTE FUNCTION onboarding_guard_plan_activation();

-- +goose StatementBegin
CREATE FUNCTION onboarding_guard_membership() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='UPDATE' AND NEW.listed IS NOT DISTINCT FROM OLD.listed AND NEW.allocation_state IS NOT DISTINCT FROM OLD.allocation_state
    AND NEW.target_quantity IS NOT DISTINCT FROM OLD.target_quantity AND NEW.target_version IS NOT DISTINCT FROM OLD.target_version
    AND NEW.channel_id=OLD.channel_id AND NEW.variant_id=OLD.variant_id
    AND NEW.external_product_id IS NOT DISTINCT FROM OLD.external_product_id AND NEW.external_variant_id IS NOT DISTINCT FROM OLD.external_variant_id
    AND NEW.external_sku IS NOT DISTINCT FROM OLD.external_sku
    AND NEW.target_allocation_revision IS NOT DISTINCT FROM OLD.target_allocation_revision THEN RETURN NEW; END IF;
 IF (NEW.listed OR NEW.allocation_state IN ('joining','participating','leaving') OR NEW.target_quantity IS NOT NULL)
    AND NOT onboarding_variant_write_allowed(NEW.channel_id,NEW.variant_id) THEN
    RAISE EXCEPTION 'ONBOARDING_WRITE_BLOCKED' USING ERRCODE='P0001';
 END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER onboarding_guard_listing BEFORE INSERT OR UPDATE ON channel_listings FOR EACH ROW EXECUTE FUNCTION onboarding_guard_membership();

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM onboarding_channel_controls) THEN RAISE EXCEPTION 'Onboarding permissions exist; use forward migration'; END IF;
END $$;
-- +goose StatementEnd
DROP TRIGGER onboarding_guard_listing ON channel_listings;
DROP TRIGGER onboarding_guard_activation ON onboarding_write_permissions;
DROP TRIGGER onboarding_approval_immutable ON onboarding_write_approvals;
DROP TRIGGER onboarding_guard_plan ON allocation_plans;
DROP TRIGGER onboarding_guard_allocation_steps ON allocation_execution_steps;
DROP TRIGGER onboarding_guard_tiki_inventory ON tiki_inventory_write_intents;
DROP TRIGGER onboarding_guard_workflows ON channel_publication_workflow_channels;
DROP TRIGGER onboarding_guard_lazada_variants ON lazada_variant_sync_requests;
DROP TRIGGER onboarding_guard_sync_events ON sync_events;
DROP TRIGGER onboarding_guard_sync_jobs ON sync_jobs;
DROP TRIGGER onboarding_guard_price_jobs ON channel_price_sync_jobs;
DROP TRIGGER onboarding_guard_publication ON channel_publication_requests;
DROP TRIGGER onboarding_guard_shopify_jobs ON shopify_product_sync_jobs;
DROP TRIGGER onboarding_guard_woo_jobs ON woocommerce_product_sync_jobs;
DROP TRIGGER onboarding_guard_lazada_jobs ON lazada_product_publish_jobs;
DROP TRIGGER onboarding_guard_tiki_jobs ON tiki_publication_deliveries;
DROP FUNCTION onboarding_guard_membership(),onboarding_guard_enqueue(),onboarding_guard_plan_activation(),onboarding_guard_permission_activation(),onboarding_approval_immutable();
DROP FUNCTION onboarding_product_write_allowed(uuid,uuid),onboarding_variant_write_allowed(uuid,uuid),onboarding_current_generation(uuid),onboarding_current_account(uuid);
DROP TABLE onboarding_write_permissions,onboarding_write_approvals,onboarding_legacy_write_grants,onboarding_channel_controls;
ALTER TABLE lazada_variant_sync_requests DROP CONSTRAINT lazada_variant_sync_requests_state_check;
ALTER TABLE lazada_variant_sync_requests ADD CONSTRAINT lazada_variant_sync_requests_state_check CHECK(state IN ('pending','queued'));
