# 01 — Data audit: DataCo / H&M

**Checked:** 2026-09-26  
**Scope:** repository-grounded feasibility evidence only. No dataset schema, row count, time span, or quality metric below is inferred from dataset names.

## Current state assessment

| Item | Status | Evidence / reusable part |
|---|---|---|
| DataCo dataset in repository | **MISSING** | Focused scan found no `.csv`, `.parquet`, `.xlsx`, `.zip`, `.ipynb`, or preprocessing data file outside dependency/build output. |
| H&M dataset in repository | **MISSING** | Same repository scan. |
| Existing preprocessing script | **MISSING** | No project Python/notebook/data preprocessing artifact was found. |
| Existing forecasting/AI implementation | **MISSING** | `README.md` states AI is not implemented; `apps/seller/src/mocks/ai.ts` is explicitly mock UI data. |
| Backend catalog / SKU source | **EXISTS** | `apps/api/db/migrations/00001_inventory.sql` creates `products` and `product_variants`, including canonical unique `sku`. |
| Backend sales-history source | **NOT YET IMPLEMENTED** | `apps/api/db/migrations/00002_reservations.sql` records reservation lifecycle, not a durable order/order-item module. |
| Sample sales data | **MISSING** | The frontend `apps/seller/src/mocks/orders.ts` has mock order examples only; it is not a data source for this audit. |

## DataCo — repository audit

### Result

**BLOCKED — dataset absent from repository.**

| Required observation | Result |
|---|---|
| File(s) inspected | None |
| Row count / column count | **UNKNOWN** — no file present |
| Time span | **UNKNOWN** — no file present |
| Field names, types, examples, missing values | **UNKNOWN** — no file present |
| Timestamp/date | **UNKNOWN** |
| Product/SKU identity | **UNKNOWN** |
| Quantity / sales / price / category / channel / inventory / customer fields | **UNKNOWN** |
| Grain/frequency | **UNKNOWN** |
| Ability to aggregate `date + sku + quantity_sold` | **NEEDS VERIFICATION against an actual DataCo extract** |
| Leakage / gaps | **UNKNOWN** |

**Dataset actual-use blocker**

- **Dataset:** DataCo
- **Step:** inspect actual schema and construct a provenance-backed sample
- **Reason:** no DataCo artifact is stored in the repository or supplied to this task
- **Next action:** obtain an authorized original dataset copy plus its data dictionary/license; then record file hash, file names, schema, sample sizes, dates, missing values, grain and aggregation query before using it.

No public metadata is treated as a substitute for the missing project dataset. Official/public metadata retrieval was not available in this session; therefore no DataCo field, license, or usage right is asserted here.

## H&M — repository audit

### Result

**BLOCKED — dataset absent from repository.**

| Required observation | Result |
|---|---|
| File(s) inspected | None |
| Row count / column count | **UNKNOWN** — no file present |
| Time span | **UNKNOWN** — no file present |
| Field names, types, examples, missing values | **UNKNOWN** — no file present |
| Timestamp/date | **UNKNOWN** |
| Product/SKU identity | **UNKNOWN** |
| Quantity / sales / price / category / channel / inventory / customer fields | **UNKNOWN** |
| Grain/frequency | **UNKNOWN** |
| Ability to aggregate `date + sku + quantity_sold` | **NEEDS VERIFICATION against an actual H&M extract** |
| Leakage / gaps | **UNKNOWN** |

**Dataset actual-use blocker**

- **Dataset:** H&M
- **Step:** inspect actual schema and construct a provenance-backed sample
- **Reason:** no H&M artifact is stored in the repository or supplied to this task
- **Next action:** obtain an authorized original dataset copy plus its data dictionary/license; then record file hash, file names, schema, sample sizes, dates, missing values, grain and aggregation query before using it.

No public metadata is treated as a substitute for the missing project dataset. Official/public metadata retrieval was not available in this session; therefore no H&M field, license, or usage right is asserted here.

## Forecasting suitability conclusion

Neither dataset can currently be assessed as suitable or unsuitable from repository evidence. In particular, it would be incorrect to claim transaction-level frequency, a `product_id`, an order date, a quantity target, or an H&M/DataCo aggregation based on a commonly circulated version of a dataset.

The only forecast input in this evidence suite is [`evidence/forecast_sample.csv`](evidence/forecast_sample.csv), labelled **SYNTHETIC TEST DATA** in its companion specification. It tests an external API payload format only; it is not evidence of either dataset's coverage, signal, quality, license, or forecast accuracy.

## Audit re-run checklist when data arrives

1. Confirm source authorization and license/terms before reading or sending records externally.
2. Hash each supplied source file, preserve its original filename, and record its source/version.
3. Measure actual rows, columns, null rates, unique product identities, date minimum/maximum, and observations per product.
4. Establish the event semantics: sale, shipment, return, cancellation, browsing event, or inventory snapshot.
5. Aggregate only completed demand events to `date, sku, quantity_sold`; retain a reproducible query/script.
6. Check date gaps, product churn, stockouts/censoring, returns/cancellations, future-derived fields, and target leakage before declaring suitability.
