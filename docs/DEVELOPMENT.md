# Hướng dẫn phát triển

## Đọc code theo luồng

`cmd/server/main.go` đọc cấu hình → mở pgx pool → tạo router → phục vụ HTTP → nhận tín hiệu tắt → dừng request và đóng pool. Router dùng handler health; handler không tự tạo kết nối DB. Thông tin nhạy cảm không được ghi vào log, panic value hoặc JSON lỗi.

Frontend: `src/main.tsx` → `app/App.tsx` → `core/api.ts` → Go API. API client xác minh JSON, kiểm HTTP status và hỗ trợ hủy request. Không có số lượng tồn kho giả. `planned` chỉ là danh sách nhãn chức năng tương lai.

## Cách thêm module từ ngày 23–24/09

Tạo `apps/api/internal/modules/inventory/` khi bắt đầu nghiệp vụ. Bắt đầu với `handler.go`, `service.go`, `repository.go` và test cạnh file. Chỉ tách package nhỏ hơn khi module thực sự lớn. Handler parse/validate request; service quản lý quy tắc và transaction; repository thực hiện truy vấn có tham số. Mỗi thay đổi hợp đồng phải cập nhật OpenAPI và API client/test.

Tạo `apps/seller/src/features/inventory/` khi có màn tồn kho. Component hiển thị số do server trả về, không dùng state của trình duyệt như nguồn tồn kho. Giao diện nhập sai được báo dễ hiểu nhưng server vẫn validate lại.

Mọi bảng nghiệp vụ đi qua SQL migration đã commit. Dùng goose/sqlc ở mốc schema; xem `apps/api/db/README.md`. Không dùng ORM auto-migrate khi khởi động API. Không tự tạo sẵn hàng chục module trống, không chạy migration phá dữ liệu lúc app mở.

## Windows

README ưu tiên PowerShell; không cần Make. `scripts/setup.mjs` và `dev-api.mjs` chạy trên Node để tránh cách đọc `.env` khác nhau giữa shell. Go dùng module độc lập ở `apps/api`, npm ở `apps/seller`.

Nếu đổi cổng DB/API trong `.env`, script dev API đọc cổng tương ứng. Vite proxy mặc định 8080; đổi proxy khi backend dùng cổng khác. Có thể thay proxy bằng `VITE_API_URL` và cập nhật CORS_ORIGINS. Không dùng wildcard origin cùng credential.

## Quy ước Git

Commit ngắn, một thay đổi có ý nghĩa: `feat`, `fix`, `test`, `docs`, `chore`. Không force-push lịch sử chung. Pull trước khi tiếp tục việc; thay đổi đồng thời cần rebase/merge có kiểm tra. Nhánh `main` không tự động deploy production.

`.env`, node_modules, dist, coverage, key/signing files không commit. `.env.example` chỉ có mẫu. Dependency khóa bằng `go.mod/go.sum/package-lock.json`; CI dùng `npm ci` sau bootstrap. Việc nâng phiên bản phải đi cùng test, không tùy ý dùng `@latest` lúc phát hành.

## An toàn và phạm vi

Đây là bản dev chỉ bind loopback, chưa có login/role, không public ra Internet cho cửa hàng thật. Production cần HTTPS và xác thực theo kế hoạch; cấu hình DB production yêu cầu verify-full. API auth/CSRF, lifecycle mobile và lựa chọn cách lưu phiên sẽ được đặc tả trước khi triển khai 01/10.

Khi thêm SSE cần rà lại write timeout, proxy buffering và reconnect. Không áp dụng cấu hình REST hiện tại rồi coi SSE đã ổn. Outbox, worker và chính sách AI chưa tồn tại trong bản này.

## Kiểm chứng không được đánh tráo

`/health/live` chỉ nói tiến trình đang phản hồi. `/health/ready` kiểm DB; database down trả 503 và không lộ lỗi kết nối. Cả hai không kiểm bất biến tồn kho. CI test/race kiểm mã Go; test tranh chấp PostgreSQL phải viết riêng khi có reservation. Playwright viewport không thay Android/iOS build/run.
