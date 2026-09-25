# DATT · AI-driven Seller App

**React + TypeScript + Vite → Capacitor WebView / Go + chi / PostgreSQL + pgx + sqlc + goose.**

Đào Nguyễn Hoàng (52300024) và Lê Quang Huy (52300029). Bản **0.3.0-reservations**, công việc Hoàng ngày **25/09/2026**: API đọc tồn, giữ hàng và xác nhận bán thật trong PostgreSQL. Chưa phải ứng dụng bán hàng hoàn chỉnh.

## Chạy trên Windows / macOS / Linux

Cần Git, Node.js 24 LTS và Docker Desktop có Compose. Windows dùng Linux containers/WSL2. Cách này không yêu cầu cài Go/PostgreSQL/goose/sqlc trực tiếp.

```powershell
git clone https://github.com/lequanghuyyy/DATT-ai-driven-cross-platform.git
cd DATT-ai-driven-cross-platform
node scripts/setup.mjs
docker compose up --build -d --wait
docker compose run --rm dbtools seed
node scripts/smoke.mjs
```

Repo đã clone: `git pull --ff-only` trước khi chạy các lệnh còn lại. Script setup sinh mật khẩu ngẫu nhiên trong `.env`, không ghi đè cấu hình cũ. Job Compose `migrate` chạy riêng; thành công rồi API mới khởi động, API không tự sửa schema. Seed gọi chủ động, chạy lặp không đặt lại lượng tồn đã thay đổi.

Web: **http://localhost:5173**. API: **http://localhost:8080**. UI hiện vẫn là khung kiểm tra kết nối; màn quản lý tồn kho thuộc công việc frontend của Huy. Thử API:

```powershell
Invoke-RestMethod http://localhost:8080/api/v1/inventory/SHOE-001-BLK-42
```

Seed ban đầu có bốn SKU số lượng 5/10/7/3 theo báo cáo 19/09. `smoke-inventory.mjs` kiểm đúng số dư gốc; chỉ chạy trước các thao tác ghi trên database demo sạch, không reset dữ liệu chỉ để ép test pass.

```powershell
docker compose ps
docker compose logs --tail=100 api migrate web db
docker compose run --rm dbtools status
docker compose down
```

`down` giữ volume. **Không dùng `down -v` khi có dữ liệu cần giữ.** Đổi mật khẩu `.env` không tự đổi mật khẩu trong DB cũ. Migration 00002 thêm reservation nhưng giữ dữ liệu hiện có; downgrade bị chặn khi còn ACTIVE hold. Không reset/xóa reservation đang giữ chỉ để vượt qua guard. Đọc [hướng dẫn database](apps/api/db/README.md) trước khi thao tác.

## Reserve và confirm — mới ngày 25/09

Các lệnh sau bán một đơn vị trong **database demo**, không dùng dữ liệu cửa hàng thật:

```powershell
$base = 'http://localhost:8080'
$reserveKey = [guid]::NewGuid().ToString()
$body = @{ sku = 'SHOE-001-BLK-42'; order_id = [guid]::NewGuid().ToString(); quantity = 1 } | ConvertTo-Json
$hold = Invoke-RestMethod -Method Post -Uri "$base/api/v1/inventory/reserve" -ContentType 'application/json' -Headers @{ 'Idempotency-Key' = $reserveKey } -Body $body
$hold
$sellKey = [guid]::NewGuid().ToString()
$sellBody = @{ reservation_id = $hold.id } | ConvertTo-Json
Invoke-RestMethod -Method Post -Uri "$base/api/v1/inventory/sell" -ContentType 'application/json' -Headers @{ 'Idempotency-Key' = $sellKey } -Body $sellBody
# Retry dung key/body da dung: khong tru them ton.
Invoke-RestMethod -Method Post -Uri "$base/api/v1/inventory/sell" -ContentType 'application/json' -Headers @{ 'Idempotency-Key' = $sellKey } -Body $sellBody
Invoke-RestMethod "$base/api/v1/inventory/SHOE-001-BLK-42"
```

Reserve tăng `reserved`, giữ nguyên `on_hand`; confirm giảm cả hai và tăng version đúng một lần. **ATS=0 vẫn confirm được hàng đã giữ.** Timeout/mất phản hồi: dùng lại key và payload, không tạo key mới để retry. `order_id` hiện chỉ là UUID tương quan, chưa tạo bản ghi order. Xem [API và quy tắc chi tiết](docs/specs/reserve-confirm.md).

## Phạm vi đã có và chưa có

| Phần | Trạng thái |
|---|---|
| Go API, config, request ID, log/lỗi JSON, CORS, graceful shutdown | Kế thừa nền đã kiểm thử |
| Product/Variant/Balance, UUID/SKU, unique/FK/CHECK | SQL migration 00001, giữ nguyên |
| Reservation và replay command | SQL migration 00002; transaction cùng balance |
| Query sqlc/pgx | Mã sinh đã commit, CI sinh lại phải không diff |
| Seed 4 SKU, GET tồn kho | Dữ liệu thật, không reset số dư, không giả tồn bằng 0 khi lỗi |
| Reserve/confirm một SKU | API/service PostgreSQL; thiếu tồn, lặp xác nhận, rollback và lazy expiry |
| Replay tối thiểu | Same key/same input trả response gốc; khác input 409; single-shop scope |
| React/Capacitor | Giữ frontend production đóng gói qua WebView và kiểm native riêng của Huy |
| Đăng ký sandbox | Hồ sơ chuẩn bị; vẫn theo Issue #2, không tự nhận quyền đã được cấp |
| Release/cancel, worker expiry, nhiều SKU, sổ biến động, đơn/POS | Chưa hoàn thành; tiếp tục đúng Plan |
| Login/role, marketplace adapter, outbox/SSE/AI | Chưa triển khai |

`inventory_ready=false` vẫn đúng: chưa nghiệm thu toàn bộ Core. `inventory_read_available` và `inventory_write_available` chỉ mô tả route được bật. Write routes bị tắt ở APP_ENV=production cho đến khi có auth. Health chỉ kiểm kết nối DB, không chứng minh toàn bộ bất biến hoặc đồng bộ đa kênh.

## API đang có

- `GET /health/live`, `GET /health/ready`.
- `GET /api/v1/system`, `GET /api/v1/openapi.json`.
- `GET /api/v1/inventory/{sku}`.
- `POST /api/v1/inventory/reserve`, `POST /api/v1/inventory/sell` (development/test, bắt buộc Idempotency-Key).

OpenAPI runtime mô tả hai API ghi đã có. `docs/contracts/reservations.proposed.openapi.json` chỉ giữ release/cancel chưa triển khai. Lazy expiry khi confirm không thay worker quét hết hạn; hold chưa được xử lý vẫn nằm trong reserved.

## Cấu trúc source

```text
apps/api/cmd/server/                  Khoi dong Go API
apps/api/cmd/dbtool/                  Lenh migration/seed ro rang
apps/api/db/migrations/               Goose SQL migrations
apps/api/db/queries/                  SQL nguon cho sqlc
apps/api/internal/modules/inventory/  Model, repository, read handler va test
apps/api/internal/modules/reservations/ Transaction service, command handler va test
apps/api/internal/platform/dbgen/     Go duoc sqlc sinh, khong sua tay
apps/api/internal/platform/seed/      Seed demo an toan
apps/api/internal/testdb/             Schema rieng cho moi integration test
apps/api/internal/transport/          Router, middleware, OpenAPI dang chay
apps/seller/                         React/Vite/Capacitor cua nhom
scripts/                             Setup, DB CLI, smoke va contract checks
docs/specs/                          Vong doi, schema va reserve/confirm
docs/scope/                          Pham vi, ho so sandbox, draft hoi thay
docs/audits/                         Bien ban va ket qua kiem chung
```

Đọc [bàn giao 25/09](docs/audits/2026-09-25-hoang.md), [reserve/confirm](docs/specs/reserve-confirm.md), [vòng đời mục tiêu](docs/specs/inventory-lifecycle.md), [schema](docs/specs/inventory-schema.md), [hướng dẫn phát triển](docs/DEVELOPMENT.md), [quyết định stack](docs/adr/0001-webview-go.md). Tài liệu audit các ngày trước là lịch sử, không ghi đè để biến kế hoạch cũ thành kết quả mới.

## Chạy dev không dùng container API

Cài Go 1.26.8, goose v3.27.3, sqlc v1.31.1 và Node24. Tại root:

```powershell
node scripts/setup.mjs
docker compose up -d db --wait
node scripts/db.mjs up
node scripts/db.mjs seed
node scripts/dev-api.mjs
```

Terminal khác: `cd apps/seller`, `npm ci`, `npm run dev`. Không chạy container API và Go dev cùng cổng. Đổi cổng phải chỉnh proxy và CORS origin tương ứng.

## Kiểm thử

```powershell
node scripts/verify-contracts.mjs
./scripts/verify.ps1
```

PowerShell kiểm Go, PostgreSQL tích hợp và frontend; cần goose/DB test sẵn sàng. `-SkipIntegration` chủ động bỏ DB test, không được coi là đã kiểm DB. CI Linux chạy thêm race detector, sqlc drift, Compose và Playwright. DB test dùng schema ngẫu nhiên riêng, không DROP/TRUNCATE public schema.

Reserve/confirm được kiểm trên PostgreSQL thật: ATS=0, buffer, replay, khóa đồng thời, timeout, lỗi giữa bước tăng/giảm tồn, lỗi deferred lúc COMMIT và expiry. Trigger lỗi chỉ tạo trong schema test. Bộ test GET/schema/seed/migration cũ vẫn chạy. Xem Actions của đúng commit, artifact `inventory-commands-evidence`; kết quả mới không được suy từ badge của commit cũ.

Smoke ghi có chủ đích (mỗi lượt tiêu thụ một đơn vị demo WHT-42):

```powershell
$env:ALLOW_INVENTORY_WRITES = '1'
node scripts/smoke-reservations.mjs
Remove-Item Env:ALLOW_INVENTORY_WRITES
```

Sau khi Compose chạy: `cd apps/seller`, `npx playwright install chromium`, `npm run test:e2e`. Browser mobile viewport không thay kiểm native Android/iOS.

Đường kiểm native và evidence của Huy: `npm run mobile:verify`. Script build frontend vào `dist`, kiểm Capacitor, thử tạo/sync/build Android và ghi `evidence/mobile/`. Thiếu SDK/emulator/device phải ghi BLOCKED; Windows/Linux không có macOS/Xcode để kiểm iOS. Xem [hướng dẫn mobile](docs/mobile/README.md) và [lịch máy iOS](docs/mobile/ios-machine-schedule.md). Lượt backend này không đánh dấu công việc mobile thay Huy.

## Mobile và an toàn

Capacitor dùng React bundle, không `server.url` dev server. `VITE_API_URL` phải là HTTPS backend thiết bị truy cập được; đổi địa chỉ cần build rồi sync. Native project của Huy được giữ nguyên, không coi có cấu hình là đã test native.

Các cổng Compose chỉ bind loopback. **Chưa có auth/HTTPS production; không đưa dữ liệu bán hàng thật vào đây.** CORS không phải phân quyền. Không commit `.env`, khóa sàn/model, chứng chỉ ký hoặc dữ liệu cá nhân. CI bàn giao chỉ đọc; workflow lưu mã sinh một lần đã được gỡ, không tự push/merge các tính năng tiếp theo.
