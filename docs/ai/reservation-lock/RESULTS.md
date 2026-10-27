# Kết quả Reservation Lock (MÔ PHỎNG)

Giao thức: `PROTOCOL.md` (có SỬA ĐỔI 1 ghi lại trước khi mở tập kiểm). Số liệu thô: `results*.json`. Mã: `apps/ai/reservation_lock/`. Đặc tả: `SESSION_SPEC.md`.
Tập kiểm: 60 luồng đơn 3 giờ (seed 101–160) cho phát hiện; 300 kịch bản (seed 101–400) cho chính sách. Mở một lần.

## A. Phát hiện sóng đơn (tập kiểm, shop quy mô mặc định)

| Bộ phát hiện | Bắt livestream (n=104) | Độ trễ trung vị | Bắt `ramp` (n=30) | Báo trên `sale` (24) | Báo trên `blip` (150) | Báo sai/giờ |
|---|---|---|---|---|---|---|
| **Kiểm Poisson** (dùng dự báo λ̂) | 100% | 66 giây | 93% | 4% | 0,7% | 0,69 |
| Luật cứng (≥5 đơn/60 giây) | 100% | 53 giây | 93% | 33% | 32% | 0,82 |
| Isolation Forest | 100% | 42 giây | 77% | 63% | 95% | 1,00 |

Tiêu chí (áp cho IF): (1) livestream ≥90%, trễ ≤120 giây, ≤1 báo sai/giờ: **ĐẠT** (đúng ngưỡng 1,00). (2) `ramp` không kém Poisson quá 5 điểm: **TRƯỢT** (77% so với 93%). (3) báo trên `sale` và `blip` ≤5%: **TRƯỢT** (63% và 95%).
**Isolation Forest không dùng được ở đây.** Nó báo gần như mọi `blip` (3–5 đơn trong 20 giây) và đa số `sale`, vì không phân biệt được "dồn đơn nhất thời" với sóng thật. Kiểm Poisson với tốc độ nền lấy từ dự báo đơn giản mà tốt hơn rõ ràng: lý do là mô-đun dự báo đã cho sẵn "mức bình thường" của từng biến thể, nên không cần học lại bằng cách không giám sát.
Độ nhạy khối lượng: shop nhỏ (×0,3) Isolation Forest sụp (bắt 12% livestream); shop đông (×5) IF ngang luật cứng (bắt 100%, nhưng vẫn báo 36% `blip`). Poisson ổn ở cả hai (≥98,9% livestream).

## B. Giá trị của session lock (tập kiểm, 300 kịch bản)
Hạn ngạch hai kênh bằng nhau, đồng bộ lại mỗi `sync` giây, POS rút tồn trực tiếp. "Đơn vị bán" là tổng bán được trong 2 giờ; "bán quá tồn" là tổng số đơn bị kênh nhận nhưng kho không đủ, cộng trên 300 kịch bản.

| Chu kỳ đồng bộ | Đỉnh sóng | Đơn vị bán: cố định → lock-IF (oracle) | Mất đơn kênh có sóng | Bán quá tồn: cố định → lock-IF |
|---|---|---|---|---|
| 15 giây (mặc định) | ×1 (3–20 đơn/phút) | 160,4 → 157,7 (157,6) | 0,9 → 0 | 2 → 1 |
| 60 giây | ×1 | 160,3 → 157,8 | 5,3 → 0 | 7 → 10 |
| 60 giây | ×5 | 861,2 → 846,6 | 34,1 → 0 | 8 → 58 |
| 60 giây | ×15 | 2399,4 → 2358,6 | 98,9 → 0 | 16 → 128 |
| **300 giây** | ×5 | 827,1 → **847,6** (847,9) | 89,7 → 1,9 | 0 → **250** |

* Ở cấu hình theo giao thức (đồng bộ 15 giây), **lock làm giảm tổng bán** (−2,8 đơn vị mỗi kịch bản; CI 90% −3,0 đến −2,4): kênh có sóng được nhiều hơn nhưng kênh B bị giữ hàng, tồn dư tăng. Tiêu chí 4 **TRƯỢT**; tiêu chí 5 **không áp dụng** (lock-oracle cũng không có lợi).
* Lock chỉ **tăng** số bán khi chu kỳ đồng bộ rất chậm (300 giây) và sóng lớn: +20,5 đơn vị mỗi kịch bản (CI 90% 16,2 đến 24,8), lock-IF lấy 98% mức tăng của oracle. Nhưng đổi lại **bán quá tồn tăng từ 0 lên 250 đơn** (khoảng 0,8 đơn/kịch bản), vì dồn 90% ATS về một kênh làm hạn ngạch ít được bảo vệ trước POS.
* Ở mọi chế độ khác lock **tăng bán quá tồn** (2→1 là ngoại lệ do số quá nhỏ). Mất đơn kênh có sóng giảm về ~0 nhưng bị bù hơn bởi mất đơn ở kênh còn lại.

## Kết luận
1. **Phát hiện sóng**: dùng kiểm Poisson trên dự báo nền, không dùng Isolation Forest. Bắt 100% livestream trong ~66 giây, báo sai 0,69/giờ, gần như không báo `blip`.
2. **Session lock như đã đặc tả không nên bật mặc định.** Ở chu kỳ đồng bộ ngắn nó làm tổng bán giảm; ở chu kỳ dài nó tăng bán nhưng tăng bán quá tồn. Hướng cải tiến (chưa làm, cần giao thức mới và tập kiểm mới): giữ ít hơn 90% (ví dụ theo nhu cầu dự báo trong TTL), kết hợp buffer động để che rủi ro POS, và đo ghép trong EX04 (bật/tắt từng module).
3. Mọi số liệu đến từ mô phỏng (luồng đơn, sóng, hạn ngạch); chưa có dữ liệu livestream thật. Giả định bộ phát hiện thấy cả đơn bị kênh từ chối.
