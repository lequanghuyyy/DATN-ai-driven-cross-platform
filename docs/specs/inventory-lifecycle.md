# Đặc tả vòng đời tồn kho — công việc Hoàng 23/09/2026

Ngày thực hiện/cập nhật: **28/09/2026**. Tài liệu khởi đầu là đặc tả tăng dần; đến 28/09, GET tồn, reserve/confirm và các chuyển trạng thái release/cancel/explicit-expire đã có code + integration test. Background expiry worker và reservation nhiều SKU vẫn thuộc các mốc sau.

## 1. Nguồn và các quyết định của nhóm

Nguồn: báo cáo 19/09, mục 4–8, đặc biệt trang 5–6: UUID nội bộ, mã SKU nghiệp vụ, bốn đại lượng tồn và giảm đồng thời on_hand/reserved khi xác nhận bán. Báo cáo 12/09, mục 4.2: giữ riêng cho phiên livestream khác với giữ hàng cho một đơn.

Các quy tắc thời hạn, mã lỗi, chống lặp, khóa và chuẩn hóa mã dưới đây là **quyết định triển khai của nhóm**, không trích thành yêu cầu nguyên văn của thầy. Stack tiếp tục theo [ADR 0001](../adr/0001-webview-go.md). Bản đề xuất của Huy tại PR #1 vẫn độc lập, không bị thay thế bằng tài liệu này.

## 2. Bốn đại lượng và bất biến

| Ký hiệu | Tên trong API/DB | Ý nghĩa |
|---|---|---|
| H | on_hand | Số lượng vật lý trong kho |
| R | reserved | Số lượng đang giữ cho đơn ACTIVE |
| B | safety_buffer | Số lượng chủ động không công bố để bán |
| A | available_to_sell | H - R - B; không lưu độc lập |

Bất biến V1: H ≥ 0, R ≥ 0, B ≥ 0, R + B ≤ H; A ≥ 0. SQL CHECK bảo vệ giới hạn theo từng dòng. Khi thêm reservation, service phải giữ thêm bất biến R bằng tổng lượng giữ ACTIVE tương ứng; CHECK của một dòng không tự kiểm được tổng liên bảng.

UUID nhận diện Variant ổn định. SKU được dùng để tra cứu, không phải khóa liên kết và không được phân tích chuỗi để suy màu/size. Phạm vi cơ sở hiện tại một shop, một kho; không tuyên bố đã hỗ trợ multi-tenant/multi-warehouse.

## 3. Trạng thái reservation

```mermaid
stateDiagram-v2
    [*] --> ACTIVE: reserve thành công
    ACTIVE --> CONFIRMED: confirm trước expires_at
    ACTIVE --> RELEASED: release chủ động
    ACTIVE --> CANCELLED: hủy đơn trước bán
    ACTIVE --> EXPIRED: hết hạn theo giờ database
    CONFIRMED --> [*]
    RELEASED --> [*]
    CANCELLED --> [*]
    EXPIRED --> [*]
```

Không chuyển trạng thái cuối trở lại ACTIVE. Không hủy reservation CONFIRMED để giả lập trả hàng; trả sau bán là nghiệp vụ riêng có chứng từ và kiểm tra số lượng ở giai đoạn POS.

| Thao tác | Điều kiện | Cập nhật nguyên tử | Kết quả |
|---|---|---|---|
| Reserve q | q nguyên dương, SKU hợp lệ, A ≥ q | R tăng q; tạo ACTIVE; version tăng | H giữ nguyên, A giảm q |
| Confirm | ACTIVE, chưa hết hạn, R ≥ q và H ≥ q | H giảm q, R giảm q, trạng thái CONFIRMED; version tăng | A không giảm lần thứ hai |
| Release | ACTIVE, chưa hết hạn | R giảm q, RELEASED, lý do; version tăng | H không đổi, A tăng q |
| Cancel | ACTIVE, đơn chưa bán | R giảm q, CANCELLED, lý do; version tăng | H không đổi, A tăng q |
| Expire | ACTIVE, giờ DB ≥ expires_at | R giảm q, EXPIRED; version tăng | Chạy lặp không hoàn tồn thêm |

**Confirm không yêu cầu A ≥ q.** Khi hàng đã được giữ thì quyền sử dụng nằm trong R của reservation đó; kiểm như một đơn mới sẽ chặn sai trường hợp hết tồn khả dụng.

## 4. Ví dụ trước/sau

| Bước | H | R | B | A |
|---|---:|---:|---:|---:|
| Ban đầu | 10 | 0 | 1 | 9 |
| Reserve 2 | 10 | 2 | 1 | 7 |
| Confirm chính 2 đã giữ | 8 | 0 | 1 | 7 |

Một nhánh khác: từ hàng thứ hai, release/cancel/expire thì trở lại H=10, R=0, B=1, A=9. Không thực hiện release sau confirm.

Trường hợp quan trọng: H=1, R=1, B=0, A=0; confirm reservation q=1 hợp lệ và kết thúc H=0, R=0, B=0, A=0. Bộ test `TestDocumentedLifecycleBalances` kiểm các phép tính này; **không thay thế kiểm thử transaction của API reserve chưa triển khai**.

## 5. Thời gian và xử lý đồng thời

Lưu thời gian timestamptz, API trả UTC RFC3339. TTL cơ sở đề xuất 900 giây, cho phép 60–1800 giây. Dùng thời gian database sau khi đã lấy khóa để quyết định hết hạn; không dùng đồng hồ từ điện thoại.

Tại thời điểm DB bằng expires_at, hết hạn thắng. Nếu request thấy ACTIVE nhưng đã đến hạn, thực hiện chuyển EXPIRED và giải phóng trong transaction rồi trả 410; không trả lỗi làm rollback luôn thao tác hết hạn vừa cần thực hiện. Worker hết hạn sau đó thấy EXPIRED thì không làm gì nữa.

Với một SKU: service mở transaction, khóa balance, khóa/đọc reservation liên quan, kiểm điều kiện rồi cập nhật balance + reservation + version cùng nhau. Các đường confirm/release/expire phải tuân cùng thứ tự khóa. Đơn nhiều SKU sau này khóa balance theo thứ tự UUID tăng dần; không khóa mỗi đường một thứ tự khác nhau. Reserve có thể dùng UPDATE có điều kiện và kiểm số dòng bị ảnh hưởng, nhưng vẫn phải ghi reservation cùng transaction.

Không gọi mạng sàn, gửi email, hoặc inference AI khi đang giữ khóa tồn. Context timeout/rollback không được để cập nhật dở dang. Lỗi deadlock/serialization chỉ retry có giới hạn khi cơ chế idempotency bảo đảm không phát sinh hiệu ứng lặp. Hai request tranh một sản phẩm phải kiểm bằng nhiều kết nối PostgreSQL ở mốc 26/09, không chỉ `go test -race`.

## 6. Yêu cầu lặp và trạng thái cuối

Khóa idempotency sẽ được lưu kèm fingerprint chuẩn hóa và response trong cùng transaction. Scope khóa là shop/người thao tác + operation; cùng khóa nhưng payload khác trả 409 IDEMPOTENCY_CONFLICT. Cùng khóa/cùng payload trả lại response đã commit, không giữ/trừ thêm.

Ngay cả khi khác khóa, confirm một reservation CONFIRMED trả lại cùng trạng thái mà không giảm tồn. Release một RELEASED hoặc cancel một CANCELLED cũng là no-op thành công. Thao tác khác với trạng thái cuối trả 409 STATE_CONFLICT; EXPIRED trả 410. Deadline và dữ liệu replay không tự kéo dài TTL. Việc lưu idempotency đầy đủ thuộc ngày 29/09; hợp đồng đang mô tả trạng thái mục tiêu, chưa phải chức năng đã phát hành.

## 7. Hợp đồng API và lỗi

[OpenAPI runtime](../../apps/api/internal/transport/openapi.json) hiện công bố GET tồn và POST `reserve`, `sell`, `release`, `cancel`, `expire`. File hợp đồng đề xuất cũ chỉ còn giá trị lịch sử; runtime OpenAPI và test của đúng commit là nguồn xác nhận endpoint đã triển khai.

| HTTP | Mã | Cách xử lý của client |
|---|---|---|
| 400 | INVALID_SKU / VALIDATION_ERROR | Sửa dữ liệu, không retry mù |
| 404 | SKU_NOT_FOUND / RESERVATION_NOT_FOUND | Kiểm ID, không tự tạo lại đối tượng |
| 409 | INSUFFICIENT_STOCK / STATE_CONFLICT / IDEMPOTENCY_CONFLICT | Đọc lại trạng thái và giải quyết nguyên nhân |
| 410 | RESERVATION_EXPIRED | Không tiếp tục confirm reservation cũ |
| 503 | INVENTORY_UNAVAILABLE | Báo tạm lỗi; request ghi chỉ retry cùng key khi hỗ trợ |
| 503 | INVENTORY_INCONSISTENT | Cần đối soát; không dựng số tồn bằng 0 để che lỗi |
| 500 | INTERNAL_ERROR | Lưu request_id, không hiển thị SQL/credential |

Payload lỗi thống nhất `{"error":{"code":"...","message":"...","request_id":"..."}}`. Mã ghi ở bảng nhưng không thuộc GET hiện tại chỉ có trong hợp đồng đề xuất. Cấu hình xác thực/phân quyền sẽ bổ sung trước khi public; bản dev chỉ bind loopback.

## 8. Reservation đơn khác session-aware lock

Reservation đơn có đơn/variant/quantity/TTL cụ thể. Session-aware soft lock là chính sách phân bổ hạn mức cho phiên, **không phải khóa hàng PostgreSQL kéo dài suốt livestream**.

Mốc này chưa có session lock. Khi triển khai phải chốt budget phiên rời với R và B: ví dụ L là lượng giữ cho phiên chưa chuyển thành reservation, A_public=H-R-B-L. Đơn của phiên chuyển L sang R nguyên tử, không trừ hai lần; hết phiên giải phóng L chứ không hoàn lại R của đơn. Công thức V1 hiện tại chưa có L và vẫn là A=H-R-B. Thay đổi đó phải có migration/ADR/kiểm thử và không được tự lồng vào safety_buffer rồi trừ thêm lần nữa.

## 9. Tiêu chí nghiệm thu theo mốc

23/09: tài liệu này, ví dụ trước/sau, bảng trạng thái/lỗi và OpenAPI tách deployed/proposed.
24/09: migration/seed/read hoạt động thật, ràng buộc DB và kiểm thử đọc/rollback.
25–26/09: service/API reserve/confirm và tranh chấp cuối tồn.
28/09: release/cancel/explicit-expire, replay terminal và tranh chấp confirm ↔ expire. 29/09: mở rộng idempotency/multiple-SKU theo Plan.

Không đánh dấu các mốc tương lai là đã hoàn thành chỉ vì đã viết đặc tả.
