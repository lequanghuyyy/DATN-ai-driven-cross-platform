# React + TypeScript Foundation Result

> **Implementation date:** 2026-09-26
>
> **Scope:** existing `apps/seller` application was extended; no new frontend project or package manager was introduced.

## 1. Architecture implemented

The repository continues to use one shared frontend:

```text
React 19 + TypeScript
        ↓
Vite build → apps/seller/dist
        ├── Web browser
        └── Capacitor Android WebView assets
```

The existing typed History API router (`apps/seller/src/app/routes.ts`), responsive `AppShell`, feature folders, and CSS token/breakpoint foundation were retained. The application still uses **npm** (`apps/seller/package-lock.json`). React Router was not added because the current typed route implementation already serves the present route graph.

New API-related modules are:

```text
apps/seller/src/
├── api/
│   ├── generated/openapi.ts  # generated; do not hand-edit
│   ├── client.ts             # configured typed OpenAPI fetch client
│   └── inventory.ts          # GET inventory-by-SKU operation
├── config/env.ts             # public Vite API-origin validation
└── test/setup.ts             # Vitest DOM matcher setup
```

## 2. Routes

Existing routes remain available:

- `/` — Dashboard
- `/products`, `/products/:id`
- `/inventory` — real one-SKU inventory lookup
- `/orders`, `/orders/:id`
- `/channels`, `/channels/:id`
- `/ai`, `/ai/:id`

Desktop sidebar and mobile bottom navigation/“Thêm” menu are preserved in `src/app/layout/AppShell.tsx`. Existing CSS keeps the 1100px tablet and 760px mobile breakpoints, safe-area padding, focus styles, and one-column mobile cards. The Inventory lookup form stacks at the mobile breakpoint and the result remains a card instead of a wide table.

## 3. OpenAPI client

**Runtime source of truth:** `apps/api/internal/transport/openapi.json`.

This is the Go-embedded, deployed API specification. The Seller and reservations files under `docs/contracts/` remain marked proposed and are not used to make runtime frontend calls.

Commands:

```powershell
cd apps/seller
npm run validate:contracts
npm run api:generate
npm run api:check
```

- `api:generate` runs `scripts/generate-openapi.mjs` and writes `src/api/generated/openapi.ts` using `openapi-typescript`.
- `api:check` regenerates and fails when the generated source has drifted from the checked-in contract binding.
- `src/api/client.ts` configures `openapi-fetch` with the validated public API origin.

## 4. Environment setup

`apps/seller/.env.example` contains only:

```dotenv
VITE_API_URL=
```

This variable is public build-time configuration:

- Leave it empty for local web development. Browser requests use `/api` and Vite proxies to `http://127.0.0.1:8080`.
- For packaged Android/iOS, set an **HTTPS origin reachable from the device**, then rebuild and sync.
- `src/config/env.ts` rejects non-HTTP(S) values and origins with credentials, a path, a query, or a fragment.

Do not add passwords, JWT signing values, marketplace/provider keys, database URLs, private keys, or tokens to any `VITE_*` value.

## 5. Inventory API integration

### Actual endpoint used

```text
GET /api/v1/inventory/{sku}
Operation ID: getInventoryBySKU
```

`InventoryPage` now submits a canonical SKU through this flow:

```text
InventoryPage
  → src/api/inventory.ts
  → typed openapi-fetch client
  → Go GET /api/v1/inventory/{sku}
  → server snapshot rendered unchanged
```

The UI displays backend-provided `sku`, `color`, `size`, `variant_id`, `product_id`, `on_hand`, `reserved`, `safety_buffer`, `available_to_sell`, and `version`. It has explicit initial-input, loading, success, not-found, invalid/unavailable/error, retry, and refresh states.

`available_to_sell` is never calculated in React. The only matching ATS formula text found in Seller source is the generated OpenAPI description copied from the Go contract; it is not executable frontend logic.

### Real integration evidence

A local Go/browser runtime integration attempt could not be started in this session because the execution harness repeatedly rejected the server-start tool request before process launch. Therefore no live HTTP/UI screenshot or sanitized runtime payload is claimed here. This is a **verification blocker**, not a substitute with fixture evidence.

To verify locally after the database prerequisite is ready:

```powershell
# repository root
node scripts/dev-api.mjs

# another terminal
cd apps/seller
npm run dev
```

Open `/inventory`, submit the seeded SKU `SHOE-001-BLK-42`, and verify the browser requests `GET /api/v1/inventory/SHOE-001-BLK-42` through Vite's proxy with HTTP 200. The backend documentation (`docs/specs/inventory-schema.md`) records the seeded response shape and Go handler coverage.

## 6. Vitest coverage

Added:

- `src/config/env.test.ts` — public API origin validation.
- `src/api/inventory.test.ts` — deployed GET path, typed snapshot response, structured non-2xx envelope, and non-JSON HTTP failure.
- `src/features/inventory/InventoryPage.test.tsx` — initial input state, loading, server-supplied success data, not-found state, typed error and retry.

Added minimal DOM test dependencies: React Testing Library, `@testing-library/jest-dom`, and jsdom. The existing parser, route, mock, and Capacitor configuration tests are retained.

**Executed:**

```text
npm --prefix apps/seller test
39 passed / 0 failed
```

## 7. Vite build

**Executed:**

```text
npm --prefix apps/seller run build
```

Result: **PASS** (TypeScript `tsc --noEmit` and Vite production build).

Output directory:

```text
apps/seller/dist
```

The verified build emitted `dist/index.html`, CSS, and the application JavaScript bundle.

## 8. Capacitor sync

`apps/seller/capacitor.config.ts` uses:

```ts
webDir: 'dist'
```

Vite has no custom `outDir`, so its production output is also `dist`.

**Executed:**

```text
npm --prefix apps/seller run mobile:sync
```

Result: **PASS**. The command rebuilt the Vite bundle then Capacitor copied it from `dist` to:

```text
apps/seller/android/app/src/main/assets/public
```

Capacitor reported successful Android copy/update and web update. The repository has an Android platform. It does not have an `apps/seller/ios` platform directory; iOS sync/build/run remains unverified and requires adding the platform on macOS/Xcode.

## 9. Secret scan

Added `npm run check:secrets`, backed by `apps/seller/scripts/check-frontend-secrets.mjs`, to inspect tracked/untracked Seller source/configuration (excluding dependencies, build output, and its own policy source) for prohibited public configuration names such as `VITE_*PASSWORD`, `VITE_*SECRET`, `VITE_*PRIVATE_KEY`, `VITE_*API_KEY`, `VITE_*TOKEN`, `VITE_OPENAI`, `VITE_NIXTLA`, `VITE_AWS_SECRET`, and `VITE_DATABASE_URL`. CI runs this check alongside OpenAPI validation and generated-client drift detection.

**Executed:** `npm --prefix apps/seller run check:secrets` — **PASS**. No frontend secret-bearing configuration or source match was found. The gitignore continues to exclude `.env`, `.env.*`, build output, native build caches, keys, keystores, and `node_modules`, while retaining `.env.example`.

## 10. Known blockers

1. **Live local browser-to-Go evidence:** blocked in this session because the harness rejected every background server-start request before execution. The real endpoint/client implementation and unit proof exist, but the task should not claim a live UI request was observed until the documented local/Compose command is run.
2. **Native iOS verification:** no iOS platform directory exists, and Windows cannot provide macOS/Xcode evidence. This does not affect the verified shared Vite/Android bundle sync.
3. Products, Orders, Channels, and AI remain intentionally labelled fixtures because corresponding read APIs are proposed rather than deployed. They were preserved and are not presented as live runtime integration.

## 11. How to run

```powershell
# Frontend dependencies and checks
cd apps/seller
npm ci
npm run validate:contracts
npm run api:check
npm test
npm run build
npm run mobile:sync

# Local web + Go inventory lookup (requires root .env/database prerequisites)
# terminal 1, repository root
node scripts/dev-api.mjs

# terminal 2
cd apps/seller
npm run dev
```

## 12. Definition of Done

- [x] Existing application/prototype reused where appropriate.
- [x] React + TypeScript working.
- [x] Vite development configuration retained.
- [x] Responsive navigation retained and Inventory layout extended responsively.
- [x] Runtime OpenAPI TypeScript client configured and generated.
- [x] Public environment configuration documented and validated.
- [ ] Inventory screen calls a live Go process in this session — implementation is complete but local runtime observation is blocked as described above.
- [x] Loading state.
- [x] Empty/initial and not-found states.
- [x] Error state.
- [x] Success state rendering backend schema fields.
- [x] Vitest passes: 39 passed / 0 failed.
- [x] Production web build passes.
- [x] Capacitor `webDir` matches Vite output: `dist`.
- [x] Capacitor Android sync passes.
- [x] No frontend secret found by the reviewed patterns.
- [x] No duplicated inventory business logic; React only renders backend-provided ATS.
