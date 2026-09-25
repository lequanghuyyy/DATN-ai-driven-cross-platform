# DATT · AI-driven Seller App

**React + TypeScript + Vite → Capacitor WebView / Go + chi / PostgreSQL + pgx + sqlc + goose.**

Đào Nguyễn Hoàng (52300024) và Lê Quang Huy (52300029). Bản hiện tại: **0.2.0-inventory-read**, công việc Hoàng ngày 22–24/09/2026. Có database và API đọc tồn thật; chưa phải ứng dụng bán hàng hoàn chỉnh.

## Chạy trên Windows / macOS / Linux

Cần Git, Node.js 24 LTS và Docker Desktop có Compose. Windows dùng Linux containers/WSL2. Cách này không yêu cầu cài Go/PostgreSQL/goose/sqlc trực tiếp.

```powershell
git clone https://github.com/lequanghuyyy/DATT-ai-driven-cross-platform.git
cd DATT-ai-driven-cross-platform
node scripts/setup.mjs
docker compose up --build -d --wait
docker compose run --rm dbtools seed
node scripts/smoke.mjs
node scripts/smoke-inventory.mjs
```

Repo đã clone: `git pull --ff-only` trước khi chạy các lệnh còn lại. Script setup sinh mật khẩu ngẫu nhiên trong `.env` và không ghi đè cấu hình cũ. Job Compose `migrate` chạy **riêng**, thành công rồi API mới khởi động; binary API không tự sửa schema. Seed được gọi chủ động, chạy lặp không đặt lại tồn đã thay đổi.

Web: **http://localhost:5173**. API: **http://localhost:8080**. UI hiện vẫn là khung kiểm tra kết nối của giai đoạn đầu; màn quản lý tồn kho dành cho công việc frontend của Huy. Đọc dữ liệu qua API:

```powershell
Invoke-RestMethod http://localhost:8080/api/v1/inventory/SHOE-001-BLK-42
```

Kết quả seed: `on_hand=10`, `reserved=0`, `safety_buffer=0`, `available_to_sell=10`, UUID ổn định và version 1. Bốn SKU có tồn ban đầu 5/10/7/3 theo báo cáo 19/09. `smoke-inventory.mjs` yêu cầu đúng số dư demo gốc; nếu bạn đã chỉnh tồn thì không reset dữ liệu chỉ để ép smoke pass.

```powershell
docker compose ps
docker compose logs --tail=100 api migrate web db
docker compose run --rm dbtools status
docker compose down
```

`down` giữ volume. **Không dùng `down -v` khi có dữ liệu cần giữ.** Đổi mật khẩu trong `.env` không tự đổi mật khẩu trong volume DB cũ. Đảo migration có thể xóa dữ liệu; đọc [hướng dẫn database](apps/api/db/README.md) trước khi thao tác.

## Phạm vi đã có và chưa có

| Phần | Trạng thái |
|---|---|
| Go API, config, request ID, log/lỗi JSON, CORS, graceful shutdown | Kế thừa nền đã kiểm thử |
| Product/Variant/Balance, UUID/SKU, unique/FK/CHECK | Có SQL migration 00001 |
| Query có kiểu bằng sqlc/pgx | Có mã sinh từ SQL; kiểm sinh lại trong CI |
| Seed 4 SKU | Một transaction, không reset số dư, chặn production |
| GET tồn kho | Đọc PostgreSQL thật, tính ATS, 400/404/503 và no-store |
| Đặc tả reservation | Có tài liệu trạng thái/TTL/lỗi/ví dụ và OpenAPI **đề xuất riêng** |
| React/Capacitor | Frontend production đóng gói qua Capacitor WebView; native Android/iOS được kiểm riêng bằng evidence, không dùng browser viewport thay thế |
| Đăng ký sandbox | Hồ sơ đã chuẩn bị, **bị chặn do quyền tài khoản/đăng ký và xác nhận phạm vi**; Issue #2 |
| Reserve/confirm, release/expire, chống lặp nhiều SKU | **Chưa triển khai HTTP/service**, thuộc các mốc tiếp theo |
| Login/role, POS, marketplace adapter, outbox/SSE/AI | Chưa triển khai |

`inventory_ready=false` vẫn đúng: GET chạy được không đồng nghĩa toàn bộ Inventory Core đã nghiệm thu. `inventory_read_available` chỉ mô tả endpoint đã gắn trong router. Health kiểm DB kết nối, không tự chứng minh schema hoặc mọi bất biến tồn kho.

## API đang có

- `GET /health/live`, `GET /health/ready`.
- `GET /api/v1/system`, `GET /api/v1/openapi.json`.
- `GET /api/v1/inventory/{sku}`: canonical SKU, không phân tích chuỗi mã để suy thuộc tính.

POST reserve/sell/release/cancel chỉ nằm trong `docs/contracts/reservations.proposed.openapi.json` với nhãn NOT DEPLOYED; runtime OpenAPI không khai các endpoint chưa chạy.

## Cấu trúc source

```text
apps/api/cmd/server/                Khoi dong Go API
apps/api/cmd/dbtool/                Lenh migration/seed ro rang
apps/api/db/migrations/             Goose SQL migrations
apps/api/db/queries/                SQL nguon cho sqlc
apps/api/internal/modules/inventory/ Model, repository, handler va test
apps/api/internal/platform/dbgen/   Go duoc sqlc sinh, khong sua tay
apps/api/internal/platform/seed/    Seed demo an toan
apps/api/internal/testdb/           Schema rieng cho moi integration test
apps/api/internal/transport/        Router, middleware, OpenAPI dang chay
apps/seller/                       React/Vite/Capacitor cua nhom
scripts/                           Setup, DB CLI, smoke va contract checks
docs/specs/                        Vong doi va schema
docs/scope/                        Pham vi, ho so sandbox, draft hoi thay
docs/audits/                       Bien ban va ket qua kiem chung
```

Đọc [bàn giao 22–24/09](docs/audits/2026-09-22-24-hoang.md), [vòng đời](docs/specs/inventory-lifecycle.md), [schema](docs/specs/inventory-schema.md), [hướng dẫn phát triển](docs/DEVELOPMENT.md), [quyết định stack](docs/adr/0001-webview-go.md).

## Chạy dev không dùng container API

Cài Go 1.26.8, goose v3.27.3, sqlc v1.31.1 và Node24. Cách cài SQL tooling ở db/README. Tại root:

```powershell
node scripts/setup.mjs
docker compose up -d db --wait
node scripts/db.mjs up
node scripts/db.mjs seed
node scripts/dev-api.mjs
```

Terminal khác: `cd apps/seller`, `npm ci`, `npm run dev`. Vite proxy API tới cổng 8080. Không chạy container API và Go dev cùng cổng. Đổi cổng phải chỉnh cả proxy và CORS origin tương ứng.

## Kiểm thử

```powershell
node scripts/verify-contracts.mjs
./scripts/verify.ps1
```

PowerShell kiểm Go, PostgreSQL tích hợp và frontend; cần goose/DB test sẵn sàng. `-SkipIntegration` chủ động bỏ DB test, không được coi đã kiểm database. CI Linux chạy thêm race detector và toàn bộ Compose + Playwright. Mỗi test DB mới dùng schema ngẫu nhiên riêng, không DROP/TRUNCATE public schema.

Bộ test gồm: đọc 4 SKU, reserved/buffer khác 0, lỗi unique/FK/CHECK/null, seed lặp không reset, seed lỗi rollback, đổi SKU giữ UUID, thiếu balance/DB, migration up/down/up và DDL lỗi rollback. Test ví dụ lifecycle không thay thế API ghi chưa tồn tại. Số test và trạng thái thật xem Actions ở đúng commit và artifact `inventory-read-evidence`.

Sau khi Compose chạy: `cd apps/seller`, `npx playwright install chromium`, `npm run test:e2e`. Mobile browser viewport không phải kiểm native Android/iOS.

Đường kiểm native và evidence: `npm run mobile:verify`. Script build frontend vào `dist`, kiểm cấu hình Capacitor, thử tạo/sync/build Android và ghi `evidence/mobile/`. Nếu thiếu Android SDK/emulator/device, trạng thái phải là `BLOCKED`; nếu chạy trên Windows/Linux, iOS cũng là `BLOCKED` vì cần macOS/Xcode. Xem [hướng dẫn mobile](docs/mobile/README.md) và [lịch máy iOS](docs/mobile/ios-machine-schedule.md).

## Mobile và an toàn

Capacitor dùng React bundle, không `server.url` dev server. Khi triển khai mobile: tạo `.env.local` với `VITE_API_URL` là HTTPS backend thiết bị truy cập được; build rồi cap sync. iOS cần macOS/Xcode. Native project được tạo/kiểm theo nhiệm vụ của Huy; không tự ghi rằng đã build chỉ vì có cấu hình.

Các cổng Compose chỉ bind loopback. **Chưa có xác thực hoặc HTTPS production; không đưa dữ liệu bán hàng thật vào đây.** CORS không phải phân quyền. Không commit `.env`, khóa sàn/model, chứng chỉ ký hoặc dữ liệu cá nhân. CI không tự push/merge code. PR #1 của Huy không bị thay đổi trong công việc này.
