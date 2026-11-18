# Audit and acceptance: Orders inline preview and POS checkout

Date: 2026-10-26
Branch: `feat/orders-inline-preview-pos-checkout`

## A. Initial audit

Fetched `origin/main` at `e14c168ba5c01c292ad6f71b7cf194d0f337f35b`. The local `main` HEAD was `c679c985b4986e849724fc069daea86efdbe2544`, a commit on top of that fetched origin; the feature branch started there. The workbook `docs/plan/Plan.xlsx` was inspected and already had local changes. It was not edited or staged.

The relevant Plan items include D19/F19 and PS-16 for internal orders, POS and server-backed inventory, plus the seller demo acceptance items. The backend already had transactional order creation, stock locking, same-key replay, payment confirmation and audit tests. The Plan's completed marks did not provide evidence for an end-to-end cashier payment flow or an Orders quick preview; those gaps were visible in the frontend.

- D19 and the existing payment work: backend create/payment APIs and audit behavior existed; POS had not connected payment confirmation or unknown-result recovery.
- F19 and PS-16: the POS route and live inventory source existed, but local basket clamping concealed stock changes and there was no explicit fresh-price review.
- D20 cancellation/returns: already separate from payment and from each other in the backend; left intact and outside this UI patch. No refund behavior is claimed.
- The full seller demo acceptance: no preview/paid-POS evidence was present in the initial UI/test path; the changed code and tests now cover those flows, subject to the browser-test environment gap below.

| Finding at branch start | Evidence in base commit | Impact |
|---|---|---|
| Orders opened the first filtered order automatically and used a 8/4 ledger/detail split with a sticky detail panel. | `OrdersPage.tsx:101–102,175–205` | High: narrowed the table and made preview state implicit. |
| Orders rows did not expand a preview under the selected row; narrow cells truncated long values. | `OrderApiLedger.tsx` and `OrdersLedger.tsx` | High: list and order details competed for space; preview did not follow the requested interaction. |
| POS silently clamped cart quantities to the latest catalog and clamped manual quantity edits. | `POSPage.tsx:22,71,107` | High: the basket could change without cashier acknowledgement. |
| POS header showed a fixed register and cashier/shift metadata without a runtime source. | `POSHeader.tsx:5–6,17,33` | Medium: the screen implied unverified operational context. |
| The Orders page rendered three explanatory guardrails. | `OrderGuardrails.tsx:4–6`, included from `OrdersPage.tsx:205` | Medium: the requested rows of operational content obscured the task list. |

## B. Changes delivered

| File | Change |
|---|---|
| `apps/seller/src/features/orders/OrdersPage.tsx` | Removed default row selection and right-side detail panel; reset an active preview when filters or data mode make it disappear; kept the full-width ledger. |
| `apps/seller/src/features/orders/components/OrderApiLedger.tsx` | Added one-at-a-time inline row expansion on desktop and inline card expansion on mobile; retained detail navigation and contained the wide table's horizontal scrolling. |
| `apps/seller/src/features/orders/components/OrdersLedger.tsx` | Added equivalent inline expansion for fixture mode. |
| `apps/seller/src/features/orders/components/OrderApiInlinePreview.tsx` | Added lazy `GET /orders/{id}` loading, error/retry states, per-order freshness cache, in-flight deduplication and invalidation. |
| `apps/seller/src/features/orders/components/OrderFixtureInlinePreview.tsx` | Added a concise fixture-only preview, without using fixture data in API mode. |
| `apps/seller/src/features/orders/components/OrdersHeader.tsx` | Allowed the heading and actions to wrap within narrow viewports; the 320 px browser check had exposed a 24 px overflow. |
| `apps/seller/src/features/orders/components/OrderGuardrails.tsx` | Removed the three requested UI guardrail blocks; backend reservation, cancellation, return and fulfillment services were not removed. |
| `apps/seller/src/features/orders/OrdersPage.test.tsx` | Covered initially closed previews, row switching/collapse, API lazy fetch, retry/cache, filters and guardrail absence. |
| `apps/seller/src/features/orders/OrderDetailPage.test.tsx` | Updated the API mock for the existing return summary read used by the detail page. |
| `apps/seller/src/api/inventory.ts` | Added exact-SKU lookup from the existing priced inventory-list endpoint, including cursor walking; it returns the server's current price, currency and `available_to_sell` together. |
| `apps/seller/src/features/pos/POSPage.tsx` | Added server search/pagination, fresh price/stock comparison, explicit cashier review and re-entry of tender after a basket change. Kept fixture/offline mode read-only. |
| `apps/seller/src/features/pos/pos.api.ts` | Added safe integer totals, exact minor-unit parsing, and non-mutating comparison of price, currency and availability. |
| `apps/seller/src/features/pos/pos.types.ts` | Made missing price explicit and added payment instruction types for cash or manually verified external tender. |
| `apps/seller/src/features/pos/useSaleAttempt.ts` | Persisted separate create and payment phases; replayed identical payloads with the saved idempotency key; reconciled a lost payment response with `GET /orders/{id}`; compared server order lines and total before confirming payment; blocked unsafe discrepancies. |
| `apps/seller/src/features/pos/components/CurrentSalePanel.tsx` | Added a readable price/stock review, exact amount due/change, cash/external confirmation and pending/unknown/blocked payment states. |
| `apps/seller/src/features/pos/components/POSHeader.tsx` | Replaced hardcoded register/cashier/shift claims with runtime connection status. |
| `apps/seller/src/features/pos/components/ProductCatalogPanel.tsx` | Added server search, category/colour/size filters and load-more handling. |
| `apps/seller/src/features/pos/components/ProductCard.tsx` | Kept missing-price and zero-availability variants visible but unsellable. |
| `apps/seller/src/features/pos/components/PaymentSummary.tsx` | Displays unavailable totals as unavailable rather than inventing zero. |
| `apps/seller/src/api/inventory.test.ts` | Covered exact SKU lookup and cursor pagination. |
| `apps/seller/src/features/pos/POSPage.test.tsx` | Covered live catalog, unavailable/missing-price products, mixed currencies, tender validation/change, stock and price review, changed server price at order creation, pending payment, retries and offline behavior. |
| `apps/seller/src/features/pos/useSaleAttempt.test.ts` | Covered create/payment idempotency, timeout/reload recovery, account ownership, double submit, 409 conflicts, server-priced order discrepancies and storage failure. |
| `apps/seller/src/features/pos/pos.api.test.ts` | Covered exact currency arithmetic, safe totals, price/stock review and mixed-currency rejection. |
| `apps/seller/e2e/orders-responsive.spec.ts`, `apps/seller/e2e/pos-responsive.spec.ts` | Replaced prototype selectors and added 320, 360, 390, 768, 1024, 1280 and 1440 pixel viewport assertions. |

## C. Final POS flow and limits

The UI reads the catalog from `GET /api/v1/inventory`. At confirmation it reads each exact SKU again from that same endpoint's priced inventory list, compares server price, currency and `available_to_sell` with the cashier's basket, and stops for explicit review if any of them changed. Accepting a changed basket clears the earlier cash amount or external-payment attestation.

The cashier enters the cash received, sees the exact integer-minor-unit amount due and change, or manually attests to a separately verified external payment. The existing `POST /api/v1/orders` remains the only order-creation route. The client persists the reference, create key/payload, cart and owner before sending it. A timeout retries the same key and payload. The backend remains responsible for the transactional stock movement and order idempotency.

Because the backend determines price at order creation, the client checks the returned order items, currency and `total_minor` against the prepared basket before calling the existing `POST /api/v1/orders/{orderId}/payment/confirm`. If the server's price changed between the last inventory read and order creation, it saves the real order price, leaves payment pending, clears the tender and asks the cashier to enter it again. If order lines or totals cannot be reconciled safely, it blocks the till for manual reconciliation. A payment timeout triggers a server read before a retry; the saved payment key and note remain unchanged. The UI reports completion only after `payment_status=paid` is returned or read back from the server.

Order creation still commits the existing stock sale even while manual payment remains pending. This change does not redesign Inventory Core, add offline selling, a payment gateway, automatic refunds, or a marketplace integration. Manual external payment is an operator attestation, not provider verification. Returns and physical restock remain separate from cancellation and refunds.

## D. Verification results

Commands and results for this revision:

| Command | Result |
|---|---|
| `npm ci` in `apps/seller` | PASS; 307 packages added, 0 vulnerabilities. npm reported the existing `esbuild` install script requires explicit approval; build and tests completed. |
| `npm run typecheck` in `apps/seller` | PASS. |
| `npm test -- --run` in `apps/seller` | PASS, 429 tests in 49 files. |
| `npm run build` in `apps/seller` | PASS. Vite reported the main chunk at 700.77 kB, over the 500 kB advisory threshold. |
| `npm run validate:contracts` in `apps/seller` | PASS, OpenAPI 3.0 contracts validate. |
| `go test ./...` in `apps/api` | PASS. |
| `go test -tags=integration -p 1 ./...` in `apps/api` with `APP_ENV=test` and local PostgreSQL | PASS, exit 0. |
| `node scripts/smoke-orders.mjs` against an isolated seeded test database | PASS. Verified order creation, duplicate-SKU merge, same-key replay, changed-payload conflict, stock movement, detail/list/cursor reads and insufficient-stock refusal. |
| `npm run test:e2e -- e2e/orders-responsive.spec.ts e2e/pos-responsive.spec.ts` | PASS, 4 tests across desktop and mobile projects. Each spec checked 320, 360, 390, 768, 1024, 1280 and 1440 px; POS browser coverage did not submit a sale. |
| `npm run typecheck` in `apps/seller` after final UI/spec edits | PASS. |
| `git diff --check` | PASS after the final documentation and E2E spec edits. |

The Go integration tests use isolated, disposable PostgreSQL schemas. The smoke and Playwright runs used a separate uniquely named database and temporary ADMIN account; that database and credentials were removed afterward. The local Compose database was stopped again after verification. The existing `datt` database was not reset or used for the write smoke.

## E. Remaining verification gaps

- No native Android or iOS build/device verification was performed. The added viewport checks are browser checks only.
- CI was not queried, and no PR was created; the branch is prepared for review.

## Design references

- [Shopify POS cash payments](https://help.shopify.com/en/manual/sell-in-person/shopify-pos/payment-management/cash-payments)
- [Square cash and other tender](https://squareup.com/help/us/en/article/5177-accept-cash-checks-and-other-tender)
- [Stripe idempotent requests](https://docs.stripe.com/api/idempotent_requests)
- [W3C ARIA modal dialog pattern](https://www.w3.org/WAI/ARIA/apg/patterns/dialog-modal/)

## F. Git delivery

- Branch: `feat/orders-inline-preview-pos-checkout`.
- Base: local `main` / branch start `c679c985b4986e849724fc069daea86efdbe2544`; fetched `origin/main` `e14c168ba5c01c292ad6f71b7cf194d0f337f35b` is its ancestor.
- Commit: created after this audit document; final SHA is reported with delivery.
- PR/merge: none.
