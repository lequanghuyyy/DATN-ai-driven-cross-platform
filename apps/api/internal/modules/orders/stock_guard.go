package orders

// A webhook and a poll may disagree on financial detail at the same revision.
// Keep that dispute quarantined. It is not an outstanding stock movement if
// polling already cancelled the exact same lines in Core. Alias e is the
// inbound webhook. Only non-inventory presentation fields may differ per line.
const SettledShopifyCancellation = `e.status='quarantined' AND e.reason_code='AMBIGUOUS_REVISION'
 AND e.event_type='cancelled' AND e.payload->>'source'='webhook'
 AND e.internal_order_id IS NULL AND EXISTS (
 SELECT 1 FROM shopify_order_poll_receipts p
 JOIN orders o ON o.id=p.core_order_id AND o.channel_id=p.channel_id
   AND o.external_id=p.external_order_id AND o.status='cancelled'
 JOIN inbound_order_events c ON c.internal_order_id=o.id AND c.channel_id=p.channel_id
   AND c.external_order_id=p.external_order_id AND c.status='processed' AND c.event_type='cancelled'
 WHERE p.channel_id=e.channel_id AND p.external_order_id=e.external_order_id AND p.ingestion_status='imported'
   AND p.cancelled_at=e.event_timestamp AND c.event_timestamp=e.event_timestamp
   AND c.shop_id=e.shop_id AND c.currency=e.currency AND c.payload->>'source'='polling'
   AND c.payload->>'external_updated_at'=e.payload->>'external_updated_at'
   AND c.payload->>'payment_status'=e.payload->>'payment_status'
   AND jsonb_typeof(e.payload->'lines')='array' AND e.payload->'lines'<>'[]'::jsonb
   AND jsonb_typeof(c.payload->'lines')='array'
   AND NOT EXISTS (
     SELECT 1 FROM jsonb_array_elements(CASE WHEN jsonb_typeof(e.payload->'lines')='array'
       THEN e.payload->'lines' END) WITH ORDINALITY a(line,n)
     FULL JOIN jsonb_array_elements(CASE WHEN jsonb_typeof(c.payload->'lines')='array'
       THEN c.payload->'lines' END) WITH ORDINALITY b(line,n) USING(n)
     WHERE NOT (jsonb_strip_nulls(a.line) ?& ARRAY['external_line_id','external_variant_id','external_product_id','sku','quantity'])
       OR (a.line - ARRAY['product_name','original_unit_price','final_line_total','discount_total'])
       IS DISTINCT FROM (b.line - ARRAY['product_name','original_unit_price','final_line_total','discount_total'])
   )
 )`

// ExcludeSettledStockFailure is shared by listing, withdrawal and connector
// guards. The caller aliases the candidate inbound_order_events row as e.
// A cancelled Shopify order can have several create observations. Preserve
// the failed receipt for audit, without counting it as a second open sale.
// Both the later accepted sale and its cancellation must prove the exact
// same lines, account and Core order. Missing evidence keeps the block.
const ExcludeSettledStockFailure = ` AND NOT EXISTS (
 SELECT 1 FROM inbound_order_events sale
 JOIN orders o ON o.id=sale.internal_order_id AND o.channel_id=sale.channel_id
    AND o.external_id=sale.external_order_id AND o.status='cancelled'
 JOIN inbound_order_events cancel ON cancel.internal_order_id=o.id
    AND cancel.channel_id=sale.channel_id AND cancel.shop_id=sale.shop_id
    AND cancel.external_order_id=sale.external_order_id
 WHERE e.status='quarantined' AND e.reason_code='insufficient_stock'
    AND e.event_type='created' AND e.internal_order_id IS NULL
    AND e.payload->>'source'='polling' AND e.external_event_id ~ '^shopify_poll_[a-f0-9]{48}$'
    AND jsonb_typeof(e.payload->'lines')='array' AND e.payload->'lines'<>'[]'::jsonb
    AND sale.channel_id=e.channel_id AND sale.shop_id=e.shop_id
    AND sale.external_order_id=e.external_order_id AND sale.currency=e.currency
    AND sale.status='processed' AND sale.event_type='created'
    AND sale.event_timestamp>=e.event_timestamp AND sale.payload->'lines'=e.payload->'lines'
    AND cancel.status='processed' AND cancel.event_type='cancelled' AND cancel.currency=e.currency
    AND cancel.event_timestamp>=sale.event_timestamp AND cancel.payload->'lines'=e.payload->'lines'
 ) AND (` + SettledShopifyCancellation + `) IS NOT TRUE `
