# Tiki phase status

## Current implementation — guarded create, tracking and shared stock allocation (2026-12-02)

- Current branch: `feat/tiki-product-operations` (renamed from `codex/tiki-product-operations`). Earlier entries below are historical snapshots.
- Product detail and the existing channel wizard share the Tiki configuration, effective channel price, explicit create confirmation, tracking/correlation and common publication history. Local save uses `configuration_only` and cannot schedule a marketplace mutation.
- Migration 118 adds durable publication deliveries, per-listing warehouse scope/baseline and inventory write intents. The worker validates current category/attributes/brand/documents, public media, seller model and pickup warehouse before POST v2.1 create. It requests inactive with explicit initial stock 0, polls tracking, then independently verifies request/product/seller/SKU/price/inactive/zero before mapping. A missing POST response is retained as unknown and is not blindly resent.
- A separate confirmed active-only mutation can open or stop sales only for a verified zero-stock listing outside allocation. Stock uses the existing shared allocation preview/executor, dispatcher, evidence and reconciliation adapters. Commands must match Core version, target and allocation revision (including the exact leased execution step). Increases require recent approved order intake, no backlog/unknown ACKs and an accounted remote decrease. Reserved or ambiguous remote stock is refused. Remote delivery does not modify Core stock.
- Initial supported write scope: one active Core SKU, one seller pickup warehouse, VND integer price, and registered inventory type `backorder`, `seller_backorder` or `cross_border`. Multi-variant options, multiple warehouses, dropship model translation and Tiki-held instock writes remain blocked. Tiki approval is asynchronous, so the combined automatic publication workflow explicitly directs the user to finish Tiki approval/activation before applying a shared allocation plan.
- Executed before the user's request to stop retesting: targeted Go unit suites passed; `go test -tags integration ./internal/modules/tiki ./internal/modules/publications -count=1` passed (29.211s / 4.481s), using an isolated PostgreSQL schema and synthetic HTTP. This includes real shared allocation execution, reserved/stale/freshness guards, unknown-write recovery and no Core stock mutation. Focused publication/product component tests passed (5 tests); generated TypeScript types and TypeScript check passed at that point.
- Added warehouse interaction tests and responsive create/tracking/recovery scenarios at 390/768/1440 px. The final full frontend run and these new browser scenarios were interrupted; no fresh browser result is claimed. Per user instruction, no additional test run is scheduled.
- Local runtime retains existing write gates off (product, inventory and order; price defaults off). Implemented/supported is not live-verified seller permission. No live product/price/stock mutation was performed. Docker rollout completed on 2026-12-02: `docker compose build api web migrate` succeeded, then `docker compose up -d api web` recreated API/web. PostgreSQL and API report healthy, web is running on localhost:5173, and migrate exited 0 after applying 117/118 (database version 118). Existing volumes were preserved. No additional tests were run after the user asked to stop; the web image build includes its standard TypeScript/Vite compilation. Code commit: `11d4a6a`.


## Product operations follow-up — price delivery implemented; create/stock incomplete (2026-11-30)

- Branch: `codex/tiki-product-operations`, based on `feat/tiki-open-api-integration`. Commit `185c8e7` preserves the previous Phase 7 workspace work. This follow-up adds product-detail UI and guarded remote price delivery. Remote publication and Tiki stock allocation are **not complete**.
- Product detail → Kênh bán & quản lý → Tiki and the Tiki channel product drawer now expose the same publication configuration, channel prices, shared multichannel allocation and history. Preserves OctoFlow's utilitarian design, Tabs/Card/StatusBadge/forms and semantic tokens. No new fonts, dependencies or allocation algorithm.
- Migration **117** adds generic `channel_price_sync_jobs`, linked to immutable shared `channel_variant_price_audit`. Optional `TIKI_PRICE_WRITE_ENABLED=true` requires both `TIKI_ENABLED=true` and `TIKI_WRITE_ENABLED=true`; defaults remain off. No local `.env` write gate was enabled here.
- Price saves queue only verified, unambiguous seller/SKU mappings bound to current credentials/generation. Missing mappings retain a blocked local override. The worker independently verifies seller/product/SKU, sends only positive integer VND price through documented PUT `/integration/v2.1/products/updateSku`, and reads detail back. Payloads never include quantity, warehouses or active. Core prices and stock remain untouched.
- Advisory locks and revision/generation checks prevent concurrent or stale delivery. Uncertain results enter `unknown` and block further remote price intents for that SKU. ADMIN + CSRF `POST /api/v1/products/{productId}/prices/{channelId}/{variantId}/reconcile` schedules readback only, never another PUT. Recovery actor/count and attempt count are retained. Shared history exposes pending/verified/unknown and correlation.
- Checks passed: targeted Go suites; `go build -buildvcs=false ./...` (Git ownership prevents local VCS stamping); isolated-schema PostgreSQL test for enqueue, six concurrent workers, exact readback, crash/late recovery, unknown blocking, stale revisions, shared activity/detail and unchanged Core price; existing shared publication/pricing/workflow-gate integration test; seller TypeScript; full seller suite **18 files / 95 tests**; generated types; Vite build; frontend secret policy; `git diff --check`. Vite retains its large main-chunk warning.
- Chrome fixture tests passed at **390/768/1440 px** for opening Tiki configuration, prices and common allocation, without document horizontal overflow. UI tests verify local/remote price messages, stable request keys after ambiguous save responses and STAFF permission propagation. These checks do not establish live seller write permission.
- Deployment requires migration **117 before starting the new API** and coordinated seller/API deployment. Docker remains on the previous build/schema 116. Remote price delivery requires an explicit opt-in after seller/mapping verification; no live Tiki mutation was made.
- Remaining requested engineering: seller-bound category/schema/document/media verification; durable create submission/tracking and identity recovery; verified seller warehouse/Core mapping, quantity semantics, order-freshness/increase guards and allocated-target inventory delivery/readback. Create and inventory refusal gates remain. See [official Product API](https://open.tiki.vn/docs/docs/current/api-references/product-api/#update-variant-price-quantity-active-v2-1) and [create guide](https://open.tiki.vn/docs/docs/current/guides/products/create-new-product-request/).

## Phase 7 workspace follow-up — in progress (2026-11-30)

- Subsequent local configuration: at the user's request, ignored `.env` has `TIKI_ENABLED`, `TIKI_ORDER_IMPORT_ENABLED` and `TIKI_QUEUE_CONSUME_ENABLED` set to `true`. These are server flags, not evidence of a connection or successful import. An already approved current queue may be pulled and ACKed, with eligible orders imported into Core. All marketplace write flags remain `false` because current configuration validation rejects them and their adapters are not implemented.
- Local Docker rebuild: rebuilt `api`, `web` and `migrate`; Compose applied migrations 114–116 successfully and restarted the API/web with the flags above. PostgreSQL and API health checks passed; web and `/health/ready` returned HTTP 200, and anonymous Tiki status returned 401. Before and after migration the database contained 26 products and 37 orders; before migration it had one Tiki connection and zero Tiki listings, and after migration zero queues were approved for consumption. No volumes were deleted. The separate WooCommerce containers remained stopped and the API logged a WooCommerce recovery warning. No live Tiki read or end-to-end order processing was verified by these checks.
- Browser follow-up: local Vite plus synthetic API responses were exercised in headless Chrome at 390, 768 and 1440 px. All six tabs, document horizontal overflow, arrow/Home keyboard navigation and queue approval validation passed; a separate 390 px status-error/retry test passed. The mobile tab bar now hides decorative icon glyphs to remain legible if the externally hosted icon font is unavailable. Desktop screenshots still showed fallback icon text when that font could not load. This is fixture evidence only, not a live seller, production integration or full accessibility audit. Run with `E2E_BROWSER_PATH` and `npx playwright test --config=tiki-responsive.config.ts` from `apps/seller` while Vite is serving port 5173.
- Branch `feat/tiki-open-api-integration`, starting HEAD `a8b5a8a`; preserved the existing uncommitted Phase 7 changes. No commit, deployment, migration, live Tiki request or remote write was made.
- Six-tab workspace reuses the common product workspace/wizard, pricing, inventory, order ingestion and activity history. Tiki catalog mapping and queue controls supply connector-specific evidence. Tiki price overrides and publication preflight are local only; inventory/price/publication/fulfillment writes remain gated by backend capability and the Phase 5/6 evidence gaps below.
- Shared activity includes Tiki audit, durable order receipts and local price audit, with detail and correlation where recorded. Core stock, allocation target, observed quantity/time and drift are kept distinct; aggregates describe only loaded rows and available observations. Order detail retains separate Core and remote financial/payment observations.
- Added Tiki to the common product price manager, refreshed product/channel views on changes and realtime events, refreshed order capability after changes, hid receipt retry from STAFF, and prevented live product/order failures from falling back to fixtures or displaying invented counts. Tiki status failures no longer appear as a disconnected seller. Shared backend still enforces ADMIN and CSRF on mutations.
- Audit: Tiki uses the common dynamic order and report channel lists, contact-enrichment allowlist, shared sync evidence path and generic AI channel data; no AI algorithm or model was changed. The status/queue API exposes verification evidence, not proof of live seller permissions. Official Product API, event-queue and create-request documentation were rechecked; documented endpoints alone do not establish safe seller-specific write semantics.
- Checks: Tiki/channels/transport Go unit tests passed (orders and syncing have no untagged tests); seller TypeScript, generated OpenAPI types, Vite build, frontend secret policy and the full seller suite (16 files, 92 tests) passed. Vite retains the existing large-chunk warning. Tests use synthetic responses, not live Tiki evidence.
- Remaining acceptance work: run PostgreSQL integration tests and migrations 114–116 in an isolated test database, including the new shared activity/ingestion queries; validate real queue, catalog and seller permission evidence; verify completion-driven refresh across actual background workers; extend browser and accessibility checks to live data and non-empty listings. Docker daemon was unavailable here. These omissions and the Phase 5/6 write gates mean Phase 7 is not claimed complete or production-verified.

## Current handoff — Phase 6 shared configuration/preflight (partial; remote publication gated)

- Date: **2026-11-30**. Branch: `feat/tiki-open-api-integration`.
- Starting HEAD: **`036e5d1`** (`feat(tiki): add durable order intake and fail-closed inventory adapter`). Phase 4/5 was committed at the user's request; this Phase 6 follow-up is uncommitted.
- **Phase 6 is not complete end-to-end.** Implemented shared configuration, local price overrides, explicit preflight, shared audit and wizard integration. Remote create/update/price/active submission, publication jobs and tracking/recovery remain gated, not simulated as successful.
- No live Tiki calls, production-write activation, fulfillment mutations, public-schema migration, deployment, commit, push or merge in this follow-up.

### Official documentation checked

Fetched official [create guide](https://open.tiki.vn/docs/docs/current/guides/products/create-new-product-request/), [tracking guide](https://open.tiki.vn/docs/docs/current/guides/products/tracking-product-request/) and [update guide](https://open.tiki.vn/docs/docs/current/guides/products/update-product-information/) again, alongside the Product API reference findings recorded in Phase 5.

- Create: POST `/integration/v2.1/requests`; category/attributes, required documents, publicly fetchable media, seller inventory model and warehouse data must be resolved. Each Core variant can become a separate Tiki product; multiple remote product IDs are not automatically a mapping conflict.
- The guide documents `meta_data.is_auto_turn_on=false` and describes approved requests becoming inactive. That is documentation evidence, not proof of safe seller-specific initial quantities/warehouse scope. The configuration offers an **explicit requested inactive state**, never silently defaults to a verified inactive/zero create.
- A create response `{track_id,state:queuing}` acknowledges intake only. GET `/integration/v2/tracking/{track_id}` tracks progress; track IDs expire after **30 days**. Request approval still does not prove active listing identity, seller ownership or synchronized inventory.
- Content updates use POST `/integration/v2/requests/updateProductInfo` with review; price/active updates have separate updateSku semantics. The v2 guide/v2.1 reference distinction from Phase 5 remains relevant. No combined payload or blind create/replay fallback was added.

### Implemented shared-path changes

- `tiki.PublicationSpec` is typed, bounded **local configuration**, not a raw API body: exact-string category/brand/warehouse/document IDs, attributes, certificate links, media links, operation model, option attributes and requested initial state. Rejects malformed identities, duplicate warehouses, oversized collections, unsafe/private/credential-bearing/query-token URLs and active initialization. URL validation is not a claim that content is accessible, licensed or compliant.
- Core remains authoritative for name, description and active SKU set. `publications.Preview` returns a `tiki_product` projection; effective prices resolve from existing `channel_variant_prices.override_amount` or Core prices as exact strings. No float conversion, currency inference, stock projection into a create payload, or Core overwrite.
- Reused **`publications.Service`**, existing preview/action/list/history endpoints, request-key/version deduplication, `channel_publication_requests`, `channel_publication_attempts` and `channel_publication_evidence`. A local configuration save records **`preflight_failed`**, zero remote attempts and explicit evidence; it does not queue a connector job.
- Migration **116** adds generic `channel_product_publications.configuration`, not Tiki business/product/job tables. Saves/reloads typed configuration through the shared publication collection; failed local Tiki preflight does not overwrite an existing publication fact or attach remote identities. Down refuses to discard saved configuration.
- `publicationworkflows` accepts `tiki_spec`, delegates its Tiki channel preflight to the same publication service and returns field-specific blockers/effective prices. Confirm remains blocked by publication and Phase 5 inventory readiness. A forged/resumed Tiki workflow is refused at connector dispatch too.
- Shared pricing now exposes Tiki and supports ADMIN-audited, revision/idempotency-bound **local overrides only**: positive whole VND, at most 14 digits, no currency conversion. `sync_state=blocked`, `TIKI_PRICE_WRITE_UNVERIFIED`; no remote price, stock or active job is queued. Single-Core-shop and production-channel restrictions remain.
- Existing channel wizard can select Tiki and use `TikiPublicationPanel` to configure, inspect and save locally. Uses existing controls, fonts, spacing and semantic warning tokens; no new visual system/dependencies. Remote publish/active controls are hidden for Tiki. Shared price UI clearly labels local-only saves; field edits clear stale preflight, and ambiguous local-save response retries retain the same request key.
- OpenAPI and generated seller types updated for configuration and exact-string projections. No new Tiki-specific publication endpoint or parallel publication engine.

### Actual checks

| Command/check | Result |
|---|---|
| `go test ./internal/modules/tiki ./internal/modules/publications ./internal/modules/publicationworkflows ./internal/modules/pricing ./internal/transport` | PASS on final code; `publicationworkflows` has no non-integration test files |
| `go build ./...` | PASS on final code |
| `go test -tags integration ./internal/modules/publications ./internal/modules/publicationworkflows ./internal/modules/pricing -run '^$'` | PASS — compile only, no DB assertions executed |
| `go test -tags integration ./internal/modules/publications -run TestTikiSharedPublicationPreflightAuditPricingAndWorkflowGate -count=1 -v` | **BLOCKED**: first attempt lacked `DB_PASSWORD`; second used local Compose PostgreSQL variables without exposing credentials and failed `database unavailable`. No schema was created/applied; public schema untouched. |
| `npm run api:generate` | PASS |
| `npm run typecheck` | PASS |
| `npm test -- src/features/channels/components/TikiPublicationPanel.test.tsx src/features/channels/components/TikiPanel.test.tsx` | PASS, **8 tests** |
| Same UI command plus `src/features/products/components/ChannelPriceManager.tiki.test.tsx` | PASS on final code, **9 tests / 3 files** |
| `npm run build` | PASS; Vite reports a >500 kB application-chunk size warning, not addressed by this scoped change |
| `git diff --check` | PASS |
| In-memory Swagger validation of Tiki/publication schema subset | PASS; does not replace full contract validation |
| `npm run validate:contracts` | **FAIL — pre-existing eBay inventory-location `confirm.const` is invalid for OpenAPI 3.0**; not changed in this task |

New isolated-schema test covers shared configuration/audit/replay, changed-spec idempotency conflict, exact local prices, shared collection reload, workflow confirm refusal and untouched Core stock/listings/remote jobs. It is present and compiled but **not runtime-verified** because local PostgreSQL is unavailable. UI tests use synthetic API responses, not browser E2E/live evidence. Responsive screenshots, real keyboard/focus traversal and visual contrast were not browser-tested.

### Remaining acceptance blockers

1. Apply migrations through **116** in an isolated test database and execute the new integration test, then test concurrent configuration/version changes and migration rollback guards before rollout. Deploy API and generated seller together; older schemas cannot serve the new shared configuration column.
2. Implement seller-bound read-only category/schema/value/brand/document/media and operation-model/warehouse verification. Entering IDs is not that evidence; preflight currently states exactly what is missing.
3. Implement durable submit intent, lease/fencing, frozen configuration/Core/price revisions and tracking/remote-identity recovery in the shared request/job path **before** allowing create. Unknown submission must enter reconciliation; request-key deduplication alone is not remote idempotency.
4. Implement approval/rejection polling and independent seller/SKU/product verification before attaching identities. New listings must remain excluded until Phase 5 allocation gates pass. Do not equate queued/approved with published or inventory-synchronized.
5. Verify quantity-only-safe inactive initialization and separately scoped content/price/active mutations, with audit, bounded retries and independent readback. All those remote writes remain unsupported in this follow-up, including when direct callers bypass the wizard.
6. Phase 5 remains partial. Publication cannot automatically join allocation or publish full Core stock; inventory must use the existing allocation/outbox/dispatcher when its evidence gates are implemented.
7. Order confirmation, packing, fulfillment, production-write activation and later phases remain outside this change.

## Historical handoff — Phase 5 safety boundary (partial; writes blocked)

- Date: **2026-11-30**. Branch: `feat/tiki-open-api-integration`.
- HEAD: **`3739cb4`** (`feat(tiki): fence catalog mapping previews and persist issues`).
- Preserved the substantial uncommitted Phase 4 working tree. Phase 5 changes are also uncommitted; no push, merge, deployment, public-schema migration or production writes.
- **This is not completion of Phase 5.** No safe warehouse/model write scope or scalar inventory interpretation has been established, so no write-capable adapter or successful allocation → remote write → verified readback is claimed.

### Official contract findings (fetched again)

| Official source | Finding / consequence |
|---|---|
| [Product API](https://open.tiki.vn/docs/docs/current/api-references/product-api/#update-variant-price-quantity-active-v2-1) | The reference explicitly documents **PUT `/integration/v2.1/products/updateSku`**, `product_id` or `original_sku`, optional `warehouse_quantities[{warehouse_id,qty_available}]`, optional `seller_warehouse`, `price`, `active`; response `state=approved`. `instock` inventory cannot be seller-updated. This v2.1 candidate must not be confused with the deprecated POST/scalar v2 contract. |
| [Update product guide](https://open.tiki.vn/docs/docs/current/guides/products/update-product-information/) | Single update example still uses PUT **v2**. Batch PUT **v2.1** `updateSkus` explicitly requires the full warehouse array or omitted warehouses get quantity zero. No v2 fallback, partial multi-warehouse payload, replay of out-of-scope quantities, price/status/active mutation or warehouse-membership change has been implemented. |
| [Seller warehouse](https://open.tiki.vn/docs/docs/current/guides/tiki-theory-v2/seller-inventory-v2/) | Seller warehouses carry exact `id`, `seller_id`, active status and requisition/withdrawal type. A catalog warehouse ID or primary flag is not a verified Core mapping or seller-write authority. Tiki fulfillment warehouses are not interchangeable with seller warehouses. |
| [Operation models](https://open.tiki.vn/docs/docs/current/guides/operation-models/) | Seller-held `backorder` models and Tiki-held `instock` have different authority. Seller registration alone does not prove authority for a particular listing/warehouse. |

The earlier v2 method conflict is **not** evidence that no v2.1 write API exists. The current blocking reason is instead `WAREHOUSE_SCOPE_AND_QUANTITY_SEMANTICS_UNVERIFIED`: complete verified seller/product warehouse scope, quantity semantics and safe omission/concurrency behavior are still absent. Shared catalog observations remain available and explicitly unverified; they are not summed or treated as ATS.

### Changes and shared-path boundaries

- Added `tiki.InventoryAdapter`, registered for the exact production Tiki channel in `cmd/server/main.go` through existing `syncing.AdapterRouter`. Connection identity uses the existing single-shop, credentials-bound `Repository.Status`.
- `Push` always returns a typed permanent refusal plus shared `BLOCKED` evidence and the same reason exposed by capabilities. It has no HTTP client or inventory mutation path. Even direct calls, repairs, stale versions and an accidentally enabled registry entry cannot open writes.
- `ReadStock` refuses with `WAREHOUSE_MAPPING_NOT_IMPLEMENTED`; it does **not** turn missing/ambiguous warehouse evidence into a successful zero-unit snapshot. `RepairEnabled=false` closes reconciliation and force-resync write eligibility.
- No new stock ledger, queue, allocator, reservation or POS quota implementation. Existing `allocation_plan.go` requires tracking, mapping, publication and inventory-write eligibility; Tiki tracking remains false and new mappings remain unlisted/excluded.
- Existing `AllocationOrchestrator`, dispatcher/outbox/jobs, attempts/evidence and reconciler remain the only delivery path. The new adapter can expose refusal evidence through those interfaces, but no DB-persisted attempt trace was executed in this follow-up.
- Core order changes still flow through Phase 4 shared inbound/Core/outbox, not a Tiki-to-marketplace bridge. Cross-channel order/POS/receiving/adjustment/cancellation propagation has not been re-executed here.

### Actual checks / evidence limits

- `go test ./internal/modules/tiki ./internal/modules/syncing ./internal/config ./internal/modules/orders ./internal/modules/channels ./internal/transport`: **PASS**. `syncing` and `orders` report **no test files** without the integration build tag; this is not a DB proof.
- `go build ./...`: **PASS** on the Phase 4/5 tree.
- `git diff --check`: **PASS**.
- New unit checks cover explicit refusal evidence, no acknowledgement/readback fabrication, zero/decrease/increase/direct repair refusal, matching capability reasons, environment mismatch, router write/repair policy and independent sibling routing. These use synthetic identity lookup, not a live connection or concurrent dispatcher.
- Existing non-integration Tiki tests (including Phase 4 fixtures) ran in the command above. Phase 4's earlier “not run” entry below is historical; integration-tag tests, migrations 114/115, SQL/crash/concurrency and E2E behavior remain unexecuted.
- No live seller request, warehouse mutation, queue pull/ack or remote stock read/write was made. Documentation fetches do not establish marketplace acceptance. No zero-overselling guarantee.

### Remaining Phase 5 blockers / prerequisites before Phase 6

1. Verify seller/product/warehouse ownership and operation model; persist an explicit complete authorized warehouse scope with connection generation, credential, mapping and capability revisions. Do not infer permission from identity-only catalog mapping.
2. Validate the quantity-only v2.1 contract, omitted-field/warehouse behavior and readback quantity basis against approved seller evidence. If any warehouse is outside authorized scope and cannot safely be omitted, keep the product read-only; do not replay stale values just to form a full array.
3. Implement writes only from shared allocated targets with target/allocation/lease/version supersession fences and atomic final preflight. Retain default-off flags. No Core `on_hand`/ATS fan-out.
4. Add durable Tiki order-backlog/freshness/unexplained-decrease gates on increases, including force-resync; do not reuse other channels' readiness checkpoints. These gates are **not implemented** by the unconditional refusal.
5. Execute isolated DB tests with migrations 114/115, then allocation → job → attempt → acknowledgement → independent observed-state evidence; verify stale worker, timeout/unknown acknowledgement, retry, partial multi-warehouse response and concurrent target change behavior.
6. Execute cross-channel allocation/POS reservation/quota and valid order/cancellation/receiving/adjustment scenarios; show that Tiki outages do not block sibling dispatcher jobs. Unit routing isolation is not sufficient E2E evidence.
7. Keep Phase 6/product publishing and production-write activation closed until the above evidence and explicit rollout approval exist.

## Historical handoff — Phase 4 durable order intake

- Date: **2026-11-30**. Branch: `feat/tiki-open-api-integration`.
- Phase 3 was committed at the user's request as **`3739cb4`** (`feat(tiki): fence catalog mapping previews and persist issues`). That is the starting HEAD for Phase 4.
- Phase 4 is an **uncommitted working-tree change**. No merge/push, public database migration, API/web deployment or live Tiki token/queue/order request was performed.
- Workspace search found no applicable repository `AGENTS.md`; existing project/skill conventions were retained.

### Verified contracts and boundaries

Official pages fetched again for this phase:

| Evidence | Contract used |
|---|---|
| [Event Queue API](https://open.tiki.vn/docs/docs/current/api-references/event-queue-api/) | App-owned queue identity; queue/subscription GET/POST; pull/ack are POST, maximum 100 notifications; ack applies to the previous **whole batch**, not selected successful orders |
| [In-house queue guide](https://open.tiki.vn/docs/docs/current/guides/event-queues/event-queue-for-in-house-app/) | In-house token owns queues; at-least-once notifications and UUID deduplication; empty-pull slowdown; queues/subscriptions may lose events after a prolonged seven-day outage/large backlog |
| [Event types](https://open.tiki.vn/docs/docs/current/guides/tiki-theory/event-type/) | `ORDER_CREATED_SUCCESSFULLY` v1 fires at `queueing`; `ORDER_STATUS_UPDATED` v1 is a notification containing order code/status, not a complete authoritative order |
| [Event model](https://open.tiki.vn/docs/docs/current/guides/tiki-theory/event/) | UUID event ID and seller SID. Notification timestamp type is inconsistent with API examples, so full bytes are preserved rather than inventing a timestamp conversion/watermark |
| [Order API](https://open.tiki.vn/docs/docs/current/api-references/order-api-v2/) | Detail GET v2, explicit `status_histories` include; bounded list discovery by **created** dates and page/limit; updated-date filters are deprecated and are never used |
| [Order item](https://open.tiki.vn/docs/docs/current/guides/tiki-theory-v2/order-item-v2/), [operation models](https://open.tiki.vn/docs/docs/current/guides/operation-models/) | `backorder` is seller-held stock; `instock` is Tiki-held and `preorder` is not available stock; seller confirmation and physical fulfillment are independent evidence |

Catalog/mapping identity and generation fences were inspected from HEAD and code, not inferred from a successful connection. Product IDs remain external variant identities; shared `external_listing_id` means recorded **external SKU**, not product ID. Intake uses external variant ID plus an independent Tiki `external_sku` checked against metadata and current exact Core SKU. A verified mapping can accept a genuine order without being marked `listed`, published, allocation-participating or inventory-write-enabled.

### Implemented flow

1. **Explicit setup, no duplicate creation:** ADMIN/CSRF attaches an existing app-owned, dedicated order queue. Both active v1 order subscriptions and seller SID are verified by GET; foreign or unrelated active subscriptions fail closed. Queue/subscription creation is deliberately **not automated**. Provision them separately using the official in-house-app procedure, then attach their actual identity.
2. Queue approval records actor, queue UUID, seller SID, credential fingerprint and connection generation. Queue identity cannot silently be replaced in place. Same-queue reapproval after reconnect/secret rotation is explicit; a move to another application/queue requires a separate evidence-preserving migration.
3. Reuses `channel_order_poll_requests`, its scheduler/lease/retry/observability worker and connector registry. A one-minute scheduler only enqueues approved Tiki work; it does not create remote resources. Connector execution uses a pinned session advisory lock; receipts use `SKIP LOCKED`, expiry and a unique lease ID, with the existing shared bounded retry delay.
4. Pull uses `ack_id:null`, avoiding implicit acknowledgement of any not-yet-durable response. The entire bounded response and every notification are encrypted and committed, with batch-position-to-receipt membership. Duplicate notifications share a receipt; different content for the same UUID is retained and quarantined, not overwritten.
5. Only after that commit and a complete membership-count check does explicit ack begin. Ack intent is committed as `unknown` first. A short connection/configuration fence covers the bounded ack POST; POST is not blindly retried. On timeout/crash, the next fresh pull rediscovers whatever remains unacknowledged instead of replaying an uncertain old ack token. An ambiguous historical ack remains visible as such; no business-success assumption is used to acknowledge messages.
6. Notifications with unknown type/version, bad identity or foreign seller are also retained in full as encrypted durable receipts/quarantine. Raw payloads and ack tokens never appear in operator API responses or logs.
7. Every retry fetches **latest order detail**. The narrow intake policy currently supports known seller-stock fulfillment models, explicit `is_rma=false`, no split/replacement relation, `backorder` items and seller confirmation (`seller_confirmed` / `ready_to_pick`). Pre-acceptance, waiting/held payment states, unknown states/models, Tiki-held/preorder stock, partial cancellations/withdrawals and RMA/refund structures remain quarantined.
8. Accepted snapshots enter the existing `InboundService` through additive **`ReceiveTx`**, which factors the existing receive implementation rather than duplicating business logic. Receipt lease/generation validation, Core order creation/progress/cancellation and transactional outbox commit together; a business savepoint failure keeps encrypted evidence and durable quarantine without partial Core writes.
9. Shared inbound checks Tiki's server import gate, current server credential fingerprint, exact single-shop tenant guard, approved queue, seller SID and generation, including the generic reprocess path. Connection/channel lock order is aligned with Core inbound. Old credentials, stale generations and expired/replaced receipt leases cannot apply business work.
10. Core lifecycle remains the only stock writer. Multiple lines resolving to the same variant use the existing shared merge/match/idempotency behavior. Canonical event IDs derive from normalized revision/content/generation, not changing retry time or duplicate notification UUIDs. Source remains the existing `polling` enum (queue pull / created-date recovery); no source allowlist bypass or unverified updated-date polling was added.
11. Cancellation-before-create stays durable. Tiki never auto-applies a cached pre-create cancel/progress payload: retry must refetch authoritative detail. Full cancellation requires understood pre-fulfillment history, exact complete Core line matching and shared lifecycle permission. Shipped/delivered/returned history, unknown cancellation history and partial/RMA/refund evidence do **not** become a stock return.
12. Exact external totals/payment observations and bounded contact/fulfillment data use shared external snapshots/lines/payment records, Core contact enrichment and additive shared `order_shipping_observations`. COD `payment.status=success`, prepaid flags and `complete` do not invent a paid/settled Core balance. Core catalog prices are never replaced by external totals.

### Quarantine, recovery and backfill

- Migration **115** adds queue configuration, encrypted batch/receipt evidence, membership, lease/retry state, bounded backfill checkpoints and shared shipping observations. It does not add parallel business-order or stock tables. Down refuses to discard intake/shipping evidence.
- Metadata/receipt/backfill state: `GET /api/v1/channels/{channelId}/tiki/orders?page=1` (STAFF/ADMIN, no PII/raw body/ack token).
- Queue attach/disable: `POST .../tiki/orders/configure`, requiring explicit boolean approvals. Disable works without remote verification. Enabling verifies app ownership/subscriptions; restart never provisions duplicates.
- After mapping/data correction: `POST .../tiki/orders/receipts/{receiptId}/retry` (ADMIN/CSRF). It resets retry scheduling, not validation, and goes through fresh detail plus the same `InboundService`. No force-accept endpoint exists.
- Backfill/recovery: `POST .../tiki/orders/backfill` with idempotent request key and fixed past whole-second RFC3339 bounds, maximum **7 days / 50 pages / 1,000 orders**. Discovery stores codes/receipts and advances the checkpoint in one transaction. Detail is fetched separately before business intake. Missing paging fields, duplicates, changing totals and incomplete final counts do not advance a false completion; moving scans require review/new explicit recovery. Generation changes require reapproval/new recovery.
- Scheduler handles at most ten receipt attempts and one discovery page per connector execution. At 500 outstanding retryable receipts, consumption pauses to drain durable work. Permanent quarantines remain retained and visible for operator recovery.
- The existing Sync Center activity includes Tiki receipt outcomes and shared manual poll jobs. Dedicated retry is used rather than exposing a generic retry that cannot safely identify the receipt.
- Initial historical backfill is an explicit operational action: its window must agree with the merchant's physical stock baseline. No automatic historical stock adjustment, refund/restock or arbitrary Core-order matching is performed.

### Gates and deployment prerequisites

```dotenv
TIKI_ORDER_IMPORT_ENABLED=false
TIKI_QUEUE_CONSUME_ENABLED=false
TIKI_WRITE_ENABLED=false
TIKI_PRODUCT_WRITE_ENABLED=false
TIKI_INVENTORY_WRITE_ENABLED=false
TIKI_ORDER_WRITE_ENABLED=false
```

`order_import` can now be enabled independently of unimplemented marketplace writes. Actual pull/ack additionally requires `TIKI_QUEUE_CONSUME_ENABLED=true` **and** per-queue `enabled=true, consume_events=true` ADMIN approval. Read-only created-date recovery can be approved without queue consumption. Settings/capabilities distinguish configured intake, actual seller-bound order-read evidence and unsupported product/inventory/fulfillment writes.

Apply migrations through **115** and deploy API/generated seller types together before considering opt-in. Production acceptance, database failure/crash/concurrency execution and retention/key-rotation policy remain prerequisites. No local/production environment flags were enabled or edited; shipped defaults remain off. An outage beyond Tiki's retention cannot be claimed fully recovered by a single bounded backfill window.

### Actual checks and remaining risk

- `go build ./...`: **PASS** during implementation (compilation only, not a database/marketplace acceptance test).
- `npm run api:generate`: **PASS**; new endpoint/shared canonical contracts and seller API bindings are generated.
- Added synthetic tests for acceptance/quarantine, stable IDs/exact values, cancellation/refund boundaries, missing paging fields, complete-batch-before-ack, ambiguous ack recovery, unknown notifications, mapping repair via shared inbound, repeated processing, stale lease/generation, stock/outbox ownership and bounded created-date recovery.
- **Tests have not been run**, respecting the user's instruction. Neither PostgreSQL migration/runtime queries nor a real seller integration is claimed accepted. The existing eBay full-OpenAPI-validation blocker is not changed.
- No queue/subscription provision, pull, ack, live order backfill or production write was executed by the assistant. Only official documentation was fetched.

## Historical handoff — Phase 3 catalog mapping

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
