# AI-01 · Kết luận nghiên cứu và bàn giao mô hình H&M

**Chọn LightGBM 22 đặc trưng, dự báo 24 giờ với phân phối NB2, hệ số quyết định k = 5.** Đây là cấu hình OctoFlow đang dùng, tích hợp từ ngày 21/12/2026. Gợi ý buổi sáng mặc định cần quản trị viên duyệt. Từ ngày 27/12/2026, hệ thống mặc định tự áp dụng khi nhập hàng nếu đồng bộ tồn tự động đang chạy, đã cấu hình dịch vụ dự báo cục bộ và shop chưa lưu lựa chọn. Chủ shop không phải nhập r hoặc k. Xem [cách tính năng hoạt động](../../../stock-mode/README.md).

[Hướng dẫn tích hợp và kiểm tra](HANDOFF.md) · [Mô hình](model/sku24h_lgbm_hm.txt) · [Thông số mô hình](model/sku24h_lgbm_hm.json) · [So sánh trực tiếp k = 5 và 50](k_decision.json)

[Kiểm tra bổ sung trên từng kênh H&M](../single_channel/README.md) dùng nguyên mô hình bàn giao để đánh giá khi chỉ có lịch sử bán của một kênh.

## 1. Câu hỏi và kết luận

Nhóm nghiên cứu ảnh hưởng của dự báo nhu cầu từng SKU tới quyết định dùng tồn chung hoặc chia riêng cho các kênh. Khi cùng hiển thị toàn bộ tồn vật lý trên nhiều kênh, các đơn gần nhau có thể được nhận trước khi thông tin tồn mới đến nơi. Chia riêng hạn chế bán vượt, nhưng một kênh có thể từ chối khách khi kho còn hàng ở kênh khác.

Mô hình dự báo số chiếc bán trong 24 giờ tới. [Luật quyết định trong sản phẩm](../../../../../apps/api/internal/modules/ai/stock_mode.go) kết hợp dự báo với tồn bán được, tỷ trọng từng kênh và thời gian đồng bộ. Hệ số k tăng thì luật dễ đề xuất chia riêng hơn. Mô hình không trực tiếp phân loại tồn chung hay riêng.

**Dự báo và phân bổ.** LightGBM 22 có WAPE thấp nhất trong bốn phương pháp. Trong [mô phỏng có kiểm soát 224 ngày](../../../stock-mode/rolling224/README.md), bốn mô hình giữ chung NB2 khi ra quyết định, k = 5 và r = 3. Điểm thiệt hại giảm từ 0,31642 với Mean7 xuống 0,29665 với LightGBM trên 1.000 yêu cầu, tương đương 6,25%. Mẫu gộp có 15.491 SKU và 3.123.316 yêu cầu gốc. Kết quả phụ thuộc độ trễ và cách hiệu chỉnh độ phân tán.

**Chọn k riêng.** Các bảng dưới đây so sánh cấu hình trên mẫu rộng hơn. Khi chọn k cho từng phương pháp, Mean7 làm trơn có tổng điểm thấp nhất ở r = 3. Chênh lệch 271 điểm với LightGBM chưa có ý nghĩa thống kê. Nhóm giữ Mean7 để đối chiếu và cần kiểm tra lợi ích thực tế tại từng cửa hàng.

## 2. Dữ liệu và cách đánh giá khi chọn k riêng

- [Dữ liệu H&M](../README.md) có 31.788.324 dòng giao dịch trong 734 ngày. Dùng article làm đại diện SKU. Dự báo lượng bán quan sát được. Nhu cầu thật khi hết hàng không quan sát được.
- Mô phỏng coi mỗi dòng là một yêu cầu mua một chiếc. Thời điểm đặt trong ngày, tồn ban đầu, lịch cấp hàng và trễ đồng bộ 300 giây là giả định. Hai kênh, không tự điều chuyển trong ngày. Mỗi cặp mô hình và k có trạng thái tồn và lịch sử giao riêng. Xem [cách chạy mô phỏng](../model22_k_search/METHOD.md).
- Sau 62 ngày khởi động, 12 đợt cuốn chiếu dài 56 ngày dùng dữ liệu trước mỗi kỳ. Mỗi đợt dự báo có phần huấn luyện và phần hiệu chỉnh riêng. Tám đợt đầu dùng để chọn k trên 18.802.846 yêu cầu đủ lịch sử. Bốn đợt cuối từ 12/02 tới 22/09/2020 dùng đánh giá trên 8.976.149 yêu cầu đủ lịch sử. Có 4.009.329 yêu cầu ở giai đoạn khởi động hoặc khi SKU thiếu lịch sử, vẫn tính trong kết quả toàn kỳ.
- Đây là nghiên cứu hồi cứu. Đã xem các kỳ trong những lần nghiên cứu trước, bao gồm khi chọn bộ đặc trưng. Kết quả 224 ngày giúp kiểm tra quy tắc chọn k nhưng chưa phải kiểm chứng độc lập trên shop mới.

## 3. Bằng chứng chọn mô hình

Kết quả trên 20.859.823 lượt SKU–ngày đủ lịch sử của 224 ngày cuối. Các cột điểm thấp hơn là tốt hơn. Mean7 dùng (tổng bán bảy ngày + 0,5) / 7. Ba mô hình học có cùng 22 đầu vào. Cột cuối dùng k chọn riêng theo r = 3.

| Phương pháp | MAE | WAPE | Brier | NLL | k chọn | Điểm tồn kho |
|---|---:|---:|---:|---:|---:|---:|
| Mean7 | 0,3424 | 79,57% | 0,01654 | 0,38514 | 30 | **3.139** |
| Poisson | 0,2731 | 63,47% | 0,01532 | 0,32944 | 30 | 3.226 |
| NB2 | 0,2809 | 65,28% | 0,01503 | 0,29749 | 15 | 3.880 |
| LightGBM + NB2 | **0,2615** | **60,77%** | **0,01466** | **0,29284** | 5 | 3.410 |

- [Thí nghiệm 7, 12, 22 và 27 đặc trưng](../feature_significance/README.md) cho thấy lợi ích của nhóm biến lịch sử bổ sung. Chưa phát hiện khác biệt có ý nghĩa giữa 22 và 27, nên chọn 22 để dùng ít cột hơn.
- [Kiểm định bốn phương pháp](../model22_significance/README.md) cho mức giảm WAPE 18,80 điểm phần trăm so với Mean7, p Holm = 0,00084. Chỉ tiêu này đo sai số số lượng. Không dùng p của WAPE để kết luận về chi phí.
- [So sánh bổ sung hai cấu hình đã chọn](../model22_k_search/PHAN_BIEN_MEAN7_LIGHTGBM.md) cho thấy LightGBM giao thêm 287 chiếc, nhận vượt thêm 186 chiếc so với Mean7. Chênh lệch điểm +271, khoảng tin cậy 95% từ −321 tới +828. p thô = 0,3528. Các báo cáo có p Holm khác nhau do số so sánh hiệu chỉnh khác nhau.

## 4. Tại sao chốt k = 5?

**r** dùng để chấm điểm, bằng tỷ lệ giữa chi phí tăng thêm do bán vượt và lãi đóng góp của một chiếc giao thành công. Tại r = 3, mỗi chiếc bán vượt tính ba điểm. Cộng thêm số chiếc giao hụt so với luôn chung, có giữ dấu. Không cộng thêm số lượt bị chặn vì lượt đó có thể được bù bằng một giao dịch sau.

Giữ r = 3 để so với [thí nghiệm cơ sở của nhóm](../../../stock-mode/README.md#7-kết-quả-lịch-sử-cho-phiên-bản-cũ-dùng-k--20). H&M không đo được r thực. [Tài liệu về r = 30](../model22_r_k_sensitivity/CAN_CU_R30.md) giải thích vì sao mức này phù hợp để thử tình huống phí hủy cao, lãi mỏng. Nhóm chưa có đối soát của cùng một shop cho thấy tỷ lệ 30 áp dụng chung.

[Quy tắc đã chốt](../model22_k_search/PLAN.md) là chọn k có tổng điểm nhỏ nhất trên tám đợt đầu, sau đó giữ nguyên để so sánh trên bốn đợt cuối. Các số dưới đây đều của LightGBM.

| k | 1 | 2 | 3 | **5** | 10 | 15 | 20 | 30 | **50** |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| Điểm chọn với r = 3 | 11.094 | 10.813 | 10.597 | **10.483** | 10.684 | 11.113 | 11.488 | 12.347 | 13.639 |

Theo [các khoảng lựa chọn](../model22_r_k_sensitivity/segments.csv), k = 5 đứng đầu với 483/199 < r ≤ 397/110, xấp xỉ 2,43 đến 3,61. Kết quả này bao gồm quy tắc xử lý hòa. Chỉ khi r > 65/9, xấp xỉ 7,22, k = 50 mới được chọn cho LightGBM. Đây là mức cao nhất đã thử trên lưới, không chứng minh tối ưu ngoài lưới.

### So sánh trực tiếp trên 224 ngày cuối

| Chỉ tiêu | k = 5 | k = 50 | k = 5 trừ k = 50 |
|---|---:|---:|---:|
| Nhận bán vượt, chiếc | 1.080 | 590 | +490 |
| Giao thành công, chiếc | 7.742.829 | 7.741.169 | +1.660 |
| Hụt giao ròng, chiếc | 170 | 1.830 | −1.660 |
| Điểm khi r = 3 | **3.410** | 3.600 | −190 |
| Điểm khi r = 30 | 32.570 | **19.530** | +13.040 |

Tại r = 3, giao thêm 1.660 chiếc bù được 490 × 3 = 1.470 điểm do nhận vượt. k = 5 giảm 190 điểm. k = 30 đạt 3.375 điểm trên phần kiểm tra, thấp hơn 35 điểm so với k = 5. Việc đổi sang 30 dựa vào chính kết quả kiểm tra sẽ làm mất tách biệt giữa chọn và đánh giá.

[Kiểm định bổ sung](compare_k.py) sau khi xem dữ liệu dùng bootstrap khối tròn ghép cặp theo ngày, 49.999 lần, khối chính 14 ngày. Hiệu chỉnh Holm riêng cho hai so sánh trực tiếp k = 5 với k = 50 ở r = 3 và 30, phân biệt với [tám kiểm định ban đầu](../model22_k_search/README.md) so với k = 3 và 20.

- Tại r = 3, khoảng tin cậy 95% của chênh lệch từ −2.984 đến +2.789,05, p Holm = 0,8953. Bằng chứng lựa chọn k = 5 nằm ở quy tắc chọn trên tám đợt đầu. Chưa chứng minh k = 5 vượt trội thống kê.
- Tại r = 30, khoảng từ +9.071 đến +17.873,05, p Holm = 0,00004. k = 50 có lợi khi giả định bán vượt rất đắt. Cả hai kết luận giữ nguyên khi đổi khối sang 7 và 28 ngày.
- Trên [734 ngày, chỉ để mô tả](../model22_k_search/periods.csv), k = 5 đạt 15.981 điểm so với 19.327 của k = 50 tại r = 3. [Phân tích độ nhạy](../model22_r_k_bands/README.md) cho thấy ngay cả khi LightGBM thắng Mean7, luôn chia riêng vẫn có thể tốt hơn nếu r rất cao.

## 5. Câu trả lời khi phản biện

> Nhóm em chọn k = 5 cho LightGBM vì ở giả định chi phí cơ sở r = 3, nó đạt điểm thấp nhất trong chín mức trên tám giai đoạn chọn tham số. Bốn giai đoạn cuối cho thấy k = 5 giao thêm 1.660 chiếc và nhận vượt thêm 490 chiếc so với k = 50. Chênh lệch tổng điểm chưa đủ ý nghĩa thống kê. Nhóm em chỉ đề xuất k = 50 khi có căn cứ cho thấy chi phí bán vượt cao. LightGBM dự báo tốt hơn Mean7, còn lợi ích kinh doanh phụ thuộc vào chi phí của shop. Vì vậy gợi ý buổi sáng cần quản trị viên duyệt, shop có thể tắt phần tự áp dụng khi nhập hàng, và nhóm giữ Mean7 để đối chiếu.
