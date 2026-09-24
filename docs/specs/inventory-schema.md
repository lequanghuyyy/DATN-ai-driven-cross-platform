# Schema V1 và hợp đồng đọc tồn — Hoàng 24/09/2026

## 1. Phần đã triển khai và phần để sau

Ba bảng `products`, `product_variants`, `inventory_balances` đáp ứng mốc schema/seed/GET. Báo cáo 19/09 trang 5 còn nêu orders/order_items/reservations/channel_listings; các bảng đó sẽ bổ sung bằng migration riêng khi triển khai nghiệp vụ tương ứng, không tạo bảng rỗng rồi coi đầy đủ chức năng.

```mermaid
erDiagram
    products ||--o{ product_variants : contains
    product_variants ||--o| inventory_balances : has_balance
    products { uuid id PK }
    product_variants {
        uuid id PK
        uuid product_id FK
        varchar sku UK
        varchar color
        varchar size
    }
    inventory_balances {
        uuid variant_id PK,FK
        integer on_hand
        integer reserved
        integer safety_buffer
        bigint version
    }
```

Quan hệ trong DB bảo đảm nhiều nhất một balance/variant, **chưa tự bảo đảm mọi variant luôn có balance**. Service tạo variant sau này phải tạo balance cùng transaction; GET hiện tại phát hiện thiếu balance và trả 503 INCONSISTENT thay vì trả 0.

## 2. Ràng buộc

| Bảng/trường | Quy tắc |
|---|---|
| products.id | UUID PK, mặc định gen_random_uuid(); tên sản phẩm không rỗng |
| product_variants.id | UUID ổn định, không dùng sku làm khóa chính |
| product_id | FK không xóa/cập nhật ID dây chuyền |
| sku | Unique toàn hệ thống một shop V1, 1–64 ký tự A–Z/0–9/._-, bắt đầu bằng chữ hoặc số |
| color, size | Mã thuộc tính riêng, uppercase, lần lượt tối đa 64/32 ký tự |
| (product_id,color,size) | Unique tổ hợp biến thể |
| inventory_balances.variant_id | PK đồng thời FK, không xóa variant đang được balance tham chiếu |
| on_hand, reserved, safety_buffer | INTEGER NOT NULL, từ 0 đến 2.147.483.647 |
| ngân sách tồn | reserved::bigint + safety_buffer::bigint ≤ on_hand::bigint; cast tránh tràn khi cộng |
| version | BIGINT dương, bắt đầu 1; writer tương lai tăng cùng transaction |
| available_to_sell | Không lưu cột riêng; SELECT tính H-R-B |

Uppercase là **quy ước mã nội bộ chọn cho V1**, không phải thuộc tính do báo cáo bắt buộc. BLACK/WHITE là mã màu; UI có thể hiển thị tên tiếng Việt riêng. Không ép tên sản phẩm thành mã ASCII. SKU/thuộc tính chuẩn hóa phải qua validation; GET không tự trim/uppercase hoặc đoán thuộc tính từ mã.

Phiên bản này một shop/một kho. Khi hỗ trợ nhiều shop/kho phải thay scope unique/PK và query theo thiết kế migration được duyệt; không chỉ thêm tham số mà coi đã cô lập dữ liệu. Decimal money, order, reserved-by-order và soft delete lịch sử là các mốc sau, không có trong 00001.

## 3. Đổi SKU mà không đổi UUID

Quy tắc tương lai: chỉ người có quyền đổi SKU; kiểm format/unique; giữ UUID, product/color/size và balance liên kết qua UUID; ghi audit và updated_at. Không dùng tên/mã ngoài của sàn để đổi canonical SKU. Alias mã cũ chưa triển khai, vì vậy GET mã cũ sẽ 404. Mốc 24/09 chỉ **kiểm tính ổn định của liên kết bằng SQL trong database test**, chưa có HTTP đổi SKU.

Mã seed cố định đã đổi SKU sẽ làm seed báo xung đột và rollback toàn bộ, không âm thầm đổi ngược mã. Dữ liệu demo không được dùng để reset dữ liệu người dùng.

## 4. Seed đúng bốn SKU trong báo cáo

Nguồn: Bao_Cao_Tien_Do_19_09_2026.docx, trang 6, bước 1–2.

| SKU | color | size | on_hand | reserved | safety_buffer | ATS |
|---|---|---|---:|---:|---:|---:|
| SHOE-001-BLK-41 | BLACK | 41 | 5 | 0 | 0 | 5 |
| SHOE-001-BLK-42 | BLACK | 42 | 10 | 0 | 0 | 10 |
| SHOE-001-WHT-41 | WHITE | 41 | 7 | 0 | 0 | 7 |
| SHOE-001-WHT-42 | WHITE | 42 | 3 | 0 | 0 | 3 |

Product UUID `10000000-0000-4000-8000-000000000001`; variant UUID `20000000-0000-4000-8000-000000000001` đến `...0004`. UUID cố định chỉ dành dữ liệu demo tái lập. Seed chỉ dev/test, chạy toàn bộ trong transaction, `ON CONFLICT ... DO NOTHING` không thay số dư đã có, đồng thời kiểm xung đột ID. Không TRUNCATE hoặc reset ngầm khi khởi động.

## 5. API đọc thực sự chạy

`GET /api/v1/inventory/SHOE-001-BLK-42`:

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
  "version": 1
}
```

Luồng: chi → inventory.Handler → inventory.Repository → mã sinh sqlc → PostgreSQL. Query có tham số, một SELECT trả snapshot; không nối chuỗi đầu vào thành SQL. Handler dùng timeout, JSON/no-store và request ID. SKU format sai trả 400; mã hợp lệ không có trả 404; mất DB hoặc sai dữ liệu trả 503 không lộ SQL/secret.

`inventory_read_available` ở `/api/v1/system` chỉ mô tả capability của endpoint, không kiểm rằng migration/seed đã chạy. `inventory_ready=false` vẫn đúng vì reservation và toàn bộ Inventory Core chưa nghiệm thu. Health readiness chỉ kiểm database kết nối, không cam kết nghiệp vụ đúng.

## 6. Ma trận kiểm thử

Unit: mã SKU hợp lệ/sai, biên số lượng, tràn cộng, ví dụ reserve/confirm ATS, JSON lỗi/query timeout.
Integration PostgreSQL: migration sạch; 4 SKU đọc đúng; r/b khác 0; seed lặp không reset; seed lỗi rollback; unique/FK/CHECK/NOT NULL; đổi mã giữ UUID; mất balance báo lỗi; API đọc DB thật; DB đóng trả 503; goose up/down/up; DDL giữa migration lỗi được rollback và version vẫn đúng.

Mỗi test tạo schema ngẫu nhiên riêng dưới `APP_ENV=test`, cleanup chỉ schema đó, không xóa public schema. Không dùng SQLite thay PostgreSQL hoặc mock query để tuyên bố test tích hợp. Các bài test bằng số lượng trong bộ test này không chứng minh race condition reservation chưa triển khai.

## 7. Sinh query và quản lý schema

SQL nguồn ở `db/migrations` và `db/queries`; cấu hình ở `sqlc.yaml`. Dùng sqlc **v1.31.1** thật để sinh `internal/platform/dbgen`, commit cả file sinh. Sau bootstrap CI chạy lại generation và yêu cầu không có diff; không sửa tay code sinh.

Goose CLI **v3.27.3** quản lý migration SQL. API không auto-migrate; Compose dev có job `migrate` riêng chạy trước API. Seed là lệnh do người thực hiện chủ động gọi. Hướng dẫn vận hành/khôi phục tại [db/README](../../apps/api/db/README.md).

Tài liệu kỹ thuật: https://docs.sqlc.dev/en/stable/guides/using-go-and-pgx.html ; https://docs.sqlc.dev/en/stable/howto/ddl.html ; https://github.com/pressly/goose ; https://www.postgresql.org/docs/current/ddl-constraints.html .
