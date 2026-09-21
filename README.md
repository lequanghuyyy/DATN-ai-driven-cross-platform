# DATT · AI-driven Seller App

**React + TypeScript + Vite → Capacitor WebView / Go + chi / PostgreSQL + pgx.**

Repo chung của **Đào Nguyễn Hoàng (52300024)** và **Lê Quang Huy (52300029)**. Đây là bản nền cho công việc của Hoàng ngày **21/09/2026**, không phải sản phẩm đã hoàn tất.

## Chạy nhanh trên Windows, macOS hoặc Linux

Cài **Git, Node.js 24 LTS và Docker Desktop có Compose**. Với Windows, bật Linux containers/WSL2. Không cần cài Go hoặc PostgreSQL trên máy nếu chạy bằng Docker.

```powershell
git clone https://github.com/lequanghuyyy/DATT-ai-driven-cross-platform.git
cd DATT-ai-driven-cross-platform
node scripts/setup.mjs
docker compose up --build -d --wait
node scripts/smoke.mjs
```

Mở **http://localhost:5173**. API ở **http://localhost:8080**. `setup.mjs` sinh mật khẩu database ngẫu nhiên trong `.env`, không ghi đè file đã có và không commit bí mật. Lần build đầu cần mạng để tải image/dependency.

```powershell
docker compose ps
docker compose logs --tail=100 api web db
docker compose down
```

`down` giữ volume database. **Không dùng `down -v` khi có dữ liệu cần giữ.** Nếu đổi mật khẩu `.env` sau khi đã tạo volume, PostgreSQL không tự đổi mật khẩu bên trong; hãy dùng lại cấu hình cũ hoặc thay mật khẩu có kiểm soát, không xóa volume để chữa lỗi bừa.

> Lần khởi tạo đầu, CI tạo `go.sum` và `package-lock.json` rồi chạy test/build/smoke. Job bootstrap chỉ commit lockfile và định dạng Go sau khi kiểm tra thành công trên `main`; các lần sau dùng lock đã commit. Không có workflow tự commit tính năng hoặc cập nhật dependency định kỳ. Nếu lockfile chưa xuất hiện, chạy `node scripts/lock-dependencies.mjs` trước Docker và xem log Actions.

## Hiện tại có gì?

| Thành phần | Trạng thái ở bản nền |
|---|---|
| Go API, cấu hình, request ID, log JSON, graceful shutdown | Đã có mã và kiểm thử nền |
| `/health/live`, `/health/ready` | Tách tiến trình API với kết nối PostgreSQL |
| `/api/v1/system`, `/api/v1/openapi.json` | Thông tin bản nền và hợp đồng các endpoint thực sự tồn tại |
| React responsive | Trang kiểm tra API/database thật; chức năng sắp làm có nhãn rõ |
| Capacitor | Cấu hình đóng gói web; Android/iOS cần tạo project và build theo lịch 22/09 |
| Compose, CI, unit/integration/E2E | Có cấu hình; trạng thái từng lần chạy phải xem GitHub Actions |
| Inventory Core, đăng nhập, POS, marketplace, worker, AI | **Chưa triển khai**; không được dùng với dữ liệu bán hàng thật |
| sqlc / goose | Hướng truy vấn/migration đã chốt; bắt đầu cùng schema nghiệp vụ 24/09, không tạo bảng giả để báo hoàn thành |

## Cấu trúc để phát triển tiếp

```text
apps/api/cmd/server/              Khởi động và vòng đời Go API
apps/api/internal/config/         Đọc/kiểm tra cấu hình
apps/api/internal/health/         Handler kiểm tra hệ thống
apps/api/internal/platform/       Hạ tầng database
apps/api/internal/transport/      Router, middleware, OpenAPI
apps/api/db/                      Quy ước migration/query; chưa có bảng tồn kho
apps/seller/src/app/              Khung ứng dụng và giao diện nền
apps/seller/src/core/             API client dùng chung
apps/seller/e2e/                  Test trình duyệt gọi API thật
scripts/                         Setup, chạy dev, smoke, kiểm tra
.github/workflows/                CI và bootstrap lockfile lần đầu
docs/audits/                      Biên bản kiểm kê theo ngày
docs/adr/                         Quyết định kiến trúc
docs/DEVELOPMENT.md               Hướng dẫn thêm module
```

Bắt đầu bằng [biên bản của Hoàng](docs/audits/2026-09-21-hoang.md), [hướng dẫn phát triển](docs/DEVELOPMENT.md) và [quyết định stack](docs/adr/0001-webview-go.md).

## Chạy dev để sửa code

Cài Go theo `apps/api/go.mod`, Node theo `.nvmrc`. Chạy ở root:

```powershell
node scripts/setup.mjs
docker compose up -d db --wait
node scripts/dev-api.mjs
```

Terminal khác:

```powershell
cd apps/seller
npm ci
npm run dev
```

Vite proxy `/api` và `/health` đến `127.0.0.1:8080`. Không chạy đồng thời `api` Docker và API dev trên cùng cổng. Xem `docs/DEVELOPMENT.md` để đổi cổng.

## Kiểm thử

```powershell
cd apps/api
go test -race ./...
go vet ./...
cd ../seller
npm ci
npm test
npm run build
```

Test PostgreSQL thật: `go test -race -tags=integration ./...` với các biến `DB_*` hợp lệ; hoặc dùng script `scripts/verify.ps1`. Test có tag integration **thất bại**, không skip, khi database bắt buộc không hoạt động. Bản nền chỉ kiểm kết nối DB, chưa kiểm nghiệp vụ tồn kho.

E2E: chạy Compose toàn bộ, sau đó trong `apps/seller` chạy `npx playwright install chromium` và `npm run test:e2e`. Dự án Playwright `mobile-web-viewport` **không phải kiểm thử Android/iOS native**.

## Mobile WebView

```powershell
cd apps/seller
npm ci
# Tạo .env.local với VITE_API_URL=https://<backend-thuc-su-cua-ban>
npm run build
npm run android:add
npm run mobile:sync
npm run android:open
```

Trên macOS: thay bằng `npm run ios:add` và `npm run ios:open`; cần Xcode. Chỉ `add` một lần cho mỗi nền tảng. Sau khi tạo, commit project native cùng nhóm, không tạo lại và ghi đè mỗi lần build. `localhost` trên điện thoại không phải máy chạy backend. Không có `server.url` tải website từ xa trong cấu hình bàn giao; không nhúng mật khẩu, khóa sàn hoặc khóa model vào frontend.

## Giới hạn và an toàn

Đây là nền **development**: các cổng Compose chỉ bind loopback; không có auth hoặc TLS reverse proxy production. CORS không phải phân quyền. Chỉ public môi trường sau khi hoàn thành auth/phân quyền, HTTPS và cấu hình secrets theo kế hoạch. Không dùng health endpoint hay UI đẹp làm bằng chứng tính đúng tồn kho. Không có cam kết benchmark “nhanh nhất”.
