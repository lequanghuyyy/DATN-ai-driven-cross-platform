# AI-01 · Căn cứ chọn mô hình và trả lời phản biện

**Đề xuất chọn LightGBM với mục tiêu Poisson để dự báo số bán kỳ vọng trong ngày tiếp theo. Hiệu chỉnh phân phối nhị thức âm NB2 để tính xác suất chạm các mức tồn.** Tên ngắn trên bảng kết quả là **LightGBM + NB2**.

## 1. Câu hỏi nghiên cứu

Với cùng thông tin có trước ngày dự báo, mô hình cây tăng cường có cải thiện dự báo số bán và xác suất số bán đạt một mức tồn so với trung bình trượt và hồi quy cho dữ liệu đếm không? Khi giữ nguyên quy tắc chọn chế độ tồn kho, mức cải thiện dự báo có giúp giảm bán vượt mà vẫn duy trì số lượng giao không?

H&M ghi nhận giao dịch bán theo mã hàng và ngày. Số bán quan sát được dùng làm đại diện cho nhu cầu. Khách muốn mua nhưng không đặt được khi hết hàng không xuất hiện trong dữ liệu. Xác suất số bán đạt mức tồn và xác suất hai kênh nhận bán trùng trong khoảng trễ là hai đại lượng khác nhau. Backend dùng dự báo cùng mức tồn, tỷ trọng kênh, độ trễ và trạng thái hôm trước để đề xuất chế độ.

## 2. Lý do chọn từng phương pháp trước khi xem kết quả

| Phương pháp | Câu hỏi đối chứng | Căn cứ |
|---|---|---|
| Mean7 làm trơn | Học từ nhiều biến có hơn một quy tắc chỉ dùng tuần vừa qua không? | [Hyndman & Athanasopoulos, mục 5.2](https://otexts.com/fpp3/simple-methods.html) giải thích vai trò của dự báo đơn giản. [Báo cáo M5, bản PDF trang 40, mục 4](https://statmodeling.stat.columbia.edu/wp-content/uploads/2021/10/M5_accuracy_competition.pdf#page=40) dùng trung bình trượt trong các đối chứng, xét cửa sổ 2–14 ngày. |
| Hồi quy Poisson | Mô hình hồi quy đơn giản dành cho số đếm có đủ tốt không? | Mỗi mã có thể bán 0, 1, 2… chiếc. Poisson có kỳ vọng và phương sai bằng nhau khi đã biết đầu vào. [UCLA, Poisson Regression](https://stats.oarc.ucla.edu/r/dae/poisson-regression/) mô tả mô hình và điều kiện sử dụng. |
| Hồi quy nhị thức âm NB2 | Có lợi khi cho phép lượng bán dao động lớn hơn mức Poisson dự kiến không? | [Ziel (2022), mục 2](https://arxiv.org/pdf/2107.06675#page=3) phân tích hiện tượng này trong dữ liệu bán lẻ M5. [Dạng NB2](https://www.statsmodels.org/stable/generated/statsmodels.genmod.families.family.NegativeBinomial.html) cho phép phương sai có điều kiện bằng μ + αμ². Nhiều ngày bán 0 tự nó chưa chứng minh có phân tán vượt mức. |
| LightGBM + NB2 | Khi giữ cùng 12 đặc trưng với hai hồi quy, học quan hệ phi tuyến và tương tác giữa các biến có cải thiện dự báo không? | [Ke và cộng sự (2017)](https://papers.nips.cc/paper_files/paper/2017/hash/6449f44a102fde848669bdd9eb6b76fa-Abstract.html) trình bày thuật toán cho dữ liệu lớn. [Báo cáo M5, bản PDF trang 22](https://statmodeling.stat.columbia.edu/wp-content/uploads/2021/10/M5_accuracy_competition.pdf#page=22) mô tả tổ hợp LightGBM đứng đầu phần thi độ chính xác bán lẻ. M5 dùng cấu hình khác nhóm. Đây là tiền lệ lựa chọn họ mô hình. |

**Vì sao 7 ngày và cộng 0,5?** Bảy ngày bao phủ mỗi thứ trong tuần một lần. Nhóm chọn (tổng bán 7 ngày + 0,5) / 7 để giữ kỳ vọng dương khi tuần trước không có đơn. Với phân phối Poisson có kỳ vọng bằng 0, mọi số bán dương đều có xác suất 0, khiến NLL vô hạn. [Báo cáo H&M, mục 2](../README.md) ghi nhận 37.408 lượt như vậy trong 56 ngày cuối. Cửa sổ và mức làm trơn là lựa chọn của nhóm. Trung bình thuần cũng được báo cáo để thấy ảnh hưởng của làm trơn.

**Vì sao NB2 có mặt ở hai dòng?** Hồi quy NB2 tự học số bán kỳ vọng qua hàm liên kết log. Ở dòng LightGBM, cây học số bán kỳ vọng μ bằng mục tiêu Poisson. Sau đó nhóm giữ nguyên μ và ước lượng một tham số phân tán α trên 28 ngày hiệu chỉnh của từng đợt. Trong [cả bốn đợt](README.md#từ-dự-báo-số-lượng-đến-xác-suất), với cùng μ từ cây, NB2 có NLL hiệu chỉnh thấp hơn Poisson. Nhóm không chạy hai mô hình học độc lập rồi lấy trung bình. Chênh lệch điểm xác suất trên test phản ánh toàn bộ phương pháp, gồm cả cách hiệu chỉnh.

## 3. Bằng chứng trên dữ liệu của nhóm

[Kết quả đánh giá dự báo](README.md) gồm 4 cửa sổ kiểm tra 56 ngày theo thứ tự thời gian, tổng cộng 20.859.823 lượt mã hàng theo ngày. Các phương pháp được chấm trên cùng các lượt. Mean7 chỉ cần 7 ngày, còn hai hồi quy và LightGBM cùng dùng 12 cột đầu vào.

| Phương pháp | MAE (chiếc) | WAPE | Brier | NLL |
|---|---:|---:|---:|---:|
| Mean7 làm trơn | 0,342393 | 79,57% | 0,016538 | 0,385143 |
| Hồi quy Poisson | 0,290380 | 67,48% | 0,015428 | 0,345527 |
| Hồi quy NB2 | 0,313007 | 72,74% | 0,015353 | 0,304650 |
| **LightGBM + NB2** | **0,264597** | **61,49%** | **0,014756** | **0,296006** |

Các chỉ số thấp hơn là tốt hơn. MAE và WAPE cùng dựa vào tổng sai số tuyệt đối, nên trên cùng tập kiểm tra chúng cho cùng thứ hạng. Brier đo chất lượng xác suất đạt các mức tồn giả định 1, 2, 3, 5, 10 và 12 chiếc. NLL đo xác suất gán cho số bán thực tế, phạt nặng khi phương pháp gán xác suất rất thấp cho kết quả đã xảy ra. [Kolassa (2016)](https://doi.org/10.1016/j.ijforecast.2015.12.004) phân tích hạn chế của chỉ số dự báo điểm đối với dữ liệu đếm bán lẻ và việc đánh giá cả phân phối dự báo.

LightGBM + NB2 dẫn đầu từng đợt trên các chỉ số đã chọn. So với phương pháp đứng thứ hai ở từng chỉ số, WAPE giảm 5,99 **điểm phần trăm** so với Poisson và Brier giảm 3,89% so với NB2. Trong nhóm mã có phát sinh bán gần đây, chênh lệch WAPE với Poisson còn 2,56 điểm phần trăm. Các kỳ test đã được xem trong nghiên cứu trước. Kết quả cho thấy tính nhất quán trên lịch sử H&M, chưa xác lập ưu thế trên shop mới hoặc ý nghĩa thống kê của mọi chênh lệch.

## 4. Giới hạn của quyết định chọn mô hình

- [Mô phỏng luật Go 734 ngày](../stock_mode_go/README.md) dùng hệ số quyết định 20, độ trễ 300 giây, không điều chuyển trong ngày. Trong bốn phương pháp dự báo, LightGBM + NB2 nhận bán vượt ít nhất (3.893 chiếc), còn Mean7 giao được nhiều nhất (27.125.232 chiếc). So với Mean7, LightGBM giảm 838 chiếc nhận vượt và giao ít hơn 4.077 chiếc. Tồn, giờ đặt và độ trễ là giả lập.
- [Phân tích độ nhạy](../cost_sensitivity/README.md) cho thấy nếu điểm thiệt hại bằng r nhân số chiếc nhận vượt cộng số chiếc giao hụt ròng, ở r = 3 Mean7 có điểm thấp nhất. LightGBM dẫn đầu bốn phương pháp khi r > 609/121, xấp xỉ 5,033. Ngưỡng này phụ thuộc cấu hình và cách tính mất bán. Xem [căn cứ chi phí](../cost_sensitivity/CAN_CU_CHI_PHI.md).
- [Phiên bản nghiên cứu](comparison.json) dùng 12 đặc trưng. [Phiên bản sẵn có trong sản phẩm](../../../../../apps/ai/models/sku24h_lgbm_hm.json) dùng 22. Để chứng minh tích hợp, nhóm cần triển khai đúng phiên bản đã đánh giá và kiểm tra dự báo trên cùng đầu vào, hoặc đánh giá lại bản 22 đặc trưng theo cùng quy trình. Không gán cho bản 22 đặc trưng các điểm của bản 12.

## 5. Câu trả lời gợi ý

“Nhóm muốn biết số bán kỳ vọng của từng mã ngày mai và xác suất số bán chạm mức tồn. Nhóm dùng trung bình 7 ngày làm mốc đơn giản, Poisson để mô hình hóa số đếm và hồi quy NB2 để kiểm tra tác dụng của việc cho phép phương sai lớn hơn trung bình. LightGBM được chọn để kiểm tra quan hệ phi tuyến trên cùng các đặc trưng. Sau bốn đợt đánh giá trên H&M, LightGBM kết hợp phân phối NB2 có sai số số lượng và sai số xác suất thấp nhất. Vì vậy nhóm chọn phương pháp này cho phần dự báo và đánh giá riêng hiệu quả chuyển tồn theo chi phí của shop.”

## 6. Tài liệu học thuật để trích dẫn

1. Hyndman, R. J., & Athanasopoulos, G. (2021). [Forecasting: Principles and Practice, 3rd ed., §5.2](https://otexts.com/fpp3/simple-methods.html). OTexts.
2. Ke, G. và cộng sự (2017). [LightGBM: A Highly Efficient Gradient Boosting Decision Tree](https://papers.nips.cc/paper_files/paper/2017/hash/6449f44a102fde848669bdd9eb6b76fa-Abstract.html). Advances in Neural Information Processing Systems 30.
3. Makridakis, S., Spiliotis, E., & Assimakopoulos, V. (2022). [M5 accuracy competition: Results, findings, and conclusions](https://doi.org/10.1016/j.ijforecast.2021.11.013). International Journal of Forecasting, 38(4), 1346–1364.
4. Ziel, F. (2022). [M5 competition uncertainty: Overdispersion, distributional forecasting, GAMLSS, and beyond](https://doi.org/10.1016/j.ijforecast.2021.09.008). International Journal of Forecasting.
5. Kolassa, S. (2016). [Evaluating predictive count data distributions in retail sales forecasting](https://doi.org/10.1016/j.ijforecast.2015.12.004). International Journal of Forecasting, 32(3), 788–803.
