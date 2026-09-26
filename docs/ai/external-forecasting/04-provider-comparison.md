# 04 — External forecasting provider comparison

**Assessment date:** 2026-09-26  
**Research standard:** first-party product/API, pricing, quota and privacy/terms pages only. Generic LLM/chat endpoints are excluded: emitting a plausible number is not evidence of a supported time-series forecasting capability.

> **Evidence limitation:** One Amazon Forecast official-documentation retrieval succeeded and is labelled **Verified** below. The runtime classifier rejected other web/search/network operations before execution (`cx/gpt-5.6-terra is temporarily unavailable`); their linked sources remain a research queue, **not retrieved evidence in this session**. Values marked `UNKNOWN` have not been filled from memory, blogs or vendor claims.

## Candidate comparison

| Provider / product | Forecasting capability | API / custom series / input-output | Auth / SDK / endpoint | Model/version | Free tier / trial / quota / rate limit | Pricing / billing | Retention / training use / privacy / region | Commercial data suitability | PoC result | Official source queue |
|---|---|---|---|---|---|---|---|---|---|---|
| Nixtla — TimeGPT | **NEEDS OFFICIAL VERIFICATION**. Candidate was selected because its official documentation is branded around time-series forecasting, not chat completion. | **NEEDS OFFICIAL VERIFICATION.** Confirm exact history schema, frequency field, horizon parameter, native response and custom-series limits from current API docs. | **NEEDS OFFICIAL VERIFICATION.** Planned credential variable: `NIXTLA_API_KEY`; do not record its value. | **UNKNOWN** | **UNKNOWN** | **UNKNOWN** | **UNKNOWN** | **NEEDS REVIEW** until policy and DPA/terms are verified; use only minimal aggregated/non-PII data if approved. | Live call blocked; see `05-api-poc-result.md`. | API/getting-started: <https://docs.nixtla.io/>; pricing: <https://www.nixtla.io/pricing>; privacy: <https://www.nixtla.io/privacy-policy>; terms: <https://www.nixtla.io/terms-of-service> |
| Amazon Web Services — Amazon Forecast | **Verified:** fully managed statistical/ML time-series forecasting; official docs name retail demand planning as a use case. **New-customer blocker:** AWS says Amazon Forecast is no longer available to new customers; existing customers can continue. | **Verified:** APIs, AWS CLI, Python SDK and console support importing time-series datasets, training predictors and generating forecasts. A series is `item_id` plus forecast dimensions; selecting series requires CSV/S3 plus schema. Forecasts can be queried with schema-key filters or exported to S3 (CSV/Parquet); forecast frequency follows the predictor and optional quantiles are supported. | SDK/CLI/API are verified; exact IAM policy/auth flow is **NEEDS VERIFICATION** for this project. | Vendor describes automated algorithm selection; exact current model/version is **UNKNOWN**. | **Verified free tier:** first two months; monthly up to 10,000 forecasts, 10 GB storage and 10 training hours. **Verified selected quotas:** horizon ≤500 points and ≤1/3 target-series length; 13 target-time-series columns; 3 concurrent `CreateAutoPredictor`; 10 concurrent `QueryForecast`; remaining limits in source. | **Verified:** pay-as-you-go; no minimum fee/upfront commitment; costs depend on generated forecasts, storage and training hours. Exact regional prices/billing enrollment: **NEEDS VERIFICATION**. | Region endpoints are documented (including `ap-southeast-1` Singapore); retention/training-use/privacy remains **UNKNOWN** in this evidence and must be verified before sending non-synthetic data. | **NEEDS REVIEW**; unavailable to new customers makes it unsuitable as this project’s first PoC absent an existing eligible account. | Not selected: new-customer unavailability plus non-trivial import/train workflow. | Verified 2026-09-26: <https://docs.aws.amazon.com/forecast/latest/dg/what-is-forecast.html>; quotas/endpoints: <https://docs.aws.amazon.com/general/latest/gr/forecast.html>; forecast workflow: <https://docs.aws.amazon.com/forecast/latest/dg/howitworks-forecast.html>; pricing: <https://aws.amazon.com/forecast/pricing/>; privacy: <https://aws.amazon.com/privacy/> |
| Microsoft Azure — Azure Machine Learning AutoML forecasting | **NEEDS OFFICIAL VERIFICATION.** Candidate is a managed ML workflow capable of time-series forecasting when configured/deployed; it is not assumed to be a ready-to-call zero-setup forecasting endpoint. | **NEEDS OFFICIAL VERIFICATION.** Confirm supported forecasting task inputs, training/deployment lifecycle and inference request schema. | **NEEDS OFFICIAL VERIFICATION.** Azure ML endpoint auth/SDK and deployment requirements must be verified. | **UNKNOWN** | **UNKNOWN** | **UNKNOWN** | **UNKNOWN** | **NEEDS REVIEW** pending Azure ML data/privacy/region terms and project approval. | Not selected: would require an existing authorized Azure ML workspace/model/endpoint and training/deployment scope beyond this PoC. | Forecasting guide: <https://learn.microsoft.com/azure/machine-learning/how-to-auto-train-forecast>; endpoint docs: <https://learn.microsoft.com/azure/machine-learning/how-to-deploy-online-endpoints>; pricing: <https://azure.microsoft.com/pricing/details/machine-learning/>; privacy: <https://privacy.microsoft.com/privacystatement> |

## Tentative technical selection — TimeGPT (not an approval)

**Selection status: conditional / NEEDS VERIFICATION.** TimeGPT is the preferred first research target because the intended vendor product is a dedicated forecasting API candidate and the user selected `NIXTLA_API_KEY` as the credential mechanism. This is **not** a statement that its current capability, plan, quota, price, terms, data retention, model-training use, region coverage, or commercial-data permission has been verified.

Before retrying a live request, the task owner must recheck and capture, from the listed first-party pages:

1. exact forecast endpoint/client version, accepted input dataframe/JSON fields, frequency encoding, horizon and response schema;
2. credential and account/billing prerequisites; current free/trial allowance; rate and usage limits; pricing unit/currency;
3. whether customer payload is retained, used to train/improve models, processed by subprocessors, and which location/transfer terms apply;
4. whether the proposed use of minimal aggregate commercial sales data is permitted and whether a DPA/security review is needed.

## Minimal data-sharing assessment

This is a data-minimization recommendation, **not legal approval**. Provider-specific permission remains `NEEDS REVIEW` until the official policy evidence is retrieved.

| Classification | Examples | Sending rule |
|---|---|---|
| **SAFE / REASONABLE TO SEND, subject to provider-policy verification** | Daily aggregate quantity; opaque one-series identifier; frequency; forecast horizon | Send the minimum required for the one-series PoC. Replace canonical SKU with a non-reversible local series ID when possible. |
| **NEEDS REVIEW** | Canonical internal SKU; product name/category; raw price; promotion; channel; store/location; granular timestamps | Send only if technically needed, provider terms/DPA/region are verified, and project owner/privacy review approves it. |
| **DO NOT SEND** | Customer name, email, phone, address, payment/card/bank data, account credentials, API keys, auth headers, raw order reference, raw customer/order records | Not necessary for SKU demand forecasting; prohibited from this PoC. |

## Source verification log

| Date | Action | Outcome |
|---|---|---|
| 2026-09-26 | Retrieved AWS Amazon Forecast official service documentation | Verified managed time-series capability, API/CLI/Python SDK workflow, pay-as-you-go model, stated two-month free-tier allowance, and that the service is no longer available to new customers. Privacy/retention/training-use/region and project auth details remain unverified. |
| 2026-09-26 | Tried official web search/direct fetch for other provider/dataset documentation | Blocked before execution by the current runtime tool classifier. No Nixtla/Azure/Dataset pricing, quota, free tier, retention, training-use, regional or commercial-data conclusion was derived. |

## Required refresh before a subsequent integration task

Do not carry this table forward as a verified procurement/privacy record. Retrieve each source, save access date/version/plan, and update all `UNKNOWN`/`NEEDS VERIFICATION` fields. If any essential condition cannot be verified, do not send production Seller App data and keep external integration blocked.
