-- +goose Up
-- Inbound legacy orders can continue while outbound publication is syncing.
-- Never use this predicate for enqueue, activation, inventory or price writes.
-- Reviewed identities (including later-equal SKUs) retain the connected-only fence.
-- +goose StatementBegin
CREATE FUNCTION listing_inbound_identity_verified(listing uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT COALESCE((SELECT listing_identity_verified(l.id) OR (
  c.status='syncing' AND l.external_sku=v.sku
  AND NOT EXISTS(SELECT 1 FROM onboarding_catalog_identities i WHERE i.listing_id=l.id)
  AND CASE c.code
   WHEN 'shopify' THEN EXISTS(SELECT 1 FROM shopify_connections n WHERE n.channel_id=c.id AND n.shop_id=c.shop_id AND n.uninstalled_at IS NULL AND COALESCE(n.shop_gid,'')<>'')
   WHEN 'woocommerce' THEN EXISTS(SELECT 1 FROM woocommerce_connections n WHERE n.channel_id=c.id AND n.shop_id=c.shop_id AND n.connection_status='connected' AND n.store_origin<>'' AND n.site_url<>'')
   WHEN 'lazada' THEN EXISTS(SELECT 1 FROM lazada_connections n WHERE n.channel_id=c.id AND n.shop_id=c.shop_id AND n.status='connected' AND n.seller_id<>'' AND n.country<>'')
   WHEN 'tiki' THEN EXISTS(SELECT 1 FROM tiki_connections n WHERE n.channel_id=c.id AND n.shop_id=c.shop_id AND n.status='connected' AND n.seller_id<>'')
   ELSE false END
 ) FROM channel_listings l JOIN channels c ON c.id=l.channel_id JOIN product_variants v ON v.id=l.variant_id WHERE l.id=listing),false)
$$;
-- +goose StatementEnd
-- +goose Down
DROP FUNCTION listing_inbound_identity_verified(uuid);
