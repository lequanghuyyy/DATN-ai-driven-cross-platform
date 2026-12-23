# DATT — AI-driven Seller App

> Ứng dụng quản lý sản phẩm, tồn kho, đơn hàng và kênh bán dành cho người bán. Dự án dùng một web app React có thể đóng gói thành ứng dụng Android/iOS bằng Capacitor, cùng API Go và PostgreSQL.

Xem [kết quả nghiên cứu AI](research/README.md) và [hướng dẫn tải, kiểm tra dữ liệu H&M](datasets/hm-original/README.md).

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
| Desktop | Electron (Windows/macOS) |
| API | Go, chi, REST/OpenAPI, SSE |
| Dữ liệu | PostgreSQL, pgx, sqlc, goose |
| Môi trường phát triển | Docker Compose |

```text
apps/
  api/       Go API, modules, migrations, SQL queries
  seller/    React web app và cấu hình Capacitor
  desktop/   Vỏ Electron cho Windows và macOS
docs/        Đặc tả, hướng dẫn, tích hợp và hồ sơ phát triển
scripts/     Setup, migration, seed và smoke checks
docker/      Cấu hình dịch vụ phát triển cục bộ
```

## Yêu cầu môi trường

- Git
- Node.js 24.x
- Go (nếu chạy trực tiếp), hoặc Docker Desktop với Docker Compose (Windows nên bật WSL2/Linux containers)

## Chạy không cần Docker

Cần Node.js 24 và Go. PostgreSQL được tải tự động ở lần đầu.

```powershell
node scripts/server.mjs create-admin ban@example.com
node scripts/server.mjs --seed
```

Xem [cách chạy server và build app Windows, macOS, Android, iOS](docs/da-nen-tang.md).

## Chạy lần đầu bằng Docker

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

### Test AI-03 trên Docker Desktop

Máy đã cấu hình AI-03 chỉ cần chạy `docker compose up` ở thư mục gốc. Mở
[AI → Đối chiếu sản phẩm](http://localhost:5173/ai?section=listing-review),
đăng nhập Seller, chọn shop, kênh và khoảng thời gian rồi tạo phiên quét.
Shop cần có kết nối hợp lệ trong **Kênh bán**. Stack dùng lại dữ liệu và cấu
hình kênh trong `.env`, bao gồm các quyền ghi đã bật. Hãy dùng shop thử nghiệm.
Lệnh khởi động chạy migration, không tự tạo đơn, tạo phiên quét hoặc reset kho.

Trên máy khác, chuẩn bị trước ba thư mục mô hình cục bộ dưới
`apps/ai/data/sku_matching/` (không nằm trong Git) rồi cấu hình một lần bằng
`node scripts/setup.mjs --ai03`. Các thư mục mặc định là `pair-v1-calibrated-b`,
`retrieval-v1-final-index-a` và `models/minilm-e8f8c211226b`. Có thể thay bằng
đường dẫn tuyệt đối qua `SKU_MATCHER_MODEL_ROOT`, `SKU_MATCHER_INDEX_ROOT` và
`SKU_MATCHER_TEXT_MODEL_ROOT`. Script tạo khóa nội bộ trong `.env` và chọn
`compose.yaml` cùng `compose.ai03.yaml`. Compose chạy M2b trên mạng riêng,
không cần mở cổng 8092 hoặc cài Python trên máy chủ.

Nếu muốn cấp quyền trên máy phát triển, dùng
`node scripts/setup.mjs --ai03 --grant-single-admin`. Mỗi lần khởi động,
`ai03-access` chỉ thêm quyền còn thiếu khi có đúng một shop và một ADMIN
đang hoạt động. Không nâng quyền chỉ xem, không khôi phục quyền đã thu hồi.
Đặt `AI03_GRANT_SINGLE_ADMIN=false` trong `.env` để dừng cấp tự động.
Nếu có nhiều ADMIN, cần [cấp quyền cụ thể](apps/api/internal/modules/onboarding/SESSION-API.md).

Kiểm tra bằng `docker compose ps -a` và `docker compose logs ai03-access sku-matcher`.
`migrate` và `ai03-access` kết thúc với mã 0 là bình thường. API chờ M2b sẵn sàng.
Nếu matcher báo unhealthy, kiểm tra ba thư mục, tài nguyên Docker và log trước
khi khởi động lại. Dùng `docker compose -f compose.yaml up` để chạy bản cơ sở.
M2b đưa ra gợi ý cần người bán xác nhận. Chuyển giao tồn thực vẫn bị chặn
khi thiếu bộ điều khiển checkout của sàn.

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


### AI-03: quét sản phẩm và kiểm tra đơn riêng

Trong **Trợ lý AI → Đối chiếu sản phẩm**, gian hàng OctoFlow duy nhất có quyền
được chọn tự động. Chọn tài khoản kênh rồi quét sản phẩm; không cần ngày đơn.
Danh mục đọc đủ vẫn đối chiếu được nếu một luồng đơn cũ gặp lỗi.

Mở **Đơn hàng liên quan**, chọn sản phẩm/biến thể và tài khoản, rồi chọn khoảng
ngày để đọc xem trước. Kết quả này không nhập lịch sử hoặc cấp quyền đồng bộ.
Các phiên cũ có khoảng đơn vẫn giữ lịch sử và bước xác nhận vận hành riêng.
Migration 142 và [hợp đồng kiểm tra đơn](apps/api/internal/modules/onboarding/RELATED-ORDERS-API.md)
phân biệt rõ catalog readiness, preview pagination và order/cutover coverage.

### Sau khi ghép sản phẩm mới

Trong **Kiểm tra và ghép**, chọn bản đăng cùng màu và cỡ. Nếu giá khác nhau,
chọn **Giá trong OctoFlow** cho từng biến thể. Giá mặc định lấy từ kênh mẫu.
Kiểm tra nguồn giá trước khi xác nhận. Giá riêng của từng kênh được giữ nguyên.

Sau khi nhập, sản phẩm mới ở trạng thái **Bản nháp**, mỗi biến thể mới có tồn
ban đầu bằng 0. Một đôi giày có thể được đăng trên nhiều kênh nên cộng tồn các
kênh có thể đếm trùng. Kiểm kê theo mã hàng và đối chiếu đơn đang giữ trước
khi phân bổ. Chuyển sản phẩm sang **Đang bán** trong OctoFlow không tự bật
đồng bộ với các kênh đã ghép.

Từ kết quả nhập, chọn **Thêm ảnh** để xem ảnh từ kênh mẫu hoặc chọn tệp trên
thiết bị. Chọn ảnh rồi tải lên để lưu vào thư viện. Máy chủ chỉ lấy ảnh JPEG
hoặc PNG từ các tên miền trong `ONBOARDING_IMAGE_HOSTS`. Mặc định danh sách
trống. Xem [quy tắc lấy ảnh và giá](apps/api/internal/modules/onboarding/CATALOG-API.md).

Mở sản phẩm đã nhập và chọn **Hoàn thiện sản phẩm → Kiểm kê và đồng bộ**.
Nhập số đếm thật từng cỡ và số muốn bán trên từng bản đăng. Số liệu thử trên
màn hình chưa thay đổi kho. Chọn khoảng đọc đơn rồi kiểm tra phân bổ sau khi
các tài khoản đã đọc đủ. Kết thúc phiên quét cũ sẽ dừng đối chiếu trong phiên đó.
Chỉ xác nhận chuyển giao khi đã kiểm tra đơn mở, kho và số lượng trên từng kênh.
Đồng bộ thật cần [dịch vụ kiểm soát nhận đơn](apps/api/internal/modules/onboarding/HANDOFF-API.md).
Docker mặc định chưa có dịch vụ này.
