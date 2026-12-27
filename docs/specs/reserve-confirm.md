# Reserve / confirm một SKU — phiên bản 25/09/2026

Tài liệu implementation bổ sung cho `inventory-lifecycle.md` (đặc tả mục tiêu ngày 23/09). Các phần được triển khai trong bản này: reserve, confirm, replay hai thao tác và lazy expiry lúc confirm. Release/cancel và worker expiry chưa phát hành.

> **Cập nhật 04/10/2026 — đoạn trên là trạng thái tại mốc 25/09.** Release/cancel/expire đã triển khai (xem `release-cancel-expire.md`) và background expiry sweeper đã có (`internal/modules/reservations/sweeper.go`). Hold quá hạn không còn chờ một request chạm vào mới được giải phóng.
>
> **Cập nhật 27/12/2026.** Các route ghi đã yêu cầu đăng nhập, vai trò và CSRF. Mục 2, 4 và 5 đã sửa theo mã hiện tại.

## 1. Luồng transaction

```text
HTTP JSON + Idempotency-Key
  -> validate trước transaction
  -> BEGIN READ COMMITTED
  -> claim key theo operation (reserve/sell)
     -> đã có: so fingerprint, replay kết quả đã commit
     -> mới: khóa balance của variant; khóa reservation nếu confirm
             kiểm bất biến, cập nhật balance + reservation
             lưu response vào cùng transaction
  -> COMMIT
  -> HTTP response (expiry chỉ trả 410 sau khi đã commit giải phóng)
```

Mọi đường ghi dùng thứ tự balance → reservation. Lookup variant_id trước đó không lấy khóa reservation. Reserve khóa chia sẻ Product/Variant để chống đổi mapping/ngừng bán giữa kiểm tra và cập nhật. Chỉ một transaction chứa side effect; không mở connection rời để cập nhật phần còn lại. Cleanup rollback dùng context riêng có hạn thay vì context request đã bị hủy.

R = tổng quantity của các reservation còn status ACTIVE. ACTIVE có deadline quá khứ vẫn tính vào R cho đến khi chuyển EXPIRED thực sự. Nếu phát hiện sum khác balance.reserved, trả `INVENTORY_INCONSISTENT`, không sửa số liệu âm thầm. Các endpoint điều chỉnh tồn sau này phải giữ cùng quy tắc và thứ tự khóa.

## 2. API và ví dụ PowerShell

Trước tiên cập nhật repo, chạy Compose/migration và seed (seed không reset lượng đã bán):

```powershell
git pull --ff-only
node scripts/setup.mjs
docker compose up --build -d --wait
docker compose run --rm dbtools seed
```

**Ví dụ này bán thật một đơn vị trong database demo. Không dùng dữ liệu cửa hàng thật.** Ví dụ viết khi API chưa yêu cầu đăng nhập. Hiện nay phải đăng nhập trước và thêm header `Authorization: Bearer <token>` vào mọi lệnh, cách lấy token xem `scripts/smoke-auth.mjs`.

```powershell
$base = 'http://localhost:8080'
$reserveKey = [guid]::NewGuid().ToString()
$orderId = [guid]::NewGuid().ToString()
$reserveBody = @{ sku = 'SHOE-001-BLK-42'; order_id = $orderId; quantity = 1; ttl_seconds = 900 } | ConvertTo-Json
$hold = Invoke-RestMethod -Method Post -Uri "$base/api/v1/inventory/reserve" -ContentType 'application/json' -Headers @{ 'Idempotency-Key' = $reserveKey } -Body $reserveBody
$hold
Invoke-RestMethod "$base/api/v1/inventory/SHOE-001-BLK-42"

$sellKey = [guid]::NewGuid().ToString()
$sellBody = @{ reservation_id = $hold.id } | ConvertTo-Json
$sold = Invoke-RestMethod -Method Post -Uri "$base/api/v1/inventory/sell" -ContentType 'application/json' -Headers @{ 'Idempotency-Key' = $sellKey } -Body $sellBody
$sold
# Retry CHINH request nay, dung lai key/body, khong tao key moi khi ket qua chua ro.
Invoke-RestMethod -Method Post -Uri "$base/api/v1/inventory/sell" -ContentType 'application/json' -Headers @{ 'Idempotency-Key' = $sellKey } -Body $sellBody
Invoke-RestMethod "$base/api/v1/inventory/SHOE-001-BLK-42"
```

Nếu bắt đầu H=10,R=0,B=0 thì reserve 1 → H=10,R=1,A=9; confirm → H=9,R=0,A=9; retry confirm không đổi H/R/version. Bản ghi Reservation trả ID, variant_id, order_id, quantity, status và UTC timestamps; `confirmed_at=null` trước bán. Success HTTP 200.

## 3. Payload và key

- SKU đúng canonical uppercase hiện có, không parse mã để suy màu/size.
- order_id: UUID khác zero, chỉ để tương quan; API chưa tạo order. Confirm tham chiếu reservation_id, không dùng SKU đã có thể đổi tên.
- quantity: số nguyên 1..2147483647 và không lớn hơn ATS; chuỗi, số thập phân, null không hợp lệ.
- ttl_seconds: tùy chọn, mặc định 900; chấp nhận 60..1800. Không tin thời gian do client gửi.
- Header key: đúng một `Idempotency-Key`, 1..128 ký tự chữ/số/`.`/`_`/`:`/`-`. Mỗi ý định giao dịch mới có key mới; retry ý định cũ dùng lại key và payload.
- Scope hiện tại (operation,key) trong hệ một shop; khi thêm xác thực/multi-shop phải thêm owner/shop vào scope trước khi dùng chung khách hàng. Chưa tự xóa key theo thời gian.
- Fingerprint JSON chuẩn hóa UUID về chữ thường và TTL mặc định. SKU/order/quantity/TTL khác trả 409 nếu key đã có.

Cùng key replay **response gốc đã commit**, không phải truy vấn trạng thái hiện tại. Ví dụ key reserve cũ vẫn trả ACTIVE sau khi reservation đã được confirm; không tạo hold mới và không kéo dài TTL. Đọc lại API tồn để xem số dư hiện tại. Không dùng response replay cũ làm nguồn tồn kho.

Nếu mất kết nối khi COMMIT, server có thể không biết DB đã commit hay chưa: chỉ retry cùng key để phân giải. Không retry tự động cả transaction với key mới. Lỗi validation/thiếu tồn/trạng thái không được lưu thành kết quả thành công; rollback xóa claim đang dở. Lỗi expiry 410 là ngoại lệ có thay đổi hợp lệ đã commit và được lưu replay.

## 4. Thời hạn và trạng thái

Clock lấy từ database sau khi có khóa balance/reservation, không lấy từ lúc BEGIN hay đồng hồ điện thoại. Tại expires_at, expiry thắng. Confirm quá hạn giải phóng R một lần, chuyển EXPIRED và trả 410 sau COMMIT.

CONFIRMED gọi confirm lần nữa (kể cả khác key) trả trạng thái cũ, không trừ thêm. RELEASED/CANCELLED không thể confirm. HTTP cho release, cancel và expire đã có, xem [release-cancel-expire.md](release-cancel-expire.md).

Sweeper nền chạy theo `SWEEP_INTERVAL` (mặc định 30 giây, đặt 0 để tắt) và chuyển hold hết TTL sang EXPIRED. Giữa hai lượt quét, hold hết TTL chưa có request confirm vẫn chiếm R. Bản 25/09 chưa có sweeper.

## 5. Lỗi và an toàn

400: INVALID_SKU / VALIDATION_ERROR; 404: SKU_NOT_FOUND / RESERVATION_NOT_FOUND; 409: INSUFFICIENT_STOCK / STATE_CONFLICT / IDEMPOTENCY_CONFLICT; 410: RESERVATION_EXPIRED; 413: PAYLOAD_TOO_LARGE; 415: UNSUPPORTED_MEDIA_TYPE; 503: INVENTORY_UNAVAILABLE / INVENTORY_INCONSISTENT.

Mọi lỗi JSON gồm code/message/request_id, `Cache-Control: no-store`. Không trả SQL, stacktrace hoặc mật khẩu. JSON tối đa 16KiB, từ chối field lạ/trùng/null. CORS cho POST và Idempotency-Key từ allowlist; không thay thế auth.

Các write route yêu cầu đăng nhập, vai trò Admin hoặc Staff và CSRF với phiên web. Khi APP_ENV=production, các route này vẫn chưa được đăng ký. Không public môi trường development để né guard. Compose chỉ bind loopback; hạn chế này không chứng minh hệ thống đã production-ready.

## 6. Migration và kiểm thử

00002 thêm reservations + inventory_commands, giữ nguyên catalog/số dư. Downgrade có ACTIVE hold bị từ chối để không mất đối tượng đang giữ tồn. Không dùng `down -v` hoặc reset DB thật nhằm đưa demo về số lượng ban đầu. Migration reset trong test chỉ dùng schema ngẫu nhiên riêng.

Test chính ở `apps/api/internal/modules/reservations/*_test.go`; regression migration/read ở inventory. CI sinh lại SQL bằng sqlc thật, kiểm không diff sau khi mã sinh được commit. Trigger test chèn lỗi ở DB, bao gồm deferred failure lúc COMMIT; không sửa service để giả lập thành công.

```powershell
# Smoke ghi co chu dich: tieu thu 1 don vi demo WHT-42 moi luot.
$env:ALLOW_INVENTORY_WRITES = '1'
node scripts/smoke-reservations.mjs
Remove-Item Env:ALLOW_INVENTORY_WRITES
```

Script này dùng loopback, không reset dữ liệu, so số dư trước/sau; nếu hết demo thì phải dùng database test riêng. `smoke-inventory.mjs` là phép thử số dư gốc, chỉ chạy trước các thao tác ghi trên seed sạch.
