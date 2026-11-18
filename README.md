# DATT — AI-driven Seller App

> Ứng dụng quản lý sản phẩm, tồn kho, đơn hàng và kênh bán dành cho người bán. Dự án dùng một web app React có thể đóng gói thành ứng dụng Android/iOS bằng Capacitor, cùng API Go và PostgreSQL.

## Mục tiêu

Hệ thống cung cấp một nguồn dữ liệu trung tâm cho danh mục và tồn kho theo SKU/biến thể; hỗ trợ các thao tác bán hàng, nhập hàng, xử lý đơn, theo dõi đồng bộ kênh và xem báo cáo. Các tính năng gợi ý AI chỉ hỗ trợ quyết định; thay đổi nghiệp vụ vẫn phải qua quy tắc và API của hệ thống.

Đây là đồ án đang phát triển. Không xem dữ liệu mẫu/simulator là dữ liệu của marketplace thật. Tích hợp kênh phụ thuộc cấu hình và quyền API của từng môi trường.

## Chức năng hiện có

- Đăng nhập, phiên làm việc và phân quyền Admin/Staff.
- Quản lý sản phẩm, biến thể, SKU và nhập danh mục CSV.
- Theo dõi số dư tồn, lịch sử biến động, điều chỉnh tồn, nhập hàng và giữ hàng.
- Tạo và quản lý đơn nhiều sản phẩm; trạng thái đơn, lịch sử, thanh toán, giao hàng và đổi/trả theo các API hiện có.
- POS online dùng tồn khả dụng từ API; không xác nhận bán khi chỉ có dữ liệu mẫu.
- Quản lý kênh, mapping SKU/listing, sự kiện và job đồng bộ; cập nhật tiến trình qua SSE.
- Báo cáo tổng hợp và giao diện trợ lý AI. Dự báo chỉ sẵn sàng khi provider được cấu hình.
- Connector Shopify, eBay Sandbox và WooCommerce có cấu hình riêng, tắt mặc định; các thao tác ghi phụ thuộc quyền, cờ bật và xác minh môi trường.

Chi tiết trạng thái, phạm vi và các giới hạn nghiệp vụ được ghi trong [SRS](docs/SRS.md). Hướng dẫn phát triển nằm tại [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md), còn quy tắc database tại [apps/api/db/README.md](apps/api/db/README.md).

## Kiến trúc và công nghệ

| Thành phần | Công nghệ |
|---|---|
| Web app | React, TypeScript, Vite |
| Mobile | Capacitor WebView (Android/iOS) |
| API | Go, chi, REST/OpenAPI, SSE |
| Dữ liệu | PostgreSQL, pgx, sqlc, goose |
| Môi trường phát triển | Docker Compose |

```text
apps/
  api/       Go API, modules, migrations, SQL queries
  seller/    React web app và cấu hình Capacitor
docs/        Đặc tả, hướng dẫn, tích hợp và hồ sơ phát triển
scripts/     Setup, migration, seed và smoke checks
docker/      Cấu hình dịch vụ phát triển cục bộ
```

## Yêu cầu môi trường

- Git
- Node.js 24.x
- Docker Desktop với Docker Compose (Windows nên bật WSL2/Linux containers)

Không cần cài Go hoặc PostgreSQL trực tiếp nếu chạy toàn bộ hệ thống bằng Compose.

## Chạy lần đầu

Tại thư mục gốc repository:

```powershell
node scripts/setup.mjs
docker compose up --build -d --wait
docker compose run --rm dbtools seed
```

`setup.mjs` tạo `.env` cục bộ và sinh mật khẩu phát triển; giữ file này ngoài Git. Compose chạy PostgreSQL, migration, API, web app và cửa hàng WordPress/WooCommerce phục vụ phát triển. Seed chỉ tạo dữ liệu mẫu còn thiếu; không đặt lại số tồn đã thay đổi.

| Dịch vụ | Địa chỉ mặc định |
|---|---|
| Seller web | http://localhost:5173 |
| API | http://localhost:8080 |
| WordPress/WooCommerce dev store | http://localhost:8090 |

API OpenAPI: `http://localhost:8080/api/v1/openapi.json`. Tài khoản WordPress cục bộ được sinh trong `.env`; ứng dụng Seller sử dụng cấu hình đăng nhập/seed theo môi trường, không có tài khoản dùng chung được ghi cứng trong tài liệu này.

Kiểm tra nhanh API sau khi khởi động:

```powershell
Invoke-RestMethod http://localhost:8080/health/live
Invoke-RestMethod http://localhost:8080/health/ready
Invoke-RestMethod http://localhost:8080/api/v1/openapi.json | Out-Null
```

## Lệnh thường dùng

```powershell
docker compose ps
docker compose logs --tail=100 api web db migrate
docker compose run --rm dbtools status
docker compose down
```

`docker compose down` giữ lại dữ liệu trong volume. Không thêm `-v` nếu cần giữ dữ liệu phát triển. Thay đổi password trong `.env` không tự thay password đã lưu trong database hiện hữu.

### Chạy frontend và API riêng khi phát triển

Yêu cầu Go version theo `apps/api/go.mod`, goose và sqlc theo hướng dẫn phát triển:

```powershell
node scripts/setup.mjs
docker compose up -d db --wait
node scripts/db.mjs up
node scripts/db.mjs seed
node scripts/dev-api.mjs
```

Mở terminal khác:

```powershell
cd apps/seller
npm ci
npm run dev
```

Các lệnh frontend hữu ích (chạy từ `apps/seller`):

```powershell
npm run typecheck
npm run build
npm run test
npm run test:e2e
```

Để đồng bộ hoặc xác minh bản mobile, xem [docs/mobile/README.md](docs/mobile/README.md). Trước khi chạy test tích hợp database, đọc [hướng dẫn database](apps/api/db/README.md) để dùng đúng môi trường test tách biệt.

## Tài liệu

- [Hồ sơ bàn giao nghiệp vụ BA/PM](docs/business-handover/README.md) — mục tiêu, vai trò, hành trình, quy tắc, trạng thái chức năng và nghiệm thu, không yêu cầu kiến thức công nghệ.
- [Software Requirements Specification (SRS)](docs/SRS.md) — mục tiêu, actor, yêu cầu chức năng/phi chức năng, quy tắc nghiệp vụ và tiêu chí nghiệm thu.
- [Hướng dẫn phát triển](docs/DEVELOPMENT.md) — cấu trúc code, quy ước đóng góp và an toàn dữ liệu.
- [Database và migration](apps/api/db/README.md) — migration, seed và kiểm thử database.
- [Thiết kế Seller App](docs/seller-app-design.md) — bối cảnh thiết kế frontend.
- [Tích hợp WooCommerce dev store](docs/integrations/woocommerce-development-store.md).
- [Tích hợp Lazada Open Platform VN](docs/integrations/lazada-integration.md) — OAuth, catalog, mapping SKU, polling đơn và giới hạn quyền ghi hiện tại.
- [Đặc tả inventory](docs/specs/inventory-lifecycle.md), [schema](docs/specs/inventory-schema.md), [reserve/confirm](docs/specs/reserve-confirm.md).

## Bảo mật và giới hạn môi trường

- Không commit `.env`, access token, client secret, mật khẩu hoặc dữ liệu người mua thật.
- Cấu hình connector và quyền ghi bên ngoài marketplace phải được xem xét trước khi bật; mặc định các connector/ghi từ xa bị tắt.
- Compose bind các cổng dịch vụ vào loopback để phát triển cục bộ. Không dùng cấu hình phát triển này làm triển khai Internet/public.
- Trước khi triển khai công khai cần cấu hình HTTPS, secret management, backup/restore, kiểm soát truy cập và giám sát phù hợp.
