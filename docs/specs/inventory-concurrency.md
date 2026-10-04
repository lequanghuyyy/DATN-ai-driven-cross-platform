# Kiểm thử tranh chấp tồn kho — Hoàng 26/09/2026

## Mục tiêu và nguồn

Plan ngày 26/09 yêu cầu hai request cùng giữ SKU chỉ còn một sản phẩm, bằng hai kết nối PostgreSQL; chỉ một request thành công, `reserved=1`, `available_to_sell=0`; lặp lại và chèn lỗi kiểm rollback.

Nguồn nghiệp vụ: báo cáo 19/09/2026, mục 8, bước 5, trang 6–7. Đây là kiểm tính nguyên tử của Inventory Core, không phải đo oversell giữa các marketplace.

Mã thực thi: `apps/api/internal/transport/concurrency_integration_test.go`. Test gọi HTTP thật qua `httptest.Server`, router/handler/service/repository của ứng dụng và PostgreSQL thật. Không dùng mock repository, SQLite, mutex test thay cho khóa database hoặc chỉ tính công thức trong bộ nhớ.

## 1. Chứng minh có hai request đồng thời thật

Mỗi contender có server HTTP và pool riêng, mỗi pool đúng một kết nối. Test đọc `pg_backend_pid()` và bắt buộc hai PID khác nhau. Có thêm kết nối điều khiển và quan sát, không phải toàn bộ bài test chỉ dùng hai kết nối.

Một transaction điều khiển giữ khóa dòng balance, sau đó gửi hai request có **order_id và Idempotency-Key khác nhau**. Test chỉ mở khóa khi `pg_stat_activity`, `wait_event_type=Lock` và `pg_blocking_pids` cho thấy cả hai session thực sự đang chờ khóa cùng lúc. Chỉ gọi hai goroutine, hoặc ngủ một khoảng thời gian, không được coi là đủ bằng chứng đồng thời.

Sau khi mở khóa, yêu cầu kiểm chứng:

- Một HTTP 200 với reservation ACTIVE và một HTTP 409 `INSUFFICIENT_STOCK`.
- `on_hand` không bị giảm; `reserved=1`, ATS=0; version chỉ tăng một lần.
- Đúng một reservation và một command hoàn tất; không có command pending bị lưu sót.
- `reserved` bằng tổng quantity ACTIVE, không chỉ kiểm từng dòng riêng lẻ.
- Request thứ ba tiếp tục bị từ chối; mỗi response có request ID riêng và no-store.

Có hai cấu hình: H=1/R=0/B=0 và H=2/R=0/B=1. Cả hai chỉ có một đơn vị được bán, nên đồng thời kiểm việc tôn trọng safety buffer.

## 2. Rollback khi request khác đang chờ

Request A được dừng có kiểm soát sau khi tăng reserved hoặc tại deferred COMMIT bằng trigger **chỉ tồn tại trong schema test**. Request B bắt đầu sau đó. Test xác minh B thực sự bị PID của A chặn, không chỉ chờ một khóa bất kỳ.

Kết nối quan sát kiểm trạng thái đã commit vẫn là H=1/R=0: không thấy số dư, reservation hoặc command dở dang. Mở cổng cho trigger gây lỗi A, rồi kiểm A trả 503, B giữ thành công và không còn key của A. Retry cùng key của A không bị treo hoặc phát sinh hiệu ứng đã rollback. Confirm reservation thắng đưa H/R/ATS về 0, không dùng hàng hai lần.

Hai điểm chèn lỗi: trước INSERT reservation (sau UPDATE balance), và constraint trigger trì hoãn tới COMMIT (sau khi service đã ghi response). Không thêm công tắc lỗi vào API hay code production.

## 3. Chạy lại an toàn

Cần Go theo go.mod, goose theo phiên bản trong CI, PostgreSQL test, `APP_ENV=test` và các biến DB_HOST/DB_PORT/DB_NAME/DB_USER/DB_PASSWORD phù hợp. User database cần tạo schema và xem trạng thái chính các session của mình. Không dùng dữ liệu cửa hàng thật.

Từ `apps/api`:

```powershell
go test -mod=readonly -race -tags=integration -run '^TestSep26' -count=5 -timeout=3m -v ./internal/transport
```

Toàn bộ hồi quy, gồm các ngày trước:

```powershell
go vet ./...
go test -mod=readonly -race -tags=integration -count=1 -timeout=5m -v ./...
```

Race detector cần C toolchain phù hợp; CI Linux đã cấu hình. Test tạo schema `datt_test_<random>` riêng và dọn đúng schema đó. Helper reset từ chối schema không có tiền tố này. Không DROP/TRUNCATE public, không reset volume Docker của người dùng. Nếu database/goose thiếu, integration test thất bại, không bỏ qua rồi báo đạt.

Mỗi lượt suite có 50 cuộc tranh chấp cuối tồn (25 cho mỗi buffer), hai cuộc tranh chấp có lỗi/rollback. CI chạy một lần cùng full regression và lặp thêm năm lần. Chỉ công nhận số lượng thực tế trong `concurrency-summary.json`, không dùng số cấu hình làm kết quả khi test chưa chạy.

## 4. Minh chứng và giới hạn

Artifact `inventory-concurrency-evidence` chứa `go-tests.txt`, `concurrency-repeat.txt`, `concurrency-summary.json`, log Compose/smoke, frontend và Playwright. Summary được tạo bằng đọc log thật, kiểm PID khác nhau và kết quả từng dòng; thiếu dòng hoặc lỗi thì bước summary thất bại. Có SHA tương ứng trong summary và source ZIP.

Timeout handler trong harness là 10 giây để đủ thời gian quan sát cổng khóa trên máy CI; không thay timeout production. Test dùng cùng đường xử lý nghiệp vụ, nhưng đây không phải benchmark latency hoặc thử tải không giới hạn. Các test timeout production/service đã có vẫn chạy trong full suite.

Playwright success đọc health/system thật và kiểm request ID/version; chỉ test lỗi mạng mới chặn request có chủ đích. Các màn Seller skeleton của Huy vẫn có dữ liệu mẫu và nhãn mock, không coi là nghiệp vụ đã kết nối. Android/iOS native vẫn cần minh chứng riêng; job `mobile:verify` trả exit 0 có thể chứa trạng thái BLOCKED.

Phạm vi còn lại: release/cancel, sweeper expiry, nhiều SKU, order/ledger, auth, adapter và AI theo Plan; không tự đánh dấu chúng hoàn thành.

> **Cập nhật 04/10/2026.** Release/cancel/expire, sweeper expiry, đơn nhiều SKU và ledger đọc được (`GET /api/v1/reservations`) đã triển khai — xem README. Phần còn lại: auth/RBAC, marketplace adapter, outbox/SSE, AI, và việc nối POS với `POST /api/v1/orders`. Bất biến khoá trong tài liệu này vẫn là ràng buộc: `SELECT … FOR UPDATE` trên `inventory_balances` trước mọi khoá khác, thứ tự do Go quyết định tăng dần theo `variant_id`.

## Tài liệu kỹ thuật đối chiếu

- https://www.postgresql.org/docs/17/explicit-locking.html
- https://www.postgresql.org/docs/17/functions-info.html
- https://go.dev/doc/articles/race_detector
- https://playwright.dev/docs/test-webserver
