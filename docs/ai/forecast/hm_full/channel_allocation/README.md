# Phân bổ tồn riêng theo dự báo từng mã hàng trên từng kênh H&M

**Trong kịch bản trễ 5 phút, nên giữ cách chia theo tỷ trọng 28 ngày có trọng số nếu ưu tiên số chiếc giao được và ít thao tác cấp lại hạn mức.** NB2 chặn ít hơn 9.835 yêu cầu lúc kho còn hàng, nhưng chỉ giao thêm 99 chiếc. Khoảng tin cậy của chênh lệch số giao bao gồm 0. Số lần phải điều chuyển trong ngày tăng 11.648, số lượt phải dịch hạn mức cũ khi chia lại đầu ngày tăng 1.162.955.

## 1. So sánh trên toàn bộ 734 ngày

Các phương án đều dùng tồn riêng và được chuyển cả chiếc cuối với cùng độ trễ. Số lượng tính theo chiếc, mỗi lượt chuyển trong ngày chuyển một chiếc. Cách chia có trọng số kế thừa thí nghiệm trước, còn tỷ trọng thuần là đối chứng bổ sung. Hụt ròng tính so với mức 27.126.518 chiếc giao được nếu mọi kênh truy cập cùng tồn vật lý tức thì.

| Cách chia | Giao thành công | Chặn khi còn | Hụt ròng | Điều chuyển trong ngày | Nhận vượt |
| --- | ---: | ---: | ---: | ---: | ---: |
| Tỷ trọng 28 ngày có trọng số | 27.112.968 | 328.800 | 13.550 | 3.285.891 | 0 |
| Mean7 | 27.112.485 | 322.188 | 14.033 | 3.317.718 | 0 |
| Poisson Regression | 27.113.030 | 320.639 | 13.488 | 3.292.699 | 0 |
| Negative Binomial (NB2) | 27.113.067 | 318.965 | 13.451 | 3.297.539 | 0 |
| Tỷ trọng 28 ngày thuần | 27.112.138 | 353.784 | 14.380 | 3.461.641 | 0 |

**Không có bán vượt** vì mô phỏng khóa quyền bán ở kênh nguồn trước khi cấp ở đích. Đây là tính chất của cơ chế giữ hạn mức. Chưa kiểm chứng khả năng giữ đúng điều kiện này khi tích hợp API thật.

- So với tỷ trọng có trọng số, NB2 giảm 2,99% số lượt bị chặn khi còn hàng. Nhưng số bị từ chối khi hết kho lại tăng từ 4.346.556 lên 4.356.292, tức thêm 9.736. Do tổng yêu cầu cố định, phần giao tăng ròng là 9.835 − 9.736 = 99 chiếc.
- Trên 104.547 mã có giao dịch, NB2 giao thêm tổng cộng 975 chiếc ở 809 mã, giao ít đi 876 chiếc ở 759 mã và giao đúng bằng đối chứng ở 102.979 mã.
- Nếu so với **tỷ trọng 28 ngày thuần**, NB2 giao thêm 929 chiếc, Poisson thêm 892 và Mean7 thêm 347. Chỉ riêng việc chuyển từ tỷ trọng thuần sang tỷ trọng có trọng số đã tăng 830 chiếc. Chọn đối chứng ảnh hưởng trực tiếp đến cách diễn giải lợi ích.
- Số giao tăng của NB2 chủ yếu đến từ kênh 2. So với cách chia có trọng số, kênh 2 giao thêm 3.040 chiếc trong khi kênh 1 giảm 2.941 chiếc. Không thể kết luận cả hai kênh đều hưởng lợi.

| Cách chia | Giao kênh 1 | Giao kênh 2 | Chặn kênh 1 | Chặn kênh 2 | Từ chối do hết kho |
| --- | ---: | ---: | ---: | ---: | ---: |
| Tỷ trọng 28 ngày có trọng số | 8.370.510 | 18.742.458 | 119.301 | 209.499 | 4.346.556 |
| Mean7 | 8.372.094 | 18.740.391 | 115.049 | 207.139 | 4.353.651 |
| Poisson Regression | 8.367.183 | 18.745.847 | 121.919 | 198.720 | 4.354.655 |
| Negative Binomial (NB2) | 8.367.569 | 18.745.498 | 121.153 | 197.812 | 4.356.292 |
| Tỷ trọng 28 ngày thuần | 8.371.898 | 18.740.240 | 125.458 | 228.326 | 4.322.402 |

## 2. Chi phí điều chuyển

| Cách chia | Lượt chia lại cần dịch tồn cũ | Số chiếc cần dịch | Chặn lúc đang chuyển | Chặn khi đầu ngày có 1 chiếc |
| --- | ---: | ---: | ---: | ---: |
| Tỷ trọng 28 ngày có trọng số | 1.161.399 | 1.982.832 | 122.759 | 45.750 |
| Mean7 | 1.481.557 | 2.666.410 | 115.080 | 46.505 |
| Poisson Regression | 2.056.479 | 4.431.156 | 116.088 | 43.762 |
| Negative Binomial (NB2) | 2.324.354 | 4.551.468 | 114.214 | 43.512 |
| Tỷ trọng 28 ngày thuần | 1.072.265 | 1.876.676 | 141.357 | 52.621 |

Một lượt chia lại cần dịch tồn cũ là một cặp mã hàng và ngày mà hạn mức mục tiêu đòi hỏi phải rút bớt quyền bán còn lại của một kênh, kể cả khi đã dành toàn bộ hàng vừa nhập cho kênh cần thêm. Đây là mức dịch chuyển tối thiểu theo kế hoạch, có thể thực hiện theo lô. Số lần chia lại là đại lượng để đánh giá tần suất thay đổi. Mô phỏng coi việc chia đầu ngày hoàn tất trước khi khách đến, chưa gán giá tiền hoặc độ trễ API cho bước này.

## 3. Kết quả dự báo và kết quả vận hành

Trên 48.378.167 lượt mã hàng theo ngày có đủ lịch sử, [kiểm tra dự báo](forecast_eval.py) dùng chung lịch sử H&M quan sát của hai kênh. Brier ở đây đo **kênh khách mua**, khác với sự kiện chạm tồn ở nghiên cứu trước. Với tỷ lệ dự báo cho kênh 1 là p, mỗi chiếc mua ở kênh 1 có điểm (1 − p)², kênh 2 có điểm p². Tính trung bình trên 27.778.995 chiếc. WAPE là tổng sai số tuyệt đối của số lượng chia tổng lượng bán. Hai đối chứng tỷ trọng chỉ dự báo tỷ lệ. Cả hai chỉ số càng thấp càng tốt.

| Cách chia | Brier kênh mua | WAPE kênh 1 | WAPE kênh 2 | WAPE chung |
| --- | ---: | ---: | ---: | ---: |
| Tỷ trọng 28 ngày có trọng số | 0,116546 | – | – | – |
| Mean7 | 0,117847 | 113,65% | 89,44% | 96,74% |
| Poisson Regression | 0,112566 | 78,81% | 77,13% | 77,64% |
| Negative Binomial (NB2) | 0,112672 | 81,43% | 83,30% | 82,73% |
| Tỷ trọng 28 ngày thuần | 0,123020 | – | – | – |

Poisson dự báo tỷ lệ và lượng bán tốt nhất theo hai thước đo trên. NB2 có số lượt bị chặn thấp nhất ở kịch bản 5 phút. Phân bổ còn chịu quy tắc giữ một chiếc mỗi kênh, làm tròn số nguyên, khả năng chuyển lại sau bán và lịch sử riêng của mỗi phương án.

### Riêng 224 ngày cuối đủ lịch sử

| Cách chia | Giao thành công | Chặn khi còn | Hụt ròng | Điều chuyển trong ngày | Nhận vượt |
| --- | ---: | ---: | ---: | ---: | ---: |
| Tỷ trọng 28 ngày có trọng số | 7.740.148 | 73.817 | 2.851 | 854.523 | 0 |
| Mean7 | 7.740.052 | 71.281 | 2.947 | 854.176 | 0 |
| Poisson Regression | 7.740.253 | 70.901 | 2.746 | 855.481 | 0 |
| Negative Binomial (NB2) | 7.740.195 | 70.747 | 2.804 | 859.879 | 0 |
| Tỷ trọng 28 ngày thuần | 7.739.871 | 82.429 | 3.128 | 927.532 | 0 |

Số giao chênh lệch theo từng giai đoạn so với tỷ trọng có trọng số, đơn vị chiếc. Dương là giao thêm. Tồn được giữ liên tục qua ranh giới mỗi kỳ.

| Kỳ có dự báo | Mean7 | Poisson | NB2 | 28 ngày thuần |
| --- | ---: | ---: | ---: | ---: |
| 21/11/2018 – 11/02/2020 | -387 | -43 | 52 | -553 |
| 12/02 – 07/04/2020 | 69 | 67 | 54 | -55 |
| 08/04 – 02/06/2020 | 23 | 13 | 1 | -289 |
| 03/06 – 28/07/2020 | -125 | -12 | -44 | 44 |
| 29/07 – 22/09/2020 | -63 | 37 | 36 | 23 |

## 4. Độ bất định khi so sánh

Khoảng tin cậy 95% của chênh lệch trên 1.000 yêu cầu ở kịch bản chính. Lấy [2.000 mẫu lại ghép cặp](paired.py) theo 46.834 nhóm sản phẩm, giữ các mã cùng nhóm và tất cả các ngày của nhóm đi cùng nhau. Âm là ít hơn đối chứng và dương là nhiều hơn.

| So với tỷ trọng có trọng số | Giao được | Chặn khi còn | Chuyển trong ngày |
| --- | ---: | ---: | ---: |
| Mean7 | -0,0188 đến -0,0117 | -0,2444 đến -0,1736 | 0,8942 đến 1,1097 |
| Poisson Regression | -0,0024 đến 0,0062 | -0,2946 đến -0,2201 | 0,1291 đến 0,2954 |
| Negative Binomial (NB2) | -0,0009 đến 0,0073 | -0,3466 đến -0,2742 | 0,2797 đến 0,4471 |
| Tỷ trọng 28 ngày thuần | -0,0310 đến -0,0217 | 0,7352 đến 0,8392 | 5,3743 đến 5,6785 |

Chưa có bằng chứng rõ về tăng lượng giao của Poisson hoặc NB2 so với tỷ trọng có trọng số. Mức giảm chặn khi kho còn hàng đi kèm tăng lượt điều chuyển trong ngày ở cả hai. Các khoảng trên phản ánh khác biệt giữa nhóm sản phẩm, giữ nguyên dữ liệu, hệ số và mô hình vận hành. Chưa đo độ bất định về lịch nhập, giờ mua, khả năng niêm yết và độ trễ thật.

## 5. Kiểm tra độ nhạy

Các kịch bản thay đổi một yếu tố mỗi lần so với kịch bản 5 phút. Hai lần sinh giờ mua B và C chỉ đổi thứ tự và giờ mua giả lập, không đổi số lượng theo ngày và kênh.

### Chênh lệch số giao so với tỷ trọng 28 ngày có trọng số

| Kịch bản | 28 ngày có trọng số | Mean7 | Poisson | NB2 | 28 ngày thuần |
| --- | ---: | ---: | ---: | ---: | ---: |
| Trễ 5 phút | 0 | -483 | 62 | 99 | -830 |
| Tức thì | 0 | -481 | -88 | 15 | -76 |
| Trễ 1 phút | 0 | -468 | -61 | 34 | -174 |
| Trễ 30 phút | 0 | -270 | 916 | 738 | -4.791 |
| Mục tiêu tồn 2 ngày | 0 | -715 | -74 | 15 | -228 |
| Mục tiêu tồn 5 ngày | 0 | -149 | 72 | 125 | -2.193 |
| Giờ mua B | 0 | -456 | 58 | 101 | -806 |
| Giờ mua C | 0 | -436 | 55 | 92 | -805 |

### Số yêu cầu bị chặn khi kho còn hàng

| Kịch bản | 28 ngày có trọng số | Mean7 | Poisson | NB2 | 28 ngày thuần |
| --- | ---: | ---: | ---: | ---: | ---: |
| Trễ 5 phút | 328.800 | 322.188 | 320.639 | 318.965 | 353.784 |
| Tức thì | 208.770 | 209.508 | 206.851 | 206.707 | 215.540 |
| Trễ 1 phút | 234.044 | 233.507 | 231.380 | 230.667 | 244.801 |
| Trễ 30 phút | 796.684 | 764.147 | 758.946 | 755.951 | 878.948 |
| Mục tiêu tồn 2 ngày | 531.834 | 525.087 | 525.567 | 522.317 | 558.513 |
| Mục tiêu tồn 5 ngày | 172.217 | 166.814 | 163.929 | 162.622 | 191.864 |
| Giờ mua B | 330.507 | 324.166 | 322.978 | 320.578 | 354.942 |
| Giờ mua C | 329.528 | 322.794 | 322.153 | 320.313 | 354.485 |

### Số lượt điều chuyển trong ngày

| Kịch bản | 28 ngày có trọng số | Mean7 | Poisson | NB2 | 28 ngày thuần |
| --- | ---: | ---: | ---: | ---: | ---: |
| Trễ 5 phút | 3.285.891 | 3.317.718 | 3.292.699 | 3.297.539 | 3.461.641 |
| Tức thì | 3.332.048 | 3.360.842 | 3.338.127 | 3.342.794 | 3.517.537 |
| Trễ 1 phút | 3.322.496 | 3.352.096 | 3.328.847 | 3.333.535 | 3.506.001 |
| Trễ 30 phút | 3.102.723 | 3.147.509 | 3.114.880 | 3.118.660 | 3.246.332 |
| Mục tiêu tồn 2 ngày | 4.356.510 | 4.370.662 | 4.350.283 | 4.353.348 | 4.514.858 |
| Mục tiêu tồn 5 ngày | 2.026.078 | 2.082.118 | 2.048.220 | 2.053.797 | 2.194.344 |
| Giờ mua B | 3.286.168 | 3.318.161 | 3.293.023 | 3.297.881 | 3.461.710 |
| Giờ mua C | 3.287.098 | 3.319.103 | 3.293.552 | 3.298.356 | 3.463.066 |

Khi trễ 30 phút, Poisson tăng 916 chiếc giao và NB2 tăng 738 chiếc so với cách chia có trọng số. Khi điều chuyển tức thì, Poisson giảm 88 chiếc còn NB2 tăng 15. Với độ trễ bằng 0, một khách vẫn có thể bị từ chối nếu kênh không có hạn mức và không phát sinh giao dịch để kích hoạt điều chuyển. Kết quả này chỉ áp dụng cho cơ chế tự chuyển đã chọn.

## Thiết kế thí nghiệm

**Nguồn dữ liệu.** Dùng [ma trận H&M của thí nghiệm dự báo](../README.md) và [dữ liệu kênh của lần mô phỏng trước](../simulation/README.md). Có 31.788.324 dòng giao dịch trong 734 ngày từ 20/09/2018 đến 22/09/2020. Kênh 1 có 9.408.462 chiếc, kênh 2 có 22.379.862 chiếc. Trong 105.542 mã danh mục có 104.547 mã phát sinh giao dịch. Một dòng được dùng làm một yêu cầu mua một chiếc. Không có dữ liệu kích cỡ gốc, thời điểm mua trong ngày, tồn vật lý hay việc khách bỏ đi do hết hàng.

**Huấn luyện.** Ước lượng riêng một mô hình Poisson và một mô hình NB2 cho mỗi kênh ở mỗi mốc. Các mã hàng trong cùng kênh dùng chung hệ số, mỗi mã có lịch sử và dự báo riêng. Cả hai kênh được giả định mở bán từ lần bán đầu tiên của mã trên một trong hai kênh. Các ngày sau đó không có giao dịch được ghi là 0. Tại mỗi mốc, mở rộng tập huấn luyện, chọn L2 theo NLL của 28 ngày hiệu chỉnh rồi dự báo 56 ngày kế tiếp. Có 12 đợt không trùng ngày kiểm tra, tổng cộng 48 bộ hệ số đã chọn. Bộ đặc trưng giữ như [thí nghiệm trước](../design.py), nhưng mỗi chuỗi chỉ gồm doanh số của một mã trên một kênh. NB2 học thêm tham số phân tán cho từng kênh và từng đợt.

**Lịch sử và khởi động.** Mọi nhánh dùng tỷ trọng 28 ngày có trọng số trong 62 ngày đầu của bộ dữ liệu hoặc khi mã chưa có 7 ngày lịch sử. Giai đoạn này chứa 4.009.329 yêu cầu giống nhau, còn 27.778.995 yêu cầu đủ điều kiện so sánh mô hình. Khi mô phỏng, mọi phương án cập nhật đầu vào hằng ngày từ số chiếc chính nó giao được trên từng kênh, chỉ đến hết hôm trước. Hệ số hồi quy tại từng mốc được học từ lịch sử H&M quan sát trước mốc đó. Đây là mô phỏng dùng chung mô hình huấn luyện ngoại tuyến, chưa mô phỏng việc huấn luyện lại riêng trên số bán bị giới hạn bởi từng chính sách.

**Chia đầu ngày.** Với tồn S từ 2 chiếc trở lên, cấp trước 1 chiếc cho mỗi kênh. Chia phần còn lại theo tỷ lệ của hai giá trị dự báo, làm tròn theo phần dư lớn nhất. Nếu S = 1, chiếc duy nhất thuộc về kênh có giá trị cao hơn. Hòa thì chọn kênh 1 như bộ mô phỏng ban đầu. S = 0 đóng bán. Khi S = 2, cả năm phương án đều chia 1–1.

- Tỷ trọng có trọng số dùng tối đa 28 ngày, trọng số giảm một nửa mỗi 7 ngày và cộng 0,5 vào tổng mỗi kênh. Đây là đối chứng của lần trước.
- Mean7 dùng (tổng bán 7 ngày + 0,5) / 7 trên từng kênh.
- Poisson và NB2 dùng số bán kỳ vọng ngày kế tiếp của từng kênh. Chỉ dùng tỷ lệ giữa hai kỳ vọng, chưa dùng phân vị hoặc tối ưu trực tiếp theo cả phân phối.
- Tỷ trọng thuần dùng tổng số bán tối đa 28 ngày, mọi ngày ngang nhau. Nếu cả hai bằng 0, chia theo tỷ lệ 1–1.

**Nguồn cung.** Tất cả bắt đầu với 4 chiếc khi mã bán lần đầu. Cứ 2 ngày, một sổ tham chiếu độc lập tính lượng nhập bằng phần còn thiếu đến mục tiêu 3 ngày bán, làm tròn lên và tối thiểu 2 chiếc. Mức bán tham chiếu lấy trung bình tối đa 28 ngày H&M trước đó. Mọi phương án nhận cùng số chiếc vào cùng ngày, được giữ lại hàng dư. Sổ tham chiếu đáp ứng yêu cầu theo thứ tự đến cho tới khi cạn tồn.

**Đơn mua và điều chuyển.** Giữ nguyên ngày, mã và số chiếc trên hai kênh của H&M. Dùng cùng hạt giống và [bộ sinh giờ mua trước đó](../simulation/engine.py) để trộn thứ tự kênh, với thời điểm đều ngẫu nhiên trong 12 giờ. Khi bán hết hạn mức, kênh nhận được tự chuyển một chiếc từ kênh kia, kể cả chiếc cuối, nếu không có chuyển đang chờ. Khóa chiếc đó ở nguồn trước khi cấp ở đích. Độ trễ chính là 5 phút. Giả sử mọi chuyển hoàn tất trước sáng hôm sau. Không dùng yêu cầu bị từ chối để kích hoạt chuyển. Nếu đầu ngày chỉ có một chiếc và khách đến kênh không giữ chiếc đó, yêu cầu vẫn bị chặn. Không mô phỏng việc đồng bộ thất bại, trả hàng hay mua theo giỏ nhiều chiếc.

**Chỉ số.** Bị chặn khi còn hàng là lượt khách bị từ chối vì hạn mức bằng 0 dù hàng còn ở kênh kia hoặc đang chuyển. Nhiều khách có thể bị chặn bởi cùng một chiếc, nên không cộng số bị chặn vào hụt ròng. Hụt ròng đo số giao ít hơn sổ tham chiếu. Với cùng lượng nhập, chênh lệch số giao cả kỳ bằng chênh lệch tồn cuối kỳ theo chiều ngược lại. Một chính sách có thể chặn ít khách hơn mà không bán thêm tương ứng. Không có doanh thu hay chi phí thực tế để quy đổi các chênh lệch đó thành lợi nhuận.

## Tái lập

Từ gốc dự án, dùng Python 3.12 và [các thư viện đã ghi phiên bản](../requirements.txt). Cần bộ nhớ đệm của [thí nghiệm toàn bộ H&M](../README.md) và [lần mô phỏng chuyển chế độ](../simulation/README.md). Có thể chạy lại riêng các bước sau khi đã lưu được hệ số.

```powershell
py -3.12 -B docs/ai/forecast/hm_full/channel_allocation/fit_channels.py
py -3.12 -B docs/ai/forecast/hm_full/channel_allocation/replay.py
py -3.12 -B docs/ai/forecast/hm_full/channel_allocation/paired.py
py -3.12 -B docs/ai/forecast/hm_full/channel_allocation/forecast_eval.py
```

- [Hệ số theo từng kênh](channel_models.json), [mã phân bổ và điều chuyển](allocation.py), [chương trình chạy mô phỏng](replay.py).
- [Bảng CSV](comparison.csv), [kết quả từng kịch bản](replay.json), [khoảng tin cậy](paired.json) và [điểm dự báo](forecast_scores.json). Mã và báo cáo kiểm thử kỹ thuật được giữ cục bộ.
- Trong CSV, `all` là toàn bộ, `eligible` là các ngày mã đủ lịch sử, `last224` là phần đủ lịch sử trong 224 ngày cuối. Các cửa sổ này giao nhau. `transfers` là số lần chuyển một chiếc trong ngày. `morning_shifts` là số lượt mã hàng theo ngày cần dịch tồn cũ, có thể gồm nhiều chiếc. Không suy ra số lượt gọi API từ hai chỉ số này.
