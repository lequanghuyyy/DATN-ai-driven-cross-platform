# H&M · Chuyển tồn chung và tồn riêng theo bốn mô hình dự báo

**Trong bốn chính sách dự báo, hồi quy NB2 nhận vượt ít nhất, Poisson chặn ít cơ hội mua nhất và giao nhiều nhất.** Kết quả này giữ nguyên ở cả hai cách điều chuyển khi xét trọn 734 ngày. LightGBM dẫn đầu [bài toán dự báo](../lightgbm_walk/README.md) nhưng không dẫn đầu ba chỉ tiêu vận hành trên. Việc đổi chế độ phụ thuộc vào hai ngưỡng xác suất, mức tồn cụ thể và lịch sử giao của từng nhánh.

Đây là **kết quả mô phỏng**, không phải số liệu bán vượt hoặc mất bán thực tế của H&M. Dùng 31.788.324 giao dịch quan sát từ 20/09/2018 đến 22/09/2020 làm yêu cầu giả định, với cùng đồng hồ đặt hàng, kênh, lượng nhập và độ trễ cho các chính sách.

## 1. Cho tự điều chuyển cả chiếc cuối, 734 ngày

| Chính sách | Nhận vượt | Chặn khi còn hàng | Giao thành công | Hụt giao ròng | Lượt điều chuyển |
|:--|--:|--:|--:|--:|--:|
| Mean7 làm trơn | 2.709 | 168.458 | 27.117.677 | 8.841 | 1.410.370 |
| Hồi quy Poisson | 2.843 | 154.684 | 27.118.346 | 8.172 | 1.132.553 |
| Hồi quy NB2 | 1.691 | 215.741 | 27.117.067 | 9.451 | 1.649.053 |
| LightGBM + NB2 | 1.819 | 207.682 | 27.117.135 | 9.383 | 1.687.027 |
| Luôn chung | 5.887 | 0 | 27.126.518 | 0 | 0 |
| Luôn riêng | 0 | 328.800 | 27.112.968 | 13.550 | 3.285.891 |

**Nhận vượt** là số chiếc đã nhận bán dù kho vật lý đã hết, bị hủy và không giao. **Chặn khi còn hàng** là cơ hội mất tại thời điểm mua vì hàng thuộc kênh kia hoặc đang điều chuyển. Nhiều lượt có thể bị chặn vì cùng một chiếc, và chiếc đó có thể bán về sau. **Hụt giao ròng** bằng số giao của luôn chung trừ số giao của nhánh đang xét trong cùng cửa sổ. Mỗi lượt điều chuyển bắt đầu chuyển một chiếc, khác với đổi chế độ.

Trong 31.788.324 yêu cầu của LightGBM, ngoài ba cột kết quả đầu còn 4.461.688 lượt bị từ chối khi đã hết hàng. Bốn nhóm đó có tổng đúng bằng số yêu cầu. Không cộng thêm hụt giao hay điều chuyển vào tổng.

### Đánh đổi giữa bốn mô hình

- So với Poisson, LightGBM tránh được **1.024 chiếc nhận vượt** nhưng chặn thêm **52.998 lượt** và giao ít hơn **1.211 chiếc**. Chọn hồi quy NB2 thay Poisson tránh được 1.152 chiếc nhận vượt, chặn thêm 61.057 lượt và giao ít hơn 1.279 chiếc.
- So với hồi quy NB2, LightGBM nhận vượt thêm **128 chiếc**, chặn ít hơn **8.059 lượt**, giao thêm **68 chiếc** và điều chuyển thêm 37.974 lần. Chênh lệch giao rất nhỏ so với tổng số yêu cầu.
- So với luôn chung, LightGBM giảm 4.068 chiếc nhận vượt, chặn thêm 207.682 lượt và giao hụt 9.383 chiếc. Luôn chung giao tối đa theo giả định mọi chiếc còn trong kho đều bán được ở cả hai kênh.

### Chênh lệch so với luôn riêng tự chuyển cả chiếc cuối

Đối chứng này chia hạn mức từ ngày đầu. Với giả định khóa hàng thành công, luôn riêng không nhận vượt. Mỗi cột dưới đây là số tăng hoặc số giảm tuyệt đối theo hướng ghi trong tiêu đề.

| Mô hình | Nhận vượt thêm | Bớt lượt chặn | Giao thêm | Bớt lượt điều chuyển |
|:--|--:|--:|--:|--:|
| Mean7 làm trơn | 2.709 | 160.342 | 4.709 | 1.875.521 |
| Hồi quy Poisson | 2.843 | 174.116 | 5.378 | 2.153.338 |
| Hồi quy NB2 | 1.691 | 113.059 | 4.099 | 1.636.838 |
| LightGBM + NB2 | 1.819 | 121.118 | 4.167 | 1.598.864 |

Nếu bắt buộc không nhận vượt theo giả định mô phỏng, luôn riêng là phương án duy nhất trong bảng 734 ngày đạt mức 0. Nếu chấp nhận đánh đổi, cần biết chi phí hủy đơn, giá trị phần giao tăng và chi phí điều chuyển để chọn chính sách. Không quy đổi lượt bị chặn thành doanh thu mất.

### Chuyển chế độ khi cho điều chuyển chiếc cuối

| Mô hình | Chung sang riêng | Riêng về chung | Tỷ lệ ngày mã có hàng ở chế độ riêng |
|:--|--:|--:|--:|
| Mean7 làm trơn | 779.086 | 772.452 | 11,67% |
| Hồi quy Poisson | 934.890 | 931.156 | 8,06% |
| Hồi quy NB2 | 713.609 | 707.458 | 11,99% |
| LightGBM + NB2 | 675.607 | 669.363 | 12,51% |

Poisson đổi chế độ nhiều nhất nhưng có tỷ lệ ngày ở tồn riêng thấp nhất. LightGBM ở chế độ riêng nhiều hơn NB2 mà vẫn nhận vượt nhiều hơn. Thời điểm và mã hàng được chia hạn mức cũng ảnh hưởng kết quả.

## 2. Kênh cho giữ lại một chiếc, 734 ngày

| Chính sách | Nhận vượt | Chặn khi còn hàng | Giao thành công | Hụt giao ròng | Lượt điều chuyển |
|:--|--:|--:|--:|--:|--:|
| Mean7 làm trơn | 2.735 | 1.094.025 | 27.088.000 | 38.518 | 201.231 |
| Hồi quy Poisson | 2.881 | 973.409 | 27.093.495 | 33.023 | 147.785 |
| Hồi quy NB2 | 1.741 | 1.305.041 | 27.088.454 | 38.064 | 404.122 |
| LightGBM + NB2 | 1.871 | 1.302.057 | 27.087.380 | 39.138 | 376.315 |
| Luôn chung | 5.887 | 0 | 27.126.518 | 0 | 0 |
| Luôn riêng | 0 | 2.271.482 | 27.060.333 | 66.185 | 1.056.631 |

Ở điều kiện này, LightGBM nhận vượt nhiều hơn hồi quy NB2 130 chiếc, chặn ít hơn 2.984 lượt nhưng giao ít hơn 1.074 chiếc. So với Poisson, LightGBM tránh 1.010 chiếc nhận vượt, chặn thêm 328.648 lượt và giao ít hơn 6.115 chiếc.

**Ảnh hưởng của điều chuyển lớn hơn chênh lệch giữa các mô hình về số lượt bị chặn.** Đổi từ giữ một chiếc sang cho chuyển cả chiếc cuối giúp LightGBM bớt 1.094.375 lượt chặn, giảm 52 chiếc nhận vượt và giao thêm 29.755 chiếc, đồng thời phát sinh thêm 1.310.712 lượt điều chuyển. Với luôn riêng, thay đổi này bớt 1.942.682 lượt chặn và giao thêm 52.635 chiếc, số nhận vượt vẫn bằng 0.

## 3. Tách các giai đoạn để đối chiếu

Ba cửa sổ **lồng nhau**, không cộng dồn. Khi chưa đủ lịch sử có 4.009.329 yêu cầu, bốn mô hình cùng dùng chung, giao 3.229.014 chiếc và nhận vượt 696 chiếc. Phần đủ điều kiện còn 27.778.995 yêu cầu trên 48.378.167 lượt mã hàng theo ngày. Bốn đợt cuối là tập con của phần này, có 8.976.149 yêu cầu trên 20.859.823 lượt mã hàng theo ngày.

“Luôn riêng” giữ trạng thái từ ngày đầu. “Riêng sau khởi động” dùng chung như bốn mô hình lúc chưa đủ lịch sử, rồi mới chia hạn mức theo [đối chứng cùng khởi động](../simulation/README.md). Mỗi bảng dùng đúng cơ chế điều chuyển ghi trên đầu bảng. Tồn và lịch sử giao được giữ liên tục qua mọi ranh giới, nên so sánh trong từng cửa sổ có thể chịu ảnh hưởng từ tồn chuyển tiếp.

### Đủ điều kiện, chuyển cả chiếc cuối

| Chính sách | Nhận vượt | Chặn khi còn hàng | Giao thành công | Hụt giao ròng | Lượt điều chuyển |
|:--|--:|--:|--:|--:|--:|
| Mean7 làm trơn | 2.013 | 168.458 | 23.888.663 | 8.841 | 1.410.370 |
| Hồi quy Poisson | 2.147 | 154.684 | 23.889.332 | 8.172 | 1.132.553 |
| Hồi quy NB2 | 995 | 215.741 | 23.888.053 | 9.451 | 1.649.053 |
| LightGBM + NB2 | 1.123 | 207.682 | 23.888.121 | 9.383 | 1.687.027 |
| Luôn chung | 5.191 | 0 | 23.897.504 | 0 | 0 |
| Luôn riêng | 0 | 287.261 | 23.888.365 | 9.139 | 2.879.297 |
| Riêng sau khởi động | 0 | 287.896 | 23.884.691 | 12.813 | 2.885.228 |

Khi cùng khởi động, LightGBM giao hơn đối chứng riêng sau khởi động 3.430 chiếc. Nếu đối chứng chia ngay từ ngày đầu, LightGBM giao ít hơn 244 chiếc trong riêng cửa sổ này. Hai cách khởi động dẫn tới số tồn mang sang khác nhau.

### Đủ điều kiện, giữ lại một chiếc

| Chính sách | Nhận vượt | Chặn khi còn hàng | Giao thành công | Hụt giao ròng | Lượt điều chuyển |
|:--|--:|--:|--:|--:|--:|
| Mean7 làm trơn | 2.039 | 1.094.025 | 23.858.986 | 38.518 | 201.231 |
| Hồi quy Poisson | 2.185 | 973.409 | 23.864.481 | 33.023 | 147.785 |
| Hồi quy NB2 | 1.045 | 1.305.041 | 23.859.440 | 38.064 | 404.122 |
| LightGBM + NB2 | 1.175 | 1.302.057 | 23.858.366 | 39.138 | 376.315 |
| Luôn chung | 5.191 | 0 | 23.897.504 | 0 | 0 |
| Luôn riêng | 0 | 1.890.328 | 23.867.061 | 30.443 | 910.284 |
| Riêng sau khởi động | 0 | 1.905.582 | 23.836.693 | 60.811 | 901.650 |

### 224 ngày cuối từ 12/02 đến 22/09/2020, chuyển cả chiếc cuối

| Chính sách | Nhận vượt | Chặn khi còn hàng | Giao thành công | Hụt giao ròng | Lượt điều chuyển |
|:--|--:|--:|--:|--:|--:|
| Mean7 làm trơn | 459 | 44.777 | 7.740.979 | 2.020 | 431.842 |
| Hồi quy Poisson | 506 | 39.907 | 7.741.236 | 1.763 | 322.366 |
| Hồi quy NB2 | 218 | 56.916 | 7.740.746 | 2.253 | 490.023 |
| LightGBM + NB2 | 254 | 53.371 | 7.741.012 | 1.987 | 492.597 |
| Luôn chung | 1.327 | 0 | 7.742.999 | 0 | 0 |
| Luôn riêng | 0 | 73.817 | 7.740.148 | 2.851 | 854.523 |
| Riêng sau khởi động | 0 | 73.828 | 7.739.922 | 3.077 | 854.772 |

Trong 224 ngày này, LightGBM nhận vượt nhiều hơn NB2 36 chiếc, chặn ít hơn 3.545 lượt và giao thêm 266 chiếc. So với Poisson, LightGBM nhận vượt ít hơn 252 chiếc, chặn nhiều hơn 13.464 lượt và giao ít hơn 224 chiếc.

### 224 ngày cuối, giữ lại một chiếc

| Chính sách | Nhận vượt | Chặn khi còn hàng | Giao thành công | Hụt giao ròng | Lượt điều chuyển |
|:--|--:|--:|--:|--:|--:|
| Mean7 làm trơn | 462 | 407.544 | 7.733.520 | 9.479 | 52.862 |
| Hồi quy Poisson | 507 | 355.779 | 7.735.159 | 7.840 | 37.275 |
| Hồi quy NB2 | 228 | 481.566 | 7.733.515 | 9.484 | 112.017 |
| LightGBM + NB2 | 263 | 474.898 | 7.734.007 | 8.992 | 94.667 |
| Luôn chung | 1.327 | 0 | 7.742.999 | 0 | 0 |
| Luôn riêng | 0 | 665.632 | 7.734.624 | 8.375 | 250.365 |
| Riêng sau khởi động | 0 | 668.500 | 7.728.872 | 14.127 | 250.025 |

## Điều kiện mô phỏng và kiểm tra

- Mỗi dòng [giao dịch H&M](../README.md) được coi là yêu cầu mua một chiếc. Giữ số yêu cầu theo mã, ngày và hai kênh gốc (9.408.462 và 22.379.862). Giờ mua giả lập phân bố đều trong 12 giờ, thứ tự kênh xáo không hoàn lại với seed 19830921 cộng chỉ số mã. Mọi nhánh dùng chung chuỗi này. Không mô phỏng giỏ nhiều chiếc hay khách quay lại.
- Từ ngày bán đầu tiên của mã, mỗi nhánh bắt đầu với 4 chiếc. Cứ hai ngày nhập đủ để sổ tham chiếu đạt mục tiêu 3 ngày bán, lấy trung bình tối đa 28 ngày H&M trước đó, làm tròn lên, tối thiểu 2 chiếc. Các nhánh có cùng lượng nhập và lịch nhập, giữ hàng dư sang ngày sau.
- Bốn mô hình dùng tồn chung trong 62 ngày khởi động toàn cục hoặc khi mã chưa có 7 ngày lịch sử. Sau đó mỗi sáng có hàng, tính xác suất số bán 24 giờ đạt ít nhất mức tồn S của chính nhánh đó. Từ chung sang riêng khi xác suất trên 10%, từ riêng về chung khi dưới 1%. Giữ chế độ ở giữa hai mốc hoặc khi hết hàng. Không đổi chế độ giữa ngày.
- Trong tồn chung, hai kênh cùng hiển thị S. Mỗi kênh trừ ngay đơn của mình, nhận cập nhật từ kênh kia sau 300 giây. Trong tồn riêng, chia lại đầu ngày theo tỷ trọng giao của từng kênh tối đa 28 ngày với trọng số giảm một nửa sau 7 ngày và làm trơn 0,5 mỗi kênh. Từ 2 chiếc trở lên, mỗi kênh được ít nhất 1 chiếc. Khi một giao dịch làm hết hạn mức và chưa có lượt chuyển đang chờ, có thể chuyển 1 chiếc nếu bên cho vẫn đảm bảo dự trữ theo kịch bản. Khóa ngay tại nguồn, sau 300 giây mới bán được ở đích. Lượt bị chặn không tự kích hoạt chuyển.
- [Luật sản phẩm](../../../../../apps/api/internal/modules/ai/stock_mode.go) so sánh tổn thất kỳ vọng do nhận vượt và mất bán theo hệ số chi phí. [Dịch vụ](../../../../../apps/api/internal/modules/ai/stock_mode_service.go) không bật cờ tự điều chuyển trong phép tính này. Thử nghiệm giữ luật xác suất và cơ chế điều chuyển của [mô phỏng trước](../simulation/README.md). Các giả định về đồng bộ, khóa hạn mức và đối soát không bao gồm lỗi API hay đơn đến muộn qua đêm.

### Mô hình theo thời gian

Sau khởi động, 12 đợt liên tiếp, mỗi đợt 56 ngày từ 21/11/2018 đến 22/09/2020. Huấn luyện từ ngày đích 27/09/2018, kết thúc trước 28 ngày validation liền kề mỗi đợt. Đã đối chiếu ngày và số lượt của cả ba tập ở từng đợt. Các đợt sau có thể sử dụng ngày đã kết thúc của đợt trước. Các ngày đánh giá đã được xem trong nghiên cứu trước, nên đây là đối chiếu hồi cứu.

Mean7 làm trơn và hồi quy Poisson dùng phân phối Poisson. Hồi quy NB2 dùng độ phân tán theo từng đợt. LightGBM dùng [quy trình 12 đặc trưng](../lightgbm_walk/README.md), gộp đầy đủ các bộ đầu vào trùng với trọng số và trung bình nhãn, chọn số cây theo Poisson NLL rồi hiệu chỉnh độ phân tán NB2 trên validation. Đã huấn luyện thêm 8 đợt trước và dùng nguyên 4 tệp cây cuối, đối chiếu SHA-256 và thông số với [kết quả đã lưu](../lightgbm_walk/comparison.json). Tất cả mô hình được ước lượng trên dữ liệu H&M trước đợt. Khi mô phỏng, từng nhánh chỉ tạo đặc trưng và tỷ trọng kênh từ **lượng chính nhánh đó đã giao đến hết hôm trước**. Không lấy dự báo test đã lưu làm quyết định chuyển tồn.

| Đợt | Train đến | Validation | Mô phỏng | Cây | α của LightGBM |
|--:|:--|:--|:--|--:|--:|
| 1 | 2018-10-23 | 2018-10-24 – 2018-11-20 | 2018-11-21 – 2019-01-15 | 116 | 0,414755 |
| 2 | 2018-12-18 | 2018-12-19 – 2019-01-15 | 2019-01-16 – 2019-03-12 | 143 | 0,503366 |
| 3 | 2019-02-12 | 2019-02-13 – 2019-03-12 | 2019-03-13 – 2019-05-07 | 237 | 0,338792 |
| 4 | 2019-04-09 | 2019-04-10 – 2019-05-07 | 2019-05-08 – 2019-07-02 | 169 | 0,302345 |
| 5 | 2019-06-04 | 2019-06-05 – 2019-07-02 | 2019-07-03 – 2019-08-27 | 164 | 0,362251 |
| 6 | 2019-07-30 | 2019-07-31 – 2019-08-27 | 2019-08-28 – 2019-10-22 | 240 | 0,262883 |
| 7 | 2019-09-24 | 2019-09-25 – 2019-10-22 | 2019-10-23 – 2019-12-17 | 173 | 0,667522 |
| 8 | 2019-11-19 | 2019-11-20 – 2019-12-17 | 2019-12-18 – 2020-02-11 | 240 | 0,807225 |
| 9 | 2020-01-14 | 2020-01-15 – 2020-02-11 | 2020-02-12 – 2020-04-07 | 240 | 0,285657 |
| 10 | 2020-03-10 | 2020-03-11 – 2020-04-07 | 2020-04-08 – 2020-06-02 | 240 | 0,390489 |
| 11 | 2020-05-05 | 2020-05-06 – 2020-06-02 | 2020-06-03 – 2020-07-28 | 193 | 0,363282 |
| 12 | 2020-06-30 | 2020-07-01 – 2020-07-28 | 2020-07-29 – 2020-09-22 | 240 | 0,253331 |

## Tái lập

Dùng Python 3.12 với [các gói của thí nghiệm LightGBM](../lightgbm_walk/requirements.txt). Chạy từ thư mục gốc worktree. Cần cache nguồn gồm ma trận, metadata, Parquet và `channel1.npy` của [quy trình cũ](../simulation/prepare_replay.py). Bốn tệp cây cùng JSON đi kèm nằm trong `apps/ai/results/hm_all/lightgbm_walk/` của worktree. Nếu chưa có bốn tệp này, tái tạo bằng [fit.py](../lightgbm_walk/fit.py) trước khi chạy. Mã kiểm tra thông tin và mã băm với thí nghiệm trước.

```powershell
$ai = 'D:/DATNCNTT/DATT-ai-driven-cross-platform/apps/ai'
$py = "$ai/.venv-ai12/Scripts/python.exe"
$env:HM_CACHE = "$ai/results/hm_all"
$env:OPENBLAS_NUM_THREADS = '1'
$env:MKL_NUM_THREADS = '1'
$env:OMP_NUM_THREADS = '4'
$dir = 'docs/ai/forecast/hm_full/simulation_four'
foreach ($script in 'extend.py', 'run.py', 'check.py') {
    & $py -B -u "$dir/$script"
    if ($LASTEXITCODE) { throw "$script failed" }
}
```

- [extend.py](extend.py) kiểm tra nguồn, lịch và huấn luyện tám đợt trước. Tệp lớn và tổng từng phân đoạn nằm ở `apps/ai/results/hm_all/simulation_four/` ngoài Git. Có thể bỏ qua bước này nếu đã có đủ tám model tại đó.
- [daily.py](daily.py) xử lý theo ngày và lô mã hàng, dùng trực tiếp hàm sinh giờ mua, chia hạn mức, bán chung, bán riêng và quyết định đối chứng của [engine.py](../simulation/engine.py). [run.py](run.py) kiểm tra xác suất bằng SciPy, thực hiện lần lượt hai kịch bản rồi xuất [JSON](results.json) và [CSV](comparison.csv). Hai kịch bản là `move_last` và `base`. Các cửa sổ `all`, `eligible`, `last224` là tổng hợp, sáu phần `cold`, `early`, `feb_apr`, `apr_jun`, `jun_jul`, `jul_sep` loại trừ nhau.
- **Đã kiểm tra** mã băm nguồn, ma trận và kênh, giao không vượt tồn hoặc số yêu cầu từng kênh, bảo toàn bốn nhóm yêu cầu, không bán vượt ở chế độ riêng và chênh lệch giao cuối kỳ bằng tồn dư từng mã so với luôn chung. Ba mô hình cũ, luôn chung, luôn riêng và riêng sau khởi động khớp từng bộ đếm cùng hụt giao trên cả chín cửa sổ với [kết quả cũ](../simulation/replay.json) trong hai kịch bản. [check.py](check.py) còn dựng riêng đặc trưng và tính xác suất trực tiếp bằng SciPy trên ba cụm, mỗi cụm ba mã cho mỗi kịch bản, rồi đối chiếu toàn bộ 126 dòng CSV với JSON.
