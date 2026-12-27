# OctoFlow · Phụ lục B. Sơ đồ có thể sửa

Chọn từng khối Mermaid để xem hoặc sửa trong trình hỗ trợ Mermaid. Mã UC và số hình theo đề cương. Hình 2.1 là ví dụ nghiệp vụ. Hình 4.1–4.8 vẽ theo mã ở mốc 7c6c3a75 ngày 19/12/2026, số dòng trong phần nguồn thuộc mốc đó. Ngày 27/12/2026 sửa tên UC03 và bổ sung Hình 4.9, 4.10 theo báo cáo, đối chiếu với mã ở mốc f8cccc65. Không dùng tên shop hay khóa truy cập. Mỗi chú thích dưới hình nêu giới hạn và nguồn.

## Hình 2.1 · Từ một biến thể tới hai quyền bán

```mermaid
flowchart TB
 V["AO-DEN-M • ví dụ 5 chiếc khả dụng"] --> P{"Chọn một phương án"}
 P --> C["Chung"]
 C --> X["A hiện 5 • bán 4"]
 C --> Y["B chưa cập nhật • bán 3"]
 X --> R["Nhận 7 • thiếu 2 nếu không nhập thêm"]
 Y --> R
 P --> D["Riêng"]
 D --> A["A được 3 • yêu cầu thứ 4 bị chặn"]
 D --> B["B được 2 • có thể vẫn còn"]
```
Minh họa hai thế giới độc lập, mỗi lượt một chiếc, bỏ qua POS. Đối chiếu quy tắc tồn với docs/SRS.md §7 và apps/api/internal/modules/syncing/allocation_plan.go.

## Hình 4.1 · Tác nhân và ca sử dụng

```mermaid
flowchart LR
 S[Nhân viên] --> R[Quyền chung]
 A[Quản trị viên] --> R
 subgraph SYS["OctoFlow"]
 U1([UC01 Đăng nhập])
 U2([UC02 Sản phẩm và giá])
 U3([UC03 Quản lý tồn kho])
 U4([UC04 Giữ và xác nhận])
 U5([UC05 Bán POS])
 U6([UC06 Xử lý đơn])
 U7([UC07 Kết nối và đăng bán])
 U8([UC08 Áp hạn mức])
 U9([UC09 Duyệt ghép và chuyển giao])
 U10([UC10 Theo dõi đồng bộ])
 U11([UC11 Mô phỏng lỗi])
 U12([UC12 Báo cáo])
 end
 R --> U1 & U3 & U4 & U5 & U6 & U10 & U12
 A --> U2 & U7 & U8 & U9 & U11
 A -->|Chỉnh tồn| U3
 A -->|Thử lại| U10
 R -->|Xem trước| U8
 R -->|Đọc phiên| U9
 K[Kênh ngoài] --- U7 & U6 & U10
```
Sơ đồ ca sử dụng dạng đồ thị, không biểu diễn kế thừa vai trò trong DB. UC02, UC07 là thao tác ghi quản trị, nhân viên có một số quyền đọc. Xem chi tiết handler ở apps/api/internal/transport/router.go và phụ lục A.

## Hình 4.2 · Kiến trúc logic

```mermaid
flowchart TB
 UI["React • trình duyệt hoặc WebView"] -->|REST| HTTP["Go chi • phiên, quyền, CSRF"]
 HTTP --> CAT["products • pricing • receiving"]
 HTTP --> ORD["orders • reservations • inventory"]
 HTTP --> ON["onboarding • review • catalog • handoff"]
 HTTP --> REP["reports"]
 HTTP --> SY["syncing • publications"]
 CAT & ORD & ON & REP & SY --> DB[("PostgreSQL • pgx và sqlc")]
 DB -->|sync_events| W["Dispatcher hoặc Poller theo chế độ"]
 W --> AR["AdapterRouter • kiểm quyền và đích"]
 AR --> EXT["Shopify / eBay / Woo / Lazada / Tiki"]
 AR --> SIM[Simulator]
 EXT -->|Webhook hỗ trợ hoặc đọc theo lịch| IN[Connector]
 IN --> ORD
 W --> HUB["Hub • SSE"]
 HUB -->|Báo thay đổi để đọc lại| UI
```
Cạnh từ DB chỉ nguồn sự kiện của dispatcher. Poller quét ứng viên tồn. Dịch vụ trong Go chạy cùng tiến trình. Nguồn apps/api/cmd/server/main.go L91–145, 555–681.

## Hình 4.3 · Triển khai phát triển

```mermaid
flowchart LR
 Browser[Web] --> Web
 Native[Capacitor] --> API
 subgraph Compose["compose.yaml"]
 Web[web] --> API[api]
 Mig[migrate] --> PG[(db PostgreSQL)]
 Tools[dbtools] -.-> PG
 API --> PG
 WP[wordpress] --> MY[(woocommerce-db)]
 CLI[wordpress-cli] --> MY
 API -.-> WP
 end
 API -.-> Platforms[API kênh]
```
Các cạnh chấm phụ thuộc cấu hình. WebView đi qua địa chỉ API được thiết lập. Hình chỉ mô tả dịch vụ cơ sở và profile cửa hàng thử. Nguồn compose.yaml, apps/seller/nginx.conf, scripts/setup.mjs.

## Hình 4.4 · ERD lõi, rút gọn

```mermaid
erDiagram
 products ||--o{ product_variants : has
 product_variants ||--o| inventory_balances : balance
 inventory_balances ||--o{ reservations : holds
 orders ||--o{ order_items : contains
 product_variants ||--o{ order_items : sold
 shops ||--o{ channels : owns
 channels ||--o{ channel_listings : publishes
 product_variants ||--o{ channel_listings : maps
 product_variants ||--o{ sync_events : affects
 sync_events o|--o{ sync_jobs : dispatch
 channels ||--o{ sync_jobs : destination
 product_variants {
   uuid id PK
   uuid product_id FK
   varchar(64) sku UK
 }
 inventory_balances {
   uuid variant_id PK, FK
   bigint on_hand
   bigint reserved
   bigint safety_buffer
 }
 order_items {
   uuid order_id FK
   uuid variant_id FK
   uuid reservation_id
 }
 channel_listings {
   uuid channel_id FK
   uuid variant_id FK
   varchar(128) external_sku
 }
 sync_events {
   uuid event_id UK
   uuid variant_id FK
 }
```
Chỉ vẽ quan hệ chính. order_items.reservation_id phục vụ truy vết, không thêm cạnh FK suy diễn. Xem apps/api/db/migrations/00001, 00002, 00005, 00013 (L55–57), 00016, 00017 theo tiền tố. Kiểm tra migration sau khi mô tả ràng buộc hiện hành.

## Hình 4.5 · Bán POS và phát lại

```mermaid
sequenceDiagram
 actor S as Nhân viên
 participant U as Seller
 participant O as Orders
 participant E as TxEngine
 participant D as PostgreSQL
 S->>U: Chọn SKU và số lượng
 U->>O: POST /api/v1/orders, key và giỏ
 O->>D: Mở giao dịch và kiểm tra khóa lệnh
 alt Đã xử lý và cùng nội dung
 D-->>O: Kết quả đã lưu
 O-->>U: Trả lại đơn
 else Khóa cũ nhưng khác nội dung
 O-->>U: 409 IDEMPOTENCY_CONFLICT
 else Lệnh mới
 O->>E: LockBalances theo thứ tự
 E->>D: Khóa số dư rồi kiểm toàn giỏ và hạn mức POS
 alt Không đủ
 O->>D: Rollback
 O-->>U: Từ chối
 else Đủ
 loop Từng dòng trong cùng giao dịch
 O->>E: Hold rồi Sell
 E->>D: Cập nhật số dư và ghi sự kiện nếu bật
 end
 O->>D: Hoàn tất đơn, lưu phản hồi và commit
 O-->>U: Đơn đã tạo
 opt Cần xác nhận thanh toán riêng
 U->>O: POST payment/confirm với khóa riêng
 end
 end
 end
```
Đây là trình tự logic. Không đợi đẩy xong ra ngoài mới xác nhận giao dịch nội bộ. Nguồn orders/service.go L60–339, reservations/engine.go L156–328, features/pos/useSaleAttempt.ts L568–735, scripts/smoke-orders.mjs L88–94.

## Hình 4.6 · Nhận đơn ngoài và phát tồn theo sự kiện

```mermaid
sequenceDiagram
 participant K as Kênh nguồn
 participant C as Connector
 participant O as InboundService
 participant D as PostgreSQL
 participant W as Dispatcher
 participant B as Adapter đích
 participant U as Seller
 participant A as API Go
 K-->>C: Webhook hoặc phản hồi poll
 C->>O: Sự kiện chuẩn hóa
 O->>D: Kiểm tra định danh, trùng và ánh xạ
 alt Đã xử lý
 O-->>C: Trả trạng thái trước, không bán lại
 else Thiếu liên kết hoặc sai trình tự
 O->>D: Quarantined và lý do
 else Đơn mới đủ điều kiện
 O->>D: sellWithIdentity, số dư, đơn và outbox
 W->>D: ClaimSyncEvents với lease
 loop Từng listing
 W->>D: Kiểm tra phiên bản, mục tiêu và quyền
 alt Đủ điều kiện
 W->>B: Gửi đích tồn theo connector
 B-->>W: Kết quả hoặc bằng chứng đọc lại
 W->>D: Cập nhật job, attempt, phiên bản
 else Cũ, chặn hoặc lỗi
 W->>D: Ghi lý do và hẹn lại nếu cho phép
 end
 end
 W-->>U: Hub báo thay đổi qua SSE nếu bật
 U->>A: Đọc lại tài nguyên
 end
```
Ở bước cuối U gọi API Go, không có kết nối SQL trực tiếp. Xem orders/inbound.go L374–537, 1000–1019, syncing/dispatcher.go L294–849 và db/queries/sync.sql L77–96. Đơn lịch sử không được biểu diễn như đơn mới.


## Hình 4.7 · Phân bổ và kiểm soát quyền bán

```mermaid
flowchart TB
 A["Chọn biến thể và listing"] --> B["Kiểm tra ATS và phần dành riêng POS"]
 B --> C["Xem trước hạn mức từng kênh"]
 C --> D{"Admin xác nhận thực thi?"}
 D -->|Không| X["Giữ nguyên quyền bán"]
 D -->|Có| E{"Phiên bản và quyền còn hợp lệ?"}
 E -->|Không| Y["Đọc lại và lập kế hoạch mới"]
 E -->|Có| G["Giảm hạn mức nguồn nếu cần"]
 G --> H{"Đã xác minh bước giảm?"}
 H -->|Chưa| I["Dừng cấp thêm và đối soát"]
 H -->|Rồi| J["Tăng hạn mức đích nếu cần"]
 J --> K["Đọc lại và kiểm tra cuối"]
```
Luồng UC08 khi người dùng lập kế hoạch. Xem trước và thực thi là hai thao tác khác nhau. Kế hoạch AI tự áp dụng xem Hình 4.9. Nguồn apps/api/internal/transport/router.go L493–497, apps/api/internal/modules/syncing/allocation_plan.go và allocation_orchestrator.go L512–580.

## Hình 4.8 · Đối chiếu danh mục và duyệt liên kết

```mermaid
flowchart TB
 A["Chọn shop và nguồn được phép đọc"] --> B["Tạo phiên và quét danh mục"]
 B --> C["Đối chiếu SKU, màu, kích cỡ và mã nguồn"]
 C --> D{"Đủ căn cứ xác nhận liên kết?"}
 D -->|Chưa| E["Để riêng và kiểm tra lại"]
 D -->|Có| F["Admin ghi quyết định và xem trước"]
 F --> G{"Dữ liệu còn đúng phiên và phạm vi?"}
 G -->|Không| B
 G -->|Có| H["Duyệt và xem trước danh mục"]
 H --> I["Ghi danh mục đã xác nhận"]
 I -.-> J["Kiểm tra đơn liên quan và lịch sử"]
 J -.-> K["Xem trước chuyển giao, xác nhận riêng"]
```
Luồng UC09 tập trung vào quyết định của người dùng. Các bước sau ghi danh mục tùy phạm vi và điều kiện. Nguồn apps/api/internal/modules/onboarding/ gồm review_decisions.go, review_approval.go, catalog_service.go, related_orders.go và handoff_service.go.

## Hình 4.9 · Từ dự báo 24 giờ đến quyết định phân bổ tồn theo SKU

```mermaid
flowchart TB
 A["Lịch sử bán 7–28 ngày của SKU"] --> B["Dự báo nhu cầu • 22 đặc trưng, LightGBM và NB2 dự báo 24 giờ"]
 A -.->|Mô hình không khả dụng| M["Mean7 dự phòng, ghi lý do"]
 B --> C["Chọn chế độ tồn • Go xét tồn, tỷ trọng bán và độ trễ đồng bộ"]
 M --> C
 C -.->|Thiếu dữ liệu| X["Giữ nguyên chế độ tồn"]
 C --> D{"k × số nhận vượt − số hụt giao"}
 D -->|Dương| E["Chia riêng, tính hạn mức theo dự báo"]
 D -->|Không dương| F["Tồn chung"]
 E --> G{"Admin duyệt hoặc được phép tự áp dụng?"}
 F --> G
 G -->|Không| X
 G -->|Có| H["Kiểm tra lại số dư, phiên bản và quyền ghi"]
 H --> I["Xác minh các bước giảm trước khi tăng"]
 I --> K["Đọc lại tồn trên từng kênh và đối chiếu"]
```
Hình trong báo cáo gộp thành bốn bước Dự báo, So sánh, Xét duyệt và Đồng bộ. Mã dùng ngưỡng ±0,001 thay cho 0 để SKU không đổi chế độ qua lại: đang tồn chung thì cần trên 0,001 mới chia riêng, đang chia riêng thì từ −0,001 trở xuống mới về tồn chung. Từ 27/12/2026, hệ thống mặc định tự áp dụng khi nhập hàng nếu đủ điều kiện, gợi ý buổi sáng vẫn cần duyệt. Xem docs/ai/stock-mode/README.md. Nguồn apps/ai/forecast/sku24h/serve24.py và stock_mode.go, stock_mode_service.go, stock_mode_restock.go trong apps/api/internal/modules/ai/.

## Hình 4.10 · Phân chia 12 đợt cuốn chiếu trên dữ liệu H&M

```mermaid
flowchart TB
 W["62 ngày khởi động"] --> V["Đợt 1–8 • 448 ngày chọn k riêng<br/>18.802.846 yêu cầu đủ lịch sử"]
 V --> T["Đợt 9–12 • 224 ngày đánh giá<br/>k riêng 8.976.149 yêu cầu • k chung 3.123.316 yêu cầu"]
 T -.->|Chi tiết đợt 12, năm 2020| L1
 subgraph D12["Đợt 12"]
 L1["Học đến 30/06"] --> L2["Chỉnh 01/07–28/07"] --> L3["Thử 29/07–22/09"]
 end
```
Mỗi đợt thử dài 56 ngày, có 28 ngày hiệu chỉnh ngay trước. Nguồn docs/ai/forecast/hm_full/model22_significance/models.json, docs/ai/forecast/hm_full/model22_k_search/comparison.csv và docs/ai/stock-mode/rolling224/README.md.
