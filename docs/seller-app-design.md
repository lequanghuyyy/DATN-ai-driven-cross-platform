# Seller App — Phác thảo UI và hợp đồng API

> **Trạng thái:** Thiết kế tối thiểu cho task “Phác thảo Seller App và hợp đồng API”; không phải xác nhận các module nghiệp vụ đã triển khai.
>
> **Ngày:** 25/09/2026
>
> **Phạm vi:** Một Seller App dùng chung React/TypeScript/Vite cho Web và Capacitor WebView. Backend Go là nguồn quyết định nghiệp vụ và dữ liệu tồn kho.

## 1. Current Repository Assessment

### Frontend hiện có

| Hạng mục | Quan sát | Hệ quả cho task kế tiếp |
|---|---|---|
| Stack | `apps/seller` dùng React 19, TypeScript, Vite và Vitest. | Giữ một frontend; không tạo app mobile riêng. |
| Điểm vào | `src/main.tsx` render `App`; `src/app/App.tsx` là màn nền tảng hiện tại. | Tách dần theo feature, không thay toàn bộ app trong một lần. |
| Layout/UI hiện có | Shell desktop gồm sidebar 264px, topbar, main content; breakpoint mobile ở `760px`, có safe-area inset. Theme xanh đậm/xanh nhạt, card nhẹ, chữ phân cấp rõ. | Tái sử dụng ngôn ngữ giao diện này: sidebar desktop, card trạng thái, tập trung nội dung; không đặt mục tiêu pixel-perfect. |
| Routing | Chưa có thư viện router hoặc route URL; sidebar hiện là các thẻ/placeholder. | Task UI đầu tiên nên thêm routing tối thiểu theo URL trước khi có detail screen. |
| API client | `src/core/api.ts` gọi `GET /health/live`, `GET /health/ready`, `GET /api/v1/system`; có parsing runtime và timeout/AbortController tại `App`. | Giữ API client tập trung; bổ sung type/parser theo resource, không fetch trực tiếp rải trong component. |
| Test | Vitest cho API/tooling; Playwright có desktop Chromium và `mobile-web-viewport`. | Bổ sung test cho navigation, loading/empty/error. Browser viewport không thay native Android/iOS. |
| Mobile | Capacitor config đóng gói `dist`; Android project đã có. | UI responsive dùng chung; bundle production được sync vào WebView. |

### Backend/API hiện có

Runtime OpenAPI tại `apps/api/internal/transport/openapi.json` chỉ công bố các endpoint đã deploy:

- `GET /health/live`, `GET /health/ready`;
- `GET /api/v1/system`, `GET /api/v1/openapi.json`;
- `GET /api/v1/inventory/{sku}`.

Endpoint inventory trả `InventorySnapshot` có `on_hand`, `reserved`, `safety_buffer`, `available_to_sell` và `version`. Đây là read milestone; reserve/confirm/release, order, channel và AI **chưa có handler runtime**. Hợp đồng reservation đề xuất phải luôn tách và gắn nhãn `PROPOSED / NOT DEPLOYED` cho đến khi handler, test và runtime OpenAPI cùng được bổ sung.

> **Cập nhật 04/10/2026 — đoạn trên là trạng thái tại thời điểm viết tài liệu này.** Reserve/confirm/release/cancel/expire, `GET /api/v1/inventory`, products, orders và sổ giữ chỗ đã có handler runtime. Channel và AI vẫn chưa có, và `scripts/verify-contracts.mjs` vẫn từ chối quảng bá chúng. Quy tắc tách/gắn nhãn hợp đồng vẫn đúng nguyên vẹn: `docs/contracts/seller-app.proposed.openapi.json` đánh dấu `deployed-by-runtime` cho những operation đã có handler, test và runtime OpenAPI, và `proposed-not-deployed` cho phần còn lại.

### Quy ước UI/UX áp dụng

Thiết kế kế thừa các nguyên tắc đã thể hiện trong shell hiện có và kiến trúc WebView:

1. Một vùng làm việc rõ ràng, điều hướng ổn định, ưu tiên tác vụ của seller hơn dashboard trang trí.
2. Nội dung dạng danh sách/card có tiêu đề, bộ lọc và trạng thái có thể quét nhanh.
3. Mobile là một luồng thao tác riêng: ưu tiên tìm kiếm, lọc, xem chi tiết và hành động chính; không ép bảng desktop thu nhỏ.
4. Mọi trạng thái server phải thấy được: loading, empty, error, stale/retry và capability chưa phát hành.
5. Không dùng dữ liệu mẫu để giả rằng marketplace, AI hoặc nghiệp vụ tồn kho đã chạy thật.

## 2. Seller App Information Architecture

```text
Seller App
├── Tổng quan / Dashboard
│   ├── Tình trạng hệ thống và kết nối
│   ├── Cảnh báo/tác vụ cần xử lý (khi backend hỗ trợ)
│   └── Lối tắt đến năm khu vực
├── Sản phẩm (Products)
│   ├── Danh sách sản phẩm
│   ├── Chi tiết sản phẩm
│   └── Danh sách variant/SKU của sản phẩm
├── Kho (Inventory)
│   ├── Tra cứu tồn theo SKU
│   └── Chi tiết tồn và reservation liên quan (khi API hỗ trợ)
├── Đơn hàng (Orders)
│   ├── Danh sách đơn
│   └── Chi tiết đơn / reservation trạng thái chỉ đọc
├── Kênh bán (Channels)
│   ├── Danh sách kết nối kênh
│   └── Chi tiết mapping và trạng thái đồng bộ của một kênh
└── AI
    ├── Danh sách khuyến nghị/phiên chạy
    └── Chi tiết đề xuất và trạng thái áp dụng
```

**Tổng quan** giữ màn foundation hiện tại ở giai đoạn đầu. Năm khu vực bắt buộc là Product, Inventory, Orders, Channels và AI. Những trang chưa có endpoint phải hiển thị trạng thái *Chưa kết nối API* hoặc dữ liệu mẫu có nhãn, không hiển thị trạng thái giả là thành công.

## 3. Screen Flow

```text
[Tổng quan]
  ├─ chọn Sản phẩm ────────────────> [Danh sách sản phẩm]
  │                                     └─ chọn sản phẩm ─> [Chi tiết sản phẩm]
  │                                                               └─ chọn SKU ─> [Chi tiết tồn]
  ├─ chọn Kho ─────────────────────> [Tra cứu tồn theo SKU]
  │                                     └─ xem SKU ───────> [Chi tiết tồn]
  ├─ chọn Đơn hàng ────────────────> [Danh sách đơn]
  │                                     └─ chọn đơn ───────> [Chi tiết đơn]
  ├─ chọn Kênh bán ────────────────> [Danh sách kênh]
  │                                     └─ chọn kênh ──────> [Chi tiết kênh/mapping]
  └─ chọn AI ──────────────────────> [Danh sách khuyến nghị]
                                        └─ chọn đề xuất ───> [Chi tiết đề xuất]

[Chi tiết tồn] <──── liên kết chéo từ Product variant, Order line và Channel mapping
```

- Đường đi vào **Kho** theo SKU là luồng đầu tiên có thể nối endpoint thật hiện tại.
- Product → variant → tồn cho phép seller chuyển từ thông tin catalog sang số liệu server trả về, không cần frontend tự tính tồn.
- Order, Channel và AI bắt đầu bằng read-only skeleton; mutation chỉ xuất hiện sau khi backend công bố endpoint tương ứng.

## 4. Screen Specification

### 4.1. Tổng quan / Dashboard

| Hạng mục | Thiết kế tối thiểu |
|---|---|
| Mục đích | Điểm vào ứng dụng; hiển thị tình trạng Go API/PostgreSQL và lối tắt tới năm khu vực. |
| Dữ liệu | Health/readiness, version/stage/capability; sau này là số tác vụ cần xử lý. |
| Actions | Kiểm tra lại kết nối; chuyển khu vực. Không có thao tác nghiệp vụ. |
| API | Hiện có: `GET /health/live`, `GET /health/ready`, `GET /api/v1/system`. |
| States | Loading khi refresh; connection error kèm Retry; `not_ready` phải tách khỏi API dead; không có dashboard metric giả. |

### 4.2. Products / Sản phẩm

| Hạng mục | Thiết kế tối thiểu |
|---|---|
| Mục đích | Tìm, duyệt và xem Product cùng Variant/canonical SKU. |
| Dữ liệu | Product ID, tên, trạng thái, ảnh thumbnail (nếu có), variant count; detail gồm variants với SKU, màu, size, trạng thái. |
| Actions | Tìm theo tên/SKU; lọc trạng thái; mở detail; chọn variant để xem tồn. Chuyển trạng thái (draft → active → archived/out_of_stock) qua `PATCH`; `create` vẫn chỉ hiện khi có auth. |
| API | `GET /api/v1/products`, `GET /api/v1/products/{productId}`, `PATCH /api/v1/products/{productId}`. |
| States | Skeleton list; empty theo search/filter; error có retry; product không tồn tại; zero variants được nêu rõ. |

### 4.3. Inventory / Kho

| Hạng mục | Thiết kế tối thiểu |
|---|---|
| Mục đích | Tra cứu snapshot tồn do backend trả về, bắt đầu từ canonical SKU. |
| Dữ liệu | `variant_id`, `product_id`, SKU, màu, size, `on_hand`, `reserved`, `safety_buffer`, `available_to_sell`, `version`; khi có API sau này: reservation summaries/audit. |
| Actions | Nhập/quét SKU, xem snapshot, copy SKU, refresh. Không có input sửa `on_hand`, `reserved`, `safety_buffer` hay phép tính ATS trong frontend. |
| API | **Đã có:** `GET /api/v1/inventory/{sku}`. **Dự kiến:** `GET /api/v1/inventory?query=&cursor=` và `GET /api/v1/inventory/{sku}/reservations`. |
| States | Loading; SKU trống (hướng dẫn tìm); `INVALID_SKU`; `SKU_NOT_FOUND`; `INVENTORY_UNAVAILABLE`; `INVENTORY_INCONSISTENT`; kết quả hợp lệ có timestamp/version. Không diễn giải missing balance là zero stock. |

### 4.4. Orders / Đơn hàng

| Hạng mục | Thiết kế tối thiểu |
|---|---|
| Mục đích | Duyệt đơn và hiển thị dòng hàng/reservation để seller theo dõi, chưa là POS hoàn chỉnh. |
| Dữ liệu | Order ID/reference, channel, trạng thái, created/updated time, lines gồm SKU/quantity; reservation state/expiry nếu backend trả về. |
| Actions | Tìm/lọc theo trạng thái, mở detail, refresh. Confirm/cancel/release chỉ được hiện theo capability/backend authorization; không tạo “confirm” chỉ thay state local. |
| API dự kiến | `GET /api/v1/orders`, `GET /api/v1/orders/{orderId}`; sau mốc lifecycle: command reservation có idempotency key. |
| States | Loading list/detail; empty orders; error/retry; permission error; trạng thái reservation expired/conflict được hiển thị theo error code. |

### 4.5. Channels / Kênh bán

| Hạng mục | Thiết kế tối thiểu |
|---|---|
| Mục đích | Cho biết một channel đã/ chưa được kết nối, mapping SKU và tình trạng đồng bộ; không giả rằng đã có sandbox credential. |
| Dữ liệu | Channel name/type, connection status, last sync, last error summary, mapping count; detail có external SKU ↔ canonical SKU và sync job status khi có backend. |
| Actions | Filter theo trạng thái; mở detail; thử lại sync/reauthorize chỉ khi backend có command được xác thực. |
| API dự kiến | `GET /api/v1/channels`, `GET /api/v1/channels/{channelId}`, `GET /api/v1/channels/{channelId}/mappings`, `GET /api/v1/sync-jobs`. |
| States | Empty = chưa cấu hình kênh; blocked = thiếu quyền sandbox/credential; error = lỗi API backend; external errors phải được backend chuẩn hóa, UI không tự gọi marketplace. |

### 4.6. AI

| Hạng mục | Thiết kế tối thiểu |
|---|---|
| Mục đích | Hiển thị recommendation/prediction, model metadata và trạng thái áp dụng; đây là bề mặt review, không phải nguồn quyết định tồn. |
| Dữ liệu | Recommendation ID, type, scope (SKU/order/channel), input snapshot reference, score/confidence, model version, created time, status và reason. |
| Actions | Lọc theo type/status; mở detail; acknowledge/apply chỉ khi Go có policy endpoint. UI phải cho biết thao tác đã được backend chấp nhận hay bị từ chối. |
| API dự kiến | `GET /api/v1/ai/recommendations`, `GET /api/v1/ai/recommendations/{recommendationId}`; sau này `POST .../actions` với action explicit. |
| States | Empty = chưa có recommendation, khác với AI lỗi; loading; unavailable; model/output validation error; stale result. Không gọi model trực tiếp từ React hoặc cho UI tự ghi inventory theo đề xuất. |

### Dữ liệu mẫu chỉ cho skeleton

Dữ liệu mẫu nằm ở fixture/mock adapter frontend, được gắn badge **“Dữ liệu mẫu — không phải API/runtime”**. Nó chỉ giúp dựng layout trước khi API có mặt.

| Resource | Ví dụ an toàn |
|---|---|
| Product | `Áo khoác Urban`, 2 variants; status `draft`. |
| Variant/SKU | `JACKET-URBAN-BLK-M`, màu `Đen`, size `M`. |
| Inventory | Chỉ dùng payload mô phỏng rõ nhãn: `on_hand: 10`, `reserved: 2`, `safety_buffer: 1`, `available_to_sell: 7`, `version: 3`. Không tính lại ở UI. |
| Order | `ORD-DEMO-001`, channel `POS demo`, status `pending`, 1 line SKU demo. |
| Channel | `TikTok Shop (chưa kết nối)`, `blocked` vì chưa có sandbox authorization. |
| AI | `Gợi ý kiểm tra buffer`, confidence `0.74`, status `review_required`; không cho áp dụng thật. |

Khi endpoint được deploy, fixture phải được thay bằng server response tương ứng hoặc giữ sau feature flag/mock mode rõ ràng; không trộn fixture với dữ liệu thật trong cùng bảng mà không có nhãn.

## 5. Desktop Layout

### Khung chung

```text
┌────────────────────── Sidebar ──────────────────────┬──────────── Main ────────────┐
│ DATT Seller                                         │ Breadcrumb / workspace / user │
│ • Tổng quan                                         ├───────────────────────────────┤
│ • Sản phẩm                                          │ Title + mô tả + primary action │
│ • Kho                                               ├───────────────────────────────┤
│ • Đơn hàng                                          │ Search / filters / bulk context│
│ • Kênh bán                                          ├───────────────────────────────┤
│ • AI                                                │ List/table or detail content   │
│                                                     │ pagination / empty / errors    │
└─────────────────────────────────────────────────────┴───────────────────────────────┘
```

- Giữ sidebar cố định 224–264px giống shell hiện có; active item có màu/outline và label rõ.
- Main có max width, breadcrumb ngắn, page title, trạng thái kết nối/capability khi cần và một hành động chính.
- Danh sách Products/Orders/Channels có table khi đủ chiều rộng: header sticky, cột quan trọng, sort/filter server-side và detail mở bằng route riêng thay vì modal phức tạp.
- Inventory detail ưu tiên summary cards từ payload server và metadata version/updated time. Không vẽ công thức hay client-derived balance.
- Empty/error không chiếm toàn trang nếu phần navigation còn hữu ích; đặt retry gần lỗi.

## 6. Mobile Layout

### Điều hướng và phân cấp

```text
┌──────────────────────────────────┐
│ Top app bar: title + search/menu  │
├──────────────────────────────────┤
│ Nội dung của tab hiện tại         │
│ Cards / list / detail             │
│ Primary action theo ngữ cảnh      │
├──────────────────────────────────┤
│ Tổng quan · SP · Kho · Đơn · Thêm │
└──────────────────────────────────┘
```

- Dùng bottom navigation cho bốn đích thường dùng: Tổng quan, Sản phẩm, Kho, Đơn. Mục **Thêm** mở sheet/menu cho Channels, AI và Settings; điều này tránh 5–6 tab quá chật.
- Trang detail dùng header có back button và title ngắn; action nguy hiểm/command cần confirm do backend quyết định cuối cùng.
- Kho bắt đầu bằng ô search/scan SKU ở đầu trang, sau đó card snapshot; không đặt bảng wide.
- Product/Order list dùng card một hàng hoặc list rows: title/SKU, trạng thái và chỉ số quan trọng; mở detail để xem phần còn lại.
- Khi cần table desktop, mobile chuyển thành card theo record, column thứ yếu đặt trong detail hoặc expandable section; không horizontal-scroll toàn bộ trang.
- Tôn trọng `safe-area-inset-*`, touch target tối thiểu 44px, bàn phím WebView, loading không khóa nút Back, và retry rõ ràng khi mạng gián đoạn.

## 7. Frontend vs Backend Responsibilities

| Frontend React/Capacitor | Backend Go/PostgreSQL |
|---|---|
| Render list, card, table responsive, state loading/empty/error và accessibility. | Single source of truth của product/inventory/order/channel/AI state. |
| Thu thập input, validation UI cơ bản (required, format, min/max hiển thị), gửi command với idempotency key khi contract yêu cầu. | Validate nghiệp vụ, authorization, normalize input, transaction, idempotency và response canonical. |
| Gọi API, hủy request cũ, cache/refetch presentation-level và hiển thị `request_id` khi hỗ trợ. | Tính và trả `available_to_sell`; kiểm tra đủ tồn; reserve, confirm, release, cancel, expire; tăng version nguyên tử. |
| Hiển thị dữ liệu AI/recommendation và kết quả command do server trả. | Quyết định policy cho AI, validate model output, kiểm tra quyền và áp dụng kết quả nếu được phép. |
| Hiển thị channel/sync status từ API. | Quản lý credential, OAuth/webhook, adapter marketplace, rate limit, retry, outbox/worker. |

### Quy tắc tuyệt đối về tồn kho

Frontend **không** được tự tính hoặc suy luận:

```text
available_to_sell = on_hand - reserved - safety_buffer
```

React chỉ hiển thị `available_to_sell` do API trả về trong snapshot. Cache trình duyệt không phải tồn chuẩn. Không cho phép optimistic update số dư, local decrement hoặc fallback “thiếu balance = 0”. Khi command inventory sau này trả `409`, `410` hoặc `503`, UI phải refetch snapshot và hiển thị mã lỗi/hướng xử lý; không tự sửa state để ép màn hình thành công.

## 8. Proposed API Resources

### Nguyên tắc contract

- Prefix: `/api/v1`.
- Định danh nội bộ là UUID; SKU canonical dùng để lookup và hiển thị, không phân tích chuỗi SKU để suy thuộc tính.
- List dùng `limit`, `cursor`, filter rõ ràng và trả `next_cursor`; không tải toàn bộ catalog lên mobile.
- Thời gian là UTC RFC3339; số lượng là integer không âm; money/price chưa thuộc scope skeleton.
- Runtime OpenAPI chỉ có endpoint đã deploy. Bảng dưới là **proposed contract** cho task sau, không được chép vào runtime spec trước khi có handler/test.

### Resources read-first

| Resource/endpoint đề xuất | Màn hình | Mục đích tối thiểu | Trạng thái hiện tại |
|---|---|---|---|
| `GET /api/v1/products?query=&status=&cursor=&limit=` | Products list | Product summaries, variant count, pagination. | **Deployed** |
| `GET /api/v1/products/{productId}` | Product detail | Product và variants/canonical SKU. | **Deployed** |
| `GET /api/v1/inventory/{sku}` | Inventory detail | Snapshot tồn của một canonical SKU. | **Deployed** |
| `GET /api/v1/inventory?query=&cursor=&limit=` | Inventory search/list | Tìm SKU server-side, summary snapshot. | **Deployed** |
| `GET /api/v1/orders?status=&channelId=&cursor=&limit=` | Orders list | Order summaries/filter. | **Deployed** |
| `GET /api/v1/orders/{orderId}` | Order detail | Lines, status, reservation references. | **Deployed** |
| `GET /api/v1/channels` | Channels list | Connection/sync summaries. | Proposed |
| `GET /api/v1/channels/{channelId}` | Channel detail | Capability, last sync, last error safe summary. | Proposed |
| `GET /api/v1/channels/{channelId}/mappings?cursor=&limit=` | Channel detail | External SKU to canonical SKU mapping. | Proposed |
| `GET /api/v1/sync-jobs?channelId=&status=&cursor=` | Channels | Job status/history. | Proposed |
| `GET /api/v1/ai/recommendations?type=&status=&cursor=` | AI list | Recommendation summaries/model metadata. | Proposed |
| `GET /api/v1/ai/recommendations/{recommendationId}` | AI detail | Evidence/reason/status of a recommendation. | Proposed |

Route **ghi** của catalogue là `PATCH /api/v1/products/{productId}` — writer duy nhất của
`products.status`, và của `products.is_active` theo cùng một `UPDATE`. Đây là cách duy
nhất để đưa một sản phẩm khỏi kệ mà không sửa database bằng tay. Route chỉ được đăng ký
khi `APP_ENV != production`; `/api/v1/system` báo việc này qua `catalog_write_available`,
nên một client có thể biết mình có thể viết hay không thay vì phát hiện bằng cách thử.

### Commands deferred until business service exists

Các command dưới đây không nằm trong skeleton UI deploy đầu tiên. Chúng phải được triển khai với transaction, authorization, idempotency, OpenAPI runtime và PostgreSQL integration tests trước khi UI bật action.

| Command đề xuất | Chủ sở hữu | Điều kiện contract |
|---|---|---|
| `POST /api/v1/inventory/reserve` | Inventory service | Quantity > 0; evaluate ATS server-side; `Idempotency-Key`; trả reservation canonical. |
| `POST /api/v1/inventory/sell` | Inventory service | Confirm ACTIVE reservation using `reservation_id`; không kiểm ATS như order mới; `Idempotency-Key`. |
| `POST /api/v1/reservations/{reservationId}/release` | Inventory service | Release only valid ACTIVE state; reason policy; `Idempotency-Key`. |
| `POST /api/v1/channels/{channelId}/sync-jobs` | Channel/sync service | Authenticated, queue/outbox; no marketplace call inside inventory lock. |
| `POST /api/v1/ai/recommendations/{recommendationId}/actions` | AI orchestration | Explicit action; Go validates policy/model/version; UI cannot update inventory directly. |

### Shape response list đề xuất

```json
{
  "items": [],
  "next_cursor": "opaque-cursor-or-null"
}
```

Cursor là opaque. Frontend không tự tạo offset/cursor từ dữ liệu hiện có. Khi cần total count, chỉ thêm khi backend có thể cung cấp chính xác và chi phí chấp nhận được.

## 9. Error Contract

### Envelope chuẩn

Giữ envelope đã tồn tại trong runtime OpenAPI, mở rộng `details` có kiểm soát:

```json
{
  "error": {
    "code": "INSUFFICIENT_STOCK",
    "message": "Không đủ tồn kho để giữ số lượng yêu cầu.",
    "details": {
      "sku": "JACKET-URBAN-BLK-M",
      "requested_quantity": 3
    },
    "request_id": "01J..."
  }
}
```

| Field | Bắt buộc | Quy tắc |
|---|---:|---|
| `error.code` | Có | Stable machine-readable uppercase snake case; frontend map sang UI behavior, không parse `message`. |
| `error.message` | Có | Safe, user-facing/fallback message; không chứa SQL, stack trace, token hoặc credential. |
| `error.details` | Không | Object có schema theo `code`; chỉ chứa field safe cho UI/correction, không leak topology/secret/PII. |
| `error.request_id` | Có | Correlation ID do backend/middleware cấp; UI có thể copy cho hỗ trợ. |

`details` là field **proposed**: runtime spec hiện tại mới bắt buộc `code`, `message`, `request_id`. Khi Go bắt đầu trả `details`, cập nhật schema/runtime OpenAPI, client parser và test cùng một PR.

### Mã và hành vi UI tối thiểu

| HTTP | Code | Phản ứng React |
|---:|---|---|
| 400 | `VALIDATION_ERROR`, `INVALID_SKU` | Highlight input/correction; không retry tự động. |
| 401/403 | `UNAUTHENTICATED`, `FORBIDDEN` | Điều hướng login hoặc giải thích thiếu quyền khi auth được triển khai. |
| 404 | `SKU_NOT_FOUND`, `PRODUCT_NOT_FOUND`, `ORDER_NOT_FOUND` | Empty/not-found screen, giữ search/back. |
| 409 | `INSUFFICIENT_STOCK`, `STATE_CONFLICT`, `IDEMPOTENCY_CONFLICT` | Không local mutate; refetch resource, nêu action bị xung đột. |
| 410 | `RESERVATION_EXPIRED` | Khóa action confirm cũ, yêu cầu tạo/đọc lại luồng hợp lệ. |
| 422 | `VALIDATION_ERROR` | Display field/global validation theo `details` an toàn. |
| 429 | `RATE_LIMITED` | Nêu thời điểm retry nếu backend trả metadata; không loop retry. |
| 503 | `INVENTORY_UNAVAILABLE`, `INVENTORY_INCONSISTENT`, `CHANNEL_UNAVAILABLE` | Hiển thị unavailable; không suy số tồn = 0; chỉ retry write cùng idempotency key khi contract cho phép. |
| 500 | `INTERNAL_ERROR` | Thông báo chung + request ID, không lộ nội bộ. |

## 10. Scope / Out of Scope

### In scope của skeleton

- Information architecture, screen flow và route map cho năm khu vực.
- Một application shell responsive cho desktop/mobile, navigation và status states.
- Product/Inventory/Order/Channel/AI screens ở mức list/detail skeleton.
- Dữ liệu fixture có nhãn cho UI chưa có API.
- Một contract OpenAPI đề xuất tách khỏi runtime; error envelope thống nhất.
- Inventory lookup theo endpoint đã deploy khi dựng feature Kho đầu tiên.

### Out of scope

- Pixel-perfect visual system, animation phức tạp, analytics/dashboard hoàn chỉnh.
- Tích hợp AI thật, model inference trực tiếp từ browser hoặc cho AI tự sửa tồn.
- Marketplace OAuth/webhook/sync thật, sandbox credential, hoặc tuyên bố channel đã kết nối.
- Buyer App, payment gateway, POS offline hoàn chỉnh, multi-warehouse/multi-tenant.
- Viết lại reserve/confirm/release/expire ở React hoặc tính ATS client-side.
- Full auth/RBAC trước khi backend thiết kế và deploy contract tương ứng.
- Native plugin/UI riêng Android/iOS; mobile là Capacitor WebView của React bundle.

## 11. Definition of Done

Task tiếp theo được coi là hoàn thành khi:

1. Có navigation/routing hoạt động tới Tổng quan, Products, Inventory, Orders, Channels và AI; desktop/mobile đều đi được các flow chính.
2. Mỗi màn có loading, empty, error và retry phù hợp; dữ liệu mẫu có badge rõ ràng; không có success giả.
3. Inventory screen gọi được `GET /api/v1/inventory/{sku}` và render nguyên trạng các quantity từ API; không có công thức ATS hoặc local mutation tồn.
4. Product/Order/Channel/AI skeleton chỉ dùng fixture rõ nhãn hoặc endpoint runtime đã deploy.
5. Proposed OpenAPI cho resource mới tách khỏi `apps/api/internal/transport/openapi.json`; endpoint proposed không được quảng bá là deployed.
6. Error envelope/parser/UI map được ít nhất validation, not found, conflict, expired và unavailable; `request_id` được giữ để hỗ trợ debug.
7. Có test unit cho API parser/error mapping, component/navigation states và Playwright desktop + mobile viewport. Native Android/iOS evidence tuân theo `docs/mobile/README.md`, không suy từ browser test.
8. Không thêm Redux/microfrontend/state layer mới nếu chưa có use case; không tạo backend interface/package trống.

## Files to Create or Modify in the Next Implementation Step

Danh sách dưới đây là **chính xác cho bước frontend skeleton đầu tiên**, không bao gồm handler Go/route proposed chưa được triển khai.

### Create

```text
apps/seller/src/app/routes.tsx
apps/seller/src/app/layout/AppShell.tsx
apps/seller/src/app/layout/AppShell.test.tsx
apps/seller/src/features/dashboard/DashboardPage.tsx
apps/seller/src/features/products/ProductsPage.tsx
apps/seller/src/features/products/ProductDetailPage.tsx
apps/seller/src/features/inventory/InventoryPage.tsx
apps/seller/src/features/orders/OrdersPage.tsx
apps/seller/src/features/orders/OrderDetailPage.tsx
apps/seller/src/features/channels/ChannelsPage.tsx
apps/seller/src/features/channels/ChannelDetailPage.tsx
apps/seller/src/features/ai/AIPage.tsx
apps/seller/src/features/ai/RecommendationDetailPage.tsx
apps/seller/src/features/shared/FeatureUnavailable.tsx
apps/seller/src/features/shared/ScreenState.tsx
apps/seller/src/features/shared/sample-data.ts
apps/seller/src/features/inventory/inventory-api.ts
apps/seller/src/features/inventory/inventory-api.test.ts
apps/seller/src/features/inventory/InventoryPage.test.tsx
apps/seller/src/core/api-error.ts
apps/seller/src/core/api-error.test.ts
apps/seller/e2e/seller-navigation.spec.ts
apps/seller/e2e/inventory-lookup.spec.ts
```

### Modify

```text
apps/seller/package.json
apps/seller/src/app/App.tsx
apps/seller/src/app/styles.css
apps/seller/src/core/api.ts
apps/seller/src/core/api.test.ts
apps/seller/e2e/foundation.spec.ts
```

`apps/seller/package.json` chỉ cần sửa nếu thêm router hoặc React Testing Library theo cách đã chọn. Không tạo/sửa `apps/api/internal/transport/openapi.json` hay handler Go trong bước skeleton này; chỉ làm việc đó trong task backend contract có implementation thật.
