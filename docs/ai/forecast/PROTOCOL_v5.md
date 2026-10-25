# Giao thức v5 – mô hình dự báo cho shop nhỏ của Octoflow (viết 2026-10-25 TRƯỚC khi chạy mô phỏng thu nhỏ)

## Mục tiêu
Dự án có 1 shop, vài chục đến vài trăm biến thể, vài tháng lịch sử. Mô hình v4 (hàng nghìn chuỗi, đặc trưng riêng của M5) không áp trực tiếp được.
v5 là quy trình huấn luyện đọc thẳng doanh số của app (`sql/extract_sales.sql` → `shop_train.py`) với mô hình ít tham số và **cổng chọn mô hình**.

## Quy trình chọn (cố định trong mã `shop_train.py`)
* Chia theo thời gian: validation = n ngày gốc cuối trước test, test = n ngày gốc cuối (cách 7 ngày), n = min(12, (D−1−7−56−28)//14), cần n ≥ 4 (D ≥ 148 ngày); nếu không chỉ ghi SES mặc định.
* Ứng viên (cố định): SES, TSB, MA91, GLM nhân tính trên mức SES (lịch Việt Nam, giá hiện tại, xu hướng, tỉ trọng trong sản phẩm), LightGBM nhỏ (chỉ khi ≥ 1.500 dòng huấn luyện), **mô hình tiền huấn luyện `prior`** (chỉ khi có file), Chronos + SES (chỉ khi bật), Ensemble của ≤ 3 ứng viên tốt nhất.
* `prior` = LightGBM tweedie học từ M5 panel B (mỗi cửa hàng M5 coi như một shop), chỉ dùng đặc trưng độc lập shop/lịch/danh mục (`PRIOR_COLS`). Nhãn huấn luyện kết thúc trước 330 ngày cuối của M5 nên phép đo thu nhỏ không bao giờ thấy giai đoạn đó. Shop thật dùng `prior` nhưng vẫn phải qua cổng bằng validation của chính shop; nếu `prior` không hợp (khác ngành) cổng sẽ bỏ nó.
* Mọi ứng viên nhân hệ số c = Σy/Σf trên validation, kẹp [0,85; 1,25]. Điểm = trung bình WAPE/WAPE_SES và RMSE/RMSE_SES trên validation.
* **Cổng**: mô hình có điểm thấp nhất chỉ thay SES khi điểm ≤ 0,98. Ngược lại dùng SES. Test không được dùng để chọn.

## Phép đo: shop nhỏ thu nhỏ từ dữ liệu thật (M5)
Phép đo này dùng dữ liệu cùng ngành với `prior` (cùng là Walmart), nên là cận trên về lợi ích của `prior`; với shop thời trang lợi ích có thể thấp hơn, và cổng quyết định.
Câu hỏi: ở cỡ shop nhỏ và lịch sử ngắn, quy trình (có cổng) có thắng SES trên test ngoài mẫu hay không, và cổng có tránh được trường hợp mô hình tệ hơn SES?
* Mỗi lần rút: chọn ngẫu nhiên 1 cửa hàng M5, 40 chuỗi có ≥ 50 đơn vị bán trong cửa sổ, cửa sổ = 330 ngày cuối của M5 (≈ 11 tháng). `product_id` = chính chuỗi (M5 không có biến thể cùng sản phẩm, nên đặc trưng tỉ trọng anh em không được kiểm).
* **Dữ liệu huấn luyện `prior`**: chỉ panel B.
* **Tập gỡ lỗi**: panel C, seed 1–5, có `prior` (chỉ để chạy thử mã, không dùng để báo cáo).
* **Tập báo cáo**: panel D, seed 101–130 (30 lần rút), mở một lần, quy trình có `prior`. Chạy thêm bản không `prior` trên cùng 30 lần rút chỉ để đo đóng góp của `prior` (không phải tiêu chí).
* Lịch Việt Nam áp lên ngày của M5 là vô nghĩa (M5 là Mỹ); GLM/LightGBM nhận cờ lịch nhiễu thuần tuý, nên đây là phép đo thận trọng về phần còn lại.
* Chỉ số: WAPE trên test của quy trình đã chọn so với SES và so với MA91; bias; bao phủ khoảng 80%; tỉ lệ lần cổng giữ SES.

## Tiêu chí "đạt" (đặt trước)
1. Trung vị của (WAPE_chọn / WAPE_SES) trên 30 lần rút < 1,00 và khoảng bootstrap 90% của trung bình hiệu WAPE không chứa 0.
2. Quy trình không tệ hơn SES quá 3% WAPE ở quá 20% số lần rút (cổng phải bảo vệ).
3. Độ lệch trung vị |bias| ≤ 15%; bao phủ khoảng 80% trung vị ∈ [70%, 90%] (test chỉ ~12 ngày gốc nên nới).
Trượt tiêu chí nào thì báo cáo đúng tiêu chí đó. Không đổi tham số, ứng viên, cổng hay tiêu chí sau khi xem kết quả tập báo cáo; chỉnh sau tập gỡ lỗi thì phải ghi trước khi mở tập báo cáo.

## Việc mô hình KHÔNG chứng minh
Không chứng minh chính xác trên hàng thời trang thật (chưa có dữ liệu), không chứng minh buffer đồng bộ giảm oversell (cần EX03 trên simulator), và dữ liệu mô phỏng của `shop_gen.py` không phải bằng chứng.
