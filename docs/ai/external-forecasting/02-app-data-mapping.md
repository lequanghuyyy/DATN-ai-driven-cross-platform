# 02 — Seller App data mapping for demand forecasting

**Checked:** 2026-09-26  
**Scope:** source-code schema audit only. This document does not change the database or claim that mocks are production data.

## Verified system fields

| Source | Verified field(s) | Semantics relevant to forecasting | Status |
|---|---|---|---|
| `apps/api/db/migrations/00001_inventory.sql` | `products.id`, `product_variants.id`, `product_variants.sku`, `inventory_balances.*` | Stable catalog/variant identity and inventory balance. `sku` is unique; balance contains stock state, not demand history. | Implemented backend schema |
| `apps/api/db/migrations/00002_reservations.sql` | `reservations.variant_id`, `order_id`, `quantity`, `status`, `created_at`, `confirmed_at` | A reservation/confirm lifecycle record. A `CONFIRMED` record with non-null `confirmed_at` and positive `quantity` is the closest current event to a sale fact. | Implemented backend schema, lifecycle-limited |
| `apps/api/db/queries/reservations.sql` | `MarkReservationConfirmed`, `SellReserved` | Confirmation transitions a reservation and reduces inventory within the reserve/confirm workflow. | Implementation evidence |
| `apps/seller/src/features/shared/types.ts` | `Order.updated_at`, `Order.channel`, `Order.items[{sku, quantity}]` | Desired order shape for UI mock data. | **Mock contract only** |
| `apps/seller/src/mocks/orders.ts` | Three sample orders | UI-only examples, including cancelled/pending statuses. | **Do not use as historical sales** |

`README.md` explicitly says Seller App order/channel/AI screens are skeletons with mock data. It also states that `order_id` is currently only a correlation UUID and has no order record. Those facts control the interpretation below.

## Candidate mapping

| Forecasting fact | Current backend candidate | Transformation / guard | Limitation |
|---|---|---|---|
| `date` | `reservations.confirmed_at` | Convert UTC timestamp to an agreed business-timezone calendar date. Include only `status = 'CONFIRMED'` and non-null `confirmed_at`. | `created_at` is a stock hold time, **not** a sale time. Business timezone has not been selected. |
| `sku` | `product_variants.sku` joined through `reservations.variant_id` | Use canonical `sku`; retain immutable `variant_id` internally for lineage. | Alias/external-channel mapping does not exist. |
| `quantity_sold` | `reservations.quantity` | Sum positive quantity by date and canonical SKU after the confirmed-status filter. | Current reservation lifecycle is single-SKU and is not a durable order/order-item/sales ledger. |
| `channel` (optional feature) | None in implemented backend schema | Future finalized order/channel source required. | Frontend `channel` is mock data only. |
| `price`, promotion, return/refund, fulfillment status (optional features) | None in implemented backend schema | Future sales facts required. | Do not derive these from current inventory balances or mock UI. |

### Conceptual future extraction

The following illustrates a future query shape only; it is **not production code**, does not create a schema, and must be reviewed when a durable sales module exists.

```text
confirmed reservations
  JOIN product_variants ON product_variants.id = reservations.variant_id
  WHERE reservations.status = 'CONFIRMED'
    AND reservations.confirmed_at IS NOT NULL
  GROUP BY business_date(confirmed_at), product_variants.sku
  => date, sku, SUM(quantity) AS quantity_sold
```

## Current gaps and required future facts

| Needed fact / control | Current state | Required action in a later, separately approved task |
|---|---|---|
| Durable completed order and order-line identity | Missing | Add a sales/order module with idempotent event lineage. |
| Final sale event time and business timezone | Partially represented by `confirmed_at`; timezone policy missing | Define final sale semantics and calendar policy. |
| Returns, refunds, cancellations and corrections | Missing as durable sales facts | Define whether target is gross demand, net demand, or fulfilled demand. |
| Product/SKU cross-channel mapping | Missing | Persist channel listing to canonical variant mapping. |
| Channel, price and promotion features | Missing | Persist from authorized source systems with lineage. |
| Historical backfill and retention | Missing | Establish authorized ingestion and retention policy. |
| Data-quality checks / stockout censoring | Missing | Add separate validation and business rules before training/inference. |

## Reuse and safety boundary

- Reuse the existing canonical `product_variants.id` and unique `product_variants.sku`; do not make a provider's product identifier authoritative.
- Treat aggregate forecast output as **advisory**. Go/backend must validate schema, finite/non-negative values, horizon and model metadata; then apply approved policy.
- No current or future external forecast call may update `inventory_balances`, `reserved`, `safety_buffer`, `on_hand`, or any business state directly.
- No mock order, product, channel, or AI UI data is evidence that Seller App presently has forecast-ready production history.
