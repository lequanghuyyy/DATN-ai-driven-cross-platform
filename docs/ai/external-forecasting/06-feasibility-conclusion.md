# 06 — Feasibility conclusion

> **Update 2026-12-27.** This assessment is kept as written on 2026-09-26. The H&M answers in rows 2–4 are out of date: the team later used the public H&M transactions, 31,788,324 rows over 734 days, aggregated to daily units per article. See the [H&M study](../forecast/hm_full/README.md). The default 24-hour forecast in the product is an in-house LightGBM model, see the [model hand-over](../forecast/hm_full/final/README.md).

**Assessment date:** 2026-09-26  
**TASK RESULT: PASS WITH BLOCKER**

The repository and Seller App mapping investigation is complete within the evidence available. The external live-call portion is blocked before any provider request could execute; the blocker is documented in [`05-api-poc-result.md`](05-api-poc-result.md). This is not a technical API success claim.

## Required conclusions

| # | Question | Evidence-backed answer |
|---:|---|---|
| 1 | Can DataCo be used for forecasting? | **NEEDS VERIFICATION.** No DataCo file was available, so schema, timestamp, product identity, quantity target, frequency, coverage, gaps, leakage and license cannot be assessed. See [`01-data-audit.md`](01-data-audit.md). |
| 2 | Can H&M be used for forecasting? | **NEEDS VERIFICATION.** No H&M file was available, so the same required properties cannot be assessed. |
| 3 | Which dataset is more suitable now? | **UNKNOWN.** Neither actual dataset exists in the repository/supplied task evidence. Selecting one would be an unsupported assumption. |
| 4 | What is the data frequency? | DataCo: **UNKNOWN**. H&M: **UNKNOWN**. PoC fixture: daily synthetic values only. |
| 5 | How is the forecasting target created? | Future target: sum positive completed sale quantity by business date and canonical SKU, e.g. confirmed `reservations.quantity` grouped by `confirmed_at` date and `product_variants.sku`. Current backend is not a durable sales ledger, so this remains an interim mapping/design rather than a production extraction. See [`02-app-data-mapping.md`](02-app-data-mapping.md). |
| 6 | Can Seller App later produce analogous input? | **Yes, with separately approved schema/ingestion work.** Reusable canonical SKU/variant identity exists; `CONFIRMED` reservation facts are the closest current event. Durable order-line, final-sale semantics, returns, channel, price/promotion, historical ingestion and data quality controls are missing. |
| 7 | Which external providers were surveyed? | Nixtla TimeGPT, Amazon Forecast and Azure Machine Learning AutoML forecasting were surveyed. Amazon Forecast's official docs were retrieved: it supports managed time-series workflows but is unavailable to new AWS customers, making it unsuitable for a new PoC. Nixtla/Azure product, policy and pricing facts remain `UNKNOWN`/`NEEDS VERIFICATION` because their official pages could not be retrieved. See [`04-provider-comparison.md`](04-provider-comparison.md). |
| 8 | Which provider was tested live? | **None.** TimeGPT was conditionally selected as the research target, not successfully tested. |
| 9 | Is there a real API response? | **NO.** No request reached a provider; no response artifact was created. |
| 10 | What is the blocker? | The runtime classifier prevented environment presence checking and network/search/fetch/shell calls before execution. Details and required recovery are in [`05-api-poc-result.md`](05-api-poc-result.md). |
| 11 | What are free tier/quota/pricing terms? | Amazon Forecast: official docs state a first-two-month free tier (up to 10,000 forecasts/month, 10 GB storage, 10 training hours), pay-as-you-go pricing and selected service quotas; exact regional prices and all other providers' terms are **UNKNOWN**. Amazon Forecast is unavailable to new customers. |
| 12 | What data may be sent? | Subject to verified provider policy and project privacy review: minimal daily aggregate quantities and opaque series IDs are the only reasonable PoC candidates. Canonical SKU/product/category/price/channel needs review. Customer PII, addresses, payment data, credentials, auth headers and raw orders must not be sent. |
| 13 | What are privacy/data-policy risks? | Essential provider retention, training-use, subprocessors, data residency and commercial-use terms are **NEEDS VERIFICATION**. Sending any non-synthetic Seller App data is blocked until those terms are captured and approved. |
| 14 | Should external API integration continue next? | **Not yet.** First restore tool access, verify current official provider API/pricing/quota/privacy terms, complete one minimal synthetic-data live request, then seek data/privacy approval before considering an integration task. |

## Evidence inventory

| Artifact | Classification |
|---|---|
| [`01-data-audit.md`](01-data-audit.md) | Repository actual-data audit / dataset blockers |
| [`02-app-data-mapping.md`](02-app-data-mapping.md) | Implemented schema vs mock UI mapping |
| [`03-forecast-poc-spec.md`](03-forecast-poc-spec.md) | Provider-neutral technical PoC contract |
| [`04-provider-comparison.md`](04-provider-comparison.md) | Candidate/research-source queue; no unverified commercial/policy facts presented as verified |
| [`05-api-poc-result.md`](05-api-poc-result.md) | Structured live-call blocker |
| [`evidence/forecast_sample.csv`](evidence/forecast_sample.csv) | **SYNTHETIC TEST DATA** only |
| `provider-request.json` / `provider-response.json` | Intentionally absent; no call/no response |

## Definition-of-done evaluation

| Requirement | Result |
|---|---|
| Data audit for datasets that exist | **PASS** — neither dataset exists; absence and unknowns are documented rather than fabricated. |
| Frequency and relevant attributes | **PASS WITH BLOCKER** — actual dataset frequency/attributes are unavailable; current Seller App fields are audited. |
| Forecasting input sample | **PASS** — explicitly synthetic, not misrepresented as dataset evidence. |
| Seller App mapping | **PASS** — backed by migrations, queries, models and explicit mock distinction. |
| At least one provider surveyed with verified official source, quota, pricing and policy | **PARTIAL / BLOCKED.** Amazon Forecast capability, selected quotas and pricing/free tier were verified, but its privacy/data policy was not retrieved; Nixtla/Azure evidence remains blocked. Therefore the full requirement is not met. |
| Real request/response, or documented blocker | **PASS WITH BLOCKER** — no fake response; detailed pre-execution blocker recorded. |
| API chat misrepresented as forecasting baseline | **PASS** — no generic chat endpoint was used or classified as a forecasting model. |
| Secrets / PII committed | **PASS** — no secret/response/request data was captured. |

## Next recommended task

**External forecasting evidence recovery (bounded):** when runtime web/network access is functional, retrieve and cite the selected provider's current first-party API, pricing, quota and privacy/data-use terms; confirm the user-provided `NIXTLA_API_KEY` is present without revealing it; send one minimal **synthetic** daily series; persist redacted request/real response; validate the returned horizon and values. Do not build a model registry, train a model, write a Go–Python production contract, integrate an AI workflow, or alter inventory in that task.
