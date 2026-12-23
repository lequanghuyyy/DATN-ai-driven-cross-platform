> Product-only workflow (migration 142): the combined catalog → order → readback
> sequence below applies only to legacy sessions with an explicit order window.
> `CATALOG_ONLY` uses catalog capabilities and pages exclusively, does not create
> `onboarding_order_captures`, and never checks order endpoints or receipts.
> Related-order preview has isolated leased pages and grants no intake authority.
> See [RELATED-ORDERS-API.md](RELATED-ORDERS-API.md).

# AI03-10: common scan and write authority (v1.0.3)

This layer uses the working-tree AI03-08 session/lease service and AI03-09 v1.0.3 order inbox/capture. It stages observations only. `ONBOARDING_ENABLED` remains false by default. The server registers Shopify (AI03-11), WooCommerce (AI03-12) and Lazada (AI03-13) reader implementations when their connectors are enabled. Acceptance status is recorded per task. Tiki retains `ADAPTER_NOT_READY` without marketplace IO until its reader task is implemented.

## Reader v1 contract

`NativeReader` in `scan_model.go` exposes capabilities, catalog page, variant detail, order page over a UTC interval, and order detail. Every call receives the exact shop, session, scope, channel, platform, environment, stable external account, connection generation, session revision and identity hash. Implementations must reuse native clients/credential stores; they must not call mapping importers, publication, reconciliation, stock adjustment, queue ACK or business-order import as part of reading.

Capabilities must explicitly attest catalog, variants, orders, detail and family coverage. Draft support is reported independently: absence of a draft capability does not prove no drafts exist. `CatalogPage.Total` counts flattened variants, not products; `ProductTotal` can attest product cardinality. Each product supplies `FamilyCoverage` with expected child variants and an explicit completion marker. Missing SKU, unverified currency and unknown stock retain observations with review reason codes. Empty pages require explicit pagination/interval proof.

IDs and original SKU remain strings. Price is a decimal string. Stock is an observation, never an opening balance or an allocation target. Raw fields are a small typed allowlist; source credentials and customer/order payloads are not accepted into catalog raw JSON. Normalized snapshots include source UTC, last-seen UTC, immutable fingerprint and exact run identity. A failed or retried run is retained. The current scope points to one run; the read API projects stale status when revision, generation, identity or connection status has changed.

## Capture and checkpoint sequence

1. Production uses `NewScanSessionService`: the create transaction installs controls and freezes the legacy roster for all selected connections before the session ACK. Old queued jobs are therefore fenced before the first scan-worker tick, even if no native adapter is ready. Session creation performs no native read and no order capture. The original `NewSessionService` remains the AI03-08 lease-only constructor for legacy page readers/tests; common-reader `ProtectScan` also fences those older sessions before reading. AI03-09 `BeginCapture` commits before capabilities or the first remote catalog read; `ProtectScan` then creates the source run in a short lease transaction.
2. Each catalog page is read outside a transaction. The AI03-08 checkpoint transaction writes snapshots, family/page proof and job cursor together. Duplicate variant identity (also across products), cursor loops, missing pages, changing totals/token/capabilities and incomplete families fail that source.
3. The native order walk commits AI03-09 inbox/cursor and AI03-10 page proof atomically. A crash before the independent job checkpoint resumes the already committed capture cursor. Page proof is bound to capture cycle, UTC interval and source; terminal page proof is required for staging completion.
4. Refresh the event target, reread pending order details, and finish the observed AI03-09 cycle. New arrivals require another native page/detail cycle, capped at three restarts per run. Before the final job checkpoint, recheck capture identity/revision/cycle, all registry blockers, native receipts and latest inbox sequence under account serialization. An old boolean cannot seal a newly arrived event. `TakeoverEligible` stays false.
5. Fail only the source; successful sibling runs remain readable. Explicit source retry requires admin/shop permission, matching revision and an idempotency key, retaining old runs. Global resume/retry that changes the session revision starts fresh runs for all sources instead of mixing epochs.

Limits: four page tasks and four native calls globally, four workers for detail pages, 100 catalog variants/orders/details per page, 100,000 catalog observations, 2,000 job checkpoints, 4 MiB catalog page, 1,024-byte native cursor. Three attempts per native call; exponential jitter and bounded Retry-After; 401/403 stop. Authorization, lease and generation are checked before every native call/retry. Worker page budget is 10 seconds; session lease heartbeat is independent. Readers must honor cancellation. No database transaction spans remote IO.

## Write authority and audited paths

Migration 129 creates channel controls and per-variant permissions independent of allocation membership. `READ_ONLY`, `IDENTITY_APPROVED`, `IMPORT_ONLY`, `BLOCKED`, `PARTIAL` all deny writes. `ACTIVE` requires identity approval plus a separate immutable activation approval bound to channel, variant and generation. Newly activating must use the current captured generation/account. This task exposes no approval/activation API; approval records in tests are authored future-task authority.

Migration installation enrolls no channel. The explicit production scan request freezes only existing operational listing tuples with a verified mapping and an acknowledged push (`pushed_version > 0` and `pushed_at`). Merely having an inventory target, positive remote stock or `allocation_state` is not an approval. Explicit per-variant permission overrides a legacy grant. Grants do not reseed on retry or later import, and require the same listing/channel/variant/external IDs/SKU. Same-account credential refresh preserves already adopted writes; replacement seller, environment or disconnected account is fenced. Scan and preview generations remain strict. Cancellation does not grant new write authority.

| Path | Enqueue/state guard | Final side-effect guard |
|---|---|---|
| Dispatcher and old resync jobs | `sync_events`, `sync_jobs` triggers; manual resync and retry services | Dispatcher exact listing gate, `pushWithPermission`, AdapterRouter and native client |
| Scheduled inventory poll/reconcile | Poller/Reconciler skip denied targets; queue triggers | `pushWithPermission`, AdapterRouter, native client before every mutation/retry |
| Allocation and automatic Core catch-up | Plan activation and execution-step triggers, `planWriteAllowed`, automatic plan filtering | `pushWithPermission`, AdapterRouter and native client |
| Membership and publication allocation | `RecordMembershipChange`, listing target/membership trigger, publication request/workflow queue triggers | Listing guard on state/identity/target changes; downstream publication/inventory gates |
| Manual/scheduled price | Pricing Set/Reconcile, price-job trigger | Tiki price worker durable target binding and client hook; Shopify/Woo/Lazada product jobs bind the whole product |
| Shopify product sync/lifecycle/sandbox export | Product/publication/workflow queue triggers | Product job/export entry binds Core product; GraphQL mutation and staged media upload recheck |
| Woo product sync | Product/publication/workflow queue triggers | Product job binds whole product; each HTTP POST/PUT rechecks |
| Lazada product/variant sync and image preparation | Product/variant/publication queue triggers | Publisher/image-preparation entry binds product; native API POST and image upload recheck |
| Tiki product publication and inventory intent | Publication and durable inventory-intent queue triggers | Publication worker/inventory adapter target binding; each native HTTP mutation rechecks |

`writegate.Bind` cannot broaden a parent target or replace its database authority. Listing, variant, channel and parent product must agree; product-wide jobs require all child variants to be allowed. A late revocation blocks the next HTTP attempt, including retries internal to a native client. It cannot retract a request already dispatched. Denied queued jobs are parked rather than sent; ambiguous durable requests retain their unknown/reconciliation state.

Shopify releases the rate permit for a denied mutation and explicitly closes each completed attempt, including failed metrics and retry paths. Authority classification ignores GraphQL comments/BOM/string literals, checks all definitions and treats unknown operations as requiring write authority. Sandbox exports keep the Core UUID separately from their remote custom identifier; every product gets a child context from the original parent.

Woo/Tiki mapping invalidation locks the exact listing, checks authority while it is still active, records the delist membership event/revision, then invalidates the mapping in the same transaction. `RecordMembershipChange` accepts an exact listing target for these calls. There is no general exemption for `OpDelisted`: blocked/new listings and legacy reactivation remain fenced.

Dispatcher startup only clears expired lease metadata. It preserves `next_attempt_at`, retry counters and payload/target, so a restart neither bypasses retry scheduling nor fails enqueue guards on a previously queued read-only target. Normal due-job processing parks blocked jobs and continues permitted channels; future retries and unexpired leases remain unclaimed. Startup database errors still propagate.

Ordinary Core business stock events are retained: the trigger does not reject stock/order business events. Scanning creates no balance, mapping, allocation target, membership or stock outbox event. Existing unmanaged channels keep native runtime guards and behavior. OAuth, connector verification/webhook subscription management and order fulfillment remain their existing separate flows; the scan does not invoke them.

## Images

`ONBOARDING_IMAGE_HOSTS` is an exact HTTPS hostname allowlist; empty means deny all. `safeimage` rejects credentials, non-443 ports, IP literals, private/special IPv4/IPv6, mixed public/private DNS answers and DNS rebinding. It resolves and pins a checked IP on each connection, disables proxy/cookies and rechecks every redirect (max three). Bounds: four requests, 8-second overall admission/DNS/HTTP budget, 8 MiB, 16 million pixels, 8,192 per dimension; only matching JPEG/PNG MIME/sniff/decode succeeds. Catalog work downloads at most eight images per page within its cancellation budget. Special translation, dummy, documentation and local routing prefixes are denied using the IANA registries, rather than treating `IsGlobalUnicast` as sufficient authority.

Only observation metadata (URL hash, content SHA-256, MIME, dimensions, bytes or a safe fallback reason) is persisted here. This task does not provide an image binary cache/proxy or expose source credentials. Later UI must use a controlled image service or the fallback, not bypass the policy with raw source URLs. Local tests use fake DNS and transports, never external image hosts.

See the local [AI03-10 progress report](../../../../../docs/ai/listing-allocation/ai03/progress/AI03-10.md) for exact test results, hashes, inherited failures and NOT_RUN items. Native API capability claims still need adapter-specific fixtures and authorized connector testing in tasks 11â€“14.

## Observation clock (10-R6)

Capture `read_started_at` and local read completion `OrderCatchupPage.ObservedAt` use PostgreSQL `clock_timestamp()`. The coordinator samples completion after native detail reads, including an empty result. `OrderReadPage.CoveredFrom/CoveredTo` still describe only the actual native source interval and must match the requested scope; a DB timestamp never supplies or extends that coverage. The existing `caught_up_to` storage column retains the local observation time, not proof of historical source coverage. Sequence, revision, current-cycle read receipts and FinishCatchup remain the authority for a sealed boundary. No host-clock tolerance, sleep or timestamp offset is applied in runtime.

## WooCommerce metadata extension (AI03-12 v1.0.0)

Original option names/values remain in `attributes`. WooCommerce multi-valued product options use bounded `raw_allowed.attribute_options`; source facts use a separate `raw_allowed.source_metadata` allowlist identified by `source_platform=woocommerce`. Shopify metadata keys and legacy snapshots remain supported. Drafts, shared parent stock, backorders and source price differences carry review reasons without granting writes. The existing public `raw_allowed` object and reason-code array support this extension; no public endpoint/schema changes are required.

Internal `OrderEvidence.source_metadata` is optional and omitted from legacy payloads. It retains only bounded, sanitized financial/time/site fields, including tax, fees, original line subtotals and refund lines. Unknown or customer keys, including nested tax/line keys, are rejected. Native order prices remain source evidence. Standard WooCommerce does not supply item fulfillment status; it remains missing, so capture may require reconciliation. [WooCommerce reader contract](../wooscan/README.md) documents these limits and source-coverage rules.

## Lazada metadata extension (AI03-13 v1.0.0)

Lazada options remain separate from seller/country/draft/warehouse facts in source_metadata. Typed, bounded raw_allowed.source_inventory retains native seller/FBL/campaign stock observations. None is an allocation target or an opening balance. Only an explicit single dropshipping warehouse without FBL/campaign stock can supply observed sellable stock. Draft capability remains unverified.

Internal OrderLineEvidence.source_metadata is optional and omitted from legacy payloads. Its allowlist preserves native warehouse/FBL, return/cancellation code, payment method, voucher split and quantity basis; buyer, credential and arbitrary native fields are rejected. Order-level source_metadata adds bounded seller/country/payment/warehouse/header-status facts. Native item status is never copied from a header, and missing physical fulfillment counts still require reconciliation. No public endpoint/schema changes are introduced. See [Lazada reader](../lazadascan/README.md).


## Tiki metadata extension (AI03-14 v1.0.0)

The default-off registry now includes the [Tiki reader](../tikiscan/README.md). Repository single-shop authorization remains mandatory, independently of API success. Effective product IDs, request-keyed drafts and native SKU/original_sku remain distinct. Attributes cannot overwrite seller/identity metadata. Each warehouse observation remains separate; available/reserved fields extend the bounded typed inventory envelope, not opening stock or write permission. Every Tiki snapshot carries unverified-warehouse and read-not-write review reasons.

Optional sanitized order metadata adds fulfillment, native item confirmation/inventory type and bounded status histories (ID/status/time only). Invoice item count/quantity must prove the entire detail array before inbox/cursor progress. Native item status is not inferred from a header/payment; missing evidence requires reconciliation. The shared capture/readback and DB observation clock are unchanged. No public endpoint or schema changes were introduced: raw_allowed remains the existing generic bounded object. No native write, queue consumption or business import is exposed.
# Historical subwindows (AI03-19)

`ReadScope.HistoryJobID` and `HistoryLeaseToken` are an internal extension for
historical backfill. A native reader accepts a narrower session date window only
after `ReaderWindowMatches` verifies the exact persisted job/window, live lease,
current managing actor, session revision and scope identity in DB. A caller's date
or UUID is insufficient. With both fields empty, the existing scan/capture window
check is unchanged. The four readers retain their account, generation, API rights,
sandbox/location and seller guards. Native CoveredFrom/To remain source evidence;
lease/receipt DB timestamps do not imply source coverage. See HISTORY-API.md.
