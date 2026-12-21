# AI-01 · Căn cứ chọn đặc trưng và giới hạn dữ liệu H&M

## Kết luận về phạm vi

**Có thể dùng hai bộ đầu vào để nghiên cứu dự báo số chiếc bán quan sát được của từng mã hàng trong ngày tiếp theo.** Cần đánh giá thực nghiệm trước khi kết luận nhóm biến bổ sung cải thiện dự báo. Muốn xác định nhu cầu không bị giới hạn bởi tồn kho, mức tăng do Flash Sale hoặc số đơn bán vượt thực tế còn phải có dữ liệu khác.

Đơn vị phân tích là một cặp mã hàng và ngày. [Dữ liệu H&M](https://www.kaggle.com/competitions/h-and-m-personalized-fashion-recommendations/data) trong dự án gồm ngày, khách hàng, mã hàng, giá giao dịch và mã kênh. [Bước chuẩn bị](../prepare.py) quy ước mỗi dòng là một chiếc, gộp hai kênh theo ngày, tính từ ngày bán đầu tiên và giữ cả ngày không bán. Danh mục không có cột kích cỡ. Cần nói rõ đây là dự báo theo article_id, chưa tách được từng size. H&M không cho phép tái tạo tùy ý một khoảng 24 giờ bắt đầu giữa ngày.

## 1. Những tín hiệu có thể kiểm tra ngay

Tôi đối chiếu mã băm ma trận với [kết quả nghiên cứu](comparison.json) và đếm lại 224 ngày kiểm tra. Chỉ xét các mã có ít nhất 7 ngày lịch sử. Cửa sổ nhìn lại tối đa 28 ngày, chỉ đến hết ngày trước ngày dự báo.

| Lịch sử trước ngày dự báo | Lượt mã hàng theo ngày | Lượt ngày đích có bán | Tỷ lệ có bán | Số chiếc bán ngày đích |
|---|---:|---:|---:|---:|
| Có ít nhất một ngày bán | 6.326.007 | 1.992.665 | 31,50% | 8.930.991 |
| Không ghi nhận bán | 14.533.816 | 39.636 | 0,27% | 45.158 |
| Toàn bộ | 20.859.823 | 2.032.301 | 9,74% | 8.976.149 |

Khoảng 90,26% lượt ngày đích không ghi nhận bán. Lịch sử gần đây giúp phân biệt hai nhóm có tỷ lệ phát sinh bán rất khác nhau. Chênh lệch mô tả này chưa đo mức cải thiện khi thêm từng biến. Nhóm không bán gần đây có thể chứa mã ngừng kinh doanh hoặc hết hàng. Không dùng tên “không có nhu cầu” để gọi nhóm này.

Theo [bảng kết quả H&M](README.md), WAPE của LightGBM 12 cột thấp hơn Poisson 5,99 điểm phần trăm trên toàn bộ và 2,56 điểm phần trăm trên nhóm có bán gần đây. Do 99,50% số chiếc được bán thuộc nhóm thứ hai, nên trình bày cả hai kết quả. Không dùng tỷ lệ dự đoán đúng các ngày bằng 0 làm kết luận về hiệu quả.

## 2. Lý do đưa các biến vào thí nghiệm

[Bộ 12 cột](../design.py) gồm 6 biến số và 6 chỉ báo thứ trong tuần. [Bộ 22 cột](../../../../../apps/ai/forecast/sku24h/features.py) giữ 6 biến số, bổ sung 15 biến tính từ lịch sử và thay 6 chỉ báo bằng 1 số chỉ thứ. Số cột khác số nguồn dữ liệu độc lập.

| Nhóm | Biến của dự án | Giả thuyết và giới hạn |
|---|---|---|
| Mức bán | log_mean7, log_mean14, log_mean28 | So sánh nhịp bán gần đây với nền dài hơn. Cửa sổ ngắn phản ứng nhanh nhưng dễ bị tác động bởi một ngày đột biến. |
| Bán trễ và lịch tuần | log_lag1 đến log_lag7, log_same_wd, weekday hoặc dow1 đến dow6 | Tách mẫu bán sát ngày dự báo khỏi chu kỳ thứ trong tuần. Trung bình cùng thứ có tối đa bốn quan sát, chỉ một nếu lịch sử ngắn. |
| Tần suất và gián đoạn | share_sold28, nz7, days_since_sale | Phân biệt hai mã bán cùng tổng số chiếc nhưng một mã bán rải đều và một mã dồn vào một ngày. Khi không thấy lượt bán, days_since_sale bị giới hạn bởi độ dài cửa sổ. |
| Độ biến động | log_std7, log_std28, log_max7, log_max28 | Kiểm tra liệu các đỉnh và sự phân tán trong quá khứ giúp dự báo ngày sau. Các biến này nhạy với ngoại lệ và không báo trước một chiến dịch mới. |
| Thay đổi gần đây | trend, log_ewm | So sánh hai tuần liền kề và ưu tiên ngày gần. Mã hiện tại đặt trend bằng 0 nếu chưa đủ 14 ngày. Trọng số giảm một nửa sau 7 ngày là lựa chọn thiết kế. |
| Lượng lịch sử khả dụng | log_periods | Phản ánh số ngày dùng trong tính toán, từ 7 đến 28. Khi đủ 28 ngày, biến này không còn thể hiện tuổi thật của sản phẩm. |

**Tài liệu đối chiếu.** Sprangers và cộng sự (2024), [Hierarchical forecasting at scale](https://doi.org/10.1016/j.ijforecast.2024.02.006), [bản thảo, bảng B.7 trang 17](https://staff.fnwi.uva.nl/m.derijke/wp-content/papercite-data/pdf/sprangers-2023-hierarchical-arxiv.pdf#page=17) dùng các độ trễ 1–7 ngày, trung bình 7 và 28 ngày, thứ, biến lịch, giá và thời gian bán trên M5. Bài này không xác nhận nguyên bộ 22 cột của nhóm.

Pennings, van Dalen và van der Laan (2017), [Exploiting elapsed time for managing intermittent demand for spare parts](https://doi.org/10.1016/j.ejor.2016.09.017), nghiên cứu thời gian từ lần phát sinh nhu cầu gần nhất trong ngành phụ tùng. Đây là cơ sở để thử biến trên hàng thời trang. [Hyndman và Athanasopoulos, chương 8](https://otexts.com/fpp3/exponential-smoothing.html) trình bày nguyên lý giảm trọng số theo thời gian. [Ví dụ kỹ thuật của scikit-learn](https://scikit-learn.org/stable/auto_examples/applications/plot_time_series_lagged_features.html) minh họa cách dịch chuỗi trước khi lấy trung bình và cực đại trượt để tránh dùng tương lai. Cửa sổ, cách làm trơn, biến xu hướng và cực trị cụ thể đều cần kiểm chứng trên H&M.

## 3. Những giới hạn có thể thay đổi kết luận

| Dữ liệu | Ảnh hưởng | Cách xử lý trung thực |
|---|---|---|
| Tồn khả dụng, thời điểm hết/nhập hàng, tình trạng đang niêm yết | Không biết doanh số thấp vì cầu thấp, hết hàng hay ngừng bán. Trong ví dụ đơn giản không nhập thêm, số giao bằng giá trị nhỏ hơn giữa cầu và tồn. Bán 3 khi chỉ có 3 chiếc có thể tương ứng với nhu cầu 3 hoặc 30. | Xác định mục tiêu là số bán quan sát. Tại shop, lưu thời gian còn hàng và trạng thái niêm yết. Tách hoặc mô hình hóa các kỳ hết hàng. Đưa tồn hiện tại vào bước quyết định không khắc phục được thiếu hụt lịch sử. |
| Giá dự kiến, khuyến mãi và Flash Sale | Có giá giao dịch đã xảy ra nhưng thiếu lịch giá, thời gian chạy và thông tin chương trình đã biết trước. Dễ bỏ sót đợt tăng bất thường. | Có thể thử giá trễ, biến lịch và nhóm sản phẩm ngay trên H&M. Không dùng giá giao dịch của ngày đích hoặc gắn nhãn Flash Sale từ chính lượng bán ngày đó để dự báo trước. |
| Giờ đặt và lịch sử đồng bộ | Hai kênh có cùng tổng bán trong ngày có thể có đơn cách nhau vài giây hoặc nhiều giờ. Không thể nhận diện mức trùng bán trong cửa sổ 300 giây từ tổng ngày. | Gọi kết quả vận hành là mô phỏng có điều kiện. Đo thời điểm nhận đơn, trừ kho, đẩy tồn và xác nhận từng kênh trên hệ thống thật. |
| Số đơn hủy vì hết hàng và nhu cầu bị chặn | Không có nhãn để kiểm tra trực tiếp thiệt hại nghiệp vụ. Người bị chặn có thể quay lại hoặc mua sản phẩm khác. | Tách số bán vượt, lượt bị chặn và giao hụt ròng. Ghi nguyên nhân hủy, số chiếc và các sự kiện mất bán quan sát được. |
| Mã theo kích cỡ, sản phẩm mới và kênh | H&M có mã kênh, nhưng dự báo hiện tại gộp hai kênh. Mã chưa đủ 7 ngày không được đánh giá. | Giới hạn kết luận ở cấp mã hàng đủ lịch sử. Đánh giá riêng hàng mới và biến thể size khi có nguồn phù hợp. |

Conlon và Mortimer (2013), [Demand Estimation under Incomplete Product Availability](https://doi.org/10.1257/mic.5.4.1), cho thấy bỏ qua thay đổi khả năng cung ứng có thể làm lệch ước lượng nhu cầu. Sachs và Minner (2014), [The data-driven newsvendor with censored demand observations](https://doi.org/10.1016/j.ijpe.2013.04.039), nghiên cứu nhu cầu không quan sát hết trong bán lẻ. Ma, Fildes và Huang (2016), [nghiên cứu thông tin khuyến mãi cấp SKU](https://doi.org/10.1016/j.ejor.2015.08.029), cho thấy giá trị tiềm năng của biến khuyến mãi. Không thể chuyển trực tiếp mức cải thiện của họ sang H&M. [Nguyên tắc dự báo trước thời điểm xảy ra](https://otexts.com/fpp3/forecasting-regression.html) chỉ cho phép dùng thông tin đã có lúc dự báo.

## 4. Thiết kế thí nghiệm đề xuất, chưa huấn luyện mới

1. Giữ nguyên dữ liệu và lịch chia theo thời gian. Chỉ dùng dữ liệu trước ngày đích. Dùng Mean7 làm chuẩn đơn giản, giữ Poisson và NB2 để đối chiếu. Dự báo phân phối cần đánh giá cả NLL và Brier tại các ngưỡng tồn đã quy định trước, bên cạnh MAE và WAPE.
2. Với LightGBM, so sánh theo hai yếu tố. Bộ cơ sở có 6 biến lịch sử, bộ mở rộng có 21. Khi dùng 6 chỉ báo thứ, tổng số cột lần lượt là 12 và 27. Khi dùng 1 số chỉ thứ, tổng là 7 và 22. So sánh 12 với 27 hoặc 7 với 22 để cô lập tác dụng của biến bổ sung. So sánh 12 với 22 đánh giá hai cấu hình trọn gói. Không diễn giải chênh lệch đó là do riêng 15 biến mới.
3. Cố định hoặc cân bằng ngân sách tinh chỉnh, cùng đầu ra, quy tắc hiệu chỉnh phân phối, tập mã, thời điểm và chính sách xử lý thiếu lịch sử. Gỡ từng nhóm biến và huấn luyện lại để kiểm tra đóng góp tăng thêm. Giữ cách mã hóa thứ bằng 6 chỉ báo cho hồi quy nếu dùng hồi quy đối chiếu. Không cần ép mọi thuật toán có cùng số cột hay huấn luyện lại mọi mô hình cho mọi tổ hợp.
4. Nếu ưu tiên chuyển tồn, báo cáo sai số trên mã đang bán và xác suất chạm tồn ở nhóm tồn thấp, rồi mô phỏng cùng luật Go. Định trước tiêu chí, báo cáo chênh lệch từng đợt, tránh coi 20,86 triệu lượt là các quan sát độc lập. Đánh giá bất định bằng cách lấy mẫu lại theo cụm sản phẩm hoặc khối thời gian, nêu rõ nguồn bất định đang xét. Không gọi một chênh lệch là có ý nghĩa thống kê khi chưa kiểm định.
5. Các kỳ H&M đã xem kết quả. Gọi phân tích bổ sung là so sánh hồi cứu. Để xác nhận trên shop, thu thêm một giai đoạn chưa dùng để chọn mô hình, có dữ liệu tồn và chương trình bán hàng. Dữ liệu giả chỉ hỗ trợ kiểm tra kịch bản.

## 5. Tái lập bảng mô tả

Chạy từ gốc checkout có bộ đệm H&M đã chuẩn bị. Đoạn này chỉ đọc ma trận, không huấn luyện.

```python
from pathlib import Path
import numpy as np

cache = Path("apps/ai/results/hm_all")
q = np.load(cache / "q.npy", mmap_mode="r")
first = np.load(cache / "meta.npz")["first"].astype(int)
counts = np.zeros((2, 3), dtype=np.int64)
for t in range(510, 734):
    ok = t - first >= 7
    recent = q[:, t-28:t].sum(axis=1) > 0
    for j, group in enumerate((recent, ~recent)):
        y = q[ok & group, t]
        counts[j] += [y.size, np.count_nonzero(y), y.sum()]
assert counts.sum(axis=0).tolist() == [20859823, 2032301, 8976149]
print(counts)
```
