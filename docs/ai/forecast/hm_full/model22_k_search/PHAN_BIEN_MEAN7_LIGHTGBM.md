# Khi nào cần LightGBM nếu Mean7 có điểm thiệt hại thấp hơn?

> **Cập nhật 27/12/2026.** Khuyến nghị bên dưới dựa trên phép thử chọn k riêng cho từng mô hình. Sau đó nhóm chạy [so sánh có kiểm soát 224 ngày](../../../stock-mode/rolling224/README.md), giữ chung NB2, k = 5 và r = 3, chỉ thay dự báo. LightGBM đạt 0,29665 điểm trên 1.000 yêu cầu, Mean7 đạt 0,31642, tức giảm 6,25% (p Holm = 0,0006). Sản phẩm dùng LightGBM với k = 5. Mean7 là phương án dự phòng khi mô hình không khả dụng. Hai phép thử khác tập yêu cầu (8.976.149 và 3.123.316) và khác cách chọn k, không ghép số của chúng.

**Khuyến nghị.** Dùng Mean7 làm mốc vận hành ưu tiên thử nghiệm nếu shop chấm theo tỷ lệ r = 3. Giữ LightGBM 22 đặc trưng để dự báo 24 giờ và chạy đối chiếu trên cùng dữ liệu. Chỉ chuyển sang tự động áp dụng khi có bằng chứng phù hợp với chi phí và mục tiêu của shop.

## Câu trả lời trước hội đồng

> Nhóm em dùng Mean7 làm đối chứng để kiểm tra mô hình học máy có đem lại lợi ích gì. LightGBM giảm sai số dự báo nhu cầu 24 giờ. Khi đưa dự báo vào luật chuyển tồn, chi phí còn phụ thuộc vào hệ số k và mức thiệt hại do bán vượt. Với r = 3, Mean7 có điểm thấp hơn sau khi chọn k riêng. Nhóm em chưa chứng minh được LightGBM giúp giảm chi phí chuyển tồn. Vì vậy nhóm tích hợp mô hình dự báo để có thể kiểm tra trên dữ liệu shop và giữ phương án đơn giản cho vận hành.

## Kết quả nào hỗ trợ từng nhận định?

**Dự báo 24 giờ.** [So sánh mô hình](../model22_significance/README.md) cho WAPE của Mean7 làm trơn là 79,57% và LightGBM 22 là 60,77%. Mức giảm 18,80 điểm phần trăm có ý nghĩa thống kê trong thí nghiệm hồi cứu, p sau hiệu chỉnh Holm bằng 0,00084. WAPE đo sai số số lượng, không trực tiếp đo rủi ro trùng đơn trong vài phút.

**Quyết định tồn kho.** Trên 8.976.149 yêu cầu đủ lịch sử trong 224 ngày đánh giá, hai cấu hình được chọn ở [8 đợt đầu](locked.json) có kết quả như sau.

| Chỉ số mô phỏng | Mean7, k = 30 | LightGBM 22, k = 5 | LightGBM trừ Mean7 |
|---|---:|---:|---:|
| Bán vượt (chiếc) | 894 | 1.080 | +186 |
| Giao thành công (chiếc) | 7.742.542 | 7.742.829 | +287 |
| Hụt giao ròng so với luôn chung (chiếc) | 457 | 170 | −287 |
| Lượt bị chặn khi kênh khác còn hàng | 50.901 | 23.800 | −27.101 |
| Điểm thiệt hại khi r = 3 | 3.139 | 3.410 | +271 |

Điểm chênh lệch bằng 3 × 186 − 287 = 271. Lượt bị chặn và số chiếc hụt giao đo hai hiện tượng khác nhau. Không cộng cả hai vào cùng điểm. Số liệu dịch vụ ở đây là mô phỏng dựa trên H&M với độ trễ 300 giây, tồn và giờ mua giả lập, không tự điều chuyển trong ngày.

## Hai kiểm định trực tiếp bổ sung

[Tám kiểm định ban đầu](PLAN.md) so sánh k trong từng mô hình. Hai so sánh bên dưới được thực hiện sau khi xem kết quả, chỉ mang tính thăm dò. Cùng k = 10 là mức chung đã chọn theo tổng điểm bốn mô hình trên tám đợt đầu. Khi giữ cùng k, các phương pháp vẫn có ước lượng độ phân tán và lịch sử giao riêng.

| So sánh theo điểm | Mean7 | LightGBM | Chênh lệch | Khoảng tin cậy 95% | p thô | p Holm |
|---|---:|---:|---:|---:|---:|---:|
| k riêng 30 và 5 | 3.139 | 3.410 | +271 | [−321, +828] | 0,3528 | 0,7056 |
| Cùng k = 10 | 3.437 | 3.376 | −61 | [−917, +929,05] | 0,8988 | 0,8988 |

Cả hai khoảng đều chứa 0. Chưa có bằng chứng về ưu thế chi phí của bên nào ở mức 5%. Điều này cũng chưa chứng minh tương đương. Không thay k đã chọn dựa trên kết quả kiểm tra.

[Tập lệnh tái lập](compare_mean7_lgb22.py) dùng Python và NumPy, kiểm tra mã băm [sổ ngày](daily_eligible.csv) và [tệp chốt k](locked.json), rồi dùng bootstrap khối tròn ghép cặp theo ngày, 49.999 lần, độ dài khối 14 ngày. Kết luận giữ nguyên ở khối 7 và 28 ngày. Khoảng tin cậy theo phân vị riêng từng cặp, p hai phía hiệu chỉnh Holm cho hai so sánh bổ sung. Không hiệu chỉnh toàn bộ các thử nghiệm đã xem trước đó.

**Giới hạn triển khai.** [Ghi chú về hai phiên bản LightGBM](../feature_ablation/README.md#L133) mô tả khác biệt về chuẩn hóa đầu vào và độ phân tán. Cần xác nhận dự báo từ phiên bản triển khai khớp cấu hình nghiên cứu trước khi gán các số liệu trên cho sản phẩm.
