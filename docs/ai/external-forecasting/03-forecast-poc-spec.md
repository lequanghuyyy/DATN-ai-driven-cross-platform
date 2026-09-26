# 03 — External forecasting PoC specification

**Checked:** 2026-09-26  
**Status:** *PoC configuration — not final research configuration.* This is a technical contract, not a production Go–Python contract or an inventory-control policy.

## Objective

Demonstrate whether a genuine time-series forecasting API can accept a small daily SKU demand history and return an advisory multi-step forecast. The PoC does **not** train a model, measure forecast accuracy, deploy a model, modify stock, or authorize an automated safety-buffer change.

## Input contract

Canonical normalized rows:

```csv
date,sku,quantity_sold
2026-09-01,POC-SKU-ALPHA,4
```

| Field | Type / validation | Meaning |
|---|---|---|
| `date` | ISO-8601 calendar date (`YYYY-MM-DD`), one row per SKU/date after aggregation | Agreed business-calendar day of a completed sale event. |
| `sku` | Non-empty canonical internal SKU; provider payload may replace it with a non-identifying series ID | Product/variant demand series identity. |
| `quantity_sold` | Finite, non-negative integer | Completed quantity aggregated for that day. |

Pre-send validation:

1. Include completed sales only; with the present backend evidence this means `reservations.status = 'CONFIRMED'`, non-null `confirmed_at`, and positive `quantity` if a future authorized extraction uses that interim lifecycle source.
2. Sort ascending by `date`; reject duplicate `date + sku` rows after aggregation.
3. Establish a business timezone before converting timestamps to dates.
4. Fill zero-demand daily dates only when the source's coverage window is known. Do not treat missing ingestion days as zero demand.
5. Exclude or explicitly model returns, corrections, stockouts and closed-channel periods once those facts exist.
6. Validate finite values and minimum provider-supported history at call time. The evidence fixture is deliberately small and synthetic; it does not prove production minimum history.

## PoC parameters

| Parameter | Value | Rationale / limit |
|---|---|---|
| Frequency | Daily | Lowest common aggregation appropriate for SKU demand and Dynamic Safety Buffer input. |
| Series count | One minimal series per initial live request | Minimize data sharing, cost and debugging scope. |
| Forecast horizon | 7 daily steps | Small technical check; **not** final research horizon. |
| Minimum history | Provider-specific; verify against selected API documentation/runtime validation | No provider requirement is assumed in this document. |
| Dataset provenance | Synthetic test fixture until authorized DataCo/H&M/app sales data is supplied | Cannot assert dataset quality while sources are absent. |

## Provider-neutral desired output

```json
{
  "series_id": "POC-SKU-ALPHA",
  "frequency": "D",
  "horizon": 7,
  "forecast": [
    { "date": "2026-09-15", "quantity": 0 }
  ],
  "model_or_version": "provider-supplied-or-unknown",
  "intervals": "optional/provider-supplied"
}
```

A provider may use a different request/response format. The PoC adapter/evidence must preserve its native sanitized response and record the mapping to this desired shape instead of claiming provider fields that do not exist.

## Backend validation and policy boundary

Before an output can become an input to any future Dynamic Safety Buffer workflow, backend-owned logic must at minimum:

- authenticate/authorize the call path and retain request lineage;
- parse against an explicit provider response schema;
- require exactly the requested horizon or reject/handle a documented difference;
- reject null, NaN, infinite, non-numeric and negative forecast quantities unless an approved transformation is documented;
- retain provider/model/version, timestamp, source input version and uncertainty/interval data when available;
- apply product, availability, inventory, business and human-review policy independently from the provider;
- fail closed on an unavailable or malformed provider response.

**Forbidden in this PoC:** writing `inventory_balances`, changing `on_hand`, `reserved`, `safety_buffer`, or treating a generic chat/LLM endpoint as an equivalent forecasting model.

## Data minimization for the PoC

The live provider payload, if any, should carry only date, an opaque series ID, quantity, frequency and horizon. Do not send customer identity/contact data, addresses, payment data, order references, raw order records, access tokens, or an internal SKU if a random local series ID will suffice.

See [`04-provider-comparison.md`](04-provider-comparison.md) and [`05-api-poc-result.md`](05-api-poc-result.md) for policy/research and live-call evidence status.
