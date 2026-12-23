# H&M · Khi nào LightGBM có điểm thiệt hại thấp hơn Mean7?

**Nếu giữ các hệ số k đã chọn ở r = 3**, chưa tìm thấy vùng nào LightGBM có lợi thế được dải tin cậy đồng thời 95% ủng hộ. **Nếu chọn lại k theo từng r**, lợi thế về điểm xuất hiện trên 224 ngày cuối khi r > 65/9 ≈ 7,222. Phải vượt khoảng 21,55 thì cả dải mới nằm dưới 0 với khối chính 14 ngày. Đây là kết quả thăm dò trong mô phỏng.

[Biểu đồ PDF](sensitivity.pdf) · [Kết quả cho bốn mô hình](../model22_r_k_sensitivity/README.md) · [Kế hoạch bổ sung](PLAN.md) · [Kiểm tra theo 18 mức r](grid_check.csv)

![Chênh lệch điểm thiệt hại và dải đồng thời](sensitivity.png)

## Hai câu hỏi khác nhau

Điểm mỗi nhánh bằng r × số chiếc nhận vượt + số chiếc giao khi luôn chung − số chiếc giao của nhánh. Chênh lệch Δ là điểm của LightGBM 22 trừ Mean7 làm trơn. Số âm có lợi cho LightGBM. Lượt khách bị chặn trên một kênh khi kênh khác còn hàng được báo riêng, không cộng vào điểm.

| Cách dùng k | 224 ngày kiểm tra, 8.976.149 yêu cầu đủ lịch sử | 734 ngày, 31.788.324 yêu cầu kể cả khởi động |
|---|---|---|
| A. Cố định Mean7 k = 30, LightGBM k = 5 | Δ = 186r − 287. LightGBM có điểm thấp hơn nếu 0 ≤ r < 1,5430 | Δ = 581r − 810. LightGBM có điểm thấp hơn nếu 0 ≤ r < 1,3941 |
| B. Với từng r, chọn k riêng trên 8 đợt đầu | LightGBM có điểm thấp hơn nếu r > 65/9 ≈ 7,2222 | LightGBM có điểm thấp hơn nếu r > 6.881/827 ≈ 8,3204 |

Mốc 65/9 là chỗ đổi quyết định. Đúng tại mốc, LightGBM hòa điểm chọn giữa k = 30 và 50 nên quy tắc đã chốt chọn 30. Khi vượt mốc, cả hai dùng k = 50. Trong 224 ngày cuối LightGBM bán vượt ít hơn 174 chiếc, hụt giao thêm 1.214 chiếc và Δ = 1.214 − 174r. Trên toàn kỳ, LightGBM bán vượt ít hơn 827 chiếc và hụt giao thêm 6.881 chiếc. Hệ số 50 là mức cao nhất nhóm đã thử. Không suy ra tối ưu trên mọi k.

## Dải liên tục và các kiểm định rời rạc

| Cửa sổ khi chọn k theo r | Dải 95% bắt đầu nằm dưới 0, khối 7 ngày | Khối 14 ngày, chính | Khối 28 ngày |
|---|---:|---:|---:|
| Kiểm tra 224 ngày | r > 22,87 | r > 21,55 | r > 19,86 |
| Toàn kỳ 734 ngày | r > 25,62 | r > 25,28 | r > 24,18 |

Các mốc được làm tròn. Đây là giao điểm của dải hai phía ước lượng bằng bootstrap với đường 0. Không có vùng nào của cách A mà dải nằm hoàn toàn dưới 0. Chi tiết cho cả hai hướng nằm trong [bands.csv](bands.csv).

[Phép thử trên lưới](../model22_r_k_sensitivity/tests.csv) trả lời riêng từng mốc đã chọn với hiệu chỉnh Holm cho 36 so sánh mỗi cửa sổ và mỗi độ dài khối. Theo cách B, tại r = 30, 50 và 100, LightGBM có lợi thế trên 224 ngày với cả ba độ dài khối. Trong 734 ngày, r = 30 có p Holm bằng 0,04888 với khối 14 ngày và 0,06344 với khối 7 ngày. Chỉ r = 50 và 100 đạt ở cả ba độ dài trên toàn kỳ. Hai phương pháp kiểm soát sai số khác nhau nên không diễn giải mốc 21,55 hoặc 25,28 như một lần kiểm định Holm. Dải liên tục là phân tích bổ sung sau khi đã xem các số đếm.

## Ý nghĩa cho lựa chọn sản phẩm

- Ở giả định gốc r = 3, điểm Mean7 và LightGBM lần lượt là 3.139 và 3.410 trong 224 ngày kiểm tra. Chưa có bằng chứng rằng LightGBM giảm chi phí. Tỷ lệ r phải xuất phát từ thiệt hại của shop.
- Ở r = 30 và k = 50, trên toàn kỳ, LightGBM có 106.159 điểm, Mean7 có 124.088 điểm. Kết quả chỉ có giá trị trong điều kiện mô phỏng.
- Nên giữ cả phương án luôn chia riêng làm đối chứng. Ở toàn kỳ, [sổ ngày](../model22_significance/daily_stock.csv) cho đối chứng này ghi 0 chiếc bán vượt và 132.561 chiếc hụt giao. Khi r > (132.561 − 9.679) / 3.216 ≈ 38,21, luôn chia riêng có điểm thấp hơn LightGBM k = 50. Ví dụ tại r = 50, luôn chia riêng đạt 132.561 điểm, LightGBM 170.479 và Mean7 204.948. Đây là so sánh số học, chưa kiểm định đối chứng này.

## Cách tính và tái lập

1. Chạy [bands.py](bands.py) bằng Python 3.12 và NumPy. Chương trình kiểm tra mã băm các sổ, dựng lại miền tối ưu từ giao các bất đẳng thức tuyến tính của chín k trên 448 ngày chọn. Mỗi cặp k xác định một hàm Δ(r) = xr + y. Các đơn thiếu lịch sử có đóng góp giống hệt ở hai mô hình nên triệt tiêu trong Δ, ngày khởi động vẫn thuộc mẫu toàn kỳ.
2. Với mỗi cửa sổ và độ dài khối, lấy lại 49.999 mẫu khối tròn ghép cặp theo ngày. Trên mỗi miền, đặt (u, v) là độ lệch của hai hệ số tái lấy mẫu so với hệ số quan sát. Phương sai có điều kiện của u·r + v bằng ar² + 2br + c, tính từ hiệp phương sai của khối bắt đầu tại mọi ngày, kể cả khối cuối bị cắt. Mẫu số dùng chung cho mọi lượt.
3. Tìm cực đại của |u·r + v| / √(ar² + 2br + c) trên đồng thời hai cách A và B cùng mọi r ≥ 0. Mỗi đoạn chỉ cần xét hai đầu, giới hạn ở vô cực nếu có và điểm dừng (c·u − b·v) / (a·v − b·u) nếu thuộc đoạn. Dùng phân vị 95% của các cực đại làm hệ số nhân sai số chuẩn để có dải hai phía xấp xỉ quanh Δ. Giải phương trình Δ² bằng bình phương nửa độ rộng dải và kiểm tra dấu giữa các nghiệm. Trên đồ thị, cùng chia Δ và độ rộng dải cho số yêu cầu tính theo triệu.
4. Chạy [crosscheck.py](crosscheck.py) để đối chiếu riêng 216 kết quả gồm lựa chọn k, chênh lệch, p thô và p Holm với [thí nghiệm trên lưới](../model22_r_k_sensitivity/tests.csv), đồng thời kiểm tra điểm bốn mô hình. Dùng [plot.py](plot.py) với Matplotlib để dựng biểu đồ.

Đây là phân tích hồi cứu dùng một lịch nhập và một lần giả lập giờ đặt, trễ 300 giây, không tự điều chuyển trong ngày. Giữ cố định mô hình, các k đã chọn và chuỗi trạng thái mỗi cấu hình. Dải không bao gồm bất định do huấn luyện hay chọn lại k trên dữ liệu mới. Ưu tiên kết quả 224 ngày cuối do toàn kỳ có cả giai đoạn chọn k. Cả hai khoảng thời gian đã được xem trong các phân tích trước.
