# Database — ranh giới ngày 21/09

Ngày 1 chỉ có PostgreSQL/pool/readiness, chưa có schema nghiệp vụ hoặc seed hàng hóa.
Không tạo migration giả để gọi phần Inventory Core là đã hoàn thành.

Ngày 24/09: tạo SQL migration trong `db/migrations/` bằng goose, truy vấn trong `db/queries/`, cấu hình sqlc để sinh vào `internal/platform/dbgen/` (pgx/v5). Commit cả SQL và mã sinh; CI kiểm chạy lại không có diff. Không sửa tay mã sinh.

Công cụ dự kiến đã chốt: `github.com/pressly/goose/v3/cmd/goose@v3.27.3` và `github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1`. Chỉ cài khi làm schema, không ép API tải các driver DB không dùng trong ngày 1.

Bất biến phải đặc tả trước migration: UUID ổn định; SKU là mã nghiệp vụ; Product/Variant tách; on_hand/reserved/safety_buffer không âm; ATS tính từ ba số đó; confirm phần đã giữ không kiểm ATS như đơn mới. Chưa có kiểm chứng transaction hoặc chống oversell trong bản nền này.
