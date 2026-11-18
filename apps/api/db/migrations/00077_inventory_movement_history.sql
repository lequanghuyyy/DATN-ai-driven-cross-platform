-- +goose Up
-- The outbox contains every stock movement written by the current inventory writers. Preserve
-- adjustment audit rows created before those writers recorded outbox events, using only the
-- before/after values and timestamps already stored on the adjustment itself. These are marked
-- delivered so a historical audit row can never be sent to a sales channel as a new stock edit.
INSERT INTO sync_events (
    variant_id, sku, operation, source, before, after, version,
    occurred_at, state, delivered_at
)
SELECT a.variant_id, v.sku, 'adjusted', 'adjust',
       jsonb_build_object(
           'on_hand', a.on_hand_before,
           'reserved', a.reserved,
           'safety_buffer', a.safety_buffer,
           'available_to_sell', a.on_hand_before-a.reserved-a.safety_buffer
       ),
       jsonb_build_object(
           'on_hand', a.on_hand_after,
           'reserved', a.reserved,
           'safety_buffer', a.safety_buffer,
           'available_to_sell', a.available_to_sell
       ),
       0, a.created_at, 'delivered', a.created_at
FROM inventory_adjustments a
JOIN product_variants v ON v.id=a.variant_id
WHERE a.reason NOT LIKE 'Customer return inspection; return %'
  AND NOT EXISTS (
    SELECT 1
    FROM sync_events e
    WHERE e.variant_id=a.variant_id
      AND e.operation='adjusted'
      AND e.source='adjust'
      AND e.before->>'on_hand'=a.on_hand_before::text
      AND e.after->>'on_hand'=a.on_hand_after::text
      AND abs(extract(epoch FROM (e.occurred_at-a.created_at))) <= 1
);

CREATE INDEX sync_events_variant_recent ON sync_events(variant_id, id DESC);

-- +goose Down
DROP INDEX sync_events_variant_recent;
DELETE FROM sync_events e
USING inventory_adjustments a
WHERE e.variant_id=a.variant_id
  AND e.operation='adjusted'
  AND e.source='adjust'
  AND e.version=0
  AND e.correlation_id IS NULL
  AND e.occurred_at=a.created_at
  AND e.before->>'on_hand'=a.on_hand_before::text
  AND e.after->>'on_hand'=a.on_hand_after::text;
