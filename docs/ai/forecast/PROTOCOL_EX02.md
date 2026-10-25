# Giao thức EX02 – so sánh mô hình dự báo (viết 2026-10-25 TRƯỚC khi chạy)

Kế hoạch (EX02): "Naive/ARIMA/LSTM/API cùng split/horizon; MAE/RMSE, MAPE có quy tắc zero; ghi chi phí và độ trễ. Không loại mẫu khó riêng cho một mô hình." Và (huấn luyện LSTM): "một cấu hình nhỏ, early stopping; so validation với baseline; **không mặc định LSTM tốt hơn mô hình đơn giản**."

## Bài toán và chia dữ liệu (giống hệt v5/v6)
Dự báo tổng số bán 7 ngày kế tiếp của từng SKU. Phép đo là **shop thu nhỏ** của PROTOCOL_v5/v6: mỗi lần rút chọn một "shop" từ panel D, 40 SKU có ≥ 50 đơn vị trong 330 ngày cuối, `shop_split` cho các ngày gốc kiểm (cách nhau 7 ngày). **Cùng 30 lần rút seed 101–130 trên panel D** cho cả hai nguồn dữ liệu: **M5** (tạp hoá, v5) và **H&M** (thời trang, v6). Mọi phương pháp dự báo đúng các dòng (ngày gốc, SKU) hợp lệ của `make_table` (≥ 56 ngày lịch sử, có bán trong 91 ngày), không loại mẫu nào riêng cho phương pháp nào.

## Phương pháp (cố định trước)
1. **Naive**: tổng 7 ngày vừa qua.
2. **SES**: mức làm mịn mũ α=0,1 × 7 (giá trị mặc định của dịch vụ; không chỉnh theo từng lần rút).
3. **MA91**: tổng 91 ngày / 13.
4. **ARIMA**: trên chuỗi **tuần** (tổng 7 ngày, tối đa 26 tuần cuối kết thúc tại ngày gốc). Chọn theo AICc trong {(0,0,0)+hằng, (1,0,0)+hằng, (1,0,1)+hằng, (0,1,1)}; dự báo 1 bước; chặn ≥ 0; chuỗi dưới 8 tuần hoặc toàn 0 dùng SES.
5. **LSTM nhỏ (toàn cục)**: đầu vào 13 tuần gần nhất (tổng tuần chia cho thang = trung bình + 1, mặt nạ tuần đã bán, log thang); 1 lớp LSTM 32 đơn vị → tuyến tính → softplus × thang; mất mát L1 chuẩn hoá theo thang; Adam lr 2e-3, batch 1024, tối đa 40 epoch, dừng sớm kiên nhẫn 5, seed 0. Huấn luyện **chỉ trên panel B** (mỗi nguồn dữ liệu riêng), nhãn kết thúc trước 330 ngày cuối, validation = 8 ngày gốc hàng tuần cuối của phần đó (giống `prior`). **Không** huấn luyện hay chọn tham số trên panel D.
6. **Pipeline có cổng** (hệ thống triển khai): lấy từ kết quả v5 (`results/v5_emulation_prior.json`) và v6 (`results/v6_emulation_hm.json`) trên cùng seed; chỉ để đối chiếu (số của nó đo bằng SES tuỳ chỉnh α theo từng lần rút, nên có thể lệch nhỏ với SES α=0,1 ở đây).
API ngoài (nhà cung cấp) **không chạy** trong EX02: chưa có khóa/hạn mức provider (đúng như báo cáo tiến độ 23/10).

## Chỉ số
WAPE, MAE, RMSE, độ lệch (bias), và MAPE với quy tắc zero: chỉ tính trên quan sát có y > 0, báo kèm tỉ lệ quan sát được tính. Thời gian huấn luyện, thời gian dự báo mỗi dòng (ms). So sánh từng phương pháp với SES: trung vị tỉ lệ WAPE trên 30 lần rút, hiệu WAPE trung bình và khoảng bootstrap 90% (lấy mẫu lại theo lần rút), số lần thắng/thua.

## Tiêu chí kết luận (đặt trước)
Một phương pháp được gọi là "tốt hơn SES" trên một nguồn dữ liệu chỉ khi trung vị tỉ lệ WAPE < 1 **và** khoảng bootstrap 90% của hiệu WAPE không chứa 0. Báo cáo ghi theo từng nguồn, và **LSTM chỉ được khuyến nghị nếu tốt hơn SES theo nghĩa đó ở cả hai nguồn và không kém pipeline**; ngược lại mô hình triển khai vẫn là SES/pipeline và LSTM ghi là baseline học sâu "đã chạy, không thắng". Không đổi cấu hình LSTM/ARIMA sau khi xem panel D.

## Không chứng minh
M5 là hàng tạp hoá Mỹ, H&M là chuỗi Thuỵ Điển 2018–2020; không có dữ liệu thời trang Việt. EX02 không kiểm API ngoài và không đo chi phí tiền thật.
