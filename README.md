# DATT · AI-driven Seller App

**React + TypeScript + Vite → Capacitor WebView / Go + chi / PostgreSQL + pgx.**

Repo của **Đào Nguyễn Hoàng (52300024)** và **Lê Quang Huy (52300029)**. Bản nền cho công việc của Hoàng ngày **21/09/2026**, chưa phải sản phẩm bán hàng hoàn chỉnh.

## Chạy nhanh trên Windows, macOS hoặc Linux

Cài Git, **Node.js 24 LTS** và **Docker Desktop có Compose**. Windows dùng Linux containers/WSL2. Cách này không yêu cầu cài Go hoặc PostgreSQL trực tiếp trên máy.

```powershell
git clone https://github.com/lequanghuyyy/DATT-ai-driven-cross-platform.git
cd DATT-ai-driven-cross-platform
node scripts/setup.mjs
docker compose up --build -d --wait
node scripts/smoke.mjs
```

Mở **http://localhost:5173**. API tại **http://localhost:8080**. Script setup sinh mật khẩu database ngẫu nhiên trong `.env`, không ghi đè cấu hình đã có. Lần build đầu cần mạng tải image/dependency.

```powershell
docker compose ps
docker compose logs --tail=100 api web db
docker compose down
```

`down` giữ volume database. **Không dùng `down -v` khi có dữ liệu cần giữ.** Đổi mật khẩu `.env` không tự đổi mật khẩu trong volume PostgreSQL đã khởi tạo; xử lý thay đổi có kiểm soát thay vì xóa dữ liệu.

`go.sum` và `package-lock.json` đã được tạo từ registry, kiểm thử và commit. CI hiện chỉ đọc repo, kiểm lock/test/build và lưu bằng chứng; không còn job tự commit hoặc push mã nguồn.

## Phạm vi đã có

| Phần | Nội dung |
|---|---|
| Go API | Cấu hình có kiểm tra, chi router, request ID, JSON log/lỗi, CORS allowlist và graceful shutdown |
| PostgreSQL | pgx pool; health/readiness; integration test kết nối DB thật |
| API hiện có | `/health/live`, `/health/ready`, `/api/v1/system`, `/api/v1/openapi.json` |
| React responsive | Kiểm tra API/DB thật, nút thử lại, trạng thái lỗi; không hiển thị tồn kho giả |
| Capacitor | Cấu hình đóng gói frontend vào WebView, không có `server.url` tải dev server |
| Kiểm thử | Go/race/integration, TypeScript/Vitest, production build, Compose và Playwright web |
| Tài liệu | Kiểm kê nguồn, quyết định stack, kết quả test và hướng dẫn phát triển bằng tiếng Việt |

**Chưa triển khai:** schema tồn kho, SKU/seed, reserve/confirm, login/role, POS, marketplace, outbox/worker/SSE, AI và thực nghiệm. sqlc/goose bắt đầu cùng schema ngày 24/09, không tạo migration giả để đánh dấu xong. Android/iOS native **chưa được build hoặc chạy trên thiết bị**; Playwright mobile viewport không thay thế việc đó.

## Đọc và phát triển tiếp

```text
apps/api/cmd/server/          Khởi động và vòng đời Go API
apps/api/internal/config/    Cấu hình, không log credential
apps/api/internal/health/    Kiểm tra tiến trình và database
apps/api/internal/platform/  Kết nối database
apps/api/internal/transport/ Router, middleware, OpenAPI
apps/api/db/                 Quy ước SQL migration/query
apps/seller/src/app/         Khung giao diện responsive
apps/seller/src/core/        API client và test
apps/seller/e2e/             Browser test gọi API thật
scripts/                    Setup, chạy dev và kiểm tra
.github/workflows/          CI chỉ đọc + artifact bằng chứng
docs/                       Kiểm kê, kiến trúc và hướng dẫn
```

Đọc [kiểm kê ngày 21/09 của Hoàng](docs/audits/2026-09-21-hoang.md), [kết quả kiểm chứng](docs/audits/2026-09-21-test-results.md), [hướng dẫn phát triển](docs/DEVELOPMENT.md), [quyết định stack](docs/adr/0001-webview-go.md) và [ghi chú dependency](docs/DEPENDENCIES.md).

## Chạy dev

Cài Go theo `apps/api/go.mod` (1.26.8), Node theo `.nvmrc`. Tại root, terminal thứ nhất:

```powershell
node scripts/setup.mjs
docker compose up -d db --wait
node scripts/dev-api.mjs
```

Terminal thứ hai:

```powershell
cd apps/seller
npm ci
npm run dev
```

Vite proxy `/api` và `/health` đến `127.0.0.1:8080`. Không chạy container API và Go dev cùng một cổng; dừng stack trước khi đổi chế độ. Đổi cổng phải cập nhật cả proxy/cấu hình tương ứng.

## Kiểm thử

CI trên Linux chạy `go vet`, `go test -race -tags=integration`, TypeScript, 10 test Vitest hiện tại, build, Compose và 4 test Playwright. Xem **Actions** để biết kết quả của đúng commit; số test tăng theo tiến độ, không cố định tiêu chí bằng số lượng.

PowerShell, khi database đã chạy và có Go/Node: `./scripts/verify.ps1` kiểm Go và PostgreSQL rồi frontend. Dùng `-SkipIntegration` chỉ khi chủ động bỏ bước DB; không được coi đó là đã kiểm DB. Helper PowerShell không chạy race detector khi chưa cấu hình C toolchain; race chạy trong CI Linux.

E2E: chạy Compose toàn bộ, sau đó trong `apps/seller`:

```powershell
npx playwright install chromium
npm run test:e2e
```

## Chuẩn bị app mobile

```powershell
cd apps/seller
npm ci
# Tao .env.local voi VITE_API_URL=https://<backend-cua-ban>
npm run build
npm run android:add
npm run mobile:sync
npm run android:open
```

Trên macOS, dùng `ios:add`/`ios:open`; cần Xcode. Chỉ `add` một lần mỗi nền tảng. Sau khi nhóm tạo project native, commit và tiếp tục dùng nó, không tạo đè mỗi lần build. Thiết bị cần backend HTTPS thật truy cập được: `localhost` của điện thoại không phải máy chạy API. Đổi `VITE_API_URL` cần build và sync lại.

## Giới hạn an toàn

Bản này dành cho development, các cổng Compose bind loopback. **Chưa có xác thực hoặc HTTPS production, không dùng dữ liệu bán hàng thật.** CORS không phải phân quyền. Không nhúng khóa sàn/model vào React bundle. Health/DB test không chứng minh chống oversell. Không có tuyên bố backend nhanh nhất khi chưa đo.
