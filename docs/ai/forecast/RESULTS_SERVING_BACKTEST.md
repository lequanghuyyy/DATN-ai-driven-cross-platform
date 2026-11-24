# Phép thử dịch vụ dự báo đang phục vụ trên shop H&M thật

2026-11-18. Mã: `apps/ai/forecast/backtest_serving.py`. Khác với EX02 (đánh giá trong script huấn luyện), phép thử này gọi **đúng đường phục vụ** mà API Go gọi (`POST /forecast` với trường `method`), cho từng phương pháp người bán chọn được.

**Thiết lập.** Shop H&M thật (183 biến thể, doanh số 2018-09-20 đến 2020-09-22). 12 tuần gốc cuối cùng, mỗi tuần dự báo tổng bán 7 ngày kế tiếp cho mọi biến thể đã có bán, so với doanh số thật. 2.196 cặp biến thể–tuần, 7.132 đơn vị bán; 58% số cặp có doanh số bằng 0 (nhu cầu thưa). Mọi phương pháp được chấm trên đúng các cặp đó.

| Phương pháp | Sai số (WAPE) | Lệch | Khoảng 80% trúng | Thực tế vượt q95 |
|---|---|---|---|---|
| `auto` (SES đã chỉnh α=0,2, cổng giữ SES) | 0,544 | +9,1% | 85,0% | 2,8% |
| `ses` | 0,544 | +9,0% | – | – |
| `naive` (lặp lại tuần trước) | 0,554 | +9,2% | – | – |
| **`lstm`** (LSTM nhỏ `lstm_hm`, nạp qua `SHOP_LSTM_PATH`) | **0,505** | **−10,3%** | 86,2% | 3,9% |
| SES α=0,1 (tham chiếu ngây thơ) | 0,590 | +15,0% | – | – |

**So sánh theo từng tuần gốc (LSTM trừ SES, âm là LSTM tốt hơn).** −0,092, +0,055, −0,043, −0,054, −0,065, −0,018, −0,031, −0,013, −0,036, −0,100, −0,070, −0,030. LSTM tốt hơn ở **11/12** tuần; chênh trung bình −0,041, khoảng tin cậy 95% (t, n=12) khoảng [−0,067; −0,015]. So với `naive`: tốt hơn ở 9/12 tuần, chênh trung bình −0,043.

## Cách đọc, và vì sao mặc định vẫn là SES

1. Kết quả này **khác** với số "hoà" ghi trước đây (SES 0,568 so với LSTM 0,563). Số cũ là của quy trình huấn luyện cho shop, nơi LSTM được nhân hệ số hiệu chỉnh `c` ước từ giai đoạn validation (mùa xuân 2020, bị COVID làm lệch) và SES đã chỉnh α trên validation. Phép thử này dùng LSTM thô, giống cách người bán chọn `lstm` ở giao diện. Hai phép đo trả lời hai câu hỏi khác nhau; không cái nào sai.
2. **Cổng vẫn từ chối LSTM** vì điểm validation của nó không đạt ngưỡng 0,98 so với SES. Cổng được đặt trước để tránh chọn mô hình theo cảm tính; đổi mặc định sang LSTM chỉ vì nó trông tốt trên 12 tuần cuối sẽ là chọn sau khi thấy kết quả. Vì vậy `lstm` là **một lựa chọn**, không phải mặc định.
3. **LSTM dự báo thấp hơn thực tế 10%**, trong khi SES cao hơn 9%. Dự báo thấp dẫn tới giữ ít hàng hơn cần, nên với người bán sợ hết hàng, độ lệch này không vô hại dù sai số tổng thấp hơn.
4. **Một shop, 12 tuần gốc, các tuần gốc không độc lập** (cùng mùa, cùng sản phẩm). Khoảng tin cậy ở trên nhỏ hơn thực tế. Đây là bằng chứng mô tả cho shop này, không phải khẳng định LSTM tốt hơn nói chung.
5. Khoảng dự báo của `lstm` lấy từ phần dư của SES, chưa hiệu chỉnh riêng; kết quả cho thấy độ trúng 86,2% và vượt q95 là 3,9%, nên dùng được, nhưng đây là kiểm tra sau, không phải thiết kế.
6. Dữ liệu H&M là dữ liệu công khai, không phải doanh số thật của shop Việt Nam.
