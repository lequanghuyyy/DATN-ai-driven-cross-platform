# Nghiệm thu công việc 26/09/2026 — Hoàng

## Kết luận và phạm vi

**Đạt công việc Hoàng ngày 26/09: kiểm tranh chấp hai request vào đơn vị tồn khả dụng cuối cùng, lặp lại và kiểm rollback.** Các lỗi CI/browser integration đã phát hiện trên main cũ đã được sửa. Đây không phải nghiệm thu toàn bộ sản phẩm hoặc các công việc từ 27/09 trở đi.

Khi chốt bàn giao, main đã chứa bản sửa `ba42230ba8c190c761407430f1ab305a1285a5d4`. Không áp dụng đè gói patch chưa xác minh lên các thay đổi mới của nhóm. Tài liệu này bổ sung kết quả thực đo vào [biên bản rà soát](2026-09-26-hoang.md); không sửa business service hoặc ghi thêm tính năng chưa thực hiện.

## 1. Bằng chứng được kiểm tra

- Commit triển khai: https://github.com/lequanghuyyy/DATT-ai-driven-cross-platform/commit/ba42230ba8c190c761407430f1ab305a1285a5d4
- CI trên **main**, trạng thái hoàn tất **success**: https://github.com/lequanghuyyy/DATT-ai-driven-cross-platform/actions/runs/36211583426
- Job `verify`: `108319083804`.
- Artifact `inventory-concurrency-evidence`, ID `10895558765`; SHA-256 của ZIP đã tải và kiểm lại: `6608fc8aee7636cfb119f1ee1b4a2b76dff160ed1b2436645213fc9d6960ad6a`.
- `SOURCE_COMMIT.txt` trong source ZIP và `concurrency-summary.json` cùng trỏ tới commit trên.

Đã đọc mã test và kiểm độc lập raw log, không chỉ đọc nhãn workflow xanh. Các số dưới đây thuộc đúng lượt CI trên. Không tuyên bố đã chạy Go/PostgreSQL trong môi trường soạn tài liệu local.

## 2. Kết quả thực đo

| Kiểm tra | Kết quả đã xác minh |
|---|---|
| Full Go suite | 50 test cấp ngoài; 176 dòng PASS tính cả subtest; không có FAIL hoặc DATA RACE |
| Hai request tranh tồn | 50 cuộc trong full suite và 250 cuộc ở năm lần chạy lặp, tổng **300 cuộc** |
| Rollback khi request khác đang chờ | 2 cuộc trong full suite và 10 cuộc chạy lặp, tổng **12 cuộc** |
| Frontend Vitest | **24/24 đạt** |
| Browser E2E | **10 đạt, 2 bỏ qua theo nền tảng có chủ đích**; test desktop không chạy trong mobile và ngược lại |
| Build và tích hợp | Go vet/build/race, TypeScript/build, sqlc regeneration không diff, OpenAPI, Compose migration/seed và API/web proxy smoke đều đạt |
| Dependency | npm audit có 0 cảnh báo tại lượt kiểm tra; không phải cam kết an toàn vĩnh viễn |

Mỗi cuộc tranh tồn có hai HTTP server chạy router/service thật, hai pool riêng với PostgreSQL PID khác nhau, order ID và idempotency key khác nhau. Chỉ nhả khóa điều khiển khi quan sát cả hai session đang chờ khóa database. Mỗi cuộc kết thúc đúng một HTTP 200 và một 409 `INSUFFICIENT_STOCK`; `reserved=1`, `available_to_sell=0`, version tăng một lần, đúng một reservation/command hoàn tất và tổng lượng ACTIVE khớp reserved. Có cả buffer=0 và buffer=1.

**300 cuộc thử không có nghĩa 300 request đồng thời, cũng không phải benchmark năng lực tải hoặc oversell của marketplace.**

Hai kiểu chèn lỗi là sau tăng reserved/trước INSERT reservation và deferred tại COMMIT. Test kiểm B thực sự bị A chặn; A lỗi và rollback, B thành công; không lưu lại command dở dang; confirm bên thắng chỉ bán một lần. Trigger lỗi chỉ tồn tại trong schema test riêng, không có công tắc gây lỗi trên API production.

Log để đối chiếu: `go-tests.txt`, `concurrency-repeat.txt`, `concurrency-summary.json`, `frontend-tests.txt`, `e2e-tests.txt`, `reservations-smoke.txt`, `reservations-proxy-smoke.txt` trong artifact. Phương pháp và lệnh chạy lại: [inventory-concurrency.md](../specs/inventory-concurrency.md).

## 3. Lỗi hồi quy đã giải quyết

1. Playwright không còn khởi động Vite chồng cổng web Compose: CI dùng `E2E_BASE_URL` để kiểm bản web production đang chạy.
2. Test success của Dashboard không còn mock health/system rồi gọi đó là kết nối thật. Test kiểm API/DB/version/request ID thực; lỗi mạng được chủ động tạo ở test riêng sau một lần kết nối thành công.
3. Assertion trạng thái kết nối khớp vòng đời UI; mobile navigation dùng đúng menu Thêm và tên truy cập, không xóa màn của Huy để làm test xanh.

## 4. Rà lại các ngày trước

| Ngày của Hoàng | Kết luận sau kiểm lại |
|---|---|
| 21/09 | Đạt phạm vi nền Go/chi/health/Compose, hướng dẫn và kiểm kê; hồi quy hiện tại đạt |
| 22/09 | **Chưa hoàn tất** đăng ký/cấp quyền sandbox và xác nhận phạm vi với GVHD; giữ Bị chặn, Issue #2 còn mở và chưa có bằng chứng mới |
| 23/09 | Đạt phần đặc tả vòng đời, ví dụ trước/sau và hợp đồng API; phần đề xuất không được coi là runtime |
| 24/09 | Đạt schema/migration/seed/GET tồn và ràng buộc trên PostgreSQL thật; hồi quy hiện tại đạt |
| 25/09 | Đạt reserve/confirm một SKU, replay, ATS=0, timeout, lazy expiry và rollback; không đồng nghĩa toàn bộ vòng đời tồn kho đã hoàn tất |
| 26/09 | Đạt tranh chấp và rollback theo log của đúng commit trên main |

Issue chưa hoàn tất: https://github.com/lequanghuyyy/DATT-ai-driven-cross-platform/issues/2 . Không gửi draft tới địa chỉ đoán, không tự xác nhận thầy đã đồng ý và không đưa credential vào repo.

## 5. Giới hạn bắt buộc giữ rõ

`mobile/mobile-verification.json` của lượt CI này ghi **Android BLOCKED** vì không có adb và **iOS BLOCKED** vì runner không phải macOS/Xcode. Bước kiểm điều kiện kết thúc thành công không chứng minh native build/run. Không sửa trạng thái của Huy khi chưa có bằng chứng thiết bị riêng.

Dashboard kiểm hệ thống thật; các màn Seller skeleton còn dùng dữ liệu mẫu có nhãn. Đó chưa phải API sản phẩm/đơn/kênh/AI hoàn chỉnh. Các phần release/cancel, worker quét hết hạn, nhiều SKU, ledger/order/auth/POS, adapter marketplace và AI tiếp tục theo Plan. Không đánh dấu các ngày tương lai là xong. Không dùng dữ liệu cửa hàng thật trong bản development chưa có auth/HTTPS production.

## 6. Hướng dẫn nhận bản bàn giao

Dùng main hiện hành và README để chạy. Không cần áp dụng gói `Patch_Chua_xac_minh` cũ: nội dung đó đã được thay bằng bản kiểm thử trên main và kết quả có thể kiểm chứng. Trong Plan, giữ trạng thái 26/09 Đã xong và ghi liên kết CI **main** cùng commit; giữ nguyên lịch sử ngày trước, blocker 22/09 và trạng thái của Huy.
