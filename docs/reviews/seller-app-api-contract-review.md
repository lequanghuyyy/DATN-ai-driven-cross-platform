# Review Result

**Review scope:** Task “Phác thảo Seller App và hợp đồng API”, reviewed on 2026-09-25. No product source code was changed during this review.

Overall: **FAIL**

The Seller skeleton has all five requested areas, separated mock data, a responsive shell, and no duplicated inventory business logic. It cannot be accepted yet because the contract-verification command and the E2E suite fail, the proposed OpenAPI document uses invalid OpenAPI 3.0.3 nullable syntax, and structured API errors are reduced to a string before UI rendering.

## Acceptance Criteria

| Criterion | Result | Evidence | Note |
|---|---|---|---|
| Screens: Products, Inventory, Orders, Channels, AI | PASS | `apps/seller/src/app/App.tsx:34-43`; `apps/seller/src/features/` | All five required areas have list/detail or list skeleton screens. |
| Navigation and screen flow | PASS WITH ISSUES | `apps/seller/src/app/routes.ts:8-41`; `apps/seller/src/app/layout/AppShell.tsx:5-21`; `apps/seller/src/features/dashboard/DashboardPage.tsx:6-44` | URL routing and desktop/mobile navigation handlers exist. The navigation E2E test fails because test selectors do not match the accessible names, so automated proof is not passing. Product variant → Inventory also drops the selected SKU (`ProductDetailPage.tsx:10`). |
| Desktop and mobile layout | PASS WITH ISSUES | `apps/seller/src/app/styles.css:26-120`; `AppShell.tsx:18-21` | Desktop sidebar and mobile bottom navigation/“Thêm” menu are implemented; cards collapse to one column and safe-area padding is present. Runtime proof at 1440×900 and 390×844 is missing because Playwright is configured for 1440×1050 and Pixel 7, and its suite fails. Responsive browser testing is not iOS-native testing. |
| Mock data for all areas | PASS | `apps/seller/src/mocks/products.ts:1-7`, `inventory.ts:1-8`, `orders.ts:1-7`, `channels.ts:1-7`, `ai.ts:1-6`, `mock-api.ts:1-60` | Products, Inventory, Orders, Channels, and AI fixtures are separated from components. `MockDataNotice` visibly labels them as non-runtime data. |
| Inventory mock fields | PASS | `apps/seller/src/mocks/inventory.ts:3-8`; `apps/seller/src/features/shared/types.ts:20-31` | Every record includes `on_hand`, `reserved`, `safety_buffer`, and backend-supplied `available_to_sell`. |
| Proposed OpenAPI contract | FAIL | `docs/contracts/seller-app.proposed.openapi.json:1-23`; `scripts/verify-contracts.mjs:8-40` | Proposed endpoints are correctly marked `proposed-not-deployed`, but the contract check exits non-zero and the document contains OpenAPI 3.0.3-invalid nullable syntax. |
| Unified error structure | FAIL | `apps/seller/src/core/api-error.ts:1-17`; `apps/seller/src/core/api.ts:53-70`; `apps/seller/src/features/shared/ScreenState.tsx:11-13` | An envelope parser exists, but `request()` changes the parsed error into a plain `Error` message. UI cannot use `code` or `details` without parsing text. |
| Required error cases testable without message parsing | FAIL | `apps/seller/src/core/api-error.test.ts:1-12` | Only `SKU_NOT_FOUND` parsing is tested. `VALIDATION_ERROR`, `ORDER_NOT_FOUND`, `INSUFFICIENT_STOCK`, and `INTERNAL_ERROR` are neither tested nor mapped to UI behavior. |
| No duplicated inventory business logic | PASS | `apps/seller/src/features/inventory/InventoryPage.tsx:7-14`; `apps/seller/src/mocks/inventory.ts:3-8` | Inventory only filters by SKU for presentation and displays values supplied by the mock response. No ATS calculation, stock sufficiency decision, stock mutation, or reservation lifecycle action was found in Seller TS/TSX source. |

## Build Results

| Command | Result |
|---|---|
| `npm --prefix apps/seller run build` | **PASS** — `tsc --noEmit` and Vite production build completed. |
| `npm --prefix apps/seller test` | **PASS** — 5 files / 18 tests passed. |
| `npm --prefix apps/seller run test:e2e` | **FAIL** — 6 of 10 tests failed. Both projects fail stale foundation assertions and navigation selector assumptions; the mobile test also fails because exact `available_to_sell` matches three rendered records. |
| `node scripts/verify-contracts.mjs` | **FAIL** — `AssertionError` at `scripts/verify-contracts.mjs:27`: the checker reads a `$ref` parameter as if it were an inline parameter. |
| Lint | **NOT AVAILABLE** — `apps/seller/package.json:7-22` defines no lint script. |

## OpenAPI Review

### What is good

- Runtime and proposed contracts are separated: the proposed document carries `x-status: "proposed-not-deployed"` (`docs/contracts/seller-app.proposed.openapi.json:3-4`) and the live runtime contract only declares deployed endpoints (`apps/api/internal/transport/openapi.json:4-21`).
- Names for inventory fields match exactly. `InventorySnapshot` in `apps/seller/src/features/shared/types.ts:20-31` uses `on_hand`, `reserved`, `safety_buffer`, and `available_to_sell`, matching the proposed schema (`seller-app.proposed.openapi.json:21`). There is no `availableStock` mismatch.
- A reusable `Error` schema and response components exist (`seller-app.proposed.openapi.json:20-21`), and examples exist for the product list plus important error codes.
- Proposed resource operations have unique `operationId` values and are read-first, which is appropriate for the skeleton scope.

### Defects

1. **The repository contract check fails on valid parameter references.**
   - File: `scripts/verify-contracts.mjs:22-28`
   - Several path operations use `{"$ref":"#/components/parameters/..."}` (for example `seller-app.proposed.openapi.json:7,10,12,16,19`). At line 27, the checker directly evaluates `p.in`, `p.name`, and `p.required` instead of resolving the `$ref`. It therefore rejects the proposed contract and exits 1.
   - Resolve parameter references before validating them, and keep this command passing in CI.

2. **`next_cursor` is invalid OpenAPI 3.0.3 Schema Object syntax.**
   - File: `docs/contracts/seller-app.proposed.openapi.json:21`
   - Each list shape uses `{"type": ["string", "null"]}`. In OAS 3.0.3, `type` is a string; array union syntax belongs to later JSON Schema/OpenAPI 3.1 usage. Use `{"type":"string","nullable":true}` consistently, or intentionally migrate the document to OpenAPI 3.1 and validate it as such.
   - The current structural script does not validate Schema Object syntax, so add a real OpenAPI validation step.

3. **Frontend presentation models/mock fixtures are not contract-faithful and have no explicit adapter.**
   - Files: `apps/seller/src/features/shared/types.ts:12-62`, `apps/seller/src/mocks/*.ts`, `docs/contracts/seller-app.proposed.openapi.json:6-21`
   - Examples: the proposed Products list returns `ProductSummary` (`variant_count`), whereas the page expects `category` plus full `variants`; frontend `Order` needs `updated_at` and `items`, which the proposed `Order` schema omits; frontend Channel/Recommendation add presentation fields missing from their proposed schemas; and mock IDs are descriptive strings while proposed API IDs are `uuid` format. `last_sync` mock values are presentation strings rather than proposed RFC3339 timestamps.
   - These are allowed as UI fixtures only if the boundary is explicit. Define API DTOs plus tested mappers to UI models, or make the mock API payloads conform to the contract. Without either, a deployed endpoint can silently break the UI.

4. **The proposed read-only inventory-list error description is misleading.**
   - File: `docs/contracts/seller-app.proposed.openapi.json:8,20`
   - `InventoryUnavailable` is a `503` response for `GET /api/v1/inventory` but describes `INSUFFICIENT_STOCK`, a write-time business conflict. Keep the list read response limited to availability/integrity errors; specify `INSUFFICIENT_STOCK` as a `409` on a future reserve/write operation instead.

## Frontend Architecture Review

- The structure is suitable for the stated skeleton: bounded feature folders, small shared components/hooks, and mock modules outside the UI components (`apps/seller/src/features/`, `apps/seller/src/mocks/`). It does not add unnecessary global state infrastructure.
- Manual history routing is small, readable, and covers all five top-level destinations plus their detail screens (`apps/seller/src/app/routes.ts:8-35`).
- Every skeleton page gives a clear mock/runtime-unavailable indication (`apps/seller/src/features/shared/MockDataNotice.tsx:1-7`; pages under `features/`). Channel and AI screens do not call external services; order detail explicitly prevents reservation actions (`OrderDetailPage.tsx:9-10`).
- Error parsing is incomplete for the acceptance criterion. `parseApiError()` validates `code`, `message`, optional `details`, and `request_id`, but `request()` at `api.ts:61-68` throws only an `Error` string. `ErrorState` then accepts only `error: string` (`ScreenState.tsx:11-13`). Preserve a typed error/result and map stable codes to UI behavior; do not recover behavior from message strings.

## Inventory Business Logic Check

**Result: PASS.**

Searches covered the required suspicious patterns (`on_hand - reserved`, `onHand - reserved`, stock mutations, `stock >= quantity`, reservation confirmation/release/expiration) and related inventory/reservation terms across `apps/seller/src` TS/TSX files.

- `InventoryPage.tsx:10` does a case-insensitive filter of already supplied record SKUs. This is a permitted presentation/search operation.
- `InventoryPage.tsx:13` renders `record.on_hand`, `record.reserved`, `record.safety_buffer`, and `record.available_to_sell` directly.
- `mocks/inventory.ts:3-8` explicitly documents that `available_to_sell` is supplied by the response and lists fixed values.
- No frontend expression calculates ATS, decides sufficient stock or oversell, mutates stock, or confirms/releases/expires a reservation.

The frontend therefore does not duplicate the Go/backend inventory business logic.

## Responsive Review

### Source review

- **Desktop:** `styles.css:26-43` creates a 246px sticky sidebar with main content constrained using `minmax(0, 1fr)`. At ≤1100px, it narrows the sidebar and uses two-column cards (`styles.css:118`). This is structurally appropriate for 1440px.
- **Mobile:** at ≤760px, the sidebar is hidden; the app has a fixed bottom navigation with a “Thêm” menu for Channels and AI (`AppShell.tsx:21`, `styles.css:114-119`). Main grids switch to one column, bottom safe-area inset is reserved, and common action targets use a 44px/48px minimum height.
- **Tables:** the current skeleton uses cards rather than tables, so there is no table-specific overflow behavior to approve or reject.

### Runtime evidence limitation

The requested browser viewports, **1440×900** and **390×844**, were not successfully verified. `apps/seller/playwright.config.ts:11-14` currently specifies 1440×1050 and a Pixel 7 device profile, while E2E fails before it can act as acceptance evidence. No native iOS test was performed or inferred from the browser viewport test.

## Issues

### P0 - Blocker

None found.

### P1 - Must fix before task Done

1. **Make contract verification pass and add true OAS validation.**
   - Files: `scripts/verify-contracts.mjs:22-28`, `docs/contracts/seller-app.proposed.openapi.json:21`
   - Resolve `$ref` parameters in the checker; replace OAS-3.0-invalid nullable type arrays; add a real OAS validator to CI.

2. **Preserve and use structured API errors.**
   - Files: `apps/seller/src/core/api.ts:61-68`, `apps/seller/src/core/api-error.ts:1-17`, `apps/seller/src/features/shared/ScreenState.tsx:11-13`, `apps/seller/src/core/api-error.test.ts:1-12`
   - Keep `code`, `details`, and `request_id` typed through the UI boundary. Add code-based UI tests for `VALIDATION_ERROR`, `SKU_NOT_FOUND`, `ORDER_NOT_FOUND`, `INSUFFICIENT_STOCK`, and `INTERNAL_ERROR`.

3. **Repair E2E and run the requested responsive viewport coverage.**
   - Files: `apps/seller/e2e/foundation.spec.ts:3-19`, `apps/seller/e2e/seller-navigation.spec.ts:11-34`, `apps/seller/playwright.config.ts:3-15`
   - Align the foundation test’s stale labels with `DashboardPage`; use stable, unique accessible selectors (or add intended `aria-label`s); make `available_to_sell` selection unique; configure exact 1440×900 and 390×844 browser projects; verify navigation, overflow, cards/text/buttons, and the mobile “Thêm” flow.

4. **Create a tested contract-to-UI mapping boundary.**
   - Files: `apps/seller/src/features/shared/types.ts:12-62`, `apps/seller/src/mocks/*.ts`, `docs/contracts/seller-app.proposed.openapi.json:6-21`
   - Split API list/detail DTOs from presentation models or make all mock API payloads contract-faithful. Use explicit, tested mappings for every UI-only field and UUID/RFC3339 conversion.

### P2 - Can improve later

1. **Retain SKU context from Product to Inventory.**
   - File: `apps/seller/src/features/products/ProductDetailPage.tsx:10`
   - Encode/preserve the selected SKU in a route/query value and prefill the inventory search. The current button goes to a generic `/inventory` page and requires the seller to search again.

2. **Expand successful-response/not-found examples.**
   - File: `docs/contracts/seller-app.proposed.openapi.json:6-21`
   - Product-list and several error examples are useful; representative examples for the remaining resources would make contract fixture tests more effective.

3. **Add a lint script.**
   - File: `apps/seller/package.json:7-22`
   - A lint command is absent, so the requested static-check category cannot currently be run.

## Final Decision

**FAIL.**

The task passes the screen presence, separated mock-data, and frontend-inventory-boundary portions. It fails the completion gate because the contract verification command and browser test suite are failing, the proposed OAS 3.0.3 document is invalid in its nullable fields, structured errors cannot drive UI behavior, and React mock/presentation models are not explicitly aligned to proposed API schemas. Fix P1-1 through P1-4, then rerun and record a passing build, unit suite, OpenAPI validation, and Playwright checks at 1440×900 and 390×844. Native iOS validation remains separate from browser responsiveness.
