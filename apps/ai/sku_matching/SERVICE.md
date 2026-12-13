# AI03-07 · Internal matcher 1.0.0

`sku_matching.serve:app` is an independent FastAPI process on a private interface. It imports no forecast app, LLM configuration, shop SDK or database client. It ranks **only snapshot IDs supplied by Go**; it cannot create links, reserve stock, write inventory or activate synchronization. Every result requires review and seller confirmation. M3 is not loaded.

## Start locally

Use Python 3.12 and `requirements-serve.txt`. Dependencies must match the frozen M2 registry: numpy 1.26.2, scipy 1.16.2, scikit-learn 1.9.1, LightGBM 4.7.0, ONNX Runtime 1.20.1, tokenizers 0.23.3. Additional serving versions: FastAPI 0.141.1, Pydantic 2.13.4, uvicorn 0.51.0, psutil 6.1.0. Run from `apps/ai`:

```powershell
# Generate a dedicated internal credential in this terminal; never use a shop token or LLM key.
$env:SKU_MATCHER_API_KEY = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32))
$env:SKU_MATCHER_MODEL_ROOT = (Resolve-Path 'data/sku_matching/pair-v1-calibrated-b').Path
$env:SKU_MATCHER_INDEX_ROOT = (Resolve-Path 'data/sku_matching/retrieval-v1-final-index-a').Path
$env:SKU_MATCHER_TEXT_MODEL_ROOT = (Resolve-Path 'data/sku_matching/models/minilm-e8f8c211226b').Path
$env:SKU_MATCHER_TIMEOUT_SECONDS = '2'
$env:SKU_MATCHER_WORKER_MEMORY_MIB = '768'
python -m sku_matching.serve --port 8092
```

The CLI binds **127.0.0.1**, one ASGI process and one inference worker. Forecast keeps its own process/config/port. Missing internal key leaves readiness unavailable and POST returns 503; the example placeholder key is refused. `matcher.env.example` is an operator template, not a ready-to-use secret. Paths are server-side configuration only and cannot be selected in a request.

The service pins frozen M2 registry SHA-256 `19f57df088f5045f2449103be0e21e89c798e5999ecb71c0f14e1a85643c3f7d`, M2b ID, 38-column schema, train-only lexical fingerprint and M1 encoder pin/runtime from that registry. It loads once per worker lifetime, validates file hashes before native model use, and never downloads weights. No pickle, dataset truth, training, calibration or held-out evaluation is invoked. Inference uses the existing pair feature implementation through `OnlineFeatures`; parity tests check all 38 columns. No serving embedding cache is written.

## HTTP contract

- `POST /internal/sku-matching/match`, `Content-Type: application/json`, `X-Matcher-Key: <dedicated internal key>`.
- `GET /health`: liveness/aggregate readiness, limits, load count and worker RSS. `GET /ready`: 200 for ready **or usable degraded mode**, 503 when no worker/internal auth is available. Check `ml_ready` separately. Neither endpoint returns paths, product text, source IDs, tokens or exception details.
- No public docs endpoint, forecast route, external model selection, arbitrary URL/path resolver or write endpoint. Offline OpenAPI export: `python -m sku_matching.serve --export-openapi ../../docs/ai/listing-allocation/ai03/matcher/openapi-v1.json`.

Versioned request/response schema and self-authored request/good/degraded/no-candidate/error fixtures are under `docs/ai/listing-allocation/ai03/matcher`. This internal schema **1.0.0** is a minimal projection; it does not replace ExternalVariantSnapshot contract 2.0.0 or seller's public API. Existing public OpenAPI/generated seller client remain unchanged.

The request contains `request_id`, shop/session/revision, explicit connection/channel/generation declarations, temporary snapshot IDs and digests, filtered product features/evidence, verified IDs, and a **separate candidate allowlist per source**. IDs and revisions are strict strings. Source coverage, duplicate IDs, unknown/verified/self candidates, connection generation/channel and external→Core target roles are validated. Same-channel or trusted attribute conflicts are returned in `blocked_candidates`; no high score bypasses the independent AI03-03 gate.

Go owns authentication of the seller and the authorized shop/session/snapshot revision. The internal key authenticates a trusted Go caller; Python checks consistency of the supplied scope, not permission in a business database. Go must strip PII, orders, seller tokens, raw stock/warehouse permission and irrelevant metadata before transport. Closed schemas reject extra fields; obvious email/credential/path/URL text, leaked snapshot IDs and supplied image hashes in features are also rejected. Free prose cannot be certified PII-free automatically; these checks do not replace Go's filtered projection.

Image input is **only already-processed metadata**: state `processed/missing/error`, level `parent/variant/unknown`, optional content digest. There is no path, URL, upload or fetch operation. M2 ignores image features. Image errors/missing images continue with the same text/attribute M2 probability and an explicit reason; `processed` does not establish image identity or trusted size.

Each result returns `source_snapshot_id`, echoed `source_snapshot_digest`, candidate-scope digest, outcome, review state, top 3–5 (default 5; fewer allowed), and all blocked candidates. Each candidate includes its snapshot digest, rank, method, finite score, `score_kind`, reasons and model version. A nullable field stays null; SKU strings are not rewritten. The response never grants approval.

`snapshot_digest` is Go's full immutable staging fingerprint, echoed here; Python cannot recompute it from a filtered projection. `input_digest` is SHA-256 over the parsed request with defaults using sorted-key compact UTF-8 JSON, and `candidate_scope_digest` hashes sorted candidate IDs. Defaults: top_k=5; missing image field becomes `{state:missing, level:unknown, content_sha256:null}`. These diagnostic hashes do not substitute for Go re-reading the current staging revision/fingerprint. Go should explicitly send defaults and retain its request/digest bindings.

## Meaning of failures and fallback

| Situation | HTTP / response | Interpretation |
|---|---|---|
| Healthy frozen M2 | 200 `status=ok`, method `M2b`, `calibrated_sampled_pair_probability` | Sampled synthetic-pair calibration, not production/query-top-1 confidence; always review |
| Missing, wrong-hash or incompatible model/index/encoder | 200 `status=degraded`; exact raw SKU equality + independent hard gates, method `EXACT_SKU_RULES` | Similarity **not probability**, manual only |
| Inference/encoder exception | Same degraded exact/manual response; `ml_ready=false` thereafter | Drop model components; operator restarts after fixing artifact/runtime; no automatic trust/hot reload |
| No allowed candidates/all blocked | `outcome=NO_CANDIDATES`, explicit reason | A candidate-scope result, not proof no match exists in the whole catalog |
| Degraded mode, eligible targets but no exact SKU result | `outcome=AI_UNAVAILABLE` | AI unavailable; do not interpret as no catalog match or auto-create |
| Invalid schema/scope/version | 422 typed error | Manual/correct request; no raw validation input echoed |
| Missing/wrong internal key | 503 / 401 | No inference |
| Body >256 KiB / nonidentity or non-JSON content | 413 / 415 | No inference |
| Slow request body | 408 `REQUEST_BODY_TIMEOUT` | Bounded body read |
| Busy worker, RSS cap, crashed process, invalid worker response | 503 typed error | Manual/retry policy in Go; no candidate list invented |
| Inference deadline exceeded | 504 `INFERENCE_TIMEOUT` | Kill worker; return manual-required error; next admitted request can restart |

Errors use `{schema_version,error:{code,retryable,manual_required:true}}`. `NO_CANDIDATES`, `AI_UNAVAILABLE`, `degraded` and transport errors remain distinct. Both the worker and HTTP boundary validate output IDs, ranks, digest bindings, finite scores and score provenance. Root `high_enabled=false`, `automatic_approval=false`, candidate/result `requires_review=true` cannot be upgraded by the caller.

## Bounds and isolation

Request cap 262,144 bytes is enforced on both Content-Length and streamed bodies, with a 3 s body deadline. Duplicate JSON fields/nonfinite JSON, duplicate sensitive headers and query parameters are rejected. Maximum 16 source scopes, 256 snapshots, 8 connections, 128 candidates/source, 2,048 pairs; top_k 3–5. Text lengths are bounded (title 256, description 1,024, scalar 128). Response is capped at 2 MiB.

One persistent spawned worker admits one job. Busy requests receive 503 immediately; no growing inference queue. The parent polls wall time and RSS every ≤20 ms, terminates/joins a failed worker and can restart it for the next admitted job. Disconnect/cancellation does not release admission while CPU work remains active. Default inference exchange deadline 2 s; startup has a separate 20 s cap and a cold restart can add this startup time. A Go client should check readiness before admission, use a bounded HTTP deadline consistent with this distinction, and **never hold a DB transaction across inference**.

RSS guard defaults to 768 MiB/worker (operator bounds 128–1024 MiB), sampled enforcement can overshoot between polls. Docker supplies an additional hard 1 GiB cgroup limit for the entire service, 2 CPU, 64 PIDs, nonroot UID 10001, read-only root/model volumes, bounded tmpfs, dropped capabilities. CLI ASGI concurrency is 32; workers remain 1. Resource failures require manual/retry handling, not retries that mutate inventory. These limits are not a throughput guarantee for a full shop catalog.

Logs contain only status/error code, counts and elapsed time. They omit request IDs, input/output bodies, product text, keys, paths and exception messages. Disable proxy/access body logging as well; provided uvicorn commands turn access logs off.

## Container and reproduction

The Docker build context is **only `apps/ai/sku_matching`** (self-authored fixtures/source). No H&M data/model/private prediction is sent into the image. Base image digest is pinned; model weights mount read-only at runtime. Public pip/base downloads are build-time operations; inference does not need external connectivity or a paid AI account.

```powershell
docker build -t octoflow-sku-matcher:ai03-07-v1 -f apps/ai/sku_matching/Dockerfile apps/ai/sku_matching
docker compose --env-file apps/ai/sku_matching/matcher.env.example -f apps/ai/sku_matching/compose.matcher.yml config --quiet
```

`compose.matcher.yml` has **no ports mapping** and only an `internal: true` network. Configure a dedicated key and absolute model directories before an operator starts it; the future trusted Go consumer must join that private network. This task does not start a lasting service or modify the running application's deployment.

Real loopback HTTP smoke helper, usable with operator-configured env locally or in an isolated container:

```powershell
cd apps/ai
python -m sku_matching.service_smoke --fixture ../../docs/ai/listing-allocation/ai03/matcher/request-good.json --requests 30 --expect-ready
python -m pytest -q tests/test_sku_matching_service.py
python -m pytest -q tests -rs
```

Container evidence in the progress report uses `--network none --read-only`, 1 GiB/2 CPU/64 PID limits and read-only mounts, with no port publication. It tests both real frozen M2 and missing-artifact fallback. Benchmark numbers apply only to the small authored fixture, not production load or offline held-out quality. All temporary smoke services/containers terminate afterward.

Go HTTP integration, seller/session permissions, live shops, DB writes, production multi-instance/load testing, private-network deployment and online accuracy remain **NOT_RUN** here. Consume fixtures in task 15 and preserve Go's independent ID/scope/revision/conflict checks before storing any suggestion or decision. Stop before AI03-08.
