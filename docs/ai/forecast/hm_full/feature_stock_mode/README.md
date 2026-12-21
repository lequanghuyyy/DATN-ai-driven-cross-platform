# H&M · Chuyển tồn chung và tồn riêng với bốn bộ đặc trưng LightGBM

Trong 734 ngày, **7 cột bán vượt ít nhất** trong bốn bộ. **27 cột chặn ít cơ hội nhất** khi kho còn hàng, nhưng chỉ ít hơn 22 cột 127 lượt trên gần 32 triệu yêu cầu. **22 cột giao nhiều nhất và đổi chế độ ít nhất**. Trong 224 ngày cuối, 22 cột chặn ít hơn 27 cột 895 lượt. Kết quả phụ thuộc vào mục tiêu và giai đoạn.

Dùng trực tiếp luật Go `stock_mode_cost_v2` tại `180ca63c`, hệ số 20, trễ 300 giây và không tự điều chuyển trong ngày. Kết quả là mô phỏng với giờ đặt và tồn giả lập. H&M không cung cấp số liệu bán vượt hay cơ hội bán bị mất thực tế trong dữ liệu dùng ở đây.

## Toàn kỳ từ 20/09/2018 đến 22/09/2020

Cùng 31.788.324 yêu cầu một chiếc cho mỗi chính sách, cùng thứ tự đơn, kênh, lịch nhập và tồn ban đầu.

| Chính sách | Bán vượt | Chặn khi còn hàng | Giao thành công | Hụt ròng | Đổi chế độ |
|:--|--:|--:|--:|--:|--:|
| 7 cột | 3.882 | 232.851 | 27.121.155 | 5.363 | 140.786 |
| 12 cột | 3.893 | 233.032 | 27.121.155 | 5.363 | 141.272 |
| 22 cột | 3.942 | 229.185 | 27.121.286 | 5.232 | 135.799 |
| 27 cột | 3.928 | 229.058 | 27.121.154 | 5.364 | 136.212 |
| Luôn chung | 5.887 | 0 | 27.126.518 | 0 | 0 |
| Luôn riêng | 0 | 3.452.741 | 26.993.957 | 132.561 | 0 |

- **Bán vượt** đếm số chiếc kênh đã nhận bán sau khi hết tồn vật lý, phải hủy.
- **Chặn khi còn hàng** đếm từng cơ hội mua bị từ chối khi kênh khách chọn cạn hạn mức nhưng kho vẫn còn hàng cho kênh kia. Một chiếc có thể làm nhiều lượt bị chặn rồi vẫn bán được sau đó.
- **Hụt ròng** bằng số chiếc luôn chung giao được trừ số chiếc nhánh đó giao được trong cùng cửa sổ. Không cộng lượt chặn vào hụt ròng.
- **Đổi chế độ** đếm cả hai chiều chung và riêng theo mã, không tính lần chia lại hạn mức khi vẫn giữ riêng.

Ví dụ với 22 cột, 27.121.286 giao thành công + 3.942 bán vượt + 229.185 chặn khi còn hàng + 4.433.911 từ chối khi kho hết = 31.788.324 yêu cầu.

### So sánh trực tiếp

Mỗi dòng lấy bộ đứng trước trừ bộ đứng sau. Số âm ở cột chặn nghĩa là giảm chặn, số dương ở cột giao là giao được nhiều hơn.

| So sánh | Bán vượt | Chặn khi còn hàng | Giao thành công | Hụt ròng | Đổi chế độ |
|:--|--:|--:|--:|--:|--:|
| 7 − 12 | -11 | -181 | 0 | 0 | -486 |
| 22 − 12 | +49 | -3.847 | +131 | -131 | -5.473 |
| 27 − 12 | +35 | -3.974 | -1 | +1 | -5.060 |
| 27 − 22 | -14 | -127 | -132 | +132 | +413 |
| 22 − 7 | +60 | -3.666 | +131 | -131 | -4.987 |

- **7 so với 12** giữ nguyên số giao, giảm 11 chiếc bán vượt, 181 lượt chặn và 486 lần đổi chế độ. Đây là hai cách biểu diễn thứ trên cùng sáu biến lịch sử.
- **Thêm 15 biến lịch sử** làm giảm lượt chặn nhưng tăng bán vượt ở cả hai cách mã hóa thứ. Từ 7 lên 22 cột giảm 3.666 lượt chặn, tăng 60 chiếc bán vượt và giao thêm 131 chiếc. Từ 12 lên 27 cột giảm 3.974 lượt chặn, tăng 35 chiếc bán vượt và giao ít hơn 1 chiếc.
- **27 so với 22** giảm 14 chiếc bán vượt và 127 lượt chặn. Tuy nhiên 27 cột có thêm 273 lượt từ chối khi kho hết, nên tổng số giao giảm 132 chiếc. Bộ 27 cũng đổi chế độ nhiều hơn 413 lần. Nếu ưu tiên số giao và ít thay đổi vận hành trên cả kỳ, 22 cột có lợi thế. Nếu chỉ xét hai chỉ tiêu bán vượt và chặn, 27 tốt hơn 22 trên toàn kỳ.
- **So với luôn chung**, 7 cột tránh 2.005 chiếc bán vượt (34,06%), giao ít hơn 5.363 chiếc. Với 22 cột các số tương ứng là 1.945 chiếc (33,04%) và 5.232 chiếc. Luôn chung giao nhiều nhất toàn kỳ, đồng thời bán vượt nhiều nhất.
- **So với luôn riêng**, 22 cột giao thêm 127.329 chiếc và giảm 3.223.556 lượt chặn, đổi lại có 3.942 chiếc bán vượt. Đối chứng riêng đạt 0 bán vượt nhờ giả định khóa hạn mức thành công.

## Tách cửa sổ thời gian

`all` gồm `cold` và `eligible`. `eligible` gồm `early` và `last224`. **Không cộng ba bảng tổng hợp**. Mỗi mã giữ tồn, lịch sử giao và chế độ khi qua đợt mới.

### Đủ lịch sử

Có 27.778.995 yêu cầu trên 48.378.167 lượt mã theo ngày sau 62 ngày khởi động và khi mã có ít nhất 7 ngày lịch sử. Bao gồm ngày không có tín hiệu bán và ngày hết tồn. Phần còn lại gồm 4.009.329 yêu cầu chưa đủ điều kiện, kể cả mã mới xuất hiện muộn. Cả bốn nhánh dùng chung ở phần này, giao 3.229.014 chiếc, bán vượt 696 chiếc và không chặn khi kho còn hàng.

| Chính sách | Bán vượt | Chặn khi còn hàng | Giao thành công | Hụt ròng | Đổi chế độ |
|:--|--:|--:|--:|--:|--:|
| 7 cột | 3.186 | 232.851 | 23.892.141 | 5.363 | 140.786 |
| 12 cột | 3.197 | 233.032 | 23.892.141 | 5.363 | 141.272 |
| 22 cột | 3.246 | 229.185 | 23.892.272 | 5.232 | 135.799 |
| 27 cột | 3.232 | 229.058 | 23.892.140 | 5.364 | 136.212 |
| Luôn chung | 5.191 | 0 | 23.897.504 | 0 | 0 |
| Luôn riêng | 0 | 2.694.869 | 23.919.206 | -21.702 | 0 |

Hụt ròng có thể âm trong một cửa sổ vì tồn đầu kỳ khác nhau. Khi chưa đủ lịch sử, luôn riêng giao ít hơn luôn chung 154.263 chiếc. Khi đã đủ lịch sử, luôn riêng giao nhiều hơn 21.702 chiếc nhờ mang tồn dư sang, nên cả kỳ vẫn hụt 132.561 chiếc.

### Bốn đợt cuối từ 12/02 đến 22/09/2020

Cùng 20.859.823 lượt mã theo ngày đủ điều kiện và 8.976.149 yêu cầu như [thí nghiệm dự báo](../feature_ablation/README.md). Lượt mã mới chưa đủ 7 ngày vẫn được mô phỏng trong toàn kỳ và nằm trong `cold`.

| Chính sách | Bán vượt | Chặn khi còn hàng | Giao thành công | Hụt ròng | Đổi chế độ |
|:--|--:|--:|--:|--:|--:|
| 7 cột | 752 | 62.080 | 7.741.979 | 1.020 | 39.535 |
| 12 cột | 763 | 61.851 | 7.741.959 | 1.040 | 39.374 |
| 22 cột | 769 | 61.537 | 7.741.824 | 1.175 | 38.366 |
| 27 cột | 763 | 62.432 | 7.741.797 | 1.202 | 38.372 |
| Luôn chung | 1.327 | 0 | 7.742.999 | 0 | 0 |
| Luôn riêng | 0 | 875.456 | 7.754.897 | -11.898 | 0 |

| So sánh | Bán vượt | Chặn khi còn hàng | Giao thành công | Hụt ròng | Đổi chế độ |
|:--|--:|--:|--:|--:|--:|
| 7 − 12 | -11 | +229 | +20 | -20 | +161 |
| 22 − 12 | +6 | -314 | -135 | +135 | -1.008 |
| 27 − 12 | 0 | +581 | -162 | +162 | -1.002 |
| 27 − 22 | -6 | +895 | -27 | +27 | +6 |
| 22 − 7 | +17 | -543 | -155 | +155 | -1.169 |

Trong 224 ngày này, 7 cột vừa bán vượt ít nhất vừa giao nhiều nhất trong bốn bộ. Bộ 22 chặn ít nhất và đổi chế độ ít nhất. Dù 27 cột có MAE, WAPE và NLL gộp thấp nhất trong thí nghiệm dự báo, khi áp dụng luật tồn kho bộ này chặn nhiều nhất trong bốn bộ ở cùng giai đoạn. Điểm dự báo và số đơn giao còn khác nhau vì quyết định phụ thuộc tồn, phân bổ hai kênh, độ phân tán và lịch sử giao của từng nhánh.

### Theo từng đợt 56 ngày

Mỗi ô ghi **chiếc bán vượt / lượt chặn khi còn hàng** trên các mã đủ lịch sử. Tám dòng đầu là `period_01` đến `period_08`. Bốn dòng cuối lần lượt là `feb_apr`, `apr_jun`, `jun_jul`, `jul_sep`.

| Đợt | Yêu cầu | 7 cột | 12 cột | 22 cột | 27 cột |
|:--|--:|--:|--:|--:|--:|
| 21/11/2018 – 15/01/2019 | 2.253.430 | 433 / 20.911 | 430 / 20.723 | 436 / 20.595 | 435 / 20.038 |
| 16/01/2019 – 12/03/2019 | 2.163.936 | 256 / 15.487 | 259 / 15.499 | 260 / 15.259 | 265 / 15.217 |
| 13/03/2019 – 07/05/2019 | 2.528.862 | 328 / 21.589 | 325 / 21.446 | 328 / 21.440 | 326 / 21.369 |
| 08/05/2019 – 02/07/2019 | 3.091.666 | 423 / 31.133 | 419 / 31.230 | 426 / 30.920 | 426 / 31.111 |
| 03/07/2019 – 27/08/2019 | 2.712.923 | 244 / 22.012 | 245 / 22.120 | 249 / 20.978 | 251 / 21.684 |
| 28/08/2019 – 22/10/2019 | 2.112.775 | 305 / 18.208 | 308 / 18.410 | 318 / 17.482 | 312 / 17.826 |
| 23/10/2019 – 17/12/2019 | 1.972.913 | 255 / 25.613 | 256 / 25.947 | 262 / 25.730 | 264 / 23.922 |
| 18/12/2019 – 11/02/2020 | 1.966.341 | 190 / 15.818 | 192 / 15.806 | 198 / 15.244 | 190 / 15.459 |
| 12/02/2020 – 07/04/2020 | 1.911.008 | 115 / 11.688 | 118 / 11.489 | 118 / 11.461 | 117 / 11.837 |
| 08/04/2020 – 02/06/2020 | 2.277.911 | 171 / 13.181 | 174 / 13.130 | 173 / 13.113 | 172 / 13.294 |
| 03/06/2020 – 28/07/2020 | 2.768.148 | 270 / 21.882 | 276 / 21.954 | 276 / 21.479 | 277 / 21.840 |
| 29/07/2020 – 22/09/2020 | 2.019.082 | 196 / 15.329 | 195 / 15.278 | 202 / 15.484 | 197 / 15.461 |

Bộ 27 bán vượt ít hơn bộ 22 ở 7/12 đợt, bằng ở 1 đợt và nhiều hơn ở 4 đợt. Bộ 27 chỉ chặn ít hơn trong 5/12 đợt. Tám đợt đầu bộ 27 giảm 1.022 lượt chặn so với 22, trong đó riêng 23/10–17/12/2019 đã giảm 1.808 lượt. Bốn đợt cuối bộ 27 lại tăng 895 lượt. Chênh lệch 127 lượt trên cả kỳ do bù trừ giữa các đợt.

[CSV kết quả](comparison.csv) có đủ 102 dòng cho 6 chính sách và 17 cửa sổ, gồm cả hai chiều chuyển, số ngày theo mã dùng riêng khi có hàng và số từ chối khi kho hết. [CSV chênh lệch](differences.csv) có 85 dòng, lấy `alternative` trừ `baseline`. Các trường `loss_*` giữ để đối chiếu báo cáo trước, dùng 3 lần bán vượt cộng **một trong hai** đại lượng hụt ròng hoặc chặn. Đây chỉ là điểm đánh giá giả định, tách biệt với hệ số 20 của Go.

## Cách mô phỏng

### Bốn nguồn dự báo LightGBM

Cả bốn nhánh dùng LightGBM với mục tiêu Poisson để dự báo số chiếc kỳ vọng μ trong 24 giờ. Dùng phân phối NB2 có phương sai μ + αμ², α hiệu chỉnh riêng theo từng đợt. Giữ đúng [cách tạo đầu vào và huấn luyện](../feature_ablation/README.md).

| Cột | Lịch sử | Thứ |
|--:|:--|:--|
| 7 | 6 biến cơ sở | Số 0–6 |
| 12 | 6 biến cơ sở | 6 chỉ báo, thứ hai làm mốc |
| 22 | 21 biến lịch sử | Số 0–6 |
| 27 | 21 biến lịch sử | 6 chỉ báo, thứ hai làm mốc |

Sáu biến cơ sở dùng chuẩn hóa từ train từng đợt. Nhóm 15 biến bổ sung gồm các độ trễ 2–6, trung bình 14 ngày và cùng thứ, độ lệch chuẩn, cực đại, tần suất bán, thời gian từ lần bán cuối, xu hướng và trung bình trọng số mũ. Trong mô phỏng, **mỗi nhánh chỉ đọc số chiếc chính nhánh đó đã giao đến hết ngày t−1**, cộng thứ của ngày t. Không dùng số yêu cầu hôm nay để dự báo hoặc chia hạn mức. Khi một nhánh chặn mua, lịch sử giao và dự báo sau đó có thể khác các nhánh còn lại.

Dùng 62 ngày khởi động, sau đó 12 đợt 56 ngày liên tiếp từ 21/11/2018 đến 22/09/2020. Dữ liệu để ước lượng mô hình là số bán H&M trước từng đợt. Mỗi lần mở rộng train từ ngày đích 27/09/2018 đến trước 28 ngày validation liền kề đợt. Chọn tối đa 240 cây theo Poisson NLL validation rồi hiệu chỉnh α theo NLL trên cùng validation. Không lấy dữ liệu tương lai để chọn. Lịch và mã băm chi tiết nằm trong [results.json](results.json).

Đã dùng lại 16 model ở 4 đợt cuối từ [feature_ablation](../feature_ablation/results.json) và 8 model 12 cột ở 8 đợt đầu từ [simulation_four](../simulation_four/results.json). Đã huấn luyện thêm 24 model 7, 22 và 27 cột cho 8 đợt đầu với cùng cấu hình. Không bỏ dòng để thay tập huấn luyện. Các quan sát trùng được gộp có trọng số theo [quy trình cũ](../feature_ablation/README.md). LightGBM dùng tối đa 5 triệu nhóm để dựng biên chia, sau đó học trên toàn bộ nhóm.

### Cùng luật Go và cùng luồng yêu cầu

- Dùng trực tiếp [AdviseStockMode và SplitQuota](../../../../../apps/api/internal/modules/ai/stock_mode.go) cùng [skuSalesShares](../../../../../apps/api/internal/modules/ai/sku_transfer.go) tại `180ca63cee082b89f23b29eb048a04221c178e99` qua [bộ gọi thử nghiệm](../stock_mode_go/bridge_test.go). Kiểm tra điều kiện theo [buildStockModeAdvice](../../../../../apps/api/internal/modules/ai/stock_mode_service.go) với hai listing ổn định. Chưa qua 62 ngày hoặc mã chưa có 7 ngày lịch sử thì dùng chung. Không giao được chiếc nào trong tối đa 28 ngày trước cũng dùng chung. Sau đó mới xét hết hàng để giữ chế độ hiện tại.
- Mỗi sáng, với mã đủ điều kiện và có hàng, Go tính 20 lần số chiếc dự kiến nhận vượt khi dùng chung trừ số chiếc dự kiến mất bán khi chia riêng. Chia riêng nếu chênh lệch trên 0,001 từ chế độ chung hoặc trên −0,001 từ chế độ riêng. Hệ số giờ cao điểm 2. Độ trễ đơn 300 giây, không có mẫu p95 nên cộng 0 giây. Giả định áp dụng thành công hằng ngày nên chế độ hiện tại trùng khuyến nghị trước.
- Tồn chung hiển thị toàn bộ ngân sách trên cả hai kênh, trừ ngay ở kênh nhận và sau 300 giây ở kênh kia. Tồn riêng chia lại mỗi sáng theo tỷ trọng giao của từng kênh trong tối đa 28 ngày qua, trọng số giảm một nửa sau 7 ngày, cộng 0,5 mỗi kênh. Khi đủ 2 chiếc cấp tối thiểu 1 chiếc mỗi kênh, chia phần còn lại theo phần dư lớn nhất. Hòa ưu tiên kênh 1. Đối chứng luôn riêng bắt đầu ngay từ ngày đầu, khi thiếu dữ liệu thì chia theo tỷ trọng 50/50. **Không tự điều chuyển trong ngày** ở bất kỳ nhánh nào.
- [H&M](../README.md) có 105.542 mã, trong đó 104.547 mã có giao dịch. Mỗi dòng được phát lại như một yêu cầu mua một chiếc, giữ mã, ngày và kênh. Kênh 1 có 9.408.462 yêu cầu, kênh 2 có 22.379.862. Giờ đặt giả lập phân bố đều trong 12 giờ, xáo thứ tự kênh theo lượng đã thấy với seed 19830921 cộng chỉ số mã. Mọi nhánh nhận đúng cùng các sự kiện.
- [Sổ nhập chung và quy tắc giao](../stock_mode_go/replay.py) khởi tạo 4 chiếc khi mã xuất hiện. Mỗi hai ngày, nhập lượng thiếu của sổ tham chiếu tới mục tiêu 3 ngày theo nhu cầu H&M trung bình tối đa 28 ngày trước, làm tròn lên, tối thiểu 2 chiếc. Tất cả nhánh nhận cùng lượng nhập, mang tồn dư và trạng thái qua từng đợt.

### Phạm vi diễn giải

Đây là mô phỏng hồi cứu trên một lịch nhập, một độ trễ và một seed. Số bán quan sát làm đại diện cho yêu cầu mua. Không biết tồn thật, giờ đặt thật, khách quay lại, lỗi API hay thời gian xử lý đơn bị giữ. Giả định hủy phần nhận vượt, không giao bù và không chặn đồng bộ qua đêm. Các đợt đã được xem trước, nhiều mã xuất hiện ở nhiều đợt. Không kết luận có ý nghĩa thống kê hay quy đổi lượt chặn thành doanh thu mất.

[Ứng dụng](../../../stock-mode/README.md) mặc định chỉ đưa khuyến nghị, có cơ chế chọn nguồn dự báo và dự phòng. Nghiên cứu cố định từng nguồn LightGBM, mô phỏng áp dụng mỗi sáng và không chạy luồng duyệt, tích hợp sàn hoặc cập nhật kho thật. Ngay cả bộ 22 cột ở đây cũng chuẩn hóa thêm sáu biến và dùng α cố định theo đợt, trong khi service sử dụng độ phân tán phụ thuộc μ.

## Kiểm tra và tái lập

- [prepare_models.py](prepare_models.py) kiểm tra SHA-256 của tám tệp Parquet, ma trận số bán và ma trận kênh 1. Kiểm tra thứ tự mã, ngày xuất hiện đầu tiên, lịch train, validation và test, số dòng trước gộp, tổng số chiếc và các tệp cây. Mỗi model có SHA-256 và α trong [results.json](results.json).
- [simulate_features.py](simulate_features.py) đối chiếu mã Go, test và bộ dữ liệu chuẩn với commit đã nêu, biên dịch bằng Go test overlay rồi chạy 369 ca chuẩn và 2.048 ca đối chiếu với dịch vụ. Trong từng lô kiểm tra hạn mức, số giao theo kênh và tồn không âm. Với từng mã, tồn cuối trừ tồn cuối của luôn chung phải bằng số giao hụt ròng của mã đó. Toàn bộ trường kết quả của 12 cột, luôn chung và luôn riêng trùng với [lần chạy trước](../stock_mode_go/results.json) ở cả 9 cửa sổ có sẵn.
- [audit.py](audit.py) kiểm tra lại bằng [hàm đặc trưng sản phẩm](../../../../../apps/ai/forecast/sku24h/features.py), cách đóng gói đầu vào Go độc lập và sổ đơn theo sự kiện trên 6 mã với 70.087 yêu cầu mỗi chính sách. Kiểm tra bổ sung này dùng để so từng bộ đếm với chương trình chạy lô. Các bảng chính luôn dùng toàn bộ dữ liệu. Chương trình cũng đối chiếu tổng các đợt, đọc lại hai CSV và lưu mã băm vào [checks.json](checks.json).

Dùng Python 3.12 với [các phiên bản thư viện đã cố định](../lightgbm_walk/requirements.txt), Go theo [go.mod](../../../../../apps/api/go.mod) và [cache H&M](../README.md) gồm cả `channel1.npy`. Cần 12 model 12 cột theo [lightgbm_walk](../lightgbm_walk/README.md) và [simulation_four](../simulation_four/README.md), cùng 16 model theo [feature_ablation](../feature_ablation/README.md). Bốn tệp 12 cột cho giai đoạn cuối của hai nghiên cứu có cùng SHA-256. Lượt này chỉ dùng một bản mỗi đợt để dự báo. Chạy từ gốc worktree.

```powershell
$ai = 'D:/DATNCNTT/DATT-ai-driven-cross-platform/apps/ai'
$py = "$ai/.venv-ai12/Scripts/python.exe"
$env:HM_CACHE = "$ai/results/hm_all"
$env:OPENBLAS_NUM_THREADS = '1'
$env:MKL_NUM_THREADS = '1'
$env:OMP_NUM_THREADS = '4'
$dir = 'docs/ai/forecast/hm_full/feature_stock_mode'
foreach ($script in 'prepare_models.py','simulate_features.py','audit.py') {
    & $py -B -u "$dir/$script"
    if ($LASTEXITCODE) { throw "$script failed" }
}
```

Model mới, tệp thực thi Go, dữ liệu trung gian và tiến độ nằm trong `apps/ai/results/hm_all/feature_stock_mode/` của worktree, được Git bỏ qua. Các lượt huấn luyện chạy tuần tự. Khi chạy lại cùng cấu hình, chương trình kiểm tra model đã lưu và tiếp tục theo từng lô tối đa 6.144 mã. Dùng cache thí nghiệm mới nếu muốn tính lại từ đầu.
