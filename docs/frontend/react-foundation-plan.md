# React + TypeScript Foundation Plan

> **Scope:** complete the shared React/Vite foundation by extending the existing Seller application. This is a plan only: it does not create a second React project and does not change Go inventory business logic.
>
> **Repository inspected:** current `main` workspace, including `apps/seller`, `apps/api`, contracts, tests, Capacitor configuration, and the 22–26/09 documentation.

## 1. Current State

### Repository and application locations

| Area | Evidence | Current state |
|---|---|---|
| Frontend | `apps/seller/package.json`, `apps/seller/src/main.tsx` | Existing single Seller frontend, not an empty repository. `main.tsx` mounts React's `App` into `index.html`. |
| Backend | `apps/api/cmd/server/main.go`, `apps/api/internal/...` | Go API and PostgreSQL-backed inventory modules live under `apps/api`. |
| Package manager | `apps/seller/package-lock.json` | **npm** is the authoritative frontend package manager. Do not introduce pnpm or Yarn lockfiles. |
| React | `apps/seller/package.json` | Installed: React 19.2 and React DOM 19.2. |
| TypeScript | `apps/seller/tsconfig.json` | Installed and used with strict settings; `npm run build` executes `tsc --noEmit` before Vite. |
| Vite | `apps/seller/vite.config.ts` | Installed and configured with `@vitejs/plugin-react`; development server is fixed to `127.0.0.1:5173` and proxies `/api` and `/health` to `127.0.0.1:8080`. No custom `build.outDir` exists, therefore Vite uses `dist/`. |
| Navigation | `apps/seller/src/app/routes.ts`, `apps/seller/src/app/App.tsx` | There is **no React Router dependency**. The app already has a small typed History API router with paths for dashboard, Products, Inventory, Orders, Channels, and AI plus detail routes. |
| Theme and responsive UI | `apps/seller/src/app/styles.css`, `apps/seller/src/app/layout/AppShell.tsx` | CSS custom properties define the theme. A desktop sidebar, a mobile bottom nav plus “Thêm” menu, safe-area padding, 1100px and 760px breakpoints, one-column mobile grids, visible focus styles, and reduced-motion handling already exist. |
| Capacitor | `apps/seller/package.json`, `apps/seller/capacitor.config.ts` | Capacitor 8 core/CLI/Android/iOS packages are installed. Configuration uses `webDir: 'dist'`, no `server.url`, Android exists under `apps/seller/android`, and no `apps/seller/ios` platform folder currently exists. |
| Vitest | `apps/seller/package.json`, `apps/seller/vite.config.ts`, `src/**/*.test.ts(x)` | Vitest 4 is installed and configured. Existing tests use the Node environment. There is no DOM test setup file or installed React Testing Library/jsdom dependency. |
| Environment files | `apps/seller/.env.example`, root `.env.example`, `.gitignore` | The seller app has a public `VITE_API_URL` example. Root `.env` is gitignored and is for local database/API configuration, not a frontend file. |

### Status of the requested 22/09 sample application

There is no separate runnable UI source explicitly identified in the repository as a “22/09 sample app.” `docs/scope/2026-09-22-scope-and-sandbox.md` documents 22/09 scope/sandbox work, while the runnable Seller skeleton is `apps/seller` and is documented as the later Seller App contract/skeleton work (`docs/seller-app-design.md`, dated 25/09). The implementation must therefore **continue and preserve `apps/seller`**, rather than recreate a historical sample or scaffold another frontend.

### Existing quality and integration evidence

- `apps/seller/package.json` already provides `dev`, `typecheck`, `build`, `test`, `test:e2e`, `validate:contracts`, and mobile sync/build commands.
- `apps/seller/playwright.config.ts` already defines exact desktop `1440×900` and mobile `390×844` Chromium projects.
- `docs/audits/2026-09-26-verification-results.md` records a passing CI run at that time: frontend Vitest, Vite build, browser E2E, OpenAPI validation, and Compose proxy smoke. This is historical evidence, not a substitute for rerunning verification after the planned changes.

## 2. Reusable Work from 22/09 / Seller App Contract Work

The following classification is based on the files currently present. “22/09” is used here as the requested continuation context; the runnable Seller UI itself is the later `apps/seller` skeleton described above.

| Item | Status | Evidence and treatment |
|---|---|---|
| Products screen | **REUSE** | `src/features/products/ProductsPage.tsx` and `ProductDetailPage.tsx` exist. Keep the skeleton and labelled fixture behaviour until a matching backend endpoint is deployed. |
| Inventory screen | **NEEDS UPDATE** | `src/features/inventory/InventoryPage.tsx` exists but currently calls `mocks/mock-api.ts` and displays a fixture list. Replace only its runtime data path with the deployed single-SKU lookup; retain explicit fixture support only when it remains visibly non-runtime. |
| Orders screen | **REUSE** | `src/features/orders/*` and fixture module exist. No runtime Go read endpoint exists for Orders, so it remains a labelled skeleton. |
| Channels screen | **REUSE** | `src/features/channels/*` and fixture module exist. It must not call marketplaces directly. |
| AI screen | **REUSE** | `src/features/ai/*` and fixture module exist. It must not call an AI provider from the browser. |
| Seller layout | **REUSE** | `src/app/layout/AppShell.tsx` already hosts shared desktop/mobile navigation and active-route handling. |
| Desktop navigation | **REUSE** | Sidebar navigation is implemented in `AppShell.tsx` and styled in `styles.css`. |
| Mobile navigation | **REUSE** | `AppShell.tsx` has four primary destinations plus a “Thêm” menu for Channels and AI; CSS reserves safe-area space. |
| Typed route model | **REUSE** | `src/app/routes.ts` has typed paths and route tests. Retain this lightweight router unless a concrete routing requirement exceeds it; do not add React Router solely because it is common. |
| Theme/CSS tokens | **REUSE** | `src/app/styles.css` already centralizes tokens and responsive rules. Extend, do not replace wholesale. |
| Mock data | **NEEDS UPDATE** | Separate fixtures (`src/mocks/*.ts`) are valuable for undeployed areas and deliberate demo states. The Inventory production flow must no longer present fixtures as live inventory. |
| Proposed Seller OpenAPI | **NEEDS UPDATE** | `docs/contracts/seller-app.proposed.openapi.json` is expressly `proposed-not-deployed`; it is useful for future resources but is not the source for the deployed inventory endpoint. Keep that distinction. |
| Runtime error envelope utilities | **REUSE** | `src/core/api-error.ts` already parses the envelope and keeps `code`, `details`, and `request_id` in `ApiRequestError`. Extend its presentation mapping for deployed inventory read errors rather than reverting to message parsing. |
| Handwritten health/system API module | **NEEDS UPDATE** | `src/core/api.ts` centrally validates base URLs and loads dashboard endpoints. Preserve its safe base URL policy while extracting/reusing common transport for the OpenAPI-based client. |
| Generated TypeScript OpenAPI client | **MISSING** | No `openapi-typescript`, Orval, OpenAPI Generator, generated `src/api` output, or codegen script is present. |
| Screen-level Vitest setup | **MISSING** | Vitest exists, but current configuration is Node-only and there is no DOM rendering test setup. |

## 3. Gaps

1. The deployed inventory UI path is not connected: the current Inventory screen calls `getInventory()` from the mock adapter and renders multiple fixture cards instead of calling `GET /api/v1/inventory/{sku}`.
2. The only deployed inventory read contract is a **single canonical SKU lookup**. The proposed `GET /api/v1/inventory?query=&cursor=&limit=` list endpoint is not deployed, so the frontend must not call or assume it exists.
3. The runtime OpenAPI contract is not yet used to generate TypeScript API types/client bindings.
4. Current Vitest coverage is API/parser/routing/tooling oriented. The required Inventory loading, success, empty/input-guidance, and error screen cases need a DOM test environment.
5. Android is available; iOS platform files are not. `@capacitor/ios` being installed does not mean an iOS native project has been created or validated.
6. The existing implementation has no application-auth flow. The current inventory read endpoint needs no authentication, but future token handling must follow a backend-issued/authenticated design rather than embedding credentials in Vite environment variables.

## 4. Target Architecture

Keep the present application boundary and add only the modules required for a contract-driven API layer. Do not create a second app, microfrontend, or mobile-only frontend.

```text
apps/seller/
├── src/
│   ├── app/                         # App composition, route model, shell and global CSS
│   ├── features/
│   │   ├── inventory/                # Inventory lookup UI and page-specific tests
│   │   └── ...                       # Existing Product/Order/Channel/AI skeletons retained
│   ├── api/
│   │   ├── generated/                # Generated from live Go OpenAPI; never hand-edit
│   │   ├── client.ts                 # Shared typed transport/configuration boundary
│   │   └── inventory.ts              # Thin typed operation wrapper; no stock math
│   ├── config/
│   │   └── env.ts                    # Parse public Vite config once
│   ├── core/                         # Existing shared errors/dashboard API; migrate incrementally
│   ├── mocks/                        # Explicitly labelled fixtures only
│   └── test/
│       └── setup.ts                  # DOM assertion/test setup after it is added
├── scripts/
│   ├── validate-contracts.mjs        # Existing OpenAPI validation
│   └── generate-openapi.mjs or npm script
├── vite.config.ts
├── capacitor.config.ts
└── .env.example
```

The deployed bundle remains one Vite output consumed by both targets:

```text
React + TypeScript source
        ↓ Vite build
apps/seller/dist
        ├── Web browser (Vite dev proxy locally / Nginx in Compose)
        └── Capacitor sync → Android and, when created, iOS WebView assets
```

The existing custom typed History API router remains the default navigation implementation. It already satisfies current route and responsive navigation needs without a new dependency. Reevaluate React Router only when requirements such as nested layouts, route loaders, authenticated route guards, or a materially larger route graph make the current router inadequate.

## 5. OpenAPI Client Strategy

### Source of truth and contract separation

| Contract | Role | Decision |
|---|---|---|
| `apps/api/internal/transport/openapi.json` | Embedded by Go (`router.go`) and served at `GET /api/v1/openapi.json`; lists deployed runtime operations | **Source of truth for generated frontend runtime types/client.** |
| `docs/contracts/seller-app.proposed.openapi.json` | Seller resource proposal marked `proposed-not-deployed` | Validate and retain as design documentation, but do not generate runtime calls from it. |
| `docs/contracts/reservations.proposed.openapi.json` | Proposed contract documentation | Same rule: not a frontend runtime source until handler, runtime OpenAPI, and integration tests are released together. |

### Recommended implementation

No generated TypeScript client currently exists. Add the smallest common code-generation path:

1. Add `openapi-typescript` as a locked **dev dependency** and generate `src/api/generated/openapi.ts` from `../../apps/api/internal/transport/openapi.json`.
2. Add `openapi-fetch` as a runtime dependency and construct one configured client in `src/api/client.ts`, typed by the generated `paths` map.
3. Add an npm script such as `api:generate`; make `api:check` regenerate into a temporary/worktree state or run generation followed by `git diff --exit-code -- src/api/generated/openapi.ts` in CI.
4. Keep one thin `getInventoryBySku(sku, signal)` wrapper in `src/api/inventory.ts`. It invokes the generated `GET /api/v1/inventory/{sku}` operation, converts non-2xx bodies into the existing typed error boundary, and returns the generated response type. It must contain no inventory calculations or local mutation.
5. Use `apps/seller/scripts/validate-contracts.mjs` before generation. It already invokes `@apidevtools/swagger-parser` against runtime and proposed OpenAPI files, so invalid documents fail before generated output is trusted.

This uses the existing OpenAPI validation tool, adds only two standard frontend packages, and avoids a manually maintained endpoint-specific JSON client. The generated file is a committed reproducible artifact; it must have a generated-file header and must never be edited by hand.

### Inventory request/response/error contract

**Actual deployed operation** (not the proposed list endpoint):

| Attribute | Value |
|---|---|
| Method | `GET` |
| Endpoint | `/api/v1/inventory/{sku}` |
| Operation ID | `getInventoryBySKU` |
| Path parameter | Required `sku`, canonical format `^[A-Z0-9][A-Z0-9._-]{0,63}$`, length 1–64 |
| Success | `200` with `InventorySnapshot` |
| Snapshot fields | `variant_id`, `product_id`, `sku`, `color`, `size`, `on_hand`, `reserved`, `safety_buffer`, `available_to_sell`, `version` |
| Error envelope | `{ "error": { "code", "message", "request_id" } }` |
| Error statuses/codes | `400 INVALID_SKU`; `404 SKU_NOT_FOUND`; `503 INVENTORY_UNAVAILABLE` or `INVENTORY_INCONSISTENT`; runtime OpenAPI also documents `500 INTERNAL_ERROR` |

The current Go handler in `apps/api/internal/modules/inventory/handler.go` validates the SKU before the repository, applies a bounded timeout, returns `Cache-Control: no-store`, and avoids leaking DB errors. The frontend should use server-returned `available_to_sell` as-is.

## 6. Inventory API Integration

### UI flow

1. Preserve the existing `/inventory` route and page layout.
2. Change the page from fixture-list rendering to a SKU lookup flow. Read an optional `sku` query value for a linkable/refreshed lookup, but only issue the request after a canonical SKU is provided and submitted/refreshed.
3. In `InventoryPage`, render these explicit states:
   - **Initial/empty input:** guidance to enter a SKU; this is not a claim of zero stock and does not call the API.
   - **Loading:** disable duplicate submit/refresh while retaining navigation.
   - **Success:** render exactly the backend snapshot, including version and all quantities.
   - **`INVALID_SKU`:** show input correction feedback; do not retry automatically.
   - **`SKU_NOT_FOUND`:** render a lookup-not-found state while preserving the search input.
   - **`INVENTORY_UNAVAILABLE` / `INVENTORY_INCONSISTENT` / network failure:** show an unavailable/error state with an explicit retry.
4. Preserve the other feature screens and their visibly labelled fixture adapters, because their runtime APIs are not deployed.
5. Keep the existing inventory fixture module only for intentional mock/demo tests if needed; it must not be selected silently for production lookup success.

### Frontend/backend responsibilities

| React/Vite/Capacitor | Go/PostgreSQL |
|---|---|
| Collect and URL-encode a SKU, render API fields, loading, input guidance, empty/not-found, error and retry states. | Validate canonical SKU, read the authoritative snapshot, compute and return `available_to_sell`, and preserve invariants. |
| Apply basic UX validation and display stable API error codes/request IDs. | Decide stock availability; reserve, confirm, release, expire, prevent oversell, transactions, authorization, and future idempotency semantics. |
| Abort superseded reads and do presentation-only filtering of already received data where useful. | Own all inventory mutations and business decisions. |

The following architecture is prohibited in `apps/seller`:

```ts
// Never add this to React or a browser cache:
const available = onHand - reserved - safetyBuffer;
```

React must neither decide whether stock is sufficient nor derive a fallback quantity when a balance/inventory request fails.

### Local connectivity and CORS

- `scripts/dev-api.mjs` starts the Go service on `127.0.0.1:${API_PORT || 8080}` and obtains local DB values from the gitignored root `.env`.
- In local web development, leave `VITE_API_URL` empty. `apiBase()` returns an empty prefix and Vite proxies `/api` and `/health` from port 5173 to port 8080.
- For a direct browser origin or a packaged native application, set a public HTTPS API origin in `VITE_API_URL`; it may not include credentials, path, query, or fragment. Configure the Go `CORS_ORIGINS` allowlist with the exact frontend origin when required. The current defaults include Vite web origins, `capacitor://localhost`, and `https://localhost`.
- `VITE_API_URL=http://127.0.0.1:8080` is suitable only for local browser-oriented development where that address is reachable. It is not a valid phone/device deployment address. Packaged Android/iOS must use an HTTPS API reachable by that device.
- The current read endpoint requires no auth. If authentication is introduced later, implement it in the backend/API contract and native-safe client session design; do not improvise a static secret in the bundle.

## 7. Responsive Navigation Strategy

Retain the existing `AppShell` rather than replacing it.

- **Desktop (over 760px):** retain the sticky sidebar, visible active route, top bar, and max-width main content.
- **Tablet (up to 1100px):** retain the current narrower sidebar and two-column cards where present.
- **Mobile (760px and below):** retain the fixed bottom navigation for Dashboard, Products, Inventory, and Orders; retain the accessible “Thêm” menu for Channels and AI. Preserve `safe-area-inset-*` padding and 44px/48px touch targets.
- **Inventory result:** use the current card/detail presentation, not a wide desktop table. The single deployed lookup naturally fits small WebView widths and avoids document-level horizontal scrolling.
- **Accessibility:** preserve visible `:focus-visible` styling, `aria-current`/active-state semantics where added, accessible labels, live status/error communication, and reduced-motion support.
- **Tests:** keep the exact existing `desktop-1440x900` and `mobile-390x844` Playwright projects. Browser viewport tests are responsive-web evidence only; they do not prove Android/iOS native execution.

## 8. Environment Configuration

### Public frontend configuration

`apps/seller/.env.example` remains the template:

```dotenv
# Public build-time setting, NOT a secret.
# Empty in local web development: Vite proxies /api and /health.
# Packaged Android/iOS: HTTPS backend reachable from the device.
VITE_API_URL=
```

Planned refinement:

- Parse this value once in `src/config/env.ts` (or retain/refactor the existing `apiBase` implementation into that module).
- Keep origin-only validation: HTTP(S) protocol, no embedded username/password, no path, no query and no fragment.
- Expose the parsed origin to the generated API client and existing dashboard API calls; avoid reading `import.meta.env` throughout components.
- Document that changing `VITE_API_URL` changes the compiled bundle, so the mobile workflow must rebuild and sync afterward.

### Secret rules

Every `VITE_*` value is embedded in the browser/native WebView bundle. The frontend must never define, read, or log:

```text
VITE_DATABASE_PASSWORD
VITE_JWT_SECRET
VITE_NIXTLA_API_KEY
VITE_OPENAI_API_KEY
VITE_PRIVATE_KEY
```

Marketplace credentials, AI provider keys, database credentials, signing keys, and server JWT secrets belong in backend/deployment secret storage only. The root local `.env` is ignored by `.gitignore`; it is backend/database configuration and is not imported by the Vite app. The inspected seller source/configuration has no frontend secret assignment, and `apps/seller/.env.example` declares only the public URL.

Add a lightweight CI/repository check scoped to tracked frontend source/configuration (excluding lockfiles and generated platform/vendor output) that rejects known secret-like `VITE_` names and blocks committed seller `.env` files other than `.env.example`. It must flag values/patterns without printing a secret value to logs.

## 9. Vitest Strategy

### Test foundation

1. Keep existing Node-environment tests for pure route/parser/mobile-config modules.
2. Add `@testing-library/react`, `@testing-library/jest-dom`, and `jsdom` as locked dev dependencies.
3. Update Vite/Vitest configuration so `*.test.tsx` screen tests use `jsdom` and load `src/test/setup.ts`; keep focused API tests in a Node environment where practical.
4. Use `vi.stubGlobal('fetch', ...)` or an equivalent deterministic fetch mock. Do not make screen tests depend on a live database/API.

### Minimum test matrix

| Area | Required cases |
|---|---|
| Inventory screen | Initial input guidance; loading after valid submit; success rendering of the exact server fields including server-provided `available_to_sell`; no-result/not-found state; unavailable/error state with retry. |
| Navigation | Existing typed route unit tests remain. Add screen/shell tests for main routes rendering the correct feature and for desktop/sidebar and mobile/“Thêm” navigation behaviours. |
| API client | Generated typed operation targets `GET /api/v1/inventory/{sku}`; canonical SKU is encoded as a path parameter; response is parsed/returned; `400`, `404`, `503`, malformed JSON/content type, and network errors produce typed/presentable errors; empty base uses the Vite proxy; configured origin uses the validated public base URL. |
| Environment | Reject a base URL with credentials/path/query/hash; permit empty proxy base and valid origin-only HTTP(S) URL. |
| Boundaries | Assert that the UI displays `available_to_sell` from response data. Do **not** add tests that recalculate ATS, reserve, confirm, release, expire, or attempt to duplicate backend invariants. |

Keep Playwright as the browser-level proof for navigation, no horizontal document overflow, and the real Compose health/dashboard path. Add a browser inventory lookup happy path only if the Compose seed and route are intentionally part of that E2E contract; otherwise use Vitest for the response states and retain backend integration tests as the proof of Go inventory behaviour.

## 10. Capacitor Bundle Strategy

The current configuration already satisfies the core bundle-directory invariant:

```text
Vite default build output: apps/seller/dist
Capacitor webDir:          apps/seller/dist
```

`vite.config.ts` has no custom `outDir`; `capacitor.config.ts` explicitly has `webDir: 'dist'`. Do not add `server.url`; packaged applications must receive built static assets rather than a developer machine server.

Verification commands, using npm:

```powershell
cd apps/seller
npm run build
npx cap sync
# preferred existing wrapper:
npm run mobile:sync
npm run mobile:verify
```

`mobile:sync` already runs build before `cap sync`; `mobile:verify` is the repository’s broader packaging/prerequisite check. After changing `VITE_API_URL`, run the build-and-sync command again. Android is present and can be synced today. Creating/syncing/building iOS needs an iOS platform directory and macOS/Xcode evidence; do not claim that it has happened based solely on the installed iOS package.

## 11. Security/Secret Rules

1. Treat all `VITE_*` values as public build-time metadata.
2. The API base URL is allowed in the bundle; credentials, signing material, marketplace tokens, database values, and AI provider keys are not.
3. Keep Go responsible for external provider calls, token storage/refresh, authorization, inventory calculations, and mutation decisions.
4. Continue using the Go error envelope. Render safe message/code/request ID only; never surface raw DB, SQL, stack, upstream credential, or transport details.
5. Do not use the frontend fixture layer to simulate a successful live integration. Persist its visible mock labels for undeployed modules.
6. Continue ignoring `.env`, build output, `node_modules`, native build caches, keystores, and keys as currently configured in `.gitignore`.
7. Do not introduce browser persistence for privileged tokens as part of this task. Authentication design is out of scope until its backend contract exists.

## 12. Implementation Steps

1. **Baseline and contract guard**
   - Run existing npm install/build/test/contract validation commands from `apps/seller` without creating a new project.
   - Confirm the runtime OpenAPI inventory operation remains `getInventoryBySKU` and that the proposed Seller contract remains explicitly non-deployed.

2. **Introduce reproducible OpenAPI generation**
   - Add locked `openapi-typescript` and `openapi-fetch` dependencies.
   - Add generation/check scripts and the committed generated runtime OpenAPI type file.
   - Update CI or the existing validation sequence to reject generated-type drift.

3. **Centralize public runtime configuration and transport**
   - Move/refactor `VITE_API_URL` validation into `src/config/env.ts`.
   - Create one typed OpenAPI fetch client configured from that public origin.
   - Preserve the present dashboard health/system calls by moving them gradually onto shared transport or retaining their parser behind the same configuration boundary; do not regress their abort/no-store/error behaviour.

4. **Add the typed inventory read operation**
   - Implement one thin API wrapper for `GET /api/v1/inventory/{sku}`.
   - Map the existing backend error envelope into `ApiRequestError` and stable UI presentation without parsing human messages.
   - Do not implement or call the undeployed inventory-list endpoint.

5. **Connect the existing Inventory screen**
   - Replace fixture-backed runtime lookup with a submit-driven single-SKU read.
   - Preserve responsive visual language, accessibility, URL navigation, retry, and explicit loading/initial/not-found/unavailable states.
   - Render all returned numeric fields directly; particularly render `available_to_sell` without formula or optimistic local changes.

6. **Preserve the rest of the Seller skeleton**
   - Keep Product, Orders, Channels, and AI routes/screens/layout/mock adapters. Their mocks remain visibly labelled until corresponding Go endpoints are deployed.
   - Keep the existing manual router and `AppShell` unless implementation exposes a concrete routing gap.

7. **Add focused tests**
   - Add DOM test infrastructure and Inventory screen tests.
   - Expand API/env client tests, keep current route/API/mobile tooling tests, and update E2E selectors only when required by the new Inventory interaction.
   - Do not duplicate Go inventory business tests in frontend Vitest.

8. **Verify shared web/native packaging**
   - Run typecheck, unit tests, Vite build, contract validation, Playwright responsive tests as appropriate, then `npm run mobile:sync`.
   - Inspect `dist` and the Android public assets/sync result to confirm the Vite bundle is what Capacitor copied. Record iOS as blocked unless it is genuinely created and verified on macOS/Xcode.

9. **Secret review before completion**
   - Check tracked frontend configuration/source/generated output for prohibited `VITE_*` secret names and accidental credentials.
   - Verify `.env.example` contains only public sample configuration and no actual secret values.

## 13. Definition of Done

The task is complete only when all of the following are true:

- [ ] The existing `apps/seller` React 19 + strict TypeScript + Vite application is extended; no parallel React project, mobile-only UI, or new package manager is introduced.
- [ ] `npm run build` completes successfully and produces the shared Vite bundle in `apps/seller/dist`.
- [ ] Runtime OpenAPI at `apps/api/internal/transport/openapi.json` generates committed TypeScript types and a typed client is used for the deployed inventory lookup.
- [ ] `/inventory` calls `GET /api/v1/inventory/{sku}` against the Go backend and displays the backend response including `available_to_sell` without local inventory math.
- [ ] Inventory initial, loading, success, invalid SKU, not-found, unavailable, network-error, and retry experiences are explicit and tested at the correct layer.
- [ ] Product, Orders, Channels, and AI skeleton work is preserved and continues to identify mock/non-runtime data clearly.
- [ ] Desktop/mobile navigation remains responsive and accessible at the existing 1440×900 and 390×844 browser projects.
- [ ] Vitest covers the Inventory screen states, primary navigation, API request/response/error/base URL behaviour, and does not reimplement Go inventory invariants.
- [ ] `VITE_API_URL` is the only frontend environment setting required for this integration, is documented as public, and no frontend bundle/source/configuration contains secrets.
- [ ] Vite `dist` equals Capacitor `webDir`; `npm run mobile:sync` builds then syncs that directory. Android/iOS claims are limited to evidence actually obtained.

## 14. Risks / Blockers

| Risk or blocker | Current status | Mitigation/decision |
|---|---|---|
| Inventory list/search endpoint is only proposed | **Known constraint, not blocked** | Implement the deployed single-SKU lookup; do not call `GET /api/v1/inventory?query=...` until Go handler and runtime contract exist. |
| Proposed vs runtime contracts can be confused | **Known constraint** | Generate only from `apps/api/internal/transport/openapi.json`; preserve proposed contracts and their labels. |
| Current UI inventory fixtures differ from backend seed SKUs | **Known constraint** | Replace production lookup data path; use actual seeded SKU examples such as `SHOE-001-BLK-42` in integration tests/documentation. |
| DOM screen-test tooling is absent | **Implementation work required** | Add minimal Testing Library/jsdom setup rather than skipping screen coverage or using E2E for every state. |
| Native iOS project/evidence absent | **Blocked for iOS-native proof only** | Android project exists. iOS sync/build/run requires `cap add ios` and macOS/Xcode; do not block the web/shared-bundle work on unavailable native evidence, but do not mark iOS verified. |
| Mobile device cannot reach local loopback API | **Known deployment constraint** | Require a device-reachable HTTPS backend in public `VITE_API_URL` and matching exact backend CORS origin before native device testing. |
| Secrets could be accidentally placed in Vite config | **Preventable risk** | Centralize/allowlist public frontend config and add a tracked-source secret-name check; keep external provider credentials backend-only. |
| Auth/RBAC not deployed for Seller UI | **Out of scope for this foundation** | The existing inventory read is unauthenticated. Future auth needs a separate backend/API contract and threat-modelled frontend session implementation. |

---

## Task Readiness

```text
TASK READINESS:
READY

FILES EXPECTED TO CHANGE:
- apps/seller/package.json
- apps/seller/package-lock.json
- apps/seller/vite.config.ts
- apps/seller/.env.example
- apps/seller/src/core/api.ts
- apps/seller/src/core/api.test.ts
- apps/seller/src/core/api-error.ts
- apps/seller/src/core/api-error.test.ts
- apps/seller/src/features/inventory/InventoryPage.tsx
- apps/seller/src/app/App.tsx (only if Inventory props/routing integration needs it)
- apps/seller/src/app/styles.css
- apps/seller/e2e/seller-navigation.spec.ts (only if selectors/lookup flow require adjustment)
- .github/workflows/ci.yml or the existing frontend verification path (to reject OpenAPI generated-code drift and run new tests)

FILES EXPECTED TO CREATE:
- docs/frontend/react-foundation-plan.md
- apps/seller/src/api/generated/openapi.ts
- apps/seller/src/api/client.ts
- apps/seller/src/api/inventory.ts
- apps/seller/src/api/inventory.test.ts
- apps/seller/src/config/env.ts
- apps/seller/src/config/env.test.ts
- apps/seller/src/features/inventory/InventoryPage.test.tsx
- apps/seller/src/test/setup.ts
- apps/seller/scripts/generate-openapi.mjs (or an equivalent generation mechanism)

BLOCKERS:
- None for the shared React/Vite foundation and the deployed Go single-SKU inventory read.
- iOS native validation remains blocked until an iOS platform is created and a macOS/Xcode environment is available.
- Server-side inventory list/search, authentication/RBAC, marketplace integration, and AI provider integration are not deployed and are explicitly out of scope for this implementation.
```
