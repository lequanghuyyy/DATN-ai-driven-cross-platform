# Shopify sandbox inventory sync acceptance

> **Update 2026-12-27.** This page records the review of 2026-10-27 and is kept as written. The live write is no longer blocked: on 2026-12-23 an approved allocation plan changed SKU `HM-634426-WHITE` from 12 to 7 on the Dev Store and both read-backs matched. An order recovery poller has also been added since. For the current state see [Shopify Dev Store integration](shopify-integration.md) and Bảng 5.15 in the [report](../bao-cao/Bao-cao-tot-nghiep-rut-gon.docx).

- Review date: 2026-10-27
- Branch: `feat/shopify-sandbox-inventory-confirmed-sync`
- Base: `origin/main` `b45de596eac3b547a286b5dc0c6ec3ca521aa1ec`, plus the prior committed Shopify mapping/UI work at `009fd41c65b89d99345edad131b6421232411ef8`.
- Final status: `CODE COMPLETE — LIVE WRITE BLOCKED`

## Scope and reused path

This task extends the existing inventory outbox, EDA dispatcher, channel adapter router, listing lease, poller, quota allocator and reconciler. It does not create another inventory worker or a second ATS calculation. Shopify runs only as the configured sandbox channel.

Migration `00042_shopify_inventory_sync_evidence.sql` creates the shared GraphQL rate/cost/metrics tables and per-listing sync evidence ledger, and allows a durable `deferred` polling result. It is applied through the existing explicit migration tooling; API startup does not migrate automatically.

The existing Core formula remains:

```text
global_ATS = max(0, on_hand - reserved - safety_buffer)
0 <= Shopify listing allocation <= global_ATS
sum(channel allocations) <= global_ATS
```

The existing quota policy supplies the Shopify listing target. The adapter mutates only Shopify `available` at the verified Location. It reads the other Shopify quantity states for context and never maps Core `reserved`, `safety_buffer` or physical `on_hand` to Shopify quantity states.

## Delivery and confirmation safeguards

- The adapter rechecks the sandbox shop, channel, listing identity, active state, ATS basis, tracking, InventoryItem, Location, Core version, target version, pushed version and current allocation before mutation.
- `inventorySetQuantities` uses `name = available`, the exact observed `changeFromQuantity`, and a stable idempotency key for the listing/version/target operation.
- A successful HTTP/GraphQL acknowledgement is not treated as success. The adapter reads Shopify again and only returns `VERIFIED` when the exact item/location reports the target and the Core mapping/version still match.
- The dispatcher atomically stores `VERIFIED` evidence with the listing's pushed and reported quantity state. Failed, mismatched, deferred and superseded attempts retain distinct status and safe error codes. A database failure after remote success can be replayed by reading the remote quantity first.
- The UI uses the latest Shopify evidence; a mismatch, defer, unverified attempt, stale target version or legacy row without evidence cannot display “Đã đồng bộ”.

## GraphQL rate coordination and observability

All production Shopify GraphQL operations use a PostgreSQL coordinator keyed by app client ID and shop domain. A session advisory lock serializes one bounded request across API instances sharing the database. The network request runs outside a PostgreSQL transaction. Shopify runtime cost and bucket observations update shared state; requested query cost is learned per static query hash. An unmeasured query is admitted as a serialized measurement probe instead of being assigned a guessed limit.

The coordinator admits a measured operation using projected available cost plus a small safety margin. Contention, insufficient observed budget, HTTP 429 and GraphQL `THROTTLED` produce a recorded defer with a bounded retry time. Existing EDA/polling/reconciliation paths reschedule work after that time, so the listing lease is not held while waiting. Other transient HTTP retries are bounded and jittered, and respect context cancellation.

`shopify_graphql_call_metrics` records static operation name and phase, query hash, outcome, retry index, requested/actual cost, observed bucket, requested wait and API latency. For example, `OctoFlowInventoryRead/readback` rows report per-read-back API latency. `shopify_graphql_query_costs` stores learned cost by app/store/query hash. `shopify_graphql_rate_state` stores the latest shared budget observation. No request variables, response bodies, token or order data is persisted in these metrics.

Quick aggregate queries for an operator:

```sql
SELECT verification_status, count(*) AS attempts
FROM channel_sync_evidence
WHERE channel_code = 'shopify'
GROUP BY verification_status
ORDER BY verification_status;

SELECT operation_name, outcome, count(*) AS requests,
       sum(retry_count) AS retry_index_sum,
       round(avg(retry_after_ms)) AS avg_requested_wait_ms,
       round(avg(api_latency_ms)) AS avg_api_latency_ms
FROM shopify_graphql_call_metrics
GROUP BY operation_name, outcome
ORDER BY operation_name, outcome;
```

`channel_sync_evidence` records the shop/channel/listing/variant/SKU, Core and target versions, requested target, remote before/after, read-only quantity-state snapshots, mutation acknowledgement, verification status/time, attempt count, sanitized error code, event/job/correlation identifiers and idempotency reference.

## Live sandbox evidence and blockers

The last recorded read-only acceptance found the verified Development Store `octoflow-store.myshopify.com`, API version `2026-10`, currency `VND`, and the configured active location. The four target SKUs exist, but their Shopify product is `DRAFT` and inventory tracking is disabled. Shopify no longer exposes a separate `write_webhooks` scope; webhook subscriptions are authorized by the topic scopes. On 2026-11-04 the public receiver created six non-order subscriptions, but Shopify rejected `ORDERS_CREATE`, `ORDERS_CANCELLED`, and `ORDERS_UPDATED` because the app is not approved for Protected Customer Data. The connection now records `webhook_status='pcd_required'` and inventory writes return `ORDER_WEBHOOKS_PCD_REQUIRED`; configured webhook delivery has not been proven. No inventory write approval was given for this task.

| SKU | Core variant | Shopify product | Tracking | Core version / target | Remote before / after | Result |
| --- | --- | --- | --- | --- | --- | --- |
| `SHOE-001-BLK-41` | `20000000-0000-4000-8000-000000000001` | Draft | Off | Not read for a mapping | Not read for sync | Mapping blocked |
| `SHOE-001-BLK-42` | `20000000-0000-4000-8000-000000000002` | Draft | Off | Not read for a mapping | Not read for sync | Mapping blocked |
| `SHOE-001-WHT-41` | `20000000-0000-4000-8000-000000000003` | Draft | Off | Not read for a mapping | Not read for sync | Mapping blocked |
| `SHOE-001-WHT-42` | `20000000-0000-4000-8000-000000000004` | Draft | Off | Not read for a mapping | Not read for sync | Mapping blocked |

No SKU is claimed live-mapped or live-verified. No mutation, listing import or write to the public database was performed. The separate read-only mapping acceptance and the exact Shopify identifiers remain in [shopify-acceptance.md](shopify-acceptance.md).

To unlock live acceptance, publish and enable tracking for the four listings, ensure the app has `read_orders`, `read_products`, and `read_inventory` (no separate `write_webhooks` scope exists), configure and verify the public order webhook endpoint, perform the admin mapping import, inspect the stored Core↔Shopify identifiers and allocation, then obtain separate operator approval for one controlled inventory write. A Dev Store order must be explicitly approved before testing its inbound receipt, Core order, outbox event and follow-up reconciliation. The integration has no independent remote order polling path in this phase; upward writes remain blocked without the baseline, scope, webhook readiness and matching processed-order safeguards. Do not use a production store.

The plan workbook remains unchanged by this task; live completion is not marked there.

## Verification

The offline checks for this implementation passed:

| Check | Result |
| --- | --- |
| Full Go unit suite, `go test -count=1 ./...` | PASS |
| PostgreSQL integration suite: Shopify, syncing, inventory, orders, channels and transport using disposable schemas | PASS; latest evidence, rate coordinator, push and mapping cases re-run after final logic changes |
| Seller unit suite, `npm test` | PASS — 53 files, 457 tests |
| Seller typecheck, `npm run typecheck` | PASS |
| OpenAPI generation and contract validation | PASS |
| Frontend secret scan, `npm run check:secrets` | PASS |
| Seller production build, `npm run build` | PASS — Vite reports the existing 500 KB chunk-size warning |
| Docker image build, `docker compose build api migrate web` | PASS |
| Live Shopify inventory mutation | NOT RUN — mapping is blocked and separate operator approval was not given |

The exact suite commands are:

```powershell
cd apps/api
go test ./internal/modules/shopify ./internal/modules/syncing ./internal/modules/inventory ./internal/modules/orders ./internal/modules/channels ./internal/transport
go test -p 1 -count=1 -tags=integration ./internal/modules/shopify ./internal/modules/syncing ./internal/modules/channels
go test -p 1 -count=1 -tags=integration ./internal/modules/inventory ./internal/modules/orders ./internal/transport
cd ../../apps/seller
npm run typecheck
npm test
npm run validate:contracts
npm run check:secrets
npm run build
```

`npm run api:check` is run after committing the generated OpenAPI type so it verifies the checked-in output is stable.

Integration tests use random disposable PostgreSQL schemas and remove them after each package. They do not migrate the public schema. Live write tests are not run by this acceptance.
