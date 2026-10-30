# DATT · AI-driven Seller App

**React + TypeScript + Vite → Capacitor WebView / Go + chi / PostgreSQL + pgx + sqlc + goose.**

Đào Nguyễn Hoàng (52300024) và Lê Quang Huy (52300029). API **0.4.0-lifecycle**: đọc tồn, giữ/xác nhận, release/cancel và explicit expiry thật trong PostgreSQL. Cập nhật **28/09/2026**: vòng đời terminal và tranh chấp confirm ↔ expire. Chưa phải ứng dụng bán hàng hoàn chỉnh.

Đọc [bàn giao và kiểm tra 21–26/09](docs/audits/2026-09-26-hoang.md), [phương pháp kiểm thử tranh chấp](docs/specs/inventory-concurrency.md). Báo cáo kết quả phải gắn với đúng SHA và Actions run, không suy từ trạng thái của commit cũ.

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

Web: **http://localhost:5173**. API: **http://localhost:8080**. Dashboard kiểm kết nối thật; các màn Seller skeleton của Huy đang có dữ liệu mẫu được gắn nhãn mock, không coi là đã nối API tồn kho/đơn/sàn/AI. Thử API thật:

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

## Vòng đời reservation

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
| Reserve/confirm/release/cancel/expire một SKU | API/service PostgreSQL; terminal state idempotent, TTL theo giờ DB, rollback và tranh chấp confirm ↔ expire |
| Background expiry sweeper | Đã có. `internal/modules/reservations/sweeper.go` quét hold ACTIVE quá hạn theo lô, giải phóng `reserved` qua đúng `ReleaseExpiredQuantity` mà lazy expiry dùng, và báo lỗi ra `/health/ready` |
| Đơn nhiều SKU (`POST /api/v1/orders`) và chuyển trạng thái đơn | Có; một transaction, khoá balance theo `variant_id` tăng dần, `line_total_minor` là generated column, tiền là integer minor units |
| Đọc sổ giữ chỗ | `GET /api/v1/reservations` (keyset, mới nhất trước) và `GET /api/v1/reservations/{id}`; `is_due`/`is_held` phản ánh đồng hồ chứ không phản ánh việc sweeper đã chạy |
| Vòng đời catalogue (`products.status`) | Có. `PATCH /api/v1/products/{productId}` là writer duy nhất, và nó ghi `is_active` **cùng một `UPDATE`**; đánh dấu `out_of_stock` bị từ chối khi còn tồn bán được (409 `STOCK_STILL_SELLABLE`) |
| Retention sổ replay (`inventory_commands`) | Có. `internal/modules/reservations/pruner.go` xoá **theo lô** các dòng replay đã hoàn tất vượt `REPLAY_RETENTION`; chạy ở **mọi** môi trường. Xem [chính sách retention](#chính-sách-retention-sổ-replay) |
| Tranh chấp cuối tồn | Test hai HTTP server/hai PID PostgreSQL, quan sát khóa thật, buffer và chèn lỗi giữa request cạnh tranh |
| Replay tối thiểu | Same key/same input trả response gốc; khác input 409; single-shop scope |
| React/Capacitor | Giữ frontend dùng chung và skeleton của Huy; kiểm native riêng |
| Sổ giữ chỗ và vòng đời giữ chỗ từ UI | Có. `HoldLedger` đọc `GET /api/v1/reservations` **lọc theo `variant_id`**, tra một lần giữ bằng `GET /api/v1/reservations/{id}`, và gọi `sell`/`release`/`cancel`/`expire`. Nút "Hết hạn ngay" chỉ hiện khi `is_due` đúng — API sẽ từ chối nếu không, và một nút luôn bật luôn lỗi dạy người dùng rằng route hỏng |
| Sync Center cập nhật trực tiếp | Có. `openSyncStream` mở `GET /api/v1/sync/stream` và **đọc lại** các dòng khi dispatcher phát; bảng không bao giờ được vá từ payload đẩy xuống, vì một sự kiện giao hàng chỉ nói "có gì đó đổi", không nói dòng đó giờ trông ra thế nào |
| Màn hình đọc tồn kho và catalogue | Có. `InventoryPage` và `ProductsPage` gọi `GET /api/v1/inventory` và `GET /api/v1/products`, lùi về fixture khi API lỗi, và **ghi nguồn dữ liệu lên màn hình** (badge xanh "Dữ liệu thật" / vàng "Dữ liệu mẫu") |
| POS bán hàng thật | Có. `POSPage` đọc giá và `available_to_sell` từ `GET /api/v1/inventory`, giới hạn giỏ theo số đó, và gửi `POST /api/v1/orders` với `Idempotency-Key` **sinh từ chính giỏ hàng** — bấm lại sau khi mạng đứt là phát lại đơn cũ, không bán hai lần. Ở chế độ fixture nút xác nhận bị khoá vì không có endpoint để gửi |
| Transactional outbox và luồng sự kiện đồng bộ | Có. `db/migrations/00016_sync_outbox.sql`; mọi stock writer ghi sự kiện **cùng transaction** với thay đổi tồn. Dispatcher dùng `SKIP LOCKED`, lease, backoff và dead-letter. `scripts/smoke-sync.mjs` PASS |
| Kênh bán và đối soát listing | Có. `db/migrations/00015_channels_and_listings.sql`; `external_sku` **không** suy ra từ SKU nội bộ. Drift là khoảng cách giữa tồn core, tồn đã gửi và tồn kênh báo lại, và chỉ tính khi kênh đã thực sự trả lời |
| Sync Center đọc dữ liệu runtime | Có. Đọc `/api/v1/sync-events`, `/api/v1/sync-jobs`, `/api/v1/sync/metrics`. Tab Reconciliation **không** bịa dự đoán từ event: lệch là thuộc tính của listing, nên tab này dẫn sang màn Kênh bán |
| Báo cáo tổng hợp | Có. `GET /api/v1/reports/summary?period=7d\|30d\|90d` — tổng hợp trên `orders`, `order_items`, `inventory_balances`, `sync_events`, `channel_listings`. Chuỗi ngày có **một bucket cho mỗi ngày kể cả ngày không có đơn**; nhóm `products.category` đọc từ cột thật, không phân tích chuỗi SKU |
| Giao diện chọn mô hình theo tính năng AI | Có, và nó đọc cấu hình thật. `GET /api/v1/ai/features` trả về từng tính năng kèm provider, model đang dùng và danh sách ứng viên **lấy từ biến môi trường**. Tính năng chưa cấu hình không có danh sách để chọn — một dropdown đầy mô hình mà backend sẽ không gọi tới tệ hơn là không có dropdown |
| Lớp trung gian gọi mô hình AI | Có ở mức adapter. `internal/modules/ai` gọi endpoint tương thích OpenAI, kiểm tra dải dự báo và từ chối phản hồi không dùng được. **Không có provider thì `ready=false` và `forecasts` rỗng** — nhu cầu quan sát vẫn trả về vì đó là dữ liệu đã ghi, còn dự báo thì không được bịa |
| Đăng ký sandbox | Hồ sơ chuẩn bị; vẫn theo Issue #2, chưa có bằng chứng quyền đã được cấp |
| Background expiry worker, nhiều SKU, sổ biến động, đơn/POS | Đã có ở các dòng trên |
| Nhập danh mục bằng CSV | Có. `POST /api/v1/products/import` nhận chính tệp CSV làm body. `dry_run` mặc định **true**: kiểm tra toàn bộ dòng trên danh mục thật mà không ghi gì. Một dòng bị từ chối thì **cả tệp không được ghi**. Sản phẩm mới luôn vào `draft`, không bao giờ `active`; biến thể nhập vào không có số tồn nên không thể bán |
| Cập nhật biến thể | Có. `PATCH /api/v1/products/{productId}/variants/{variantId}` là writer duy nhất của màu, kích cỡ, SKU và cờ active. **Không đổi tồn** — một sửa catalogue mà đổi `on_hand` sẽ là thay đổi tồn không có sự kiện, và nhật ký sẽ mô tả một lịch sử chưa từng xảy ra. Đổi SKU bắt buộc có lý do; hạ biến thể đã bán bị từ chối 409 vì SKU vẫn nằm trên đơn cũ |
| Điều chỉnh tồn và chuyển trạng thái sản phẩm từ UI | Có. `StockAdjustment` chỉ hiện khi số dư canonical đã tải, bắt buộc có lý do, và dùng `Idempotency-Key` ổn định cho lần thử lặp. `ProductLifecycle` chỉ vẽ cạnh chuyển trạng thái mà API thật sự chấp nhận; `archived` là trạng thái cuối |
| Login/role/RBAC | **Chưa triển khai.** Các route ghi bị tắt ở `APP_ENV=production` thay vì bằng phân quyền. Không tính là xong |
| Marketplace adapter thật | **Chưa có.** `marketplace_connected=false`; chỉ có kênh mô phỏng, và adapter từ chối mọi kênh có `environment` khác `simulated` |
| Mô hình AI tự host | **Chưa có.** Bị chặn bởi điều kiện cấp quyền và hạ tầng suy luận |

`inventory_ready=false` vẫn đúng: chưa nghiệm thu toàn bộ Core. `inventory_read_available` và `inventory_write_available` chỉ mô tả route được bật. Write routes bị tắt ở APP_ENV=production cho đến khi có auth. Health chỉ kiểm kết nối DB, không chứng minh toàn bộ bất biến hoặc đồng bộ đa kênh.

### Hai nguồn dữ liệu trên cùng một màn hình

`InventoryPage` và `ProductsPage` đọc API trước, lùi về fixture khi API lỗi. Điều đó có một
hệ quả bắt buộc: **mọi câu chữ và mọi con số trên màn hình phải đúng với nguồn đang hiển thị.**
Vì vậy ba điều sau đã bị gỡ bỏ khi nguồn là API, thay vì được giữ lại cho "giao diện đầy đủ":

| Bị gỡ | Vì sao |
|---|---|
| Cột giá trên `ProductApiTable` | `ProductSummary` **không có** trường giá nào; bổ sung sẽ là N+1 `GET /api/v1/products/{id}` mỗi dòng |
| Select kênh bán và trạng thái tồn trên `ProductFiltersPanel` | `ProductSummary` không có binding kênh, cũng không có *state* tồn — chỉ có bốn số cộng sẵn trong SQL |
| Danh sách danh mục lấy từ `categoryOptions` | Đó là tên hiển thị tiếng Việt của prototype (`Giày thể thao`), còn API trả enum đã lưu (`FOOTWEAR`). Hai tập chuỗi rời nhau: dùng chung là mọi dòng biến mất ngay khi chạm vào bộ lọc |

Số liệu tổng hợp cũng được **đếm từ các dòng đang hiển thị** chứ không lấy nguyên văn từ
prototype: "1.482 master SKU" cạnh một catalogue 14 dòng là một tuyên bố về một catalogue khác.
Ở chế độ API, mọi màn hình đều ghi rõ nguồn bằng badge, và nút "Thử lại API" chỉ xuất hiện khi
ta **biết** API đã thất bại — không phải mỗi lần fixture hiện lên.

### POS: những gì đã bị gỡ, và vì sao

`POSPage` dùng cùng khuôn đó. Fixture của POS là một **danh sách khác**, không phải cùng dữ
liệu với nhãn khác: `SHOE-001-BLK-42` được prototype ghi là "AeroGlide Runner 001" giá
`1.850.000₫`, còn seed ghi "Running Shoe 001" giá `990.000` (`catalog.sql:91`). Vì vậy:

| Bị gỡ ở chế độ API | Vì sao |
|---|---|
| Ba thẻ "Chỉ số ca bán" | `₫ 12.4M` là con số của prototype cho một kệ sáu sản phẩm. Không có endpoint đọc đơn nào lấp đầy chúng, nên chúng **biến mất** thay vì hiện ba dấu gạch ngang |
| Nút "Xác nhận bán" ở chế độ fixture | Fixture là local state; bấm F9 ở đó chỉ là trang trí. Nút được khoá và ghi rõ *cần Go API* thay vì giả vờ bán được |
| Cảnh báo "Mất mạng / Khóa" đổi từ `role="alert"` sang `role="status"` | Nó không phải lỗi của phiên hiện tại, chỉ là trạng thái của một bộ giả lập; `alert` khiến trình đọc màn hình báo động về một thứ không hỏng |

Giỏ hàng được giới hạn bằng `available_to_sell` **đọc từ API**, không phải bằng `maxQty` lưu trong
giỏ: giữa lúc thêm vào giỏ và lúc bấm F9, một quầy khác có thể bán mất đơn vị cuối. Số vượt ngưỡng
được cắt ở tầng API; dòng đã hết hàng bị loại khỏi giỏ trước khi gửi.

Biểu tổng tiền **đọc `total_minor` của đơn đã commit**, không cộng lại ở client — tổng bên server là
tổng các cột generated `line_total_minor`, và một client tự tính lệch là quầy thu tiền sai.

`Idempotency-Key` sinh từ chính nội dung giỏ (`sku × qty`, sắp xếp) chứ không sinh mỗi lần bấm. Đó
là điều kiện để bấm F9 lần nữa sau khi mạng đứt **phát lại** đơn cũ thay vì bán thêm. Khi giỏ thay
đổi — kể cả khi thu ngân xoá giỏ rồi dựng lại đúng giỏ cũ — khóa được sinh lại, vì `Date.now()`
chỉ có độ phân giải mili giây và một khóa trùng sẽ khiến server phát lại đơn của khách trước cho
khách sau.

## API đang có

- `GET /health/live`, `GET /health/ready`.
- `GET /api/v1/system`, `GET /api/v1/openapi.json`.
- `GET /api/v1/inventory/{sku}`, `GET /api/v1/inventory` (danh sách, keyset theo `(sku, id)`).
- `POST /api/v1/inventory/reserve`, `sell`, `release`, `cancel`, `expire` (development/test, bắt buộc Idempotency-Key).
- `POST /api/v1/inventory/adjust` (development/test; phát issue không bao giờ đẩy `on_hand` xuống dưới `reserved + safety_buffer`).
- `GET /api/v1/products`, `GET /api/v1/products/{productId}`.
- `PATCH /api/v1/products/{productId}` (ghi là development/test; đổi `status` và `is_active` trong một câu lệnh, có `Idempotency-Key` và lịch sử `product_status_audit`).
- `GET /api/v1/reservations`, `GET /api/v1/reservations/{reservationId}`.
- `POST /api/v1/orders`, `GET /api/v1/orders`, `GET /api/v1/orders/{orderId}`, `PATCH /api/v1/orders/{orderId}` (ghi là development/test).
- `GET /api/v1/channels`, `GET /api/v1/channels/{channelId}`, `GET /api/v1/channels/{channelId}/mappings`.
- `GET /api/v1/sync-events`, `GET /api/v1/sync-events/{eventId}`, `GET /api/v1/sync-jobs`, `GET /api/v1/sync/metrics`, `GET /api/v1/sync/stream` (SSE).
- `POST /api/v1/channels/simulator/fault`, `POST /api/v1/channels/simulator/report` (chỉ khi có simulator gắn vào, không bao giờ ở `APP_ENV=production`).
- `POST /api/v1/products/import` (ghi là development/test; body là chính tệp CSV, `dry_run` mặc định true).
- `PATCH /api/v1/products/{productId}/variants/{variantId}` (ghi là development/test; đổi màu/kích cỡ/SKU/cờ active, có `Idempotency-Key` và `variant_update_audit`).
- `GET /api/v1/reports/summary?period=7d|30d|90d&channel=&category=`.
- `GET /api/v1/ai/recommendations?horizon_days=1..90&category=`.
- `GET /api/v1/ai/features` (registry mô hình theo tính năng; đọc cấu hình, không cần DB).

Hai route đọc sổ giữ chỗ được bật **ngoài** cổng write: ở `APP_ENV=production` mọi write route bị tắt, và một bề mặt audit biến mất đúng lúc nó cần nhất — hàng đang bị giữ, không có gì bán được nó, và cách duy nhất xem hold nào kẹt là `psql`.

Cùng lý do đó, route đọc catalogue tách khỏi route ghi (`Products` và `ProductWrites` là hai field của `transport.Dependencies`). Ở `APP_ENV=production` người dùng vẫn xem được danh mục mà không sửa được nó, và `/api/v1/system` báo việc đó bằng `catalog_available` / `catalog_write_available`. Route không bật trả **405**, không phải 404: `GET` trên cùng path đã được đăng ký, nên 404 sẽ chẩn đoán sai — nó nói "đường dẫn không tồn tại" thay vì "phương thức này không được phép".

OpenAPI runtime mô tả đúng các route đang phục vụ; `test(api): assert the runtime contract and the router describe the same routes` soát hai chiều giữa router và hợp đồng. `inventory_ready=false` cho tới khi Core được nghiệm thu đầy đủ.

### Chính sách retention sổ replay

`inventory_commands` là bảng **duy nhất** phình vô hạn trong hệ thống. `reservations`, `orders` và
`order_items` là lịch sử bán hàng: kích thước của chúng là hệ quả của việc cửa hàng bán được bao
nhiêu, đó là quyết định kinh doanh chứ không phải lỗi — và xoá chúng là mất dữ liệu vĩnh viễn lần
đầu tiên dự án này cố ý chịu đựng. Riêng `inventory_commands`, replay chỉ có ích trong một khoảng
thời gian hữu hạn: client retry một acknowledgement bị mất trong vài giây hoặc vài phút, không
phải vài tháng.

| Biến | Mặc định | Ý nghĩa |
|---|---|---|
| `REPLAY_RETENTION` | `720h` (30 ngày) | Tuổi để một dòng replay đã hoàn tất bị xoá. Dưới 24h → **API từ chối khởi động**. `0` tắt hẳn |
| `PRUNE_INTERVAL` | `1h` | Chu kỳ quét. `0` tắt hẳn |
| `PRUNE_BATCH` | `500` | Số dòng tối đa mỗi câu `DELETE` |

Ba quyết định đứng sau những con số đó:

1. **Cửa sổ dài, có chủ đích.** Sai hướng ở đây không phải là "bảng nhỏ hơn lý tưởng" mà là
   **bán trùng không có dấu hiệu**: một client đã bán thành công, mất phản hồi, rồi retry
   `Idempotency-Key` cũ *sau khi dòng đó biến mất* — nhận một lần thực thi mới và trừ tồn kho
   lần thứ hai. Sai theo hướng ngược lại chỉ là một bảng to. Vì thế có trần **24h** cứng khi khởi
   động: một `REPLAY_RETENTION` vài giờ *trông* hợp lý và sinh ra lỗi im lặng.
2. **Chỉ xoá dòng `http_status <> 0`.** `http_status = 0` nghĩa là transaction đã chèn claim và
   chưa commit kết quả. Dòng đó thuộc về transaction đang mở của một connection khác; xoá nó là
   xoá việc của người khác. Vị từ này được viết lại **trong câu `DELETE`**, không chỉ nằm ở index
   — index là gợi ý hiệu năng, còn đây là quy tắc.
3. **Theo lô, không xoá không giới hạn.** Bảng nằm trên đường ghi của *mọi* mutation, nên một
   `DELETE` không giới hạn sẽ giữ đúng những khoá mà nó sinh ra để bảo vệ. Vòng lặp gọi lại nên tồn
   đọng vẫn thoát được mà không câu nào giữ quá `PRUNE_BATCH` dòng.

Pruner **không** nằm sau cổng `APP_ENV`, khác với các write route: nó xoá không trạng thái sống nào,
và một bảng phình vô hạn cuối cùng sẽ ngừng nhận ghi — đó là thất bại nặng hơn áp lực ổ đĩa mà nó
ngăn được. Nó cũng khác sweeper ở chỗ sweeper bảo vệ một bất biến (mất hàng), còn pruner không bảo
vệ gì cả — lỗi của nó chỉ là bảng lớn hơn cần, tức vấn đề sức chứa, không phải tính đúng.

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
apps/api/internal/transport/          Router, middleware, OpenAPI va test HTTP tranh chap
apps/seller/                         React/Vite/Capacitor cua nhom
scripts/                             Setup, DB CLI, smoke, contract va evidence checks
docs/specs/                          Vong doi, schema, reserve/confirm va concurrency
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

## WooCommerce development store

Stack Compose có WordPress + WooCommerce với MariaDB và volume riêng, tách khỏi PostgreSQL của OctoFlow. Chạy `node scripts/setup.mjs`, sau đó `docker compose up --build -d --wait`; cấu hình WordPress, seed SKU, tạo đơn BACS offline và kiểm tra URL mạng tại [hướng dẫn WooCommerce](docs/integrations/woocommerce-development-store.md). Reset cửa hàng mà vẫn giữ PostgreSQL bằng `./scripts/reset-woocommerce.ps1`.

## Kiểm thử

```powershell
node scripts/verify-contracts.mjs
./scripts/verify.ps1
```

PowerShell kiểm Go, PostgreSQL tích hợp và frontend; cần goose/DB test sẵn sàng. `-SkipIntegration` chủ động bỏ DB test, không được coi là đã kiểm DB. CI Linux chạy thêm race detector, sqlc drift, Compose và Playwright. DB test dùng schema ngẫu nhiên riêng, không DROP/TRUNCATE public schema.

Từ apps/api, sau khi cấu hình APP_ENV=test và DB test:

```powershell
go test -mod=readonly -race -tags=integration -run '^TestSep26' -count=5 -timeout=3m -v ./internal/transport
```

Race detector cần C toolchain. Lệnh này chạy test trong schema tạm, không tiêu thụ hàng demo public. Test giữ hai kết nối chờ khóa thật rồi mở cổng, kiểm một 200/một 409, R=1/ATS=0, không có bản ghi dở dang. Test lỗi giữa transaction và deferred COMMIT còn chứng minh request đang chờ tiếp tục thành công sau rollback. Xem [hướng dẫn chi tiết](docs/specs/inventory-concurrency.md).

Bộ test GET/schema/seed/migration/ATS=0/replay/timeout/expiry của các ngày trước vẫn chạy. Xem Actions của đúng commit, artifact **inventory-concurrency-evidence**, đặc biệt `concurrency-summary.json` và raw logs. Kết quả mới không được suy từ badge của commit cũ.

`smoke-inventory` là script **chỉ đọc** và kiểm `on_hand` bằng đúng số seed, nên nó phải chạy
**trước** các script ghi — các script đó cố ý tiêu thụ tồn demo. Muốn chạy lại nó sau đó thì
`go run ./cmd/dbtool reset-demo-stock --confirm-destructive`, lệnh này từ chối chạy ngoài
dev/test. Chi tiết: [docs/audits/2026-10-13-test-environment.md](docs/audits/2026-10-13-test-environment.md).

Smoke ghi có chủ đích (mỗi lượt tiêu thụ một đơn vị demo WHT-42):

```powershell
$env:ALLOW_INVENTORY_WRITES = '1'
node scripts/smoke-reservations.mjs
Remove-Item Env:ALLOW_INVENTORY_WRITES
```

Để kiểm web production của Compose đang chạy:

```powershell
cd apps/seller
npx playwright install chromium
$env:E2E_BASE_URL = 'http://127.0.0.1:5173'
npm run test:e2e
Remove-Item Env:E2E_BASE_URL
```

Có E2E_BASE_URL thì Playwright dùng server đó, không mở Vite chồng lên cùng cổng. Không đặt URL thì Playwright quản lý Vite, nhưng các test tích hợp health vẫn cần backend Go/PostgreSQL. Success path không mock health/system. Màn skeleton mẫu vẫn được ghi rõ là mock.

### Môi trường kiểm thử và giới hạn

Docker **không có** trên máy đã đo, nên `docker compose up` không chạy được ở đây. Thay thế là
PostgreSQL 17.11 native trên `127.0.0.1:5433`, với **cùng cơ chế cách ly** (`internal/testdb`
tạo schema ngẫu nhiên, không chạm `public`). Số liệu dưới đây đo trên PostgreSQL đó, không phải
trong container; những gì chỉ CI chứng minh được được liệt kê rõ trong
[docs/audits/2026-10-13-test-environment.md](docs/audits/2026-10-13-test-environment.md).

Tranh chấp đồng thời có bằng chứng đo, không phải nhãn: `evidence/concurrency-summary.json`
tổng hợp từ log thô — 50 vòng tranh chấp trong một lần chạy đầy đủ, 250 vòng khi lặp 5 lần, mỗi
vòng là hai HTTP server với **hai PostgreSQL backend PID khác nhau** và kết quả `200/409`.
Riêng trường hợp **nhiều kênh tranh cùng tồn khan hiếm** có hai test riêng (`-count=20` đều xanh):
4 kênh tranh 3 đơn vị và 6 writer tranh 1 đơn vị cuối rồi confirm — `on_hand` về 0, `reserved` về
0, đúng một hold `CONFIRMED`. Phép đo là đơn vị thực sự rời kệ, đếm từ `reservations WHERE
status='CONFIRMED'`, không phải từ số dòng lệnh — đếm số dòng lệnh là đếm số lần *thử*.

### Route nào có màn hình gọi tới, và route nào cố ý không có

36 operation trong hợp đồng; **33 có màn hình gọi tới**. Ba route còn lại không có, và đó là
quyết định chứ không phải thiếu sót:

| Route | Vì sao không có UI |
|---|---|
| `GET /api/v1/openapi.json` | Hợp đồng máy đọc. Một màn hình cho nó sẽ là một màn hình không làm gì |
| `POST /api/v1/channels/simulator/fault` | Công cụ nhà phát triển để làm một kênh hỏng có chủ đích. Route này chỉ được đăng ký khi có simulator gắn vào và **không bao giờ ở `APP_ENV=production`** — đưa nó lên UI nghĩa là trao một công cụ phá hoại cho người dùng cuối |
| `POST /api/v1/channels/simulator/report` | Như trên: đây là đường để *giả lập* kênh báo lại tồn. Một nút trong UI để báo số tồn không có thật sẽ chỉ là một cách tự thuyết phục mình rằng đối soát đã đúng |

Mọi route khác — kể cả năm lệnh vòng đời giữ chỗ, sổ giữ chỗ, chi tiết sự kiện và luồng SSE —
đều có màn hình gọi tới và có test.

### Đối chiếu báo cáo 11/10/2026

Báo cáo 11/10 khai bốn hạng mục là "Đã xong" trong khi mã nguồn chưa có dòng code tương ứng.
Nhóm không sửa lại báo cáo đã theo dõi theo thời gian, mà ghi khoảng cách và trạng thái mới vào
[docs/audits/2026-10-13-bao-cao-11-10-doi-chieu.md](docs/audits/2026-10-13-bao-cao-11-10-doi-chieu.md).
Tóm tắt: ba hạng mục (outbox + dispatcher, retry/backoff + Sync Center, lớp trung gian gọi mô hình
AI) nay **có mã nguồn và bằng chứng chạy thật**; **mô hình AI tự host vẫn chưa có** và vẫn bị chặn.

Bốn lỗi dưới đây chỉ lộ ra khi chạy stack thật, không phải khi đọc code — ghi lại vì "test xanh"
là loại bằng chứng yếu hơn "chạy được":

1. `ai_ready` trả `true` khi không có provider (con trỏ nil trong interface không nil).
2. Chuỗi ngày của báo cáo lệch một ngày và mất ngày cuối do `date_trunc` cắt theo timezone session.
3. `average_order_value_minor` có trong hợp đồng nhưng không có trong JSON trả về.
4. `check:secrets` không chạy được khi không có `.git`.

### Trạng thái kiểm thử đã đo được (13/10/2026)

| Cổng | Kết quả |
|---|---|
| `go vet`, `gofmt -l` | sạch |
| `go test -race -tags=integration ./...` trên PostgreSQL 17.11 thật | 17/17 package xanh |
| `npm run typecheck`, `npm test`, `npm run build` | sạch · 301/301 test · build xong |
| `npm run validate:contracts`, `npm run api:generate`, `npm run check:secrets` | PASS |
| goose migration lên `00016` | không có sai lệch |
| `smoke` · `smoke-inventory` · `smoke-reservations` · `smoke-orders` · `smoke-sync` · `smoke-analytics` · `smoke-variants` · `smoke-import` | 8/8 PASS (kể cả qua proxy 5173) |
| Số test | Go integration 17 package · Vitest 322 · Playwright 34 |
| sqlc drift | `sqlc generate` không đổi file nào; client OpenAPI regenerate không đổi |
| Migration | goose lên `00018_product_import`, không sai lệch |
| Playwright desktop 1440×900 + mobile 390×844 | 34/34 xanh, 2 bỏ qua theo viewport |

Các cổng trên cần PostgreSQL thật và API đang chạy. `smoke-reservations` và `smoke-orders` cố ý
tiêu thụ một đơn vị demo mỗi lượt và yêu cầu `ALLOW_INVENTORY_WRITES=1`; chúng **không** reset dữ
liệu để ép xanh. Kết quả đo ở đây được lấy trên PostgreSQL cục bộ 17.11 vì máy này không có
Docker; CI chạy lại cùng cổng trên Compose.

Đường kiểm native và evidence của Huy: `npm run mobile:verify`. Script build frontend vào `dist`, kiểm Capacitor, thử tạo/sync/build Android và ghi `evidence/mobile/`. Thiếu SDK/emulator/device phải ghi BLOCKED; Windows/Linux không có macOS/Xcode để kiểm iOS. Xem [hướng dẫn mobile](docs/mobile/README.md) và [lịch máy iOS](docs/mobile/ios-machine-schedule.md). Exit 0 của script kiểm điều kiện không thay bằng chứng native build/run. Không thay trạng thái công việc mobile của Huy.

## Mobile và an toàn

Capacitor dùng React bundle, không `server.url` dev server. `VITE_API_URL` phải là HTTPS backend thiết bị truy cập được; đổi địa chỉ cần build rồi sync. Native project của Huy được giữ nguyên, không coi có cấu hình là đã test native.

Các cổng Compose chỉ bind loopback. **Chưa có auth/HTTPS production; không đưa dữ liệu bán hàng thật vào đây.** CORS không phải phân quyền. Không commit `.env`, khóa sàn/model, chứng chỉ ký hoặc dữ liệu cá nhân. CI chỉ đọc, không tự push/merge các tính năng tiếp theo. Không suy khả năng chịu tải hoặc giảm oversell đa kênh từ các test nguyên tử một SKU.
