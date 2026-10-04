# Phát triển tiếp từ mốc schema/read 24/09

## Luồng hiện tại

`cmd/server/main.go` → config → pgx pool → chi router → inventory.Handler → inventory.Repository → sqlc query → PostgreSQL. API nhận và kiểm SKU, query có timeout, trả snapshot hoặc lỗi không lộ dữ liệu kết nối. Migration/seed nằm ở `cmd/dbtool`, không chạy bên trong startup API.

Mở theo thứ tự: `docs/specs/inventory-lifecycle.md`, `inventory-schema.md`, `internal/modules/inventory`, SQL migration/query, generated code để đối chiếu. Không sửa tay `dbgen`.

Giao diện React hiện vẫn kiểm tra kết nối. Luồng frontend `main.tsx` → `App.tsx` → `core/api.ts`. Khi Huy dựng màn kho, thêm `features/inventory/`; dữ liệu tồn lấy từ server, không tự coi cache của trình duyệt là tồn chuẩn. Không thay toàn bộ giao diện để giả rằng các module đã hoàn thành.

## Nối sang công việc reserve/confirm ngày 25/09

Thêm schema order/reservation và service nghiệp vụ theo đặc tả; handler chỉ parse/validate. Service giữ ranh giới transaction. Repository nhận transaction khi nhiều truy vấn phải commit cùng nhau. Giữ các package đơn giản, không tạo interface trống không dùng.

Reserve kiểm ATS; confirm kiểm lượng đã giữ của reservation, không kiểm ATS như một đơn mới. Một transaction cập nhật balance + reservation + version. Khi thêm ledger/outbox phải đưa vào cùng transaction tương ứng. Không gọi sàn/AI khi giữ khóa DB. Phải có test rollback/lặp confirm và sau đó tranh chấp bằng nhiều kết nối thật; `go test -race` không thay test database.

Hợp đồng đề xuất ở docs/contracts chưa được runtime expose. Khi triển khai một route, chuyển hợp đồng đã xác minh vào runtime OpenAPI, cập nhật client/test, rồi điều chỉnh script kiểm tra deployed/proposed cho đúng phạm vi mới. Không sửa script chỉ để che một route chưa có handler.

## Quy ước thay đổi database

Migration mới theo số tăng dần; dùng goose v3.27.3. Query nguồn có tên sqlc; sinh bằng sqlc v1.31.1, commit đầu ra và CI kiểm không diff. Seed demo chỉ tạo thiếu, không reset. Muốn reset test dùng schema disposable, không sửa seed thành TRUNCATE.

**Migration đã commit thì đóng băng.** Sửa một file `.sql` đã từng chạy trên database nào đó là thao tác vô hiệu với database đó: goose ghi version vào `goose_db_version` và không bao giờ chạy lại, nên database cũ giữ nguyên constraint cũ trong khi mọi schema tạo mới nhận bản sửa. Hai bên lệch nhau mà không có gì báo.

Đã xảy ra đúng một lần: `00006` được sửa tại `7afcfd6` để thêm `order_cancel` vào CHECK của `inventory_commands.operation`, sau khi nó đã chạy ở `83bfb9b`. Mọi test integration vẫn xanh — `testdb.New` migrate từ version 0 nên luôn thấy bản sửa — trong khi server thật trả 503 cho mọi chuyển trạng thái đơn, vì database dev giữ constraint cũ. Sửa đúng là thêm `00007`; test chặn lại nằm ở `internal/migration_contract_test.go`.

Bài học rút ra, áp dụng cho mọi thay đổi schema sau này:

- Muốn đổi schema thì **thêm migration mới**, không sửa file cũ.
- Một `operation` mới trong `inventory_commands` phải có migration cho phép nó. Tên operation là string literal ở `adjust.go`, `orders/service.go`, `service.go`; không có gì ràng buộc chúng với CHECK constraint ngoài test ở trên.
- Test tạo schema mới **không** bắt được loại lỗi này. Muốn bắt thì phải nâng cấp từng version một trên một database đã có, hoặc so file migration với schema sống.

Các trường version/updated_at phải được writer tương lai tăng/cập nhật nguyên tử. Hiện endpoint chỉ đọc; DB admin tự sửa ngoài service không được coi là luồng nghiệp vụ đã hỗ trợ.

## Môi trường và an toàn

Windows: dùng PowerShell/Node scripts; không bắt buộc Make. Root `.env` chứa cấu hình Compose; apps/seller `.env.local` chỉ chứa cấu hình build công khai. Password không đưa vào command line, log hoặc bundle.

Cài Go theo go.mod và Node theo .nvmrc. Khi dùng script verify cần goose; DB integration chạy APP_ENV=test và tạo schema riêng. Không chạy test với tài khoản production. Postgres/Go/Seller cùng version nguồn khi debug; tránh trộn container cũ với dev API mới.

Local chỉ loopback; public phải bổ sung auth/role, HTTPS, giới hạn request và quy tắc session trước. Khi thêm SSE cần sửa WriteTimeout, proxy buffering/reconnect cho phù hợp; cấu hình REST hiện tại không được coi đã phục vụ streaming đúng.

## Hợp tác

Pull trước khi làm; không force-push lịch sử chung. PR #1 của Huy là tài liệu riêng đang mở; không tự merge hoặc đánh dấu công việc Huy xong. Commit theo feat/fix/test/docs/chore với phạm vi rõ. Main chỉ được cập nhật sau khi các kiểm tra cần thiết đạt.

Bằng chứng CI phải gắn đúng SHA. Không đánh tráo dữ liệu seed/simulator thành dữ liệu sàn, bản proposed thành route deployed hoặc mobile viewport thành app native. Xem Issue #2 cho quyền sandbox còn thiếu.
