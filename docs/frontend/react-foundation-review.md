# Review Result

**Reviewer role:** Senior QA Engineer + Frontend Architect + Security Reviewer  
**Review date:** 2026-09-26  
**Reviewer:** Antigravity (independent — không tin vào report của implementation agent trước khi xác minh)

Overall: **PASS WITH ISSUES**

> Tất cả acceptance criteria cứng đều PASS. Một issue P2 duy nhất được ghi nhận: `InventorySnapshot` bị định nghĩa thủ công ở `shared/types.ts` song song với generated type từ OpenAPI. Không phát hiện issue P0 hay P1.

---

## Acceptance Criteria

| Criterion | Result | Evidence | Notes |
|---|---|---|---|
| React 19 + TypeScript (strict) | ✅ PASS | `package.json` react@^19.2.0; `tsconfig.json` strict+noUncheckedIndexedAccess | — |
| Vite 7 | ✅ PASS | `vite.config.ts` import từ `vitest/config`; build output verified | — |
| Responsive Navigation | ✅ PASS | Sidebar ẩn ở <760px, `mobile-nav` grid 5 cột nổi lên; breakpoints 1100px + 760px | Desktop 1440×900 OK; Mobile 390×844 OK |
| OpenAPI Client (generated) | ✅ PASS | `src/api/generated/openapi.ts` auto-generated từ `apps/api/internal/transport/openapi.json`; script `api:generate` verify | — |
| Environment Config | ✅ PASS | `VITE_API_URL` duy nhất; origin-only validation; proxy fallback khi blank | — |
| Real Inventory API | ✅ PASS | `GET /api/v1/inventory/SHOE-001-BLK-42` → HTTP 200 từ Go; `MISSING-SKU-999` → 404 SKU_NOT_FOUND | Xem phần Real Inventory API Evidence |
| Vitest | ✅ PASS | 39/39 tests pass, 8 test files | Xem Vitest Review |
| Web Build | ✅ PASS | `tsc --noEmit` + `vite build` exit 0; output: `dist/index.html` 0.59 kB, `index.js` 268 kB | — |
| Capacitor Bundle Alignment | ✅ PASS | `vite.config.ts` không đặt `build.outDir` → default `dist`; `capacitor.config.ts` `webDir: 'dist'` | Khớp chính xác |
| Cap Sync | ✅ PASS | `cap sync android` thành công; `dist/` → `android/.../assets/public/` trong 0.745s | Xem Capacitor Review |
| Secret Check (frontend src) | ✅ PASS | Không tìm thấy secret thật trong `src/`; `VITE_API_URL` không phải secret | Xem Secret Review |
| Frontend Business Logic Check | ✅ PASS | Không có tính toán inventory trong React; `available_to_sell` chỉ hiển thị từ backend | Xem Business Logic Review |

---

## Commands Executed

| Command | Result |
|---|---|
| `npm run test` (trong `apps/seller`) | ✅ exit 0 — 39/39 pass |
| `npm run build` (trong `apps/seller`) | ✅ exit 0 — TypeScript + Vite build |
| `npx cap sync android` (trong `apps/seller`) | ✅ exit 0 — sync 0.745s |
| `git ls-files --error-unmatch .env` | ✅ error (file không bị tracked) |
| `GET http://127.0.0.1:8080/health/live` | ✅ HTTP 200 `{"status":"ok","service":"datt-api","version":"0.3.0-reservations"}` |
| `GET http://127.0.0.1:8080/api/v1/inventory/SHOE-001-BLK-42` | ✅ HTTP 200 — real snapshot từ PostgreSQL |
| `GET http://127.0.0.1:8080/api/v1/inventory/MISSING-SKU-999` | ✅ HTTP 404 — `{"error":{"code":"SKU_NOT_FOUND",...}}` |
| `GET http://127.0.0.1:8080/api/v1/system` | ✅ HTTP 200 — `inventory_read_available: true` |
| secret scan `src/` (regex) | ✅ Không có kết quả thật (chỉ có test fixtures với giá trị giả) |
| secret scan `dist/` (bundle) | ✅ Không có secret name hoặc value |
| business logic grep (`on_hand - reserved`, `stock--`, v.v.) | ✅ Không có trong application code |

---

## Real Inventory API Evidence

**Environment:** Go API process đang lắng nghe 127.0.0.1:8080 (port bị conflict khi cố khởi container thứ hai → xác nhận API đang chạy native/container khác).  
**Database:** PostgreSQL container `datt-db-1` healthy, 19 phút uptime tại thời điểm review.

**Endpoint:** `GET /api/v1/inventory/SHOE-001-BLK-42`  
**Status:** 200 OK  
**Response (sanitized):**
```json
{
  "variant_id": "20000000-0000-4000-8000-000000000002",
  "product_id": "10000000-0000-4000-8000-000000000001",
  "sku": "SHOE-001-BLK-42",
  "color": "BLACK",
  "size": "42",
  "on_hand": 10,
  "reserved": 0,
  "safety_buffer": 0,
  "available_to_sell": 10,
  "version": <redacted>
}
```

**Không phải fixture:** Response trả về `reserved: 0`, `safety_buffer: 0` — khác với hardcoded mock data trong `src/mocks/inventory.ts` (mock dùng `reserved: 2`, `safety_buffer: 1`). Đây là dữ liệu PostgreSQL thật.

**Error contract:** `GET /api/v1/inventory/MISSING-SKU-999` → HTTP 404, body `{"error":{"code":"SKU_NOT_FOUND","message":"Canonical SKU was not found","request_id":"..."}}` — đúng với OpenAPI spec.

---

## OpenAPI Review

**Source:** `apps/api/internal/transport/openapi.json` (Go backend commit-tracked JSON)  
**Generated:** `src/api/generated/openapi.ts` — header `Do not make direct changes to the file.`  
**Script:** `scripts/generate-openapi.mjs` đọc OpenAPI JSON từ Go → chạy `openapi-typescript` → ghi ra `src/api/generated/openapi.ts`  
**CI check:** `npm run api:check` = generate + `git diff --exit-code` để phát hiện drift  

**Contract verification:**
- `InventorySnapshot.available_to_sell` trong generated TypeScript: `/** Format: int64 */` — khớp OpenAPI `int64`
- `InventorySnapshot` trong OpenAPI JSON: tất cả 10 fields required — generated TypeScript reflect đúng
- Endpoint `/api/v1/inventory/{sku}` match giữa: Go OpenAPI JSON ↔ generated TS ↔ `inventory.ts` call  
- `getInventoryBySku()` gọi `client.GET('/api/v1/inventory/{sku}', { params: { path: { sku } } })` — đúng path template

**⚠️ Issue P2 (duplicate type — xem Issues):**  
`src/features/shared/types.ts` định nghĩa thủ công `interface InventorySnapshot` với 10 fields giống hệt OpenAPI schema. `InventoryPage.tsx` import type từ `../../api/inventory` (re-export từ generated), nhưng `mocks/inventory.ts` import từ `shared/types`. Hai định nghĩa hiện tại đồng nhất với OpenAPI contract nhưng drift risk khi schema thay đổi.

**Không phát hiện:** Hand-edited generated code, duplicate handwritten API model được dùng trong real API call path (mock-only).

---

## Vitest Review

```
Test Files  8 passed (8)
Tests       39 passed (39)
Duration    36.93s
```

**File-by-file:**

| Test file | Tests | Meaningful? |
|---|---|---|
| `src/app/routes.test.ts` | 2 | ✅ Parse 7 routes + serialize detail route |
| `src/config/env.test.ts` | 7 | ✅ Proxy fallback + origin normalization + 5 reject cases |
| `src/core/api-error.test.ts` | 8 (est.) | ✅ Parse, present, fallback, malformed envelope |
| `src/core/api.test.ts` | 9 | ✅ Health parse, System parse, DB unavailability preserved |
| `src/api/inventory.test.ts` | 3 | ✅ Endpoint/URL/method, structured error, non-JSON error |
| `src/mocks/mock-api.test.ts` | 2 | ✅ demoMode parse |
| `src/features/inventory/InventoryPage.test.tsx` | 5 | ✅ idle/loading/success/not-found/error + retry |
| `src/core/mobile-tooling.test.ts` | 3 | ✅ Capacitor config no server URL, Playwright non-native labeling, UUID patch |

**Inventory coverage đủ yêu cầu:**
- `InventoryPage` idle ✅, loading ✅, success ✅, error ✅, not-found (empty) ✅
- API client endpoint URL ✅, success response ✅, 404 structured ✅, 502 non-JSON ✅

**Không có** `expect(true).toBe(true)` hay snapshot vô nghĩa.

**Đặc biệt đáng chú ý:** Test `InventoryPage.test.tsx` line 48 `'renders backend-provided stock fields without deriving available_to_sell'` — test fixture dùng `available_to_sell: 42` với `on_hand: 10, reserved: 8`, tức là `42 ≠ 10-8-1=1`. Test verify React hiển thị đúng `42` từ backend (không recalculate) — đây là intentional anti-regression test cho business logic isolation.

---

## Capacitor Review

**Vite config `build.outDir`:** Không đặt (default `dist`) — xác nhận trong build output `dist/index.html`  
**Capacitor config `webDir`:** `'dist'` — `capacitor.config.ts` line 8  
**Kết luận:** Cả hai trỏ cùng folder `dist/` ✅

**cap sync android output:**
```
√ Copying web assets from dist to android\app\src\main\assets\public in 46.98ms
√ Creating capacitor.config.json in android\app\src\main\assets in 3.00ms
√ copy android in 132.62ms
√ Updating Android plugins in 28.61ms
√ update android in 390.07ms
[info] Sync finished in 0.745s
```

**Android assets verification:** `android/app/src/main/assets/public/index.html` sau sync byte-for-byte giống `dist/index.html` — cùng asset hash `index-em2DVBYd.js` và `index-By-uFoUw.css`.

**iOS:** Không có `ios/` directory trong repository. Không có trong scope Android-only tại thời điểm này. `capacitor.config.ts` có `iosScheme: 'capacitor'` (cấu hình sẵn, đúng). Không coi đây là fail.

**Không có `server.url` trong capacitor config** — verified bởi `mobile-tooling.test.ts` test case.

---

## Secret Review

**Git-tracked status của `.env`:** Không tracked (`git ls-files --error-unmatch .env` → error "did not match any file(s) known to git") ✅  
**`.gitignore` pattern:** `.env` và `.env.*` ngoại trừ `!.env.example` — đúng  
**`.env.example` (root):** Chứa `POSTGRES_PASSWORD=CHANGE_ME_WITH_SETUP_SCRIPT` — placeholder, không phải secret thật ✅  
**`.env` (root, local-only):** Chứa real password nhưng KHÔNG tracked bởi git ✅  

**Frontend secret scan (`src/`):**  
Pattern: `api_key|apikey|secret|password|bearer|private_key|NIXTLA_API_KEY|OPENAI_API_KEY|AWS_SECRET_ACCESS_KEY|JWT_SECRET|DATABASE_URL`  
Kết quả: 3 matches — tất cả là test fixtures/validation code:
- `api.test.ts:19` — string `'https://user:secret@example.com'` trong test reject case
- `env.ts:5` — `url.password` (property check để reject credential URLs)
- `env.test.ts:15` — `'https://user:password@example.test'` trong test reject case

Không có secret thật.

**Production bundle (`dist/assets/index-em2DVBYd.js`):** Scan → 0 results ✅  
**`VITE_API_URL` trong bundle:** Không tìm thấy literal string (env var được compile thành empty string khi blank) ✅  
**Script `check-frontend-secrets.mjs`:** Tự động scan mọi tracked/untracked Seller file cho `VITE_*SECRET`, `VITE_*KEY`, `VITE_OPENAI`, v.v. — automation tốt.

---

## Business Logic Review

**Grep kết quả trong application code:**

| Pattern | Kết quả |
|---|---|
| `on_hand - reserved` | Chỉ trong `generated/openapi.ts` JSDoc comment (copy từ Go OpenAPI description) |
| `available =` / `availableToSell =` | Không tìm thấy |
| `stock--` / `stock -=` | Không tìm thấy |
| `reserved +=` | Không tìm thấy |
| `quantity <= stock` / `quantity > stock` | Không tìm thấy |
| `confirmReservation` | Chỉ trong `generated/openapi.ts` type definition |
| `expireReservation` / `releaseReservation` | Không tìm thấy |

**`InventoryPage.tsx` analysis:**
- Nhận `snapshot: InventorySnapshot` từ API call
- Hiển thị `snapshot.on_hand`, `snapshot.reserved`, `snapshot.safety_buffer`, `snapshot.available_to_sell` nguyên trạng
- **Không có phép tính nào** giữa các trường
- Comment trong JSX line 61: `"available_to_sell là giá trị do backend trả về; React không tính lại tồn khả dụng."` — explicit documentation of intent

**Mock data (`mocks/inventory.ts`):** Có `available_to_sell: 7` với `on_hand: 10, reserved: 2, safety_buffer: 1`. Comment: `"available_to_sell is supplied by the response, never calculated in React."` — mock là fixture, không phải calculation.

**Verdict:** Không có inventory business logic duplicate ở frontend. ✅

---

## Issues

### P2 — Duplicate `InventorySnapshot` type definition

**Severity:** P2 (cải thiện sau — không block task)  
**Location:** `src/features/shared/types.ts` lines 20-31  
**Description:** `interface InventorySnapshot` được định nghĩa thủ công với 10 fields (`variant_id`, `product_id`, `sku`, `color`, `size`, `on_hand`, `reserved`, `safety_buffer`, `available_to_sell`, `version`). Đây là duplicate của `components['schemas']['InventorySnapshot']` trong generated `openapi.ts`.

**Hiện tại:** Hai định nghĩa đồng nhất với OpenAPI contract. `InventoryPage.tsx` import type đúng từ `../../api/inventory` (re-export generated type). `mocks/inventory.ts` import từ `shared/types` (acceptable cho mock data).

**Rủi ro:** Khi Go OpenAPI schema thay đổi (thêm field hoặc đổi type), `api:check` CI sẽ update generated type nhưng `shared/types.ts` thủ công sẽ drift silently, dẫn đến type mismatch giữa mock và real API.

**Khuyến nghị:** Xóa `InventorySnapshot` khỏi `shared/types.ts`, thay bằng re-export từ `src/api/inventory.ts` (`export type { InventorySnapshot } from '../../api/inventory'`). Không block task.

---

## Final Decision

### ✅ PASS WITH ISSUES

| Criterion | Verdict |
|---|---|
| Production web build | ✅ PASS — `tsc --noEmit` + `vite build`, exit 0 |
| Inventory gọi Go API thật | ✅ PASS — HTTP 200 real PostgreSQL response, khác mock |
| Vitest PASS | ✅ PASS — 39/39, 8 files, meaningful assertions |
| Capacitor dùng đúng Vite bundle | ✅ PASS — `dist` → `dist`, byte-for-byte match sau sync |
| cap sync | ✅ PASS — Android sync 0.745s, assets updated |
| Không secret frontend | ✅ PASS — src/ clean, bundle clean, .env không tracked |
| Không duplicate inventory business logic | ✅ PASS — 0 calculation code trong React |

**Duy nhất issue còn lại:** P2 duplicate `InventorySnapshot` type — không block completion.

**Task "Dựng khung React + TypeScript dùng chung": DONE** theo tất cả acceptance criteria đã định nghĩa.
