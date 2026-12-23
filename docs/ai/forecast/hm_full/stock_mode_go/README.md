# Mô phỏng H&M với luật tồn kho của sản phẩm tại 180ca63c

**Trong bốn mô hình, LightGBM + NB2 nhận vượt ít nhất, Mean7 làm trơn giao nhiều nhất và chặn ít lượt nhất khi kho còn hàng.** Nếu tính một lần nhận vượt bằng ba chiếc hụt giao ròng, Mean7 đạt 15.479 điểm, sát với Poisson ở 15.566 điểm. LightGBM đạt 17.042 điểm. Không có phương án dẫn đầu mọi chỉ tiêu.

Đã phát lại 31.788.324 yêu cầu từ 20/09/2018 đến 22/09/2020. Luật quyết định và chia hạn mức gọi trực tiếp Go của backend. Mọi nhánh đều **không tự điều chuyển trong ngày**. Đây là kết quả mô phỏng, không phải thống kê bán vượt thực tế của H&M hoặc kết quả vận hành trên sàn.

## 1. Luật sản phẩm trên toàn bộ 734 ngày

| Chính sách | Nhận vượt | Chặn khi còn hàng | Giao được | Hụt ròng | Đổi chế độ |
|:--|--:|--:|--:|--:|--:|
| Mean7 làm trơn | 4.731 | 131.545 | 27.125.232 | 1.286 | 79.334 |
| Hồi quy Poisson | 4.619 | 169.393 | 27.124.809 | 1.709 | 83.416 |
| Hồi quy NB2 | 4.101 | 203.089 | 27.120.572 | 5.946 | 121.282 |
| LightGBM + NB2 | 3.893 | 233.032 | 27.121.155 | 5.363 | 141.272 |
| Luôn chung | 5.887 | 0 | 27.126.518 | 0 | 0 |
| Luôn riêng | 0 | 3.452.741 | 26.993.957 | 132.561 | 0 |

- **Nhận vượt** là số chiếc đã nhận bán khi kho vật lý hết, phải hủy. **Chặn khi còn hàng** là số lượt bị từ chối vì kênh khách chọn đã hết hạn mức trong khi kênh kia còn hàng. Nhiều lượt có thể bị chặn do cùng một chiếc, rồi hàng đó vẫn bán được về sau.
- **Giao được** đếm số chiếc giao thành công. Ba nhóm trên cùng số yêu cầu bị từ chối khi kho hết tạo thành bốn nhóm loại trừ nhau. Với LightGBM, 27.121.155 giao được + 3.893 nhận vượt + 233.032 chặn khi còn hàng + 4.430.244 từ chối khi hết = 31.788.324 yêu cầu.
- **Hụt ròng** bằng số chiếc luôn chung giao được trừ số chiếc nhánh đó giao được trong cùng khoảng. **Đổi chế độ** cộng số lần từ chung sang riêng và từ riêng về chung, không tính việc chia lại quota mà giữ chế độ. [CSV](comparison.csv) ghi riêng từng chiều.

### Đánh đổi khi chọn dự báo

- So với **luôn chung**, LightGBM tránh 1.994 chiếc nhận vượt (33,87%) và giao ít hơn 5.363 chiếc. Mean7 tránh 1.156 chiếc nhận vượt và giao ít hơn 1.286 chiếc.
- So với **Mean7**, LightGBM tránh 838 chiếc nhận vượt, chặn thêm 101.487 lượt khi còn hàng, giao ít hơn 4.077 chiếc và đổi chế độ thêm 61.938 lần.
- So với **hồi quy NB2**, LightGBM vừa nhận vượt ít hơn 208 chiếc vừa giao thêm 583 chiếc. Tuy nhiên, LightGBM chặn thêm 29.943 lượt và đổi chế độ thêm 19.990 lần. Lượt chặn tại thời điểm mua và hụt giao cuối kỳ cho hai góc nhìn khác nhau.
- So với **luôn riêng**, LightGBM giao thêm 127.198 chiếc, bớt 3.219.709 lượt chặn, đổi lại có 3.893 chiếc nhận vượt. Luôn riêng đạt 0 nhận vượt nhờ giả định khóa hạn mức thành công.

### Cách tính thiệt hại ảnh hưởng đến lựa chọn

Dùng tỷ lệ 3:1 để đánh giá sau mô phỏng, tách biệt với hệ số **20** mà Go sử dụng trong quyết định hằng ngày. Điểm chính dưới đây là 3 × nhận vượt + hụt giao ròng. Cột cuối thay hụt giao ròng bằng số lượt bị chặn, cho tình huống coi mỗi cơ hội mua bị chặn là một tổn thất riêng. Điểm càng thấp càng tốt.

| Chính sách | Tổng điểm theo hụt ròng | Điểm theo hụt ròng / 1.000 yêu cầu | Điểm theo lượt chặn / 1.000 yêu cầu |
|:--|--:|--:|--:|
| Mean7 làm trơn | 15.479 | 0,487 | 4,585 |
| Hồi quy Poisson | 15.566 | 0,490 | 5,765 |
| Hồi quy NB2 | 18.249 | 0,574 | 6,776 |
| LightGBM + NB2 | 17.042 | 0,536 | 7,698 |
| Luôn chung | 17.661 | 0,556 | 0,556 |
| Luôn riêng | 132.561 | 4,170 | 108,617 |

Mean7 hơn Poisson 87 điểm trên toàn kỳ theo hụt ròng. Chênh lệch nhỏ này chưa cho thấy ưu thế ổn định ngoài kịch bản đã chạy. Nếu tính từng lượt chặn riêng, luôn chung có điểm thấp nhất. Đây là hai quy ước đánh giá minh bạch trên lịch cung ứng của thí nghiệm này. Không so ngang các con số với bảng nghiên cứu ở mục 7 của [tài liệu sản phẩm](../../../stock-mode/README.md), nơi báo cáo trung bình nhiều độ trễ và thiết kế tồn kho khác có thể làm thay đổi số mất bán.

## 2. Tách giai đoạn đủ điều kiện và 224 ngày cuối

Ba cửa sổ lồng nhau, **không cộng dồn**. Khi chưa đủ điều kiện có 4.009.329 yêu cầu trong 62 ngày đầu hoặc trước khi từng mã có 7 ngày lịch sử. Bốn mô hình cùng dùng tồn chung, giao 3.229.014 chiếc, nhận vượt 696 chiếc và không chặn khi còn hàng.

### Đủ điều kiện theo lịch dự báo

27.778.995 yêu cầu trên 48.378.167 lượt mã hàng theo ngày. Bao gồm cả các ngày Go chọn chung vì không có tín hiệu bán và ngày hết tồn. Ví dụ với LightGBM, 28.338.219 lượt không có tín hiệu, 344.777 lượt giữ chế độ khi hết tồn và 19.695.171 lượt đi vào hàm quyết định chi phí.

| Chính sách | Nhận vượt | Chặn khi còn hàng | Giao được | Hụt ròng | Đổi chế độ |
|:--|--:|--:|--:|--:|--:|
| Mean7 làm trơn | 4.035 | 131.545 | 23.896.218 | 1.286 | 79.334 |
| Hồi quy Poisson | 3.923 | 169.393 | 23.895.795 | 1.709 | 83.416 |
| Hồi quy NB2 | 3.405 | 203.089 | 23.891.558 | 5.946 | 121.282 |
| LightGBM + NB2 | 3.197 | 233.032 | 23.892.141 | 5.363 | 141.272 |
| Luôn chung | 5.191 | 0 | 23.897.504 | 0 | 0 |
| Luôn riêng | 0 | 2.694.869 | 23.919.206 | −21.702 | 0 |

### 224 ngày cuối từ 12/02 đến 22/09/2020

8.976.149 yêu cầu trên 20.859.823 lượt mã hàng theo ngày đủ lịch sử. Giữ nguyên tồn và lịch sử giao chuyển tiếp qua cả bốn đợt.

| Chính sách | Nhận vượt | Chặn khi còn hàng | Giao được | Hụt ròng | Đổi chế độ |
|:--|--:|--:|--:|--:|--:|
| Mean7 làm trơn | 966 | 40.118 | 7.742.622 | 377 | 24.572 |
| Hồi quy Poisson | 976 | 47.059 | 7.742.615 | 384 | 22.899 |
| Hồi quy NB2 | 824 | 56.330 | 7.740.624 | 2.375 | 34.191 |
| LightGBM + NB2 | 763 | 61.851 | 7.741.959 | 1.040 | 39.374 |
| Luôn chung | 1.327 | 0 | 7.742.999 | 0 | 0 |
| Luôn riêng | 0 | 875.456 | 7.754.897 | −11.898 | 0 |

Riêng LightGBM nhận vượt lần lượt 118, 174, 276 và 195 chiếc, ít nhất trong bốn mô hình ở từng đợt 56 ngày. So với Mean7 trên 224 ngày, LightGBM tránh 203 chiếc nhận vượt, chặn thêm 21.733 lượt và giao ít hơn 663 chiếc.

**Vì sao luôn riêng có hụt ròng âm?** Nhánh này giao ít hơn luôn chung 154.263 chiếc ở phần chưa đủ điều kiện nên mang nhiều tồn hơn sang phần còn lại. Nhánh đó có thể giao nhiều hơn trong một cửa sổ con. Toàn bộ 734 ngày vẫn hụt 132.561 chiếc. Chỉ dùng điểm 3:1 theo hụt ròng trên toàn kỳ để xếp hạng.

## 3. Đổi riêng luật quyết định trong cùng điều kiện

Đối chứng dùng ngưỡng 10%/1% với cùng cách chia quota Go, cùng các điều kiện đầu vào và **không điều chuyển trong ngày**. Hai nhánh luôn chung và luôn riêng có số đếm giống hệt giữa hai lượt chạy. Bảng dưới ghi bốn mô hình theo luật ngưỡng trên 734 ngày.

| Chính sách | Nhận vượt | Chặn khi còn hàng | Giao được | Hụt ròng | Đổi chế độ |
|:--|--:|--:|--:|--:|--:|
| Mean7 làm trơn | 2.735 | 1.226.809 | 27.083.216 | 43.302 | 1.502.131 |
| Hồi quy Poisson | 2.876 | 1.091.056 | 27.089.412 | 37.106 | 1.753.734 |
| Hồi quy NB2 | 1.787 | 1.638.241 | 27.074.444 | 52.074 | 1.441.261 |
| LightGBM + NB2 | 1.908 | 1.590.135 | 27.077.067 | 49.451 | 1.419.086 |

### Chuyển từ luật ngưỡng sang luật sản phẩm, trọn 734 ngày

| Dự báo | Nhận vượt thêm | Bớt lượt chặn | Giao thêm | Bớt lần đổi chế độ |
|:--|--:|--:|--:|--:|
| Mean7 làm trơn | 1.996 | 1.095.264 | 42.016 | 1.422.797 |
| Hồi quy Poisson | 1.743 | 921.663 | 35.397 | 1.670.318 |
| Hồi quy NB2 | 2.314 | 1.435.152 | 46.128 | 1.319.979 |
| LightGBM + NB2 | 1.985 | 1.357.103 | 44.088 | 1.277.814 |

Luật Go chấp nhận nhiều lượt nhận vượt hơn để hạn chế mất bán khi chia riêng. Chẳng hạn, LightGBM giảm từ 4.388.117 xuống 84.132 lượt mã có hàng ở chế độ riêng. Điểm 3:1 theo hụt ròng của LightGBM giảm từ 1,736 xuống 0,536 trên 1.000 yêu cầu. Kết quả không có nghĩa luật Go tối ưu cho mọi chi phí hủy hoặc mọi độ trễ.

<details>
<summary>Luật ngưỡng trong hai cửa sổ con</summary>

#### Đủ điều kiện

| Chính sách | Nhận vượt | Chặn khi còn hàng | Giao được | Hụt ròng | Đổi chế độ |
|:--|--:|--:|--:|--:|--:|
| Mean7 làm trơn | 2.039 | 1.226.809 | 23.854.202 | 43.302 | 1.502.131 |
| Hồi quy Poisson | 2.180 | 1.091.056 | 23.860.398 | 37.106 | 1.753.734 |
| Hồi quy NB2 | 1.091 | 1.638.241 | 23.845.430 | 52.074 | 1.441.261 |
| LightGBM + NB2 | 1.212 | 1.590.135 | 23.848.053 | 49.451 | 1.419.086 |

#### 224 ngày cuối

| Chính sách | Nhận vượt | Chặn khi còn hàng | Giao được | Hụt ròng | Đổi chế độ |
|:--|--:|--:|--:|--:|--:|
| Mean7 làm trơn | 452 | 441.651 | 7.732.764 | 10.235 | 454.928 |
| Hồi quy Poisson | 496 | 384.223 | 7.734.503 | 8.496 | 521.223 |
| Hồi quy NB2 | 233 | 571.403 | 7.729.035 | 13.964 | 415.622 |
| LightGBM + NB2 | 265 | 542.030 | 7.733.418 | 9.581 | 443.536 |

</details>

## Cách chạy đúng luật Go

Mốc mã nguồn là `180ca63cee082b89f23b29eb048a04221c178e99`. [backend.py](backend.py) đối chiếu tệp làm việc với nội dung Git tại mốc này, sau đó dùng `go test -overlay` để ghép [bộ gọi thử nghiệm](bridge_test.go) vào gói Go của backend khi biên dịch. Tệp thực thi nằm ngoài Git. Không khởi động dịch vụ, không sửa mã ứng dụng, không kết nối kho hay kênh bán.

1. Giả định hai listing hợp lệ, ổn định, kênh 1 đứng trước kênh 2. Phạm vi không đổi. [Thứ tự kiểm tra của dịch vụ](../../../../../apps/api/internal/modules/ai/stock_mode_service.go) được áp dụng trước khi chạy luật. Nếu chưa có dự báo thì dùng chung. Nếu không kênh nào giao được hàng trong tối đa 28 ngày trước thì dùng chung. Sau hai bước này, nếu hết tồn mới giữ chế độ hiện tại. Hai nhánh có cùng điều kiện đầu vào này khi so sánh luật.
2. Từng nhánh chỉ dùng **lịch sử giao thành công của chính mình** đến hết ngày trước, kể cả các ngày giao 0. [skuSalesShares](../../../../../apps/api/internal/modules/ai/sku_transfer.go) của Go lấy tối đa 28 ngày chung, tối thiểu 7 ngày. Điểm mỗi kênh bằng 0,5 cộng số giao có trọng số giảm một nửa sau mỗi 7 ngày. Chuẩn hóa hai điểm thành tỷ trọng.
3. [AdviseStockMode và SplitQuota](../../../../../apps/api/internal/modules/ai/stock_mode.go) chạy trực tiếp trong Go. Độ trễ là 300 giây cộng 0 giây vì không có mẫu p95 đẩy tồn. Hệ số giờ cao điểm bằng 2, `AutoTransfer=false`. Go tính chênh lệch bằng 20 lần số chiếc dự kiến nhận vượt nếu dùng chung trừ số chiếc dự kiến mất bán nếu chia riêng. Chọn riêng nếu chênh lệch lớn hơn 0,001 khi hôm trước gợi ý chung, hoặc lớn hơn −0,001 khi hôm trước gợi ý riêng. Giả định áp dụng thành công hằng ngày nên khuyến nghị trước và chế độ hiện tại trùng nhau.
4. Nếu chia riêng, mỗi kênh được tối thiểu một chiếc khi đủ hàng. Phần dư phân bổ theo tỷ trọng và phần thập phân lớn nhất, hòa ưu tiên kênh 1. Khi chỉ có một chiếc, giao cho kênh có tỷ trọng cao hơn. Đối chứng luôn riêng bắt buộc chia từ đầu, nên riêng khi chưa đủ lịch sử hoặc không có tín hiệu bán, dùng tỷ trọng 50/50 với cùng hàm Go. Giữ nguyên hạn mức trong ngày ngoài số trừ do giao. Không chuyển chiếc cuối, không điều chuyển khi cạn hạn mức, không dùng yêu cầu bị chặn để phân bổ lại.
5. Đối chứng ngưỡng cũng dùng các bước kiểm tra, chia hạn mức và trễ như trên. Chỉ thay bước chọn chế độ khi có dự báo, bằng xác suất số bán đạt mức tồn. Chuyển sang riêng khi trên 10%, về chung khi dưới 1%, giữ trạng thái ở giữa. Vì mỗi nhánh nhận quyết định riêng, tồn và lịch sử giao có thể khác dần. Không lấy số liệu của các kịch bản tự chuyển trước đây để so trực tiếp.

### Dữ liệu, dự báo và giả định khi áp dụng

- Dùng [bản H&M đã kiểm chứng](../README.md), 105.542 mã trong danh mục, 104.547 mã có giao dịch. Mỗi dòng giao dịch là một yêu cầu một chiếc, giữ mã, ngày và kênh, tổng 9.408.462 yêu cầu ở kênh 1 và 22.379.862 ở kênh 2. [Hàm tạo đơn cũ](../simulation_four/daily.py) sinh giờ mua đều trong 12 giờ và xáo thứ tự kênh không hoàn lại theo seed 19830921 cộng chỉ số mã. Tất cả chính sách và cả hai lượt chạy dùng cùng chuỗi.
- Mỗi mã bắt đầu với 4 chiếc ở ngày đầu có bán, toàn bộ tồn là ngân sách online. Mỗi hai ngày nhập phần thiếu của sổ tham chiếu đến mức cao hơn giữa 2 chiếc và 3 ngày nhu cầu trung bình lịch sử H&M tối đa 28 ngày, làm tròn lên. Mọi nhánh nhận cùng lượng nhập và giữ tồn dư qua ngày. Tồn chung hiển thị toàn bộ số có sẵn trên cả hai kênh, trừ ngay ở nơi nhận đơn, cập nhật sang kênh kia sau 300 giây. Nhận vượt thì hủy, không giao bù. Khách bị chặn không quay lại.
- Dùng lại [12 đợt walk-forward](../simulation_four/results.json) và kiểm tra mã băm cả 12 tệp cây. Sau 62 ngày khởi động, 12 đợt × 56 ngày liên tiếp, từng đợt chỉ huấn luyện trên các ngày trước 28 ngày hiệu chỉnh liền kề. Mã cần tối thiểu 7 ngày lịch sử. Không huấn luyện lại, không chọn hệ số bằng test. Dùng đặc trưng từ lượng đã giao từng nhánh để tính lại dự báo mỗi sáng. Các đợt đánh giá đã được xem trong nghiên cứu trước.
- Thay riêng nguồn kỳ vọng μ và độ phân tán α bằng bốn phương pháp nghiên cứu. Mean7 làm trơn bằng (tổng giao 7 ngày + 0,5) / 7 và hồi quy Poisson đều có α = 0. Hồi quy NB2 dùng α ước lượng từng đợt. LightGBM có 12 đặc trưng và α hiệu chỉnh NB2 trên validation. Trong [sản phẩm](../../../stock-mode/README.md), bộ chọn ưu tiên `lgbm_nb` với mô hình sản phẩm 22 đặc trưng, tiếp đến `mean7_nb`, sau đó Mean7 hoặc kỳ vọng dòng dự báo với độ phân tán dự phòng. Bốn nhánh ở đây cố định nguồn riêng để so sánh.
- Giả định mỗi sáng nhận hàng, đối soát, áp dụng gợi ý và chia lại hạn mức theo tồn hiện tại, kể cả khi vẫn giữ chế độ riêng. Đếm đổi chế độ chỉ khi chung và riêng đổi qua lại. Sản phẩm mặc định chỉ gợi ý. Mô phỏng không chạy luồng duyệt, kế hoạch đồng bộ, retry, giữ đơn hay chặn cập nhật sau sự cố. Không có số liệu giỏ nhiều chiếc, tồn thực, giờ mua thực hoặc p95 thực. Đây là kết quả hồi cứu của một lịch cung ứng, một độ trễ và một seed.

## Tái lập và kiểm tra

Dùng Go theo [go.mod](../../../../../apps/api/go.mod), Python 3.12 và [các gói đã cố định](../lightgbm_walk/requirements.txt). Chạy từ thư mục gốc của worktree. Cần cache H&M đã chuẩn bị, gồm ma trận, metadata, tám tệp Parquet và `channel1.npy`, cùng 12 model cục bộ của [thí nghiệm bốn mô hình](../simulation_four/README.md). Nếu thiếu model, dùng [fit.py](../lightgbm_walk/fit.py) cho 4 đợt cuối và [extend.py](../simulation_four/extend.py) cho 8 đợt đầu theo hướng dẫn trước. Các lệnh bên dưới không huấn luyện lại.

```powershell
$ai = 'D:/DATNCNTT/DATT-ai-driven-cross-platform/apps/ai'
$py = "$ai/.venv-ai12/Scripts/python.exe"
$env:HM_CACHE = "$ai/results/hm_all"
$env:OPENBLAS_NUM_THREADS = '1'
$env:MKL_NUM_THREADS = '1'
$env:OMP_NUM_THREADS = '4'
$dir = 'docs/ai/forecast/hm_full/stock_mode_go'
foreach ($script in 'backend.py', 'replay.py', 'check.py', 'export.py') {
    & $py -B -u "$dir/$script"
    if ($LASTEXITCODE) { throw "$script failed" }
}
```

[replay.py](replay.py) chạy hai luật tuần tự theo lô mã. Tệp thực thi, cấu hình biên dịch và số đếm trung gian nằm tại `apps/ai/results/hm_all/stock_mode_go/`, được Git bỏ qua. [export.py](export.py) kiểm tra và ghi [JSON](results.json) cùng [CSV](comparison.csv). Trong mỗi kịch bản, sáu phân đoạn `cold`, `early`, `feb_apr`, `apr_jun`, `jun_jul`, `jul_sep` loại trừ nhau. Ba hàng tổng hợp `all`, `eligible`, `last224` có giao nhau.

- Đã chạy các bài kiểm thử stock mode của Go với 369 trường hợp [golden](../../../../../apps/api/internal/modules/ai/testdata/stock_mode_golden.json), kiểm tra cả xác suất, kỳ vọng, hạn mức, ngưỡng, hệ số và chống đổi chế độ. Bộ gọi khớp `buildStockModeAdvice` trên 2.048 trường hợp bổ sung, gồm 1.230 quyết định chia riêng. Cũng kiểm tra tình huống thiếu dự báo hoặc thiếu tín hiệu bán đồng thời hết tồn.
- Trên toàn bộ lượt chạy, kiểm tra số giao theo kênh, số giao không vượt tồn, khóa hạn mức khi chia riêng, đối soát số yêu cầu và chênh lệch tồn cuối từng mã bằng hụt giao ròng. Hai đối chứng cho số đếm trùng nhau khi chạy lại ở cả hai luật. Luôn chung trùng sổ tham chiếu trước đây trên từng cửa sổ vì không dùng điều chuyển.
- [check.py](check.py) kiểm tra thêm trên một tập nhỏ các mã có thời điểm xuất hiện và lượng bán khác nhau. Dựng độc lập đầu vào từng ngày, dùng cách đóng gói khác để gọi cùng mã Go, đối chiếu xác suất bằng SciPy cho luật ngưỡng, dựng sổ nhận đơn theo từng kênh rồi so toàn bộ bộ đếm với chương trình chạy lô. Kiểm tra này bổ sung cho lần chạy toàn danh mục.
