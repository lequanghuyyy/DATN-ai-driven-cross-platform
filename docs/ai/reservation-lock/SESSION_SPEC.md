# Đặc tả session lock (Reservation Lock)

Cài đặt tham chiếu: `apps/ai/reservation_lock/session.py` (Python, đã có test). Go sẽ cài lại đúng đặc tả này khi tích hợp.

## Khái niệm
Session lock là "vùng giữ" tạm thời, tách một phần ATS của **một biến thể** về một **kênh có sóng đơn**. Nó **không tạo tồn** và không phải reservation của đơn hàng: chỉ đổi cách chia ATS giữa các kênh.
`ATS_total = on_hand − reserved − safety_buffer` (đã trừ buffer và reserved như hiện nay). Lock lấy `hold` từ chính ATS_total:
`hold = min(budget, max(ATS_total, 0))`; hạn ngạch kênh có sóng = `hold + phần chia theo trọng số của (ATS_total − hold)`, các kênh khác chỉ nhận phần chia theo trọng số. **Tổng hạn ngạch đăng luôn bằng ATS_total** (không cộng trùng với reserved/buffer, không âm).

## Vòng đời
`active → released | expired` (không quay lại). Mỗi biến thể tối đa một lock `active`.
| Sự kiện | Điều kiện | Kết quả |
|---|---|---|
| Mở | bộ phát hiện báo sóng cho biến thể, chưa có lock, `floor(0,9 × ATS_total) ≥ 1` | `budget = floor(0,9 × ATS_total lúc mở)`; kênh = kênh có nhiều đơn nhất trong 2 phút qua; TTL 15 phút |
| Nhả sớm (`quiet`) | tốc độ 2 phút ≤ 2× tốc độ nền (dự báo) + 1 đơn/2 phút liên tục ≥ 240 giây | `released` |
| Gia hạn | tới TTL mà sóng còn (tốc độ cao), đã gia hạn < 3 lần | +300 giây |
| Hết hạn (`ttl`) | tới TTL mà hết sóng hoặc đã gia hạn 3 lần | `expired` |
| Nhả tay | người có quyền nhả | `released` (lặp lại không đổi gì) |
`hold` tự co lại khi tồn giảm (không bao giờ vượt `ATS_total` hiện tại) và bằng 0 khi lock không còn `active`.

## Ranh giới
* Lock đổi hạn ngạch ở lần đồng bộ kế tiếp của từng kênh (không tức thì); độ trễ đồng bộ vẫn áp dụng.
* Mọi mở/nhả phải ghi audit (lock id, biến thể, kênh, ngân sách, nguồn tín hiệu, mô hình/phiên bản, lý do nhả). Mô hình lỗi hoặc quá hạn → không mở lock, dùng chia mặc định.
* Điểm của bộ phát hiện chỉ là điểm xếp hạng; giao diện không được trình bày như xác suất.
