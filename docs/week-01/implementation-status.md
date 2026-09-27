# Week 01 — Implementation Verification & Demo Evidence

## 1. Demo environment

- Date: 2026-09-27
- Branch: `main`
- Commit: `a0136c6dc3c104323219469c8989ebaea5e67470`
- OS: Windows 11 Home Single Language, `win32/x64`
- Go: `go1.26.3 windows/amd64`
- Node: `v24.9.0`
- npm: `11.17.0`
- Browser evidence: Chromium through Playwright screenshot CLI; Playwright `1.58.2`
- Backend URL: `http://127.0.0.1:8080` (not running in this verification)
- Frontend URL: `http://127.0.0.1:5174` (Vite dev server)
- Docker: installed, but Docker Desktop Linux engine was unavailable during verification

The working tree already contained untracked project documentation. No source-code file was changed during this verification.

## 2. Verification summary

| Component | Expected proof | Status | Evidence |
|---|---|---|---|
| Go backend | Process starts and serves a real HTTP response | NOT VERIFIED | `evidence/go-api/compose-up.log`, `compose-exit.txt`, `inventory-api.log` |
| React Seller App | Build succeeds and browser renders the app | VERIFIED | `evidence/web/build.log`, `dev-server.log`, `http-check.log`, desktop/mobile screenshots |
| Inventory screen | Browser request reaches Go and response renders in UI | PARTIAL | UI/source and unit tests exist; live Go response was not available. See Section 5 |
| Responsive shell | Basic shell renders at desktop and mobile browser viewports | VERIFIED | `seller-web-desktop.png`, `seller-web-mobile.png`; this is shell evidence only |
| Capacitor | React build and `cap sync` use the configured web bundle | PARTIAL | `evidence/app/capacitor-sync.log`, `mobile-verify.log`; native build/launch not verified |
| Other features | Feature-specific runtime proof | NOT IMPLEMENTED / NOT VERIFIED | Section 8 |

## 3. Go backend evidence

### Implementation found

- Server entrypoint: `apps/api/cmd/server/main.go`
- Router: `apps/api/internal/transport/router.go`
- Runtime inventory route: `GET /api/v1/inventory/{sku}`
- Database-backed repository: `apps/api/internal/modules/inventory`
- Compose API service: `compose.yaml`, bound to `127.0.0.1:8080`

### Commands used

```powershell
node scripts/setup.mjs
docker compose up --build -d --wait
Invoke-WebRequest -UseBasicParsing `
  -Uri 'http://127.0.0.1:8080/api/v1/inventory/SHOE-001-BLK-42' `
  -Method Get -TimeoutSec 5
```

### Result

`node scripts/setup.mjs` completed without changing `.env`. The Compose command failed before starting PostgreSQL/API because the Docker Desktop Linux engine was unavailable:

```text
unable to get image 'postgres:17-alpine'
open //./pipe/dockerDesktopLinuxEngine: The system cannot find the file specified.
exit_code=1
```

The inventory request therefore returned no HTTP response. No response body or server log is claimed as evidence.

Evidence:

- `evidence/go-api/setup.log`
- `evidence/go-api/compose-up.log`
- `evidence/go-api/compose-exit.txt`
- `evidence/go-api/inventory-api.log`
- Screenshot placeholder: `evidence/go-api/inventory-api-screenshot-placeholder.md`

### Conclusion

The Go inventory implementation and endpoint are present in source, but the backend was **NOT VERIFIED at runtime in this session**. The source files are not proof that the process or database response ran.

## 4. React Seller App evidence

### Commands used

```powershell
cd apps/seller
npm run build
npm run test
npm run dev -- --host 127.0.0.1 --port 5174
```

### Results

- Production build: PASS. TypeScript check and Vite build completed.
- Unit tests: PASS, 8 test files and 39 tests.
- Dev server: PASS at `http://127.0.0.1:5174`.
- HTTP document check: `200 text/html`.
- Browser screenshots were captured at desktop and mobile browser viewports.

Evidence:

- `evidence/web/build.log`
- `evidence/web/unit-tests.log`
- `evidence/web/dev-server.log`
- `evidence/web/http-check.log`
- `evidence/web/seller-web-desktop.png`
- `evidence/web/seller-web-mobile.png`

### Conclusion

The Seller App shell **VERIFIED** as a buildable and browser-renderable React/Vite application. This does not prove backend-connected screens.

## 5. React → Go Inventory integration

### Expected request

- URL: `GET /api/v1/inventory/SHOE-001-BLK-42`
- Method: `GET`
- Expected runtime status with seeded database: `200`
- Expected response source: Go repository/PostgreSQL, not frontend mock data

The source path is present:

`InventoryPage.tsx` → `getInventoryBySku()` → generated API client → `/api/v1/inventory/{sku}`.

### Browser verification result

The browser integration test was run against the Vite server while Go/PostgreSQL was unavailable. It timed out waiting for the expected inventory response, so a real Go `200` response was **not observed**. The test result is evidence of a blocked verification, not evidence of integration success.

Evidence:

- `evidence/web/network-integration-test.log`
- `evidence/web/inventory-screen-desktop.png` shows the inventory screen shell/idle state only
- `evidence/web/network-log-placeholder.md` describes the screenshot/network capture still required after backend startup
- `apps/seller/src/features/inventory/InventoryPage.tsx`
- `apps/seller/src/api/inventory.ts`

### Conclusion

Status: **PARTIAL**. The request path is implemented and unit-tested, but React → Go → PostgreSQL → rendered response was not demonstrated in this environment.

## 6. Responsive shell

- Desktop viewport evidence: `1440x900`, `seller-web-desktop.png`
- Mobile browser viewport evidence: `390x844`, `seller-web-mobile.png`
- Inventory desktop shell evidence: `inventory-screen-desktop.png`

The evidence demonstrates a basic responsive Seller App shell and viewport rendering. It does **not** establish pixel-perfect design, native Android/iOS behavior, or complete responsive feature coverage.

Status: **VERIFIED for basic browser shell only**.

## 7. Capacitor

### Configuration

- Config: `apps/seller/capacitor.config.ts`
- `webDir`: `dist`
- No development `server.url` configured
- Android project exists under `apps/seller/android`

### Commands and results

```powershell
cd apps/seller
npm run mobile:sync
npm run mobile:android:build
npm run mobile:verify
```

| Layer | Result | Evidence |
|---|---|---|
| React production build | PASS | `evidence/app/capacitor-sync.log` |
| Capacitor `webDir=dist` checks | PASS | `evidence/app/mobile-verify.log` |
| `cap sync` | PASS | `evidence/app/capacitor-sync.log` |
| Android native build | NOT VERIFIED | Gradle failed with `-classpath requires class path specification`; `android-build.log` |
| Android native launch | NOT VERIFIED | Android SDK/adb unavailable; `mobile-verify.log` |
| iOS native build/launch | NOT VERIFIED | Windows host has no macOS/Xcode; `mobile-verify.log` |

### Conclusion

Capacitor is **PARTIAL**: React build and sync are verified. This must be described as `sync verified`, not as a completed native mobile app.

## 8. Feature status

| Feature | Status | Evidence / Notes |
|---|---|---|
| Seller shell/navigation | VERIFIED | Browser screenshots and React build; basic shell only |
| Product management | PARTIAL | Mock/skeleton UI exists; no runtime product API demonstrated |
| Product Variant / SKU model | PARTIAL | Go schema/seed and inventory lookup source exist; end-to-end runtime not demonstrated |
| Inventory read | NOT VERIFIED | Endpoint and UI code exist, but backend/database did not start |
| Reserve/sell | NOT VERIFIED | Source/tests exist in repository; no live API run in this verification |
| Marketplace sync | NOT IMPLEMENTED | No verified marketplace runtime or credentials |
| Channel Adapter | NOT IMPLEMENTED | Architecture/source proposal only; no demonstrated adapter runtime |
| Event-driven sync | NOT IMPLEMENTED | No demonstrated event/outbox/worker runtime |
| AI modules | NOT IMPLEMENTED | No verified AI provider/model runtime |
| Capacitor web bundle sync | VERIFIED | `npm run mobile:sync` passed |
| Android native build | NOT VERIFIED | Gradle/SDK environment blocked |
| iOS native build/launch | NOT VERIFIED | Requires macOS/Xcode |

## 9. Not yet demonstrated

- Go API process running against PostgreSQL in this session.
- Real HTTP response from `GET /api/v1/inventory/SHOE-001-BLK-42`.
- Browser Network evidence showing a successful React → Go inventory request.
- Inventory response rendered from the live backend.
- Reserve/sell live demo in the current environment.
- Marketplace API, sandbox, adapter, webhook, or synchronization demo.
- Event-driven synchronization, outbox, worker, or SSE demo.
- AI model/provider request and applied recommendation.
- Android native build and launch.
- iOS native build and launch.

## 10. Short conclusion

### VERIFIED

- React/Vite production build.
- Seller App browser dev server and basic shell render.
- Desktop and mobile browser viewport screenshots.
- React unit tests in the current checkout.
- Capacitor `webDir=dist` checks and `cap sync`.

### BASIC/PROTOTYPE ONLY

- Seller App product/order/channel/AI screens are skeleton/mock surfaces.
- Inventory screen and API client are implemented, but live integration is not demonstrated.
- Capacitor bundle synchronization is verified; native app completion is not.

### NOT YET VERIFIED / NOT IMPLEMENTED

- Go/PostgreSQL runtime and real inventory API response in this session.
- React → Go inventory integration.
- Marketplace/event-driven synchronization.
- AI modules.
- Native Android/iOS build and launch.
