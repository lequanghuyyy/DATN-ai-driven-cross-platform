# 05 — Live external forecasting API PoC result

**Assessment date:** 2026-09-26  
**Selected research target:** Nixtla TimeGPT, conditional on official documentation/policy verification and availability of `NIXTLA_API_KEY` in the session environment.

## Result

**BLOCKED — no live request was executed and no provider response was received.**

A credential mechanism was selected by the task owner, but the environment-presence check and the selected-provider network operations were blocked before execution by the runtime tool classifier. (One Amazon Forecast documentation request succeeded, but that service is not available to new AWS customers and was not selected for this call.) This task therefore does not claim an authentication failure, HTTP response, quota exhaustion, billing requirement, latency, provider/model version, or forecast result.

## Required blocker record

| Field | Evidence |
|---|---|
| Provider | Nixtla TimeGPT (candidate; current product/API details must still be confirmed from official docs) |
| Step | Check that `NIXTLA_API_KEY` is present without revealing it; retrieve official API documentation; issue one minimal forecast request |
| Error | `cx/gpt-5.6-terra is temporarily unavailable, so auto mode cannot determine the safety of [tool] right now. Wait a moment and then try this action again.` |
| HTTP status | **NOT APPLICABLE** — no HTTP request reached a provider |
| Reason | Runtime classifier rejected the environment-check, web-search, direct-fetch and shell-network tool calls before they ran. |
| Billing required | **UNKNOWN for selected TimeGPT provider** — its official pricing/account prerequisites could not be retrieved in this session. (Amazon Forecast's official docs say pay-as-you-go, but it is not the selected provider and is unavailable to new customers.) |
| Approval required | Provider data-policy/terms verification plus project privacy approval for any non-synthetic data; credential must be present in environment without being pasted/committed. |
| Quota | **UNKNOWN for selected TimeGPT provider** — its official quota/rate-limit sources could not be retrieved. |
| Next action | Restore tool access; retrieve first-party API/pricing/quota/privacy sources; check only boolean presence of `NIXTLA_API_KEY`; use an explicitly synthetic minimal history; make one sanitized request; record actual status, timing and native response. |

## Evidence manifest

| Intended artifact | Status | Meaning |
|---|---|---|
| [`evidence/forecast_sample.csv`](evidence/forecast_sample.csv) | **SYNTHETIC TEST DATA** | Fourteen deterministic daily values for an opaque `POC-SKU-ALPHA`. It is only an API-payload mechanical fixture and is not DataCo, H&M, Seller App, or customer data. |
| `evidence/provider-request.json` | **NOT CREATED** | No provider request was formed or sent. Creating a plausible payload after a non-call could be misread as a real request. |
| `evidence/provider-response.json` | **NOT CREATED** | No response exists. A mock response would violate this task's evidence requirements. |

No secret, `Authorization` header, API key, PII, payment data, canonical production SKU, or raw order/customer record was collected or persisted.

## Required output checks if a later request succeeds

A successful later run must record the following as **actual observed evidence**:

1. provider/product and exact endpoint or SDK/client version;
2. redacted request payload, timestamp, number of history rows/series, frequency and horizon;
3. HTTP status, latency and sanitized native response;
4. provider model/version and uncertainty/interval fields if returned;
5. parseability, exact horizon count, null/NaN/infinite detection and non-negative quantity validation;
6. actual quota/billing behavior only if observed, with contemporaneous official documentation links.

This PoC does not require accuracy validation and does not authorize any inventory action.
