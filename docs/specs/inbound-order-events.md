# Inbound Order Event Normalization

## Boundary

Inbound events are processed as:

`external payload -> ChannelAdapter.Normalize -> validate -> canonical event -> database deduplication -> channel_listings mapping -> orders.Service transaction -> result ledger`

`sync_events` remains the outbound inventory outbox. It is not the inbound event ledger.

The canonical identity is `(shop_id, channel_id, external_order_id)`. Event replay identity is
`(shop_id, channel_id, event_id)`. The database enforces both scopes; an event ID is not treated as
globally unique.

`order created` creates an order with `payment_status=pending` and `fulfillment_status=pending`.
It is not a POS payment. Stock is sold using the existing order/reservation transaction and writes
the existing transactional inventory outbox. `order cancelled` uses the existing cancellation
state machine and restores stock once.

## Quarantine

Every line must resolve through `channel_listings` for the exact shop and channel, be listed, point
to an active variant/product with a price, and use the channel's external identifier. The external
SKU is never copied into the canonical SKU field. If any line fails, the complete event is stored as
`quarantined`; no order, reservation, stock movement, or outbound outbox row is committed.

Retrying the same event after the mapping is repaired re-runs the mapping and transaction. A
cancellation received before creation is deferred as `quarantined`; a later creation applies the
deferred cancellation in the same transaction. A cancellation after `shipped` or `delivered` is
quarantined because returns are outside this order API. A replay of an already-cancelled event is
`processed` without another stock credit.

## Development Simulator

The simulator is an internal development/test adapter, not an official Shopee, Lazada, or TikTok
Shop sandbox. Its write routes are only wired when `APP_ENV != production` and are protected by the
existing authentication, admin-role and CSRF middleware:

```text
POST /api/v1/channels/simulator/orders
POST /api/v1/channels/simulator/orders/{eventId}/reprocess
```

`{eventId}` is the internal `inbound_order_events.id` returned as `event_record_id`; it is
different from the marketplace-facing `event_id`.

Example payload:

```json
{
  "shop_id": "10000000-0000-4000-8000-0000000000f1",
  "channel_id": "30000000-0000-4000-8000-000000000001",
  "external_order_id": "SIM-ORDER-001",
  "event_id": "SIM-EVENT-001",
  "event_type": "created",
  "external_status": "placed",
  "event_timestamp": "2026-10-19T10:00:00Z",
  "currency": "VND",
  "lines": [
    {"external_listing_id": "SIM-LISTING-41", "quantity": 2}
  ]
}
```

For cancellation, use `event_type=cancelled`, the same external order ID, a new event ID, and a
non-empty `reason`; lines are omitted. The response reports `processed` or `quarantined` and lists
missing external identifiers. Do not expose these routes through a public webhook or present their
results as a marketplace sandbox integration.

## Verification

With PostgreSQL, Goose and a disposable test database configured:

```powershell
cd apps/api
$env:APP_ENV = "test"
go test -race -tags=integration -count=1 -timeout=5m ./internal/modules/orders
```

The integration suite covers duplicate, multi-line, missing mapping/reprocess, cancellation replay,
concurrent duplicate, event conflict, rollback/retry, and out-of-order events in
`internal/modules/orders/inbound_integration_test.go`.
