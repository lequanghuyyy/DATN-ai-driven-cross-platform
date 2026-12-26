package orders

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
 ) `
