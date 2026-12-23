-- +goose Up
-- A draft job is permission to attempt CREATE only. Never an inventory, price,
-- update or publish grant. No backfill for previous jobs or existing listings.
ALTER TABLE shopify_product_sync_jobs ADD COLUMN first_draft boolean NOT NULL DEFAULT false;
CREATE TABLE onboarding_native_draft_jobs (
 job_id uuid PRIMARY KEY, channel_id uuid NOT NULL REFERENCES channels(id),
 product_id uuid NOT NULL REFERENCES products(id), product_version bigint NOT NULL,
 generation bigint NOT NULL, account_key text NOT NULL, created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 verified_at timestamptz
);
CREATE TABLE onboarding_native_listings (
 listing_id uuid PRIMARY KEY REFERENCES channel_listings(id) ON DELETE CASCADE,
 job_id uuid NOT NULL REFERENCES onboarding_native_draft_jobs(job_id),
 variant_id uuid NOT NULL REFERENCES product_variants(id),
 external_sku text NOT NULL, external_product_id text NOT NULL, external_variant_id text NOT NULL
);
-- +goose StatementBegin
CREATE FUNCTION onboarding_first_draft(ch uuid, prod uuid, own_job uuid DEFAULT NULL)
RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS (
   SELECT FROM channels c JOIN onboarding_channel_controls ctl ON ctl.channel_id=c.id
   WHERE c.id=ch AND c.status='connected' AND c.code IN ('shopify','woocommerce','tiki','lazada')
     AND c.shop_id=ctl.shop_id AND c.environment=ctl.environment
     AND onboarding_current_account(ch)=ctl.account_key AND onboarding_current_generation(ch)>=ctl.connection_generation
 ) AND EXISTS(SELECT FROM product_variants WHERE product_id=prod)
 AND NOT EXISTS (
   SELECT FROM product_variants v WHERE v.product_id=prod AND (
     NOT v.is_active OR NULLIF(trim(v.sku),'') IS NULL
     OR EXISTS(SELECT FROM channel_listings l WHERE l.channel_id=ch AND
        (l.variant_id=v.id OR upper(trim(l.external_sku))=upper(trim(v.sku))))
     OR EXISTS(SELECT FROM onboarding_write_permissions WHERE channel_id=ch AND variant_id=v.id)
     OR EXISTS(SELECT FROM onboarding_legacy_write_grants WHERE channel_id=ch AND variant_id=v.id)
     OR EXISTS(SELECT FROM onboarding_cutover_write_fences WHERE channel_id=ch AND variant_id=v.id)
     OR EXISTS(SELECT FROM onboarding_channel_controls ctl JOIN onboarding_scopes s ON s.id=ctl.scope_id
       JOIN onboarding_variant_snapshots sn ON sn.run_id=s.current_source_run_id
       WHERE ctl.channel_id=ch AND upper(trim(sn.original_sku))=upper(trim(v.sku)))
   )
 )
 AND NOT EXISTS(SELECT FROM channel_product_publications WHERE channel_id=ch AND product_id=prod
                AND (remote_product_id IS NOT NULL OR remote_listing_id IS NOT NULL))
 AND NOT EXISTS(SELECT FROM woocommerce_product_publications WHERE channel_id=ch AND product_id=prod AND remote_product_id IS NOT NULL)
 AND NOT EXISTS(SELECT FROM lazada_product_publications p WHERE p.channel_id=ch AND p.product_id=prod
                AND NULLIF(p.remote_item_id,'') IS NOT NULL AND NOT EXISTS(
                  SELECT FROM lazada_product_publish_jobs j WHERE j.id=own_job AND j.id=p.latest_job_id
                  AND j.operation='create' AND j.remote_item_id=p.remote_item_id AND j.submitted_at IS NOT NULL))
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION onboarding_draft_job_valid(ch uuid,prod uuid,job uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT FROM onboarding_native_draft_jobs d JOIN products p ON p.id=d.product_id
 WHERE d.channel_id=ch AND d.product_id=prod AND d.job_id=job AND d.verified_at IS NULL
   AND p.shopify_sync_version=d.product_version AND d.account_key=onboarding_current_account(ch)
   AND d.generation=onboarding_current_generation(ch))
 AND onboarding_first_draft(ch,prod,job)
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION onboarding_variant_write_authority(channel uuid, variant uuid) RETURNS boolean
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
 IF EXISTS(SELECT FROM onboarding_native_listings n JOIN onboarding_native_draft_jobs j ON j.job_id=n.job_id
    JOIN channel_listings l ON l.id=n.listing_id JOIN product_variants v ON v.id=l.variant_id
    WHERE j.channel_id=channel AND j.product_id=v.product_id AND j.verified_at IS NOT NULL
      AND j.account_key=onboarding_current_account(channel) AND j.generation=onboarding_current_generation(channel)
      AND n.variant_id=variant AND l.channel_id=channel AND l.variant_id=variant
      AND n.external_sku=v.sku AND l.external_sku=v.sku AND l.external_verified_at IS NOT NULL
      AND n.external_product_id=l.external_product_id AND n.external_variant_id=l.external_variant_id)
 THEN RETURN true; END IF;
 RETURN EXISTS(SELECT 1 FROM onboarding_legacy_write_grants g JOIN channel_listings l ON l.id=g.listing_id
    WHERE g.channel_id=channel AND g.variant_id=variant AND l.channel_id=channel AND l.variant_id=variant
    AND COALESCE(l.external_product_id,'')=g.external_product_id
    AND COALESCE(l.external_variant_id,'')=g.external_variant_id AND l.external_sku=g.external_sku
    AND ((l.listed AND l.allocation_state IN ('participating','leaving')) OR managed_publication_cycle(l.id)));
END $$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION onboarding_guard_enqueue() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE row_data jsonb:=to_jsonb(NEW); channel uuid; variant uuid; product uuid; allowed boolean:=true; job uuid;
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
 -- Only explicit draft paths may enter the worker without previous authority.
 IF NOT allowed AND product IS NOT NULL AND variant IS NULL AND (
    (TG_TABLE_NAME='channel_publication_requests' AND row_data->>'operation' IN ('draft','retry'))
    OR (TG_TABLE_NAME='channel_publication_workflow_channels' AND row_data->>'state'='queued')
    OR (TG_TABLE_NAME='shopify_product_sync_jobs' AND row_data->>'first_draft'='true')
    OR (TG_TABLE_NAME='woocommerce_product_sync_jobs' AND row_data->>'operation'='draft')
    OR (TG_TABLE_NAME='tiki_publication_deliveries' AND row_data->'payload'->>'operation'='draft')
    OR (TG_TABLE_NAME='lazada_product_publish_jobs' AND row_data->>'operation'='create')
 ) AND onboarding_first_draft(channel, product) THEN
    IF TG_TABLE_NAME IN ('channel_publication_requests','channel_publication_workflow_channels') THEN RETURN NEW; END IF;
    job:=COALESCE(row_data->>'id',row_data->>'request_id')::uuid;
    IF TG_OP='INSERT' OR (TG_TABLE_NAME='shopify_product_sync_jobs' AND row_data->>'state'='pending') THEN
      INSERT INTO onboarding_native_draft_jobs(job_id,channel_id,product_id,product_version,generation,account_key)
      SELECT job,channel,product,p.shopify_sync_version,onboarding_current_generation(channel),onboarding_current_account(channel)
      FROM products p WHERE p.id=product AND p.shopify_sync_version=
         COALESCE(row_data->>'product_version', row_data->'payload'->>'product_version')::bigint
      ON CONFLICT DO NOTHING;
    END IF;
    allowed:=onboarding_draft_job_valid(channel,product,job);
 END IF;
 IF NOT allowed THEN RAISE EXCEPTION 'ONBOARDING_WRITE_BLOCKED' USING ERRCODE='P0001'; END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM onboarding_native_listings) THEN RAISE EXCEPTION 'Verified native listings exist; use forward migration'; END IF;
END $$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION onboarding_guard_enqueue() RETURNS trigger LANGUAGE plpgsql AS $$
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
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION onboarding_variant_write_authority(channel uuid, variant uuid) RETURNS boolean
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
    AND ((l.listed AND l.allocation_state IN ('participating','leaving')) OR managed_publication_cycle(l.id)));
END $$;
-- +goose StatementEnd
DROP FUNCTION onboarding_draft_job_valid(uuid,uuid,uuid),onboarding_first_draft(uuid,uuid,uuid);
DROP TABLE onboarding_native_listings,onboarding_native_draft_jobs;
ALTER TABLE shopify_product_sync_jobs DROP COLUMN first_draft;
