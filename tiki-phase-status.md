# Tiki phase status

## Current handoff — Phase 3 catalog mapping

- Inspected: **2026-11-30**. Branch: `feat/tiki-open-api-integration`.
- Starting HEAD: **`9ad0cf2`** (`feat(tiki): normalize read-only marketplace observations`); starting worktree was clean.
- Phase 3 changes are **uncommitted**. No push, merge, production deployment or public-schema migration was performed.
- Scope: complete catalog → canonical observations → durable preview → corrections → guarded confirm → shared listings/metadata/issues → audit/refetch.
- No Core import/create path was connected: existing Core products/variants are the only mapping targets. No order ingestion, publication, allocation opt-in or inventory writer was enabled.

### Verified foundations and official contracts

HEAD/diff, the Phase 2 ledger below, Core product/version triggers, channel listing constraints, shared workspace/issues/capability readers and Tiki connection code were inspected directly.

- Positive Tiki product IDs stay exact strings; Tiki SKU, seller `original_sku` and Core SKU remain separate. Matching is case-sensitive/exact; no name guessing, trimming to find a match, Core SKU rewrite or automatic identity reassignment.
- Shared uniqueness remains `(channel_id,variant_id)`, `(channel_id,external_sku)` and the existing non-null `(channel_id,external_variant_id)` index. Tiki metadata also enforces `(channel_id,remote_product_id)` and listing identity equality.
- Phase 1/2 had **no generation fence**. Credential fingerprint and row locks alone were not treated as a version. Migration **114** adds a monotonic generation and fences reconnect/status/credential/seller changes, with durable `verification_lost` issues. Earlier unfenced verification is invalidated once on migration.
- Core snapshots include product/variant row content and existing product sync versions; mapping snapshots include listing/metadata row content and PostgreSQL row revisions, not inventory balances masquerading as catalog versions.
- Official [Product API](https://open.tiki.vn/docs/docs/current/api-references/product-api/), [scopes](https://open.tiki.vn/docs/docs/current/getting-started/scope-of-access/) and [common exceptions](https://open.tiki.vn/docs/docs/current/api-references/commons/common-exceptions/) were fetched again for this phase. Confirmed v2.1 catalog `include=inventory`, v2.1 detail plural `includes=seller,inventory,images`, v2 `findBy?original_sku=...`, product scope, bounded page/limit envelope and 429 handling. There is no assumed legacy endpoint/auth fallback.

### Preview/confirm and recovery contract

1. Token acquisition/renewal retains the existing connection guard. Catalog, detail and findBy network calls then run **after its transaction commits**. No catalog scan holds product/listing locks.
2. Full scan retains the 200-page / 10,000-product cap and rejects duplicate product IDs, missing/empty intermediate pages, changing totals/page metadata and final count mismatch. Any failed scan aborts without a disappearance sweep or partial mapping writes.
3. `POST .../tiki/mappings/preview` records a five-minute preview in `tiki_mapping_previews`: shop/channel/seller/credential generation, credential fingerprint, exact remote observation digest, Core/mapping state digest, snapshot time, expiry and report. Preview/audit evidence is allowed; it does **not** create mappings, clear verification, create Core products or touch stock.
4. Preview includes valid/previously mapped candidates, missing/duplicate SKUs, conflicting remote/Core identities, inactive/unknown remote state and lost-verification warnings. Inactive/unknown identity can be mapped without activation; its unresolved state is retained as an issue.
5. Confirm reloads the stored fingerprint, checks generation/TTL, re-scans, verifies every candidate with findBy and seller-checked detail, and repeats the complete scan to detect catalog movement during validation. Known catalog active state must agree with detail; catalog unknown stays unknown, not an inferred active value.
6. A short final transaction rechecks tenant/connection generation, Core/mapping digest and TTL under table/connection locks, then atomically writes listings, metadata, durable issues, audit and the confirmed result. Changes require a **new preview**, never an identity overwrite. No HTTP calls occur under these final locks.
7. Repeated successful confirm returns the recorded result with `replayed=true` and makes no mapping/audit changes or new catalog calls. It is historical confirmation, not a new claim of remote freshness. A changed connection generation still rejects replay.
8. `tiki_mapping_issues` retains reason, correction/retry instructions and first/last seen/resolution timestamps. A successful complete confirm resolves corrected issues and reopens remaining ones atomically. Failed/partial scans leave previous issues and mappings intact.
9. SKU/identity conflict, missing remote product and inactive Core target invalidate shared listing verification and clear sale/stock projections using the shared listing lifecycle semantics, without deleting Core or rebinding the identity. If a legacy listing had allocation membership, its delist is recorded through the existing membership outbox rather than silently stealing/reallocating stock.
10. Correction is performed through the existing Core/Tiki catalog management, followed by another preview/confirm. There is deliberately no force-reassign, remote SKU mutation or new Core-import endpoint. Conflicting identities must be restored/reconciled, not automatically repointed.

Tiki API calls have no atomic snapshot token. Double scanning and independent identity probes detect observed movement but cannot promise that Tiki will not change after the final response; timestamps are observations, not a distributed transaction guarantee.

### Shared workspace and ownership

- Reuses `channel_listings`; confirmed identity is `external_verified_at`. New mappings remain `allocation_state=excluded`, `listed=false`. Mapping is **not** publication or inventory activation, even when remote metadata says active.
- Shared product workspace reads Tiki metadata for observed active/inactive/unknown state, separate from `publication_state=not_exported`; it exposes verified/pending/conflict mapping and catalog states. Identity issues appear in shared mapping status, issue pagination/counts and product `needs_attention`.
- Generation changes revoke stale verification/capability evidence; SKU/visibility issues never preserve eligibility from an older observation.
- Shared capability/action gates are unchanged: Tiki map/read is separate from unsupported product/inventory/order writes. Inventory tracking/write/allocation readiness is not granted by successful mapping.
- Core name/price/SKU/variant creation, `on_hand`, reservation and other channels are not catalog-owned and are not modified.
- The seller UI loads durable issues through the existing shared mapping endpoint. After confirm/recovery it refetches issues and capabilities, notifies the parent to refresh channel counts, and invalidates shared product rows/counts through an additive `refreshRevision` prop without remounting the workspace.
- OpenAPI describes preview/confirm, exact-string generation, TTL, candidate state/warnings, replay and shared issue recovery text. Seller types use regenerated `TikiMappingReport` / `TikiMappingCandidate`.

### Checks actually performed before the stop-testing instruction

- `go test ./internal/modules/tiki ./internal/modules/channels ./internal/transport ./internal/config -count=1`: **PASS**.
- `go test -tags integration ./internal/modules/tiki -count=1`: **PASS**, 14.510s, isolated schemas and synthetic HTTP responses.
- The integration test covers preview non-mutation, repeated confirm, stale Core/mapping versions, edits during remote calls, expiry, reconnect generation, incomplete scans, changed/duplicate SKU, complete disappearance, durable shared issues/recovery, inactive/unknown, no Core creation/stock mutation and token-free audit.
- Remote fixture callbacks use `NOWAIT` locks to prove connection/listing transactions are not held over catalog/detail/findBy requests.
- `npm run api:generate`: **PASS**.
- `npm run typecheck`: initially reported old Tiki mapping test fixtures missing the new required fields. Those fixtures and their shared-mapping mocks were updated, but **not rerun**.
- The final generation-issue migration changes, warning cleanup and UI test updates were made after the last passing integration run. **No test/build/typecheck was run after the user's instruction “không cần test”.** Do not interpret the earlier results as final-tree acceptance.
- The independent eBay `confirm.const` full OpenAPI validation blocker from Phase 2 is not changed or claimed fixed.

### Handoff limits

- Migration 114 must be applied before running the updated API. It has been exercised only in disposable schemas before the final edits; no user/public database upgrade was run.
- Final-tree tests remain unexecuted at user request; migration, API/web and generated types should be released together only after an explicitly approved check.
- Real seller acceptance remains unperformed. No live Tiki token/catalog/probe or production write was requested or performed.
- Stored previews/audit are retained for evidence; no automatic retention purge is added here.
- Phase 3 is catalog management only. The older Phase 2 list of future order/event-queue work below is not authorization to implement it.

## Historical handoff — Phase 2

- Inspected: **2026-11-29**.
- Branch: `feat/tiki-open-api-integration`.
- HEAD: **`7a290508da60b85a2d6c8fc3329d53c923ce4236`** (Phase 1).
- Phase 2 is an **uncommitted working-tree change** on that HEAD. No merge, push or production rollout was performed.
- Outcome: read-only seller/catalog/warehouse/order evidence normalization, with existing canonical order and shipping contracts reused.
- No order intake worker, event queue setup/ack, reservation, deduction, allocation, product publication or marketplace writer was enabled.
- No live seller acceptance test was performed. Documentation and synthetic fixtures are not marketplace acceptance.

## Phase 1 reassessment

Verified from `tiki/{client,model,repository,mapping}.go`, config, transport guards and the executed isolated PostgreSQL tests, not solely the older integration report:

| Foundation | Current evidence / limit |
|---|---|
| Credentials | Basic client credentials, form grant, strict token lifetime/type, no refresh-token fallback; encrypted at rest with shop/channel/seller/credential-fingerprint AAD |
| Identity | Seller ID must match configured seller, nonempty name, `active=1`; missing/null/0/unknown active cannot establish identity |
| Tenant | Exactly one Core shop, `shops` SHARE lock, channel/shop equality and Tiki production identity checks; multiple shops still fail closed |
| Renewal/disconnect | Connection row locks; eight concurrent fixture reads renew once; disconnect removes encrypted token and prevents reuse |
| Failure atomicity | Nested transaction rolls back callback writes on identity/auth failure; tested with audit evidence |
| Permissions | Existing session/RBAC/CSRF tests pass; no route guard removed |
| Generation/version | **Absent.** Credential fingerprint and locks are not a reconnect generation or durable worker fence. No claim of stale-worker/reconnect safety |
| Migration | Existing migration 113 Up/Down executed successfully in an empty disposable schema; no migration edited or added |
| Live acceptance | Not performed; seller permissions and real payload variations remain unverified |

Docker Desktop and only the local PostgreSQL service were started for isolated-schema tests. No API/web container was rebuilt or started for this phase, and the public schema was not reset/reseeded. Test schemas were cleaned up by the existing harness.

## Shared contracts inspected before implementation

| Existing contract | Decision |
|---|---|
| `products.Product`, `Variant`, `ProductMedia` | Core-owned name/price/currency/media. Remote catalog is not a command to these services; images remain references and are not downloaded |
| Pricing / publication / channel listing contracts | No pricing or publication commands. Existing confirmed SKU mapping uses shared `channel_listings`; new mappings remain allocation-excluded |
| `syncing.ChannelStockSnapshot`, `ReconciliationSnapshot`, `StockReader` | These imply an interpretable stock basis. Ambiguous Tiki warehouse quantities must not implement these interfaces or become repair/ATS inputs |
| `orders.CanonicalOrderEvent`, `CanonicalOrderLine`, `ValidateCanonicalOrderEvent` | Reused unchanged for the pure order projection, including exact decimal strings, external IDs, existing source allowlist and quantity limits |
| `orders.UnifiedShippingDetails` | Reused with raw remote state and `DeliveryStatus=unknown`; no physical or Core lifecycle success inferred |
| `ExternalOrderSnapshot`, `PaymentObservation`, Lazada/WooCommerce adapters | Existing write-side persistence/receive paths are not called by Tiki normalization |

The only additive shared model is `channels.RemoteObservation` / `RemoteField`, with `ValidateRemoteObservation`. It is an allowlisted source-path evidence map, not a second product/order/inventory framework. It records source, observation time, verification, field kind, units, semantics and `missing` / `null` / `value`. Values are exact text, so empty string, false, zero, signed quantities and decimals stay distinct.

Existing shared Core schemas, validators, enums and inbound source allowlists are unchanged. The new evidence model and Tiki read responses are described in OpenAPI; seller types consume the regenerated definitions.

## Remote-to-canonical ownership and validation

| Remote source | Projection | Validation / ownership |
|---|---|---|
| Seller `id`, `sid`, `name`, `active`, `operation_models` | Seller identity plus shared evidence | Positive decimal IDs are strings, up to 32 digits; SID is deprecated metadata. Operation models do not grant write capabilities |
| Product `product_id` / detail `id` | Existing Tiki product identity and evidence | Keep separate from Tiki `sku` and seller `original_sku`; conflicting IDs fail closed |
| Product grouping/type/name/SKUs | Evidence including master/super references | Zero grouping reference is a no-parent sentinel. No Core product/variant creation or name overwrite; no name-based mapping |
| `active` | Nullable legacy display plus exact presence evidence | Missing/null is unknown, 0 remains 0; values other than 0/1 are unverified and never enable a listing |
| `price`, optional `currency` | Exact decimal string plus evidence | 16 integral / 4 fractional digits, no exponent/float/negative customer price. Documented catalog payload omits currency; price remains currency-unverified |
| Thumbnail/images | Allowlisted URL, image ID and position evidence | Max 100 entries; HTTP(S), no userinfo/query/fragment. Never downloaded, embedded as HTML or copied to Core media |
| Inventory type / fulfillment model | Raw, unverified enums | Seller registration names and order fulfillment enums are not interchangeable |
| Warehouse IDs and all four quantity fields | Per-warehouse evidence, unit `units`, unverified Core meaning | Missing/null/zero and negative reserved values preserved. No sum, subtraction, clamp, Core warehouse mapping, `on_hand` or ATS |
| Order `code`, item IDs and product IDs | Existing canonical external identities | Item IDs unique; each item seller must match connection; quantity integer 1..2^31-1 and shared cumulative limit. Tiki SKU/seller product code stay in evidence, not Core SKU |
| Order invoice / item invoice | Shared decimal-string observation fields | Customer subtotal/discount/shipping/grand total and unit/row amounts reused directly. Signed seller fees/income remain evidence, not customer payment or Core catalog price |
| Order currency | Explicit caller-established currency | Missing source currency is recorded as missing. If supplied remotely it must agree with caller context; missing caller currency fails. No default from locale |
| Payment | Canonical status `unknown`, raw method/status/prepaid evidence | Even COD `status=success` is not receipt or settlement proof. `AmountPaid` / `AmountDue` are not invented; collectible amount stays evidence |
| Shipping / delivery / warehouses / store | Shared shipping view plus evidence | Carrier/tracking/raw state and delivery flags/times retained; physical status remains unknown. No allocation or fulfillment action |
| Order created/updated/payment/delivery times | UTC RFC3339 from documented UTC+07:00 strings | Strict order timestamp format; invalid dates and reversed created/updated sequence fail. Catalog timezone is not independently specified, so its timestamp text is unverified |
| Order lifecycle / unknown statuses / RMA | `updated` observation with empty `LifecycleTarget` | Known and unknown statuses cause no Core transition. Unknown status marked unverified. RMA flag does not invent a refund, restock or cancellation |
| Customer, address, contact and unrecognized fields | Omitted | No raw order body or customer PII retained in normalized output; errors never echo payloads or secrets |

### Read-path wiring and bounds

- Existing catalog page, complete catalog scan, product detail and SKU confirmation now normalize before returning.
- Detail seller/ID checks still run before accepting the product; original SKU is not synthesized when absent.
- Existing explicit mapping confirmation retains sanitized inventory fields and adds observation provenance inside `tiki_listing_metadata.remote_inventory`. There is no migration or backfill; older rows have no new observation until a later explicit confirmation.
- `NormalizeOrder(raw, NormalizationContext)` is pure and applies the shared canonical validator. `Repository.OrderObservation` fetches a single detail under the existing tenant/connection lock. There is **no new order HTTP endpoint, scheduled poller, registered inbound adapter or call to `InboundService.Receive`**.
- Existing HTTP response cap: 4 MiB. Product/seller cap: 64 KiB. Order cap: 256 KiB. Collections: 100 entries. Individual evidence values: 2,048 bytes. Evidence map: 4,096 fields.
- Full catalog scan remains capped at 200 pages / 10,000 products and rejects missing pages, duplicates, changing pagination and final count mismatch. A single UI page does not claim scan completeness. `findBy` must return a complete first/only page.
- Raw product fields are discarded after projection; unknown inventory fields are removed before metadata persistence. Only bounded allowlisted evidence is retained.

### Tiki browser wire correction

Tiki `price` is now `string | null`; warehouse IDs and quantity fields are strings. The former hand-written numeric browser type could round exact values. OpenAPI/generated types, `api/tiki.ts` and `TikiPanel.tsx` were updated together; the UI displays the exact value and no longer asserts VND without currency evidence.

This changes **Tiki-specific** numeric display fields, not shared Core money/stock fields. Deploy API/web together; any untracked external consumer expecting numeric Tiki fields must migrate. There is no numeric compatibility fallback that silently rounds money. Evidence is additive and is authoritative for presence distinctions that the old display fields cannot represent.

## Official evidence matrix

All links below were fetched and inspected **2026-11-29**. They are documentation contracts, not verified live seller behavior.

| Source | Verified contract / uncertainty |
|---|---|
| [Client credentials](https://open.tiki.vn/docs/docs/current/oauth-2-0/auth-flows/client-credentials/) | `POST /sc/oauth2/token`, form `grant_type=client_credentials`; no refresh token for this flow |
| [Token endpoint auth](https://open.tiki.vn/docs/docs/current/oauth-2-0/auth-flows/token-endpoint-auth-method/) | Client must be configured for Basic vs body auth; no silent fallback |
| [Access token](https://open.tiki.vn/docs/docs/current/oauth-2-0/tokens/access-token-%ef%bf%bc/) | Protected resources require the access token; expiry is authoritative. Actual in-house-app permissions still need seller acceptance |
| [Scopes](https://open.tiki.vn/docs/docs/current/getting-started/scope-of-access/) | `product` for catalog, `order` for orders; `inventory` is for seller inventories, **not** updating stock. Legacy `all` is deprecated |
| [Seller API](https://open.tiki.vn/docs/docs/current/api-references/seller-api/) | `GET /integration/v2/sellers/me`; `active` 1/0, deprecated SID, operation-model registration. Legacy header examples say `tiki-api`; OAuth path uses Bearer and no legacy fallback |
| [Product API](https://open.tiki.vn/docs/docs/current/api-references/product-api/) | Deprecated v2 listing/detail, documented v2.1 multi-warehouse successor; listing `include=inventory`, detail plural `includes`; findBy example uses v2 and string original SKU despite Integer parameter table |
| Product API examples | `data`/`paging` pagination; listing sample lacks active/currency; IDs, grouping, images and four warehouse quantities; sample includes negative reserved values. No verified Core ATS interpretation |
| [Order API](https://open.tiki.vn/docs/docs/current/api-references/order-api-v2/) | `GET /integration/v2/orders/{code}`; listing page/limit; timestamp `yyyy-MM-dd HH:mm:ss` is UTC+07:00; updated-date filters deprecated in favor of event queues; missing detail can be HTTP 400 |
| [Order model](https://open.tiki.vn/docs/docs/current/guides/tiki-theory-v2/order-v2/) | Customer invoice versus signed seller statement, COD/payment ambiguity, fulfillment types, shipping/delivery/store/warehouse fields; currency absent from documented sample |
| [Order item](https://open.tiki.vn/docs/docs/current/guides/tiki-theory-v2/order-item-v2/) | Product identity and nonunique seller code, purchased units/price/row total, inventory model at purchase, confirmation and requisition semantics |
| [Order statuses](https://open.tiki.vn/docs/docs/current/guides/tiki-theory-v2/order-status-v2/) | English/Vietnamese aliases and operation-dependent states; no Core lifecycle or financial inference in this phase |
| [Operation models](https://open.tiki.vn/docs/docs/current/guides/operation-models/) | Instock/backorder/preorder location meaning, registration versus fulfillment enum differences, confirmation/delivery/payment responsibilities |
| [Common exceptions](https://open.tiki.vn/docs/docs/current/api-references/commons/common-exceptions/) | `errors[]`; 400/401/403/405/406/429/500/503; documented ceiling **200 requests/sec/seller**. Docs also say do not retry 4xx generally; existing client explicitly treats 429 as bounded retryable and stops 401/403 |
| [Update product guide](https://open.tiki.vn/docs/docs/current/guides/products/update-product-information/) | v2 PUT `updateSku` with warehouse quantities conflicts with deprecated v2 reference POST/scalar contract; v2.1 batch omission may zero omitted warehouses. No write probe performed |
| [Event queue API](https://open.tiki.vn/docs/docs/current/api-references/event-queue-api/) | Max 100 events, previous-batch `ack_id`, queue creation/subscription/pull/ack mutations. Recorded as Phase 3 prerequisites only; none implemented or invoked |

## Tests actually executed

No further test reruns after the user's instruction to stop retesting.

| Check | Actual result |
|---|---|
| Phase 1 focused `go test ./internal/modules/tiki ./internal/config ./internal/transport -count=1` before edits | PASS |
| Final `go test ./... -count=1` | PASS |
| `go vet ./...` | PASS |
| `go test -tags integration ./internal/modules/tiki -count=1` with `APP_ENV=test` and local PostgreSQL | PASS, 7.322s on final run; fixture requests only |
| Existing migration 113 Up/Down test in disposable schema | PASS as part of the integration command |
| `sqlc compile` | PASS |
| `npm run api:generate` | PASS; regenerated tracked types |
| `npm run build` | PASS after updating the numeric display consumer; existing large-chunk warning remains |
| `npm test` | PASS: 13 files / 81 tests reported at that working-tree state, before final test-file consolidation; not a claim that all final tests ran |
| `npm test -- TikiPanel.test.tsx` | PASS: new exact decimal/warehouse display test before consolidation; four existing tests were subsequently retained alongside it, with no rerun per user instruction |
| `npm run check:secrets` | PASS: 416 source / 11 built bundle files checked |
| `npm run validate:contracts` | FAIL on the pre-existing two eBay `confirm.const` OpenAPI 3.0 schema errors; no Tiki error reported |
| Tiki-only OpenAPI 3.0.3 validation using installed Swagger Parser on an in-memory document | PASS: both changed read paths and all four referenced schemas |

Coverage added: 32-digit IDs, values beyond JavaScript safe integer, fractional/signed/zero money, seller-ID binding, source/currency validation, UTC+07:00, missing/null/empty/false/zero, missing/unknown active, negative/ambiguous warehouse quantities, duplicate warehouses, unknown lifecycle/payment evidence, RMA without refund inference, malformed dates/URLs/numbers, oversized payloads and PII canaries.

The PostgreSQL test compares Core products, variants (including prices), inventory balances and order/reservation/inventory-command/adjustment/sync-event counts before and after normalized reads and explicit mapping confirmation. These remain unchanged. Existing complete-scan and tenant/concurrency/auth-rollback/disconnect tests also pass. This is isolated fixture evidence, not a production data assertion.

## Blockers and Phase 3 entry conditions

1. Obtain explicit approval and real-seller read acceptance, including seller ownership, effective scopes, exact payloads, currency and operation models. Do not use fixtures to mark a capability live-verified.
2. Add a durable connection generation/version fence before asynchronous work. Bind queued jobs, deduplication and results to shop/channel/seller/generation; test reconnect, disconnect, credential rotation and stale-worker races.
3. Design durable event-batch receipt and idempotency before any queue acknowledgment. Preserve the whole batch before ack; recover ambiguous create/subscription/pull/ack results. Do not use deprecated `updated_at` filters as a reliable watermark.
4. Explicitly design which order observations may become shared Core commands, with verified mapping, split/cancel/RMA/payment semantics and existing inventory-version/reservation guards. The Phase 2 `updated` projection and raw-body-derived event ID are **not** an ingestion/idempotency policy.
5. Retain the single-shop restriction until shared authentication actually supports tenant membership. A supplied shop ID is not authorization.
6. Establish warehouse mapping and operation-model-specific quantity semantics before implementing `StockReader`, reconciliation or any writer. Resolve method/version/payload conflicts; protect omitted warehouses and require versioned writes/read-back.
7. Resolve the independent eBay OpenAPI validation defect before claiming the entire contract pipeline is green.
8. Coordinate API/web deployment for the corrected Tiki exact-string fields; no rollout is included here.

Phase 3 has **not started**. All existing order-import/product/inventory/order write gates remain disabled/unsupported; production writes have not been activated.
