-- PostgreSQL 17, psql -X -qAt -v ON_ERROR_STOP=1. Compare the complete output
-- before and after PA3. Hash external references instead of printing them.
-- No writes, temporary objects, remote calls or locks on individual rows.
BEGIN TRANSACTION ISOLATION LEVEL REPEATABLE READ READ ONLY;
SET LOCAL statement_timeout = '12s';
SET LOCAL TIME ZONE 'UTC';
SET LOCAL search_path = pg_catalog, public;

WITH product AS (
    SELECT p.* FROM products p
    WHERE p.master_sku = 'HM-634426'
       OR p.id = '09071cc8-b56f-58d6-8b8d-5ec411df79c3'
), variants AS (
    SELECT v.* FROM product_variants v
    WHERE v.product_id IN (SELECT id FROM product)
       OR v.sku IN ('HM-634426-WHITE', 'HM-634426-DARK-GREEN')
), listings AS (
    SELECT v.sku, c.code, c.environment, c.status, l.listed, l.allocation_state,
           l.target_quantity, l.pushed_quantity, l.reported_quantity,
           l.target_version, l.pushed_version, l.target_allocation_revision,
           l.pushed_allocation_revision, l.external_verified_at IS NOT NULL AS verified,
           encode(sha256(convert_to(jsonb_build_array(
               v.id, c.shop_id, c.id, l.id, l.external_sku, l.external_product_id,
               l.external_variant_id, l.external_inventory_item_id, l.external_location_id,
               l.external_offer_id, l.external_listing_id, l.external_marketplace_id,
               l.merchant_location_key, l.inventory_tracking_enabled, l.woocommerce_stock_managed
           )::text, 'UTF8')), 'hex') AS binding
    FROM variants v JOIN channel_listings l ON l.variant_id = v.id
    JOIN channels c ON c.id = l.channel_id
), publications AS (
    SELECT 'channel' AS kind, channel_id, product_id, to_jsonb(p) - 'updated_at' AS body
    FROM channel_product_publications p WHERE product_id IN (SELECT id FROM product)
    UNION ALL
    SELECT 'lazada', channel_id, product_id, to_jsonb(p) - 'updated_at' - 'qc_checked_at' - 'verified_at'
    FROM lazada_product_publications p WHERE product_id IN (SELECT id FROM product)
    UNION ALL
    SELECT 'woocommerce', channel_id, product_id, to_jsonb(p) - 'updated_at'
    FROM woocommerce_product_publications p WHERE product_id IN (SELECT id FROM product)
), checks AS (
    SELECT '01-catalog' AS section, 'Samantha' AS item,
        jsonb_build_object(
            'database', current_database(),
            'products', (SELECT count(*) FROM product),
            'variants', (SELECT count(*) FROM variants),
            'images', (SELECT count(*) FROM product_media WHERE product_id IN (SELECT id FROM product)),
            'published', (SELECT count(*) FROM verified_stock_publications WHERE variant_id IN (SELECT id FROM variants)),
            'participating', (SELECT count(*) FROM listings WHERE listed AND allocation_state = 'participating' AND environment <> 'simulated'),
            'catalog_sha256', encode(sha256(convert_to(jsonb_build_array(
                (SELECT jsonb_agg(to_jsonb(p) ORDER BY id) FROM product p),
                (SELECT jsonb_agg(to_jsonb(v) ORDER BY id) FROM variants v),
                (SELECT jsonb_agg(jsonb_build_array(m.id, m.variant_id, m.color_code, m.position,
                            m.is_primary, m.mime_type, m.byte_size, m.sha256, sha256(m.image_data)) ORDER BY m.id)
                 FROM product_media m WHERE product_id IN (SELECT id FROM product)),
                (SELECT jsonb_agg(to_jsonb(w) ORDER BY variant_id)
                 FROM verified_stock_publications w WHERE variant_id IN (SELECT id FROM variants)),
                (SELECT jsonb_agg(to_jsonb(pub) ORDER BY kind, channel_id, product_id) FROM publications pub)
            )::text, 'UTF8')), 'hex')
        ) AS result
    UNION ALL
    SELECT '02-stock', v.sku, jsonb_build_object(
        'variant', v.id, 'active', v.is_active, 'price', v.price_minor,
        'stock', to_jsonb(b) - 'updated_at', 'online', s.available_online,
        'allocation', to_jsonb(a) - 'updated_at', 'pos', to_jsonb(pa) - 'updated_at',
        'reservations', (SELECT count(*) FROM reservations WHERE variant_id = v.id),
        'orders', (SELECT count(*) FROM order_items WHERE variant_id = v.id),
        'plans', (SELECT count(*) FROM allocation_plans WHERE variant_id = v.id),
        'events', (SELECT count(*) FROM sync_events WHERE variant_id = v.id),
        'activity_sha256', encode(sha256(convert_to(jsonb_build_array(
            (SELECT jsonb_agg(jsonb_build_array(id, status, quantity) ORDER BY id)
             FROM reservations WHERE variant_id = v.id),
            (SELECT jsonb_agg(jsonb_build_array(id, status) ORDER BY id)
             FROM allocation_plans WHERE variant_id = v.id),
            (SELECT jsonb_agg(jsonb_build_array(id, state, attempts) ORDER BY id)
             FROM sync_events WHERE variant_id = v.id)
        )::text, 'UTF8')), 'hex')
    )
    FROM variants v
    LEFT JOIN inventory_balances b ON b.variant_id = v.id
    LEFT JOIN variant_allocation_state a ON a.variant_id = v.id
    LEFT JOIN variant_pos_allocations pa ON pa.variant_id = v.id
    LEFT JOIN variant_publication_stock s ON s.variant_id = v.id
    UNION ALL
    SELECT '03-channel', sku || '/' || code, to_jsonb(l) - 'sku' - 'code'
    FROM listings l
)
SELECT section, item, result FROM checks ORDER BY section, item, result::text;
ROLLBACK;
