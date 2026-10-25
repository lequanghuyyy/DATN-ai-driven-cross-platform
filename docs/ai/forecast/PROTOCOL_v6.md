# Giao thức v6 – tiền huấn luyện trên dữ liệu thời trang thật (H&M) cho shop nhỏ của Octoflow (viết 2026-10-25 TRƯỚC khi chạy)

## Mục tiêu
v5 chứng minh quy trình có cổng thắng SES trên shop thu nhỏ từ M5, nhưng toàn bộ phần thắng đến từ `prior` học trên hàng tạp hoá Mỹ.
Shop của dự án bán thời trang. v6 thay dữ liệu tiền huấn luyện bằng **H&M Personalized Fashion Recommendations** (Kaggle; giao dịch thời trang thật, 2018-09-20 → 2020-09-22)
và hỏi: `prior` học từ thời trang có thắng SES ở cỡ shop nhỏ hay không, và có tốt hơn `prior` M5 (v5) trên thời trang hay không.

## Dữ liệu và quy ước
* `transactions_train.csv`: mỗi dòng = 1 đơn vị bán; nhu cầu ngày d của article a = số dòng (t_dat = d, article_id = a). Giá = trung bình `price` trong ngày (H&M đã chuẩn hoá giá; chỉ dùng tương đối), điền tiếp giá gần nhất.
* `articles.csv`: `product_code` (các màu của cùng một sản phẩm), `product_group_name` (làm `category`).
* **Chia rời nhau theo `product_code`** (không chỉ theo article, để các màu của cùng sản phẩm không rơi vào hai tập): xáo trộn mã sản phẩm với seed 20261101, 50% → B, 10% → C, 40% → D.
* Cửa sổ đo = 330 ngày cuối của H&M (như v5). Điều kiện đủ điều kiện: B cần ≥ 100 đơn vị trong phần TRƯỚC cửa sổ; C và D cần ≥ 50 đơn vị TRONG cửa sổ (đúng điều kiện chọn SKU của phép đo).
* Lấy mẫu: B 3.000 article (seed 20261102), C 1.000 (seed 20261103), D 3.000 (seed 20261104). Chia "shop" ngẫu nhiên: B 10 nhóm × 300, C 10 nhóm × 100, D 30 nhóm × 100.
* Quy trình mô hình, ứng viên, cổng 0,98, chia thời gian, khoảng dự báo, tiêu chí: **giữ nguyên PROTOCOL_v5** (không đổi tham số). `prior` v6 dùng đúng `PRIOR_COLS`, tham số LightGBM của `train_prior.py`; bước nhảy ngày gốc huấn luyện = 3 (vì H&M chỉ có ~400 ngày trước cửa sổ).
* `prior` chỉ học nhãn kết thúc trước 330 ngày cuối; xác thực sớm dừng trên 8 ngày gốc hàng tuần cuối của phần đó (như v5).

## Phép đo
* Gỡ lỗi: panel C, seed 1–5 (chỉ để chạy thử mã, không báo cáo).
* **Báo cáo: panel D, seed 101–130 (30 lần rút), mở một lần**, mỗi lần chọn ngẫu nhiên 1 nhóm D rồi 40 article có ≥ 50 đơn vị trong cửa sổ, `product_id` = chính article.
* Ba nhánh trên đúng 30 lần rút đó: **(chính) `prior` H&M**; (thông tin) `prior` M5 của v5 (sha256 `59243e40…a92d279`, kiểm khi chạy) để đo mức chuyển giao từ tạp hoá sang thời trang; (thông tin) không `prior`.

## Tiêu chí "đạt" (đặt trước, chỉ cho nhánh chính)
1. Trung vị (WAPE_chọn / WAPE_SES) trên 30 lần rút < 1,00 và khoảng bootstrap 90% của hiệu WAPE trung bình không chứa 0.
2. Không tệ hơn SES quá 3% WAPE ở quá 20% số lần rút.
3. Độ lệch |bias| trung vị ≤ 15%; độ phủ khoảng 80% trung vị ∈ [70%, 90%].
Kỳ vọng (chưa phải tiêu chí): `prior` H&M có tỉ lệ WAPE trung vị thấp hơn `prior` M5 trên cùng D. Nếu không, báo cáo đúng như vậy.
Trượt tiêu chí nào thì báo cáo đúng tiêu chí đó. Không đổi tham số, ứng viên, cổng, hay tiêu chí sau khi xem D.

## Việc v6 KHÔNG chứng minh
* H&M là chuỗi bán lẻ Thuỵ Điển 2018–2020 (gồm cú sốc COVID trong cửa sổ đo, trên cả B/C/D): không chứng minh độ chính xác cho thời trang Việt.
* Lịch Việt Nam áp lên ngày H&M là vô nghĩa (đặc trưng Tết, 11/11 chưa được kiểm).
* H&M không có size và không có biến thể của cùng sản phẩm trong phép đo (đặc trưng tỉ trọng anh em không được kiểm); giá đã chuẩn hoá.
* Không chứng minh buffer đồng bộ giảm bán quá tồn (cần EX03).
