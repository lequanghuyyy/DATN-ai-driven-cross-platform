# Matcher wire fixtures · AI03-07 · 1.0.0

These fixtures are authored product examples and temporary IDs, with no customer, order, shop credentials or H&M source data. Internal API: `POST /internal/sku-matching/match`; header `X-Matcher-Key` is configured by the operator, never stored in these files. The dedicated OpenAPI schema is `openapi-v1.json`.

| File | Expected use |
|---|---|
| `request-good.json` | Woo M source, Shopify M candidate, Shopify L hard-conflict candidate; explicit per-source allowlist and generations |
| `response-good.json` | Actual frozen M2b response, sampled-pair probability, review required; L target blocked with SIZE_CONFLICT |
| `response-degraded.json` | Same request, missing/invalid artifact: exact raw SKU + rules, similarity not probability, manual only |
| `request-no-candidates.json`, `response-no-candidates.json` | Empty candidate scope is valid and distinct from empty batch (422) or AI failure |
| `request-missing-size.json`, `response-missing-size.json` | AT03: missing source size produces REQUIRED_SIZE_MISSING and mandatory review, high=false |
| `error-timeout.json` | HTTP 504, INFERENCE_TIMEOUT, manual/retry |
| `error-overload.json` | HTTP 503, MATCHER_BUSY, manual/retry |
| `error-memory.json` | HTTP 503, MEMORY_LIMIT_EXCEEDED, manual/retry |
| `error-invalid-scope.json` | HTTP 422 INVALID_REQUEST, no retry without correction |
| `error-version.json` | HTTP 422 UNSUPPORTED_SCHEMA_VERSION |

Error fixture envelopes contain `http_status` and the exact HTTP `body`; successful response files contain the body directly. `schema_version=1.0.0` is the minimized matcher contract, independent of the complete staging schema 2.0.0. The source/candidate snapshot digests are authored fingerprints here, not proof that a live staging revision has been checked.

The valid M2 fixture score is approximately 0.169734, below frozen review threshold 0.4, so `review_state=MANUAL_REQUIRED`. Its name means a valid response, not a claim the model recognizes this out-of-domain authored item confidently. No thresholds were changed to improve fixture scores.

Future Go consumer requirements:

1. Construct this projection only after authenticating seller/session/shop and checking connection generations/current immutable snapshots. Do not forward a raw catalog API response or order payload.
2. Retain the exact per-source candidate allowlist and source/target fingerprints. Use string IDs, including temporary IDs. Do not equate SKU with variant identity.
3. Apply bounded HTTP timeouts, distinguish body/status failure from NO_CANDIDATES and degraded AI_UNAVAILABLE, and use manual handling on malformed/unavailable replies. Do not hold a transaction during HTTP.
4. Validate schema/model/hash, unique complete source coverage, request binding, candidate IDs/ranks/scores and source/target fingerprint echoes. Re-read current staging revision before saving. `input_digest` is the service's canonical filtered-request digest with documented defaults, not the full staging fingerprint.
5. Re-run Go's independent hard-conflict and group checks over **every pair**, and enforce the authorized allowlist. Scores are suggestions; high=false and review/confirmation remain mandatory. No mapping, inventory, order or activation write is granted by this response.

Python contract tests parse all fixtures, test invalid replies and compare the exported OpenAPI with the app. Go HTTP/client integration and live staging/DB checks belong to later tasks and are **NOT_RUN** in 07. Details: `apps/ai/sku_matching/SERVICE.md`.
