-- +goose Up
-- Identity approval is independent of write authority. This function never
-- activates a listing and cannot substitute for onboarding_variant_write_allowed.
-- +goose StatementBegin
CREATE FUNCTION listing_identity_verified(listing uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT COALESCE((SELECT CASE WHEN l.external_sku=v.sku AND NOT EXISTS(SELECT 1 FROM onboarding_catalog_identities previous WHERE previous.listing_id=l.id) THEN true ELSE EXISTS(
  SELECT 1 FROM onboarding_catalog_identities i
  JOIN onboarding_variant_snapshots snap ON snap.id=i.snapshot_id
  JOIN onboarding_catalog_previews cp ON cp.id=i.preview_id
  JOIN onboarding_catalog_choices choice ON choice.preview_id=cp.id
  JOIN onboarding_review_decisions d ON d.id=choice.decision_id
  JOIN onboarding_sessions sess ON sess.id=cp.session_id
  WHERE i.listing_id=l.id AND i.channel_id=l.channel_id AND i.variant_id=l.variant_id
   AND i.external_product_id=l.external_product_id AND i.external_variant_id=l.external_variant_id AND i.external_sku=l.external_sku
   AND i.connection_generation=onboarding_current_generation(c.id)
   AND sess.shop_id=c.shop_id AND cp.committed_at IS NOT NULL AND d.status='APPROVED'
   AND d.session_id=cp.session_id AND choice.result->>'variant_id'=l.variant_id::text
   AND EXISTS(SELECT 1 FROM jsonb_array_elements(choice.result->'links') link
    WHERE link->>'snapshot_id'=i.snapshot_id::text AND link->>'channel_id'=i.channel_id::text
     AND link->>'external_product_id'=i.external_product_id AND link->>'external_variant_id'=i.external_variant_id
     AND link->>'external_sku'=i.external_sku AND link->>'fingerprint'=i.fingerprint
     AND link->>'account_identity'=i.account_identity AND link->>'generation'=i.connection_generation::text)

   AND (choice.result->'create'->'variants'->0->>'sku'=v.sku OR choice.result->'existing_core'->>'sku'=v.sku)
   AND snap.external_product_id=i.external_product_id AND snap.external_variant_id=i.external_variant_id AND snap.original_sku=i.external_sku
   AND snap.fingerprint=i.fingerprint AND l.external_verified_at IS NOT NULL
   AND snap.listing_status IN ('active','ACTIVE','publish','enabled')
   AND CASE c.code
    WHEN 'shopify' THEN EXISTS(SELECT 1 FROM shopify_connections native WHERE native.channel_id=c.id AND native.shop_id=c.shop_id AND native.uninstalled_at IS NULL
      AND i.account_identity=native.shop_gid||'|'||native.shop_domain
      AND l.external_inventory_item_id=snap.normalized->'raw_allowed'->'source_metadata'->>'inventory_item_gid'
      AND l.external_location_id=snap.normalized->'raw_allowed'->'source_metadata'->>'selected_location_gid'
      AND l.inventory_tracking_enabled AND snap.normalized->'raw_allowed'->'source_metadata'->>'inventory_tracked'='true')
    WHEN 'woocommerce' THEN EXISTS(SELECT 1 FROM woocommerce_connections native WHERE native.channel_id=c.id AND native.shop_id=c.shop_id AND native.connection_status='connected'
      AND i.account_identity=native.store_origin||'|'||native.site_url
      AND snap.normalized->'raw_allowed'->'source_metadata'->>'stock_mode'='managed'
      AND snap.normalized->'raw_allowed'->'source_metadata'->>'backorders'='no' AND l.woocommerce_stock_managed)
    WHEN 'lazada' THEN EXISTS(SELECT 1 FROM lazada_connections native WHERE native.channel_id=c.id AND native.shop_id=c.shop_id AND native.status='connected'
      AND i.account_identity=native.seller_id||'|'||native.country
      AND snap.normalized->'raw_allowed'->'source_metadata'->>'fbl'='false'
      AND snap.normalized->'raw_allowed'->'source_metadata'->>'warehouse_mode'='dropshipping')
    WHEN 'tiki' THEN EXISTS(SELECT 1 FROM tiki_connections native JOIN tiki_listing_metadata m ON m.channel_id=native.channel_id AND m.listing_id=l.id
      WHERE native.channel_id=c.id AND native.shop_id=c.shop_id AND native.status='connected'
      AND i.account_identity=native.seller_id||'|'||native.sid||'|'||native.credential_fingerprint
      AND m.remote_product_id=l.external_product_id AND l.external_variant_id=m.remote_product_id AND m.seller_sku=l.external_sku
      AND m.tiki_sku=snap.normalized->'raw_allowed'->'source_metadata'->>'tiki_sku'
      AND snap.normalized->'raw_allowed'->'source_metadata'->>'identity_kind'='product'
      AND m.inventory_type=snap.normalized->'raw_allowed'->'source_metadata'->>'inventory_type')
    ELSE false END
 ) END FROM channel_listings l JOIN channels c ON c.id=l.channel_id JOIN product_variants v ON v.id=l.variant_id
 WHERE l.id=listing AND c.status='connected'),false)
$$;
-- +goose StatementEnd

-- Enqueue, lease and last-attempt guards share the identity fence. The original
-- authority implementation remains intact; this is an additional requirement,
-- never a grant or a replacement for activation/legacy roster checks.
-- +goose StatementBegin
CREATE FUNCTION onboarding_variant_write_authority(channel uuid, variant uuid) RETURNS boolean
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
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION onboarding_variant_write_allowed(channel uuid,variant uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT onboarding_variant_write_authority(channel,variant) AND NOT EXISTS(
  SELECT 1 FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id
  WHERE l.channel_id=channel AND l.variant_id=variant
   AND (l.external_sku<>v.sku OR EXISTS(SELECT 1 FROM onboarding_catalog_identities i WHERE i.listing_id=l.id))
   AND NOT listing_identity_verified(l.id))
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION onboarding_variant_write_allowed(channel uuid, variant uuid) RETURNS boolean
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
DROP FUNCTION onboarding_variant_write_authority(uuid,uuid);
DROP FUNCTION listing_identity_verified(uuid);
