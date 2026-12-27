# Release, cancel và expire — Hoàng — 28/09/2026

## Phạm vi

Mốc này hoàn thiện vòng đời **reservation một SKU** sau reserve/confirm:

- `POST /api/v1/inventory/release`
- `POST /api/v1/inventory/cancel`
- `POST /api/v1/inventory/expire`

Cả ba yêu cầu đăng nhập với vai trò Admin hoặc Staff và mã CSRF, giống reserve/sell. Khi viết tài liệu này (28/09/2026), các route chỉ mở ở môi trường phát triển vì chưa có đăng nhập và phân quyền.

## Quy tắc transaction

Mọi writer của một reservation dùng cùng thứ tự:

1. tìm `variant_id` bất biến;
2. khóa `inventory_balances` bằng `FOR UPDATE`;
3. kiểm tổng ACTIVE = `reserved`;
4. khóa reservation bằng `FOR UPDATE`;
5. đọc `clock_timestamp()` **sau khi đã lấy lock**;
6. quyết định trạng thái;
7. giảm `reserved`, cập nhật trạng thái và version trong cùng transaction;
8. kiểm lại bất biến trước COMMIT.

Không gọi marketplace/AI/mạng ngoài trong transaction.

## Semantics

| Thao tác | ACTIVE trước deadline | ACTIVE tại/sau deadline | Gọi lại cùng terminal | Terminal khác |
|---|---|---|---|---|
| release | RELEASED + hoàn reserved | EXPIRED + hoàn reserved, HTTP 410 | no-op 200 | 409 |
| cancel | CANCELLED + hoàn reserved | EXPIRED + hoàn reserved, HTTP 410 | no-op 200 | 409 |
| expire | 409, chưa đến hạn | EXPIRED + hoàn reserved | no-op 200 | 409 |
| confirm | CONFIRMED + trừ on_hand/reserved | EXPIRED + hoàn reserved, HTTP 410 | CONFIRMED no-op 200 | 409/410 |

Một terminal transition chỉ tăng version đúng một lần. Retry cùng key trả response đã commit; dùng key khác nhưng cùng terminal vẫn không hoàn/trừ lần hai. Idempotency nhiều SKU và scope người dùng/shop được mở rộng ở mốc 29/09.

## Tranh chấp confirm ↔ expire

Test integration giữ khóa balance bằng một transaction thứ ba, cho **confirm và expire cùng bị quan sát đang chờ PostgreSQL lock**, sau đó nhả khóa. Với reservation đã tới hạn:

- confirm phải kết thúc bằng EXPIRED/410;
- expire trả EXPIRED thành công;
- `reserved` chỉ giảm một lần;
- `on_hand` không giảm;
- version chỉ tăng một lần cho terminal transition.

Do cả hai đường đi khóa cùng thứ tự, không có nhánh “confirm xong rồi expire hoàn tồn lần nữa”.

## Expiry worker

Endpoint `expire` là primitive transaction cho worker tương lai và để kiểm thử. **Mốc 28/09 chưa có background sweeper.** Hold ACTIVE đã quá hạn chỉ được giải phóng khi confirm/release/cancel/expire chạm vào nó cho tới khi worker được triển khai theo Plan.

> **Cập nhật 04/10/2026 — worker đã có, đoạn trên là trạng thái tại mốc 28/09.** `apps/api/internal/modules/reservations/sweeper.go` chạy nền trong `cmd/server`, quét theo lô (`DueExpiredReservations`, `ORDER BY expires_at, id`) và giải phóng `reserved` qua `ReleaseExpiredQuantity` — cùng cây lệnh mà lazy expiry dùng, có chủ đích, để hai đường không trôi lệch nhau. Hai quyết định còn lại:
>
> - Không dùng `SKIP LOCKED`. Hai lần quét chạy đồng thời phải không chia nhỏ cùng một lô rồi mỗi lần chỉ hoàn một phần; lấy lô trong một câu lệnh và để khoá balance tuần tự hóa việc dịch chuyển kho làm cho lần quét đồng thời trở nên idempotent thay vì hoàn trùng.
> - Lỗi sweeper làm `/health/ready` báo không sẵn sàng, vì một sweeper đang chạy mà không giải phóng gì vẫn hỏng âm thầm theo đúng kiểu lỗi repo này sinh ra để tránh.
>
> Sổ giữ chỗ đọc được bằng `GET /api/v1/reservations` (`internal/modules/reservations/reader.go`), nên sweeper không còn là thứ chỉ nhìn thấy qua log và con số `reserved` tổng hợp nữa.

## Bằng chứng

- Integration tests: `apps/api/internal/modules/reservations/lifecycle_integration_test.go`.
- HTTP route/OpenAPI tests chạy trong pipeline chung.
- Compose smoke kiểm release/cancel rồi reserve/confirm trên database demo.
- Audit bàn giao: `docs/audits/2026-09-28-hoang.md`.

Chỉ đánh dấu mốc này xong sau khi CI của đúng commit merge vào `main` thành công.
