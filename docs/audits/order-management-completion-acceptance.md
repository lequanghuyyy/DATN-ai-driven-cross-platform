# Order management completion audit

Audit date: 2026-10-24

Base reviewed: `origin/main` fetched for this branch

Branch: `feat/complete-order-management`

## Acceptance status

**IMPLEMENTED — NOT FULLY VERIFIED.** This branch connects the counter-sale button to `/pos`, adds server-side search/filter/counts and full-scope KPI aggregates, exposes saved status history, records manual payment confirmations, supports a separate partial-return workflow, streams CSV exports, and supports all-or-nothing manual packed-to-shipped batches. The user asked to skip the testing phase, so the final return/KPI/API/UI changes have not been tested or built.

## Plan versus current source

| Requirement | Plan item | Backend | Frontend | Tests | Conclusion |
|---|---|---|---|---|---|
| Internal orders, POS, reservation, payment confirmation, idempotency | D19 | Existing atomic POS creation plus manual payment command, actor audit and replay protection | POS route connected; payment confirmation dialog on order details | Focused payment PostgreSQL integration passed; final Seller suite not rerun after later UI work | Partial; no external payment provider verification |
| POS SKU and quantity sale through backend | F19 | Existing order creation transaction | Existing `/pos`; Orders action now navigates there | Route UI test and full Seller suite | POS flow exists; full-stack end-to-end smoke was not run |
| Cancel before shipment versus post-sale return | D20 | Cancellation remains pre-shipment; separate return request/receive/inspect commands, sellable-only restock, idempotency, actor audit, inventory adjustment and outbox | Detail page has partial-return quantities, receive, inspection condition and sellable quantities, status history | No tests run after return implementation at user's direction | Implemented, not verified; return concurrency and full lifecycle evidence remain |
| Order list, filters, status, history, KPI, responsive data | F20 | Search, channel/status/fulfillment/date filters, exact counts, multi-currency value and delivered/returned unit aggregates run before pagination | Live filters, count tabs, result count, timeline, manual payment and CSV controls; KPI scope follows active filters | Backend unit/targeted integration passed before the latest changes; no final UI/test run per user direction | List/history/KPI implemented; responsive evidence missing |
| Normalize order events and preserve simulator input | D27 | Inbound simulator paths unchanged | No simulator UI changes | Orders PostgreSQL integration suite | No inbound regression in package tests; full all-repository integration was constrained by database container failure |
| Marketplace channel lifecycle | D42 | Unchanged | Unchanged | Not applicable | Out of scope; no marketplace API integration claimed |
| CSV export and manual bulk fulfillment | Additional acceptance items | Filtered/selected CSV; atomic `packed → shipped` transition | Filtered/selected download and packed-only batch preview | Targeted PostgreSQL integration passed before return changes; no final frontend rerun | Implemented, not fully verified |

## Source findings

- POS is already an authenticated route and uses the existing POS page. The previous Orders button was disabled; it now navigates to the existing `/pos` route.
- Lifecycle changes are persisted in `order_status_history`, and cancellation reasons are written with the transition. A new authenticated, staff/admin read endpoint returns up to 100 saved events in newest-first order.
- The history endpoint exposes database event ID, transition, timestamp, saved reason, and actor ID only for rows where a writer recorded one. Old rows are not attributed to a guessed user.
- The detail timeline reads from the API, handles loading/error/retry/empty states, and aborts a stale request when the order changes.
- Order listing filters in PostgreSQL before keyset pagination. Search covers reference, external ID, customer name, and phone. Date-only filters use UTC; `placed_to` is exclusive. The response returns exact filtered `total_count` and `status_counts` across the active scope while omitting the selected status.
- A one-row probe distinguishes an exactly full final page from a page with more rows, so the final page omits `next_cursor`. Trigram indexes support contains search; very short searches may still scan. No production-scale query plan was captured.
- Live text search is debounced, changing filters resets selection and page one, and in-flight old page requests are aborted. The visible count and tab counts come from the server.
- KPI aggregates run over the complete active server filter scope before pagination. Values remain separated by currency; gross order value includes cancelled orders and is explicitly not cash received, manually paid value requires a persisted manual confirmation record, and delivered units are shown net of physically received returns.
- CSV exports all rows in the active server-side filter scope or intersects that scope with up to 500 selected IDs. It writes UTF-8 with BOM in stable order and prefixes formula-like text fields. Customer name is the only personal field exported.
- Manual payment confirmation is an operator attestation, not provider verification. It is idempotent, writes actor/time/note audit, rejects cancelled or already-paid orders, and does not touch inventory or fulfillment.
- Bulk fulfillment is all-or-nothing for 1–50 distinct IDs. It locks in UUID order, requires every order to be `packed`, records actor history, and creates no stock, tracking, carrier, or outbox record.
- No production write gate was changed. No marketplace provider, shipping provider, tracking number, or simulator endpoint was introduced.

## API and schema

Added `GET /api/v1/orders/{orderId}/history` and extended `GET /api/v1/orders` with `q`, `fulfillment_status`, `placed_from`, and `placed_to`, plus total/status counts. These endpoints use the existing authenticated staff/admin boundary. The history read uses the existing `order_status_history` table.

Added `POST /api/v1/orders/{orderId}/payment/confirm`, `GET /api/v1/orders/export`, and `POST /api/v1/orders/bulk/ship`. `GET /api/v1/orders` also returns `metrics`, aggregated for the complete active filter scope before pagination: per-currency gross, non-cancelled, manually paid and cancelled order values; delivered/returned/net-delivered units; cancelled and delivered order counts. Staff/admin authentication protects reads and CSRF protects writes.

Migration `00034_inventory_bulk_adjustment.sql` is already part of the main branch schema history. Migration `00035_order_search_indexes.sql` adds trigram indexes for searchable order text and a fulfillment listing index. It creates `pg_trgm` in `public` when absent and qualifies the operator class so isolated-schema integration tests can resolve it. Rollback drops the indexes and leaves the extension installed because it may predate this migration or serve other indexes.

Migration `00036_manual_order_payment.sql` adds manual payment audit, actor attribution on future order history rows, and replay scopes for payment and bulk transitions while preserving the `adjust_bulk` operation introduced by migration 00034.

Migration `00037_order_returns.sql` adds separate return request, item, and status-history tables and replay scopes for create/receive/inspect/cancel/reject commands. The inspection command adds only the sellable quantity to on-hand and writes the adjustment ledger plus transactional outbox event in the same transaction. Damaged quantity never increases inventory; no refund is recorded. A physically received but rejected return continues to count against the quantity already returned; only a pre-receipt cancelled request releases that quantity.

The result is limited to the latest 100 rows. Current lifecycle transitions are few, but if the system later allows longer histories, cursor pagination should be added before that bound becomes material.

## State machines and safety

Order transitions remain `placed → confirmed → packed → shipped → delivered`, with cancellation limited to pre-shipment states. Manual payment changes only payment status; delivery does not imply payment. Return requests have their own `requested → received → completed` path, with pre-receipt cancellation and post-receipt rejection paths; they do not rewrite order status or payment state. Bulk fulfillment only permits `packed → shipped`.

No inventory mutation occurs in the history read path. The POS route reuses the existing transaction/idempotency implementation. This patch does not add evidence of before/after inventory balances, ledger rows, or outbox records because no live PostgreSQL smoke workflow was run.

## Test evidence

Commands run on this branch:

- `go test ./...` from `apps/api` — **PASS**.
- `go vet ./...` from `apps/api` — **PASS**.
- `go test -p 1 -tags=integration ./internal/modules/orders -count=1` from `apps/api` — **PASS** against local PostgreSQL.
- Focused payment, CSV, bulk, and migration-operation integration checks — **PASS** against disposable PostgreSQL schemas.
- Migration contract checks for upgrade/rollback — **PASS** after qualifying `public.gin_trgm_ops`.
- `go test ./internal/modules/orders ./internal/transport` from `apps/api` — **PASS**.
- `tsc --noEmit` from `apps/seller` — **PASS**.
- Focused Seller Orders/detail suites passed before final bulk UI adjustments. A later run showed two frontend assertion failures; assertions were corrected, then testing was stopped at the user's request, so no final rerun is claimed.
- Full Seller Vitest suite — **PASS, 431 tests across 49 files**.
- `npm run build` from `apps/seller` — **PASS**; Vite reports the main bundle at 669.51 kB.
- OpenAPI contract validation — **PASS**.
- `git diff --check` — **PASS**.

The full `go test ./...` and `go vet ./...` passed after the payment, CSV, and bulk API additions. An earlier `go test -p 1 -tags=integration ./...` did not complete because PostgreSQL exited with code 137. `go test -race ./internal/modules/orders ./internal/transport` could not run because CGO is unavailable. Playwright desktop/mobile, full-stack POS-to-return smoke, and before/after inventory-ledger-outbox evidence were not collected. No screenshots are included. Per the user's instruction, no tests, typecheck, or build were run after the final return and KPI changes. The historical logs listed above do not cover those final changes.

Raw command logs: [Go unit output](evidence/2026-10-24-order-go-test.log), [Orders PostgreSQL integration output](evidence/2026-10-24-order-postgres-integration-final.log), and [Seller Vitest output](evidence/2026-10-24-order-seller-vitest-final.log). The all-repository integration output is not a passing result.

## Delivery

- Commits: the branch history contains POS/history, server-side filters, payment, CSV, and bulk fulfillment changes.
- Branch pushed: `feat/complete-order-management`.
- Draft PR: https://github.com/lequanghuyyy/DATN-ai-driven-cross-platform/pull/12.
- CI was not checked for the final revision because the user asked to skip the test/verification phase.

## Remaining acceptance gaps

- Return workflow integration/concurrency tests, verification of inventory ledger/outbox effects, and before/after stock evidence; skipped at the user's request.
- Desktop/mobile browser evidence, race tests, E2E, and full lifecycle smoke evidence; skipped at the user's request.
- Final Seller typecheck/Vitest/build after the latest return and KPI UI changes; skipped at the user's request.
- Full repository PostgreSQL integration after the earlier local database container resource failure.
