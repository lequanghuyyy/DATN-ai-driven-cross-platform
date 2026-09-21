# ADR 0001 — Một frontend WebView, backend Go chia module

Ngày: 21/09/2026. Trạng thái: **đã chọn theo yêu cầu của Hoàng trong cuộc trao đổi**; không phải xác nhận mới của giảng viên.

## Bối cảnh và quyết định

Báo cáo 19/09 trang 3 mô tả Flutter/FastAPI. Hoàng yêu cầu dùng web nhúng WebView và ưu tiên backend có hiệu năng tốt. Plan đã cập nhật trước khi code.

Chọn React/TypeScript/Vite cho giao diện, Capacitor đóng gói bundle cho Android/iOS; Go/chi cho API, PostgreSQL/pgx, sqlc cho query có kiểu và goose cho SQL migration khi triển khai schema. Repo chung; backend một ứng dụng chia module, không xây microservices từ đầu.

Mỗi module nghiệp vụ sẽ có HTTP handler, service và repository khi thực sự cần. Không tạo repository/interface chỉ để thêm tầng. Transaction đặt tại service/use case; repository nhận transaction khi nhiều thao tác cần nguyên tử. Frontend không tự tính lại hoặc sửa số dư tồn của backend.

## Ranh giới sau này, chưa triển khai hôm nay

Inventory Core bảo vệ bất biến tồn; adapter chỉ chuyển dữ liệu sàn sang hợp đồng nội bộ. Thay đổi tồn và outbox cùng transaction. Go worker xử lý mạng ngoài transaction; lease/dedup/version/retry/đối soát theo lịch tháng 10. Không mặc định SKIP LOCKED tạo ra exactly-once.

Python riêng phục vụ mô hình hoặc gọi API model ngoài; Go kiểm kết quả, phiên bản, quyền và áp dụng policy. Không giữ khóa tồn khi gọi AI hoặc marketplace. SSE cập nhật UI triển khai sau; timeout/middleware ở bản nền là cho REST và phải rà lại trước SSE.

## Đánh đổi

Go không được khẳng định là nhanh nhất tuyệt đối. Đo p50/p95, throughput/lỗi, truy vấn và độ trễ sàn riêng. Hai bạn cần học Go/TypeScript; CI và code gọn giúp giảm sai lệch môi trường. WebView vẫn phải test keyboard, safe area, Back, resume và đường build iOS trên macOS. Không coi mobile viewport là ứng dụng iOS đã nghiệm thu.

## Ghi nhận trong báo cáo

Giữ nguyên báo cáo cũ. Báo cáo tiếp theo cần giải thích thay đổi công nghệ, không viết rằng Flutter/FastAPI đã triển khai. Phạm vi Seller App và các tiêu chí nghiệp vụ vẫn giữ.

## Tài liệu kỹ thuật

- https://go.dev/doc/diagnostics
- https://github.com/go-chi/chi
- https://pkg.go.dev/github.com/jackc/pgx/v5/pgxpool
- https://capacitorjs.com/docs/basics/workflow
- https://capacitorjs.com/docs/getting-started/environment-setup
- https://vite.dev/guide/
- https://docs.sqlc.dev/en/stable/howto/transactions.html
- https://github.com/pressly/goose
