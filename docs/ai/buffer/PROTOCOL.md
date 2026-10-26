# Giao thức EX03 – Dynamic Safety Buffer chống bán quá tồn trong độ trễ đồng bộ (viết 2026-10-25 TRƯỚC khi chạy)

**Đây là thí nghiệm MÔ PHỎNG.** Nó kiểm một chính sách (cách đặt buffer), không kiểm độ chính xác của dự báo. Dữ liệu nhu cầu do bộ sinh sinh ra, ghi rõ `simulated`.

## Cơ chế được mô phỏng (khớp `apps/api/internal/experiment`)
* Mỗi biến thể có `on_hand`. Hai kênh bán (A 60%, B 40% nhu cầu). Mỗi kênh định kỳ (mỗi Δ phút, lệch pha ngẫu nhiên) đọc và **đăng lại** `pub = max(0, on_hand − buffer)`; giữa hai lần đồng bộ kênh nhận đơn đến mức `pub` (kênh không hỏi kho gốc).
* Đơn được kênh nhận → vào kho gốc ngay: đủ hàng thì bán; **không đủ hàng thì là bán quá tồn** (đơn bị huỷ, mất uy tín). Đơn bị kênh từ chối trong khi kho gốc còn đủ hàng là **bán hụt** (do buffer hoặc dữ liệu cũ).
* Kênh không trừ `on_hand` của kênh kia cho tới lần đồng bộ sau: đây là nguồn bán quá tồn.

## Bộ sinh nhu cầu (giả định, ghi lại để kiểm độ nhạy)
* 466 biến thể; nhu cầu nền μ_i (đơn vị/ngày) ~ lognormal(trung vị 0,3, σ=1,3) (đuôi nặng: ít mặt hàng chủ lực bán nhiều; chỉnh trước khi chạy vì σ=1,0 làm đợt flash-sale gần như không tạo đơn dồn). Độ nhạy khối lượng: nhân μ với 0,5 và 2 ở tập kiểm (chỉ báo cáo, không là tiêu chí); hình dạng ngày 24 giờ (cao điểm tối); nhân nhiễu theo ngày Gamma(hình dạng k, trung bình 1); số lượng 1 (90%) hoặc 2 (10%).
* Đợt flash-sale: 2 đợt trong 14 ngày, mỗi đợt kéo 2 giờ, áp lên 20% biến thể với hệ số nhân M. **Đã lên lịch (shop biết trước)** với xác suất 0,7; còn lại bất ngờ (viral).
* Tồn đầu kỳ: phủ nhu cầu U(3, 21) ngày, tối thiểu 2 đơn vị; không nhập thêm trong 14 ngày.
* Dự báo dùng cho chính sách: λ̂_i = mức SES (α=0,1) của 120 ngày lịch sử mô phỏng (đúng như `serve_shop.py` dự phòng); biết lịch flash-sale đã lên lịch với hệ số dự kiến M̂ = 10.

## Chính sách so sánh (họ tham số cố định trước)
* P0: buffer = 0.
* PF(b): buffer cố định b ∈ {1, 2, 3, 5} đơn vị mọi biến thể.
* PP(r): buffer = ceil(r × tồn đầu kỳ còn lại), r ∈ {0,05; 0,10; 0,20} (cách làm phổ biến).
* PD(p): **buffer động** = phân vị p của nhu cầu hai kênh trong cửa sổ 2Δ tới (nhị thức âm trung bình λ̂·2Δ/1440·hình dạng ngày·hệ số flash-sale đã biết, phân tán α=1/k), p ∈ {0,90; 0,95; 0,99}; không vượt quá `on_hand`.
* PD-oracle(p): như PD nhưng dùng nhu cầu thật (cận trên, chỉ để tham chiếu, không phải đề xuất).
Biến thể bổ sung của PD (đo độ nhạy): λ̂ nhân s ∈ {0,7; 1,3} (dự báo lệch), và PD không biết lịch flash-sale (M̂=1).

## Quy trình đo
* Δ ∈ {1, 5, 15, 60} phút. Chi phí = 3 × (đơn bán quá tồn / 1000 đơn) + (đơn bán hụt / 1000 đơn); đồng thời báo từng thành phần. Độ nhạy tỉ lệ phạt 1 và 10.
* **Chọn tham số trên tập chọn**: seed 1–20, bộ sinh k=4, M ~ U(8,30). Với mỗi Δ và mỗi họ, chọn tham số có chi phí trung bình thấp nhất.
* **Báo cáo một lần trên tập kiểm**: seed 101–200 với bộ sinh khác (**k=2 hơn nhiễu, M ~ U(8,60)**, tỉ lệ flash-sale đã lên lịch 0,5) để không vòng tròn. Tham số đã khoá từ tập chọn.
* Kiểm paired theo seed: hiệu chi phí trung bình, bootstrap 90% (5.000 lần).

## Tiêu chí "đạt" (đặt trước, trên tập kiểm, cho PD đã chọn)
1. Với ít nhất 3/4 giá trị Δ: chi phí PD thấp hơn chi phí của họ tốt nhất trong {PF, PP} và khoảng bootstrap 90% của hiệu không chứa 0.
2. Giảm số đơn bán quá tồn ≥ 50% so với P0 ở mọi Δ ≥ 5 phút.
3. Bền với dự báo lệch: với s=0,7 và s=1,3, chi phí PD vẫn thấp hơn P0 ở mọi Δ ≥ 5 phút.
Trượt tiêu chí nào thì báo cáo đúng tiêu chí đó. Không đổi lưới, chi phí hay bộ sinh kiểm sau khi xem tập kiểm.

## Việc thí nghiệm KHÔNG chứng minh
Nhu cầu và flash-sale do mô phỏng tạo ra; độ lớn thật của bán quá tồn trên sàn thật phụ thuộc vào dữ liệu thật. Chỉ có ý nghĩa tương đối giữa các chính sách dưới cùng cơ chế.

## SỬA ĐỔI 1 (2026-10-25, sau 1 lần chạy thử trên seed 1 của tập chọn, TRƯỚC khi chạy tập chọn chính thức và tập kiểm)
Đọc `apps/api/internal/modules/syncing/allocation.go` cho thấy hệ thống thật **chia ATS giữa các kênh theo hạn ngạch** (tổng đăng ≤ ATS), nên bản mô phỏng đầu (cả hai kênh cùng đăng đủ ATS) sai cơ chế. Cơ chế đúng, thay phần "Cơ chế được mô phỏng" ở trên:
* Ba nguồn đơn: kênh A (42%), kênh B (28%), **POS cửa hàng (30%)**. POS bán thẳng từ kho gốc, tức thì, nếu còn hàng.
* Mỗi Δ phút (lệch pha ngẫu nhiên theo kênh) kênh đọc ATS = `on_hand − buffer` và nhận hạn ngạch theo trọng số 3:2 (largest remainder, giống `QuotaPolicy`); giữa hai lần đồng bộ kênh nhận đơn đến hết hạn ngạch của nó, không hỏi kho gốc.
* Bán quá tồn = kênh nhận đơn nhưng kho gốc không đủ (chỉ xảy ra do POS rút tồn hoặc đồng bộ gián đoạn). Bán hụt = kênh từ chối trong khi kho gốc còn đủ (do buffer, hạn ngạch kênh kia còn dư, hoặc dữ liệu cũ).
* **Gián đoạn đồng bộ**: mỗi kênh mỗi ngày 3% xác suất mất đồng bộ 120–480 phút (kênh giữ thông tin lần đồng bộ cuối).
* Flash-sale chỉ tăng đơn online (A, B). Chi phí tính trên 1000 đơn **của kênh**.
* Chính sách động: PD (biết tỉ lệ POS π̂=0,30) buffer = phân vị p của nhu cầu POS trong cửa sổ w×Δ; PDT (chỉ có dự báo tổng) dùng nhu cầu tổng; PDO (cận trên) dùng nhu cầu POS thật. Lưới: p ∈ {0,90; 0,95; 0,99}, w ∈ {1, 2, 4}. Bỏ biến thể "nocal"/lịch flash-sale vì flash-sale không rút tồn POS.
* Tập kiểm chỉ chạy các chính sách đã khoá từ tập chọn (mỗi họ một tham số) + P0 + biến thể độ lệch dự báo s ∈ {0,7; 1,3} của PD đã chọn. Độ nhạy tỉ lệ phạt: 1, 3 (chính), 10, 30.
* Tiêu chí 1 đổi tên đối tượng: so PD (đã chọn) với họ tốt nhất trong {P0, PF, PP}; tiêu chí 2 giữ nguyên (giảm ≥ 50% đơn bán quá tồn so với P0, ở mọi Δ ≥ 5 phút); tiêu chí 3 giữ nguyên (s=0,7 và 1,3).
* Kỳ vọng đã biết trước khi chạy: bán quá tồn hiếm ở quy mô shop này, nên P0 có thể là chính sách tốt nhất ở tỉ lệ phạt 3. Nếu vậy, báo cáo đúng như thế, kèm tỉ lệ phạt hoà vốn.

## SỬA ĐỔI 2 (2026-10-25, sau khi thấy 2 seed của tập chọn cho 0 đơn bán quá tồn ở chính sách P0, TRƯỚC khi chạy tập chọn/kiểm chính thức)
Ở chế độ thường bán quá tồn gần như không xảy ra dù không có buffer, nên không so được các chính sách. Thêm **hai chế độ**, mỗi chế độ tự chọn tham số trên tập chọn của nó và tự báo cáo trên tập kiểm của nó:
* `base` (như SỬA ĐỔI 1): POS 30%, tồn đầu kỳ phủ U(3,21) ngày, gián đoạn đồng bộ 3%/kênh/ngày.
* `stress`: POS 50% (kênh A 30%, B 20%), tồn đầu kỳ phủ U(1,7) ngày, gián đoạn đồng bộ 10%/kênh/ngày. Đây là điều kiện mô phỏng cho shop nhiều cửa hàng vật lý, hàng sắp hết, nhà cung cấp kênh hay lỗi; không phải ước lượng thực tế của shop.
* Tỉ lệ POS shop biết (π̂) = tỉ lệ POS thật của chế độ (một con số tổng có thể ước từ lịch sử đơn).
* Tiêu chí 1–3 chỉ áp dụng ở chế độ có **P0 ≥ 5 đơn bán quá tồn trên 1000 đơn kênh** (ở chế độ còn lại ghi "không áp dụng: bán quá tồn quá hiếm"). Kết quả của cả hai chế độ đều được báo cáo.
