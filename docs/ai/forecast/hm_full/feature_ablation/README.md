# H&M · So sánh LightGBM với 7, 12, 22 và 27 cột

**Thêm 15 biến lịch sử cải thiện cả bốn chỉ số trong cả bốn đợt trên toàn bộ mã đủ điều kiện.** Đổi cách mã hóa thứ có tác động nhỏ hơn và kết quả tùy từng đợt. Trên 224 ngày, bộ 27 cột có MAE, WAPE và NLL thấp nhất. Bộ 22 cột có Brier thấp nhất và đứng đầu về MAE, WAPE, Brier trong nhóm có bán gần đây.

Nếu chọn một bộ để nghiên cứu tiếp, tôi ưu tiên **22 cột** vì Brier tốt nhất ở cả hai nhóm, sai số lượng thấp nhất trên nhóm có bán gần đây và WAPE toàn bộ chỉ cách bộ 27 cột 0,0024 điểm phần trăm. Nếu mục tiêu duy nhất là điểm WAPE hoặc NLL gộp thấp nhất thì 27 cột đứng đầu. Chưa có kiểm định cho thấy chênh lệch nhỏ này có ý nghĩa thống kê.

## 1. Gộp 224 ngày

Toàn bộ **20.859.823 lượt mã hàng theo ngày**, 103.880 mã đủ điều kiện và 8.976.149 chiếc bán ra. Điểm càng thấp càng tốt, in đậm giá trị thấp nhất.

| Cột | MAE | WAPE | Brier | NLL |
|--:|--:|--:|--:|--:|
| 7 | 0,2644505 | 61,4561% | 0,01474898 | 0,2959865 |
| 12 | 0,2645969 | 61,4901% | 0,01475600 | 0,2960065 |
| 22 | 0,2614974 | 60,7698% | **0,01465938** | 0,2928439 |
| 27 | **0,2614873** | **60,7675%** | 0,01466313 | **0,2927972** |

### Nhóm có bán trong tối đa 28 ngày liền trước

Nhóm này có 6.326.007 lượt với 8.930.991 chiếc, chiếm 99,50% tổng số bán được chấm. Điều kiện chọn chỉ dựa vào lịch sử.

| Cột | MAE | WAPE | Brier | NLL |
|--:|--:|--:|--:|--:|
| 7 | 0,8431216 | 59,7201% | 0,04746008 | 0,9204929 |
| 12 | 0,8436951 | 59,7607% | 0,04748348 | 0,9206016 |
| 22 | **0,8415334** | **59,6076%** | **0,04717929** | 0,9150427 |
| 27 | 0,8418293 | 59,6285% | 0,04719196 | **0,9150403** |

**Vì sao thứ hạng WAPE đảo chiều?** So với bộ 22 cột, bộ 27 cột tăng tổng sai số tuyệt đối khoảng 1.871,3 chiếc ở nhóm có bán gần đây nhưng giảm khoảng 2.082,5 chiếc trong 14.533.816 lượt không có bán gần đây. Gộp lại, bộ 27 cột chỉ giảm khoảng 211,2 chiếc sai số tuyệt đối. Các số này tính bằng MAE chưa làm tròn nhân số lượt từng nhóm, không phải số chiếc bán thêm.

### Cách chấm và cách gộp

MAE là trung bình |μ − y| theo chiếc. WAPE bằng tổng |μ − y| chia tổng y. Với từng lượt, Brier lấy trung bình đều sai số bình phương của sáu xác suất bán ít nhất 1, 2, 3, 5, 10 và 12 chiếc. NLL là trung bình âm log tự nhiên của xác suất gán cho y. Gộp MAE, Brier và NLL bằng trọng số số lượt, WAPE bằng trọng số số chiếc bán. Không lấy trung bình đều bốn đợt. Xem [điểm gốc](scores.csv) và [kết quả máy đọc được](results.json).

## 2. Thêm lịch sử và đổi cách mã hóa thứ

Δ là điểm của bộ sau trừ bộ trước, âm nghĩa là cải thiện. Cột cuối đếm số đợt cải thiện trong bốn đợt. MAE và WAPE luôn cùng chiều trên cùng tập chấm.

### Toàn bộ

| So sánh | Δ MAE | Δ WAPE (điểm %) | Δ Brier | Δ NLL | Số đợt giảm MAE / Brier / NLL |
|:--|--:|--:|--:|--:|--:|
| 7 → 22 | -0,0029531 | -0,6863 | -0,00008959 | -0,0031426 | 4 / 4 / 4 |
| 12 → 27 | -0,0031096 | -0,7227 | -0,00009287 | -0,0032092 | 4 / 4 / 4 |
| 7 → 12 | +0,0001464 | +0,0340 | +0,00000702 | +0,0000200 | 2 / 0 / 2 |
| 22 → 27 | -0,0000101 | -0,0024 | +0,00000375 | -0,0000466 | 1 / 2 / 2 |

- **Thêm lịch sử.** 7 → 22 giảm tương đối 1,12% MAE, 0,61% Brier và 1,06% NLL. 12 → 27 giảm tương đối 1,18% MAE, 0,63% Brier và 1,08% NLL. Mức giảm WAPE tương ứng 0,6863 và 0,7227 điểm phần trăm.
- **Đổi một cột thứ sang sáu chỉ báo.** Với sáu biến lịch sử, bộ 7 tốt hơn bộ 12 trên cả bốn điểm gộp. Với lịch sử mở rộng, bộ 22 thắng MAE và WAPE ở ba đợt. Lợi thế của bộ 27 ở đợt 3 đủ bù ba đợt kia. Brier và NLL mỗi bộ thắng hai đợt, nhưng hướng chênh lệch gộp khác nhau.
- **So với mốc 12 cột trước đây.** Bộ 22 giảm WAPE khoảng 0,7203 điểm phần trăm. So sánh trực tiếp 12 → 22 thay đồng thời hai yếu tố, nên không dùng riêng con số này để đo tác dụng của 15 biến.

### Nhóm có bán gần đây

| So sánh | Δ MAE | Δ WAPE (điểm %) | Δ Brier | Δ NLL | Số đợt giảm MAE / Brier / NLL |
|:--|--:|--:|--:|--:|--:|
| 7 → 22 | -0,0015881 | -0,1125 | -0,00028080 | -0,0054502 | 3 / 4 / 4 |
| 12 → 27 | -0,0018658 | -0,1322 | -0,00029152 | -0,0055613 | 3 / 4 / 4 |
| 7 → 12 | +0,0005735 | +0,0406 | +0,00002339 | +0,0001088 | 2 / 0 / 2 |
| 22 → 27 | +0,0002958 | +0,0210 | +0,00001267 | -0,0000024 | 1 / 2 / 2 |

Ở đợt 1, thêm lịch sử làm MAE và WAPE nhóm này tăng trong cả hai cặp, dù Brier và NLL giảm. Tính trên cả bốn đợt, khoảng 83,69% mức giảm tổng sai số tuyệt đối khi đi từ 7 đến 22 cột đến từ nhóm không có bán gần đây. Với 12 → 27, tỷ lệ tương ứng khoảng 81,80%. Vì vậy lợi ích về lượng bán nhỏ hơn khi chỉ xét mã có bán gần đây. [Bảng thay đổi](effects.csv) ghi cả chênh lệch tuyệt đối và tương đối, WAPE trong CSV là tỷ lệ từ 0 đến 1 đối với các điểm đã đo.

## 3. Điểm theo từng đợt 56 ngày

### Toàn bộ mã đủ điều kiện

| Đợt | Cột | MAE | WAPE | Brier | NLL |
|--:|--:|--:|--:|--:|--:|
| 1 | 7 | 0,2558136 | 64,0315% | 0,01516849 | 0,3019721 |
| 1 | 12 | 0,2561697 | 64,1206% | 0,01518042 | 0,3020726 |
| 1 | 22 | **0,2528256** | **63,2835%** | **0,01509517** | **0,2977028** |
| 1 | 27 | 0,2530588 | 63,3419% | 0,01510535 | 0,2977778 |
| 2 | 7 | 0,2781511 | 62,3799% | 0,01456566 | 0,2911306 |
| 2 | 12 | 0,2785879 | 62,4778% | 0,01457831 | 0,2911895 |
| 2 | 22 | **0,2733299** | **61,2986%** | **0,01444055** | **0,2879298** |
| 2 | 27 | 0,2736088 | 61,3612% | 0,01445214 | 0,2880001 |
| 3 | 7 | 0,2993543 | 57,7733% | 0,01639098 | 0,3343323 |
| 3 | 12 | 0,2992715 | 57,7574% | 0,01639425 | 0,3342872 |
| 3 | 22 | 0,2976120 | 57,4371% | 0,01630448 | 0,3317607 |
| 3 | 27 | **0,2970772** | **57,3339%** | **0,01629911** | **0,3314579** |
| 4 | 7 | 0,2262062 | 63,0254% | 0,01299940 | 0,2588913 |
| 4 | 12 | 0,2261284 | 63,0037% | 0,01300071 | 0,2588693 |
| 4 | 22 | **0,2238294** | **62,3632%** | 0,01292528 | 0,2562173 |
| 4 | 27 | 0,2238483 | 62,3685% | **0,01292510** | **0,2562042** |

### Nhóm có bán gần đây

| Đợt | Cột | MAE | WAPE | Brier | NLL |
|--:|--:|--:|--:|--:|--:|
| 1 | 7 | **0,7172619** | **61,7783%** | 0,04337747 | 0,8330155 |
| 1 | 12 | 0,7182684 | 61,8650% | 0,04341231 | 0,8332751 |
| 1 | 22 | 0,7201915 | 62,0307% | **0,04319091** | **0,8286151** |
| 1 | 27 | 0,7208688 | 62,0890% | 0,04322060 | 0,8288249 |
| 2 | 7 | 1,0003035 | 60,5700% | 0,05247858 | 1,0062478 |
| 2 | 12 | 1,0020528 | 60,6760% | 0,05252604 | 1,0065093 |
| 2 | 22 | **0,9913367** | **60,0271%** | **0,05202473** | **0,9984038** |
| 2 | 27 | 0,9924088 | 60,0920% | 0,05206798 | 0,9986659 |
| 3 | 7 | 0,9098101 | 56,4944% | 0,05004110 | 0,9932541 |
| 3 | 12 | 0,9097868 | 56,4930% | 0,05005174 | 0,9932461 |
| 3 | 22 | 0,9095211 | 56,4765% | 0,04977836 | 0,9880211 |
| 3 | 27 | **0,9090656** | **56,4482%** | **0,04976275** | **0,9876568** |
| 4 | 7 | 0,7663656 | 61,2395% | 0,04459342 | 0,8590356 |
| 4 | 12 | 0,7661308 | 61,2207% | 0,04459819 | 0,8589846 |
| 4 | 22 | **0,7650781** | **61,1366%** | 0,04434485 | 0,8543248 |
| 4 | 27 | 0,7651235 | 61,1402% | **0,04434422** | **0,8542663** |

## 4. Số cây và hiệu chỉnh

Mỗi ô là số cây được giữ / hệ số phân tán α của NB2. Có 11 trong 16 lượt chọn mức tối đa 240 cây. Chưa xác định được các lượt đó có tiếp tục cải thiện nếu tăng ngân sách hay không.

| Đợt | 7 cột | 12 cột | 22 cột | 27 cột |
|--:|--:|--:|--:|--:|
| 1 | 240 / 0,284176 | 240 / 0,285657 | 240 / 0,275246 | 240 / 0,276869 |
| 2 | 239 / 0,388635 | 240 / 0,390489 | 240 / 0,379199 | 240 / 0,380951 |
| 3 | 164 / 0,365037 | 193 / 0,363282 | 136 / 0,343901 | 170 / 0,343888 |
| 4 | 240 / 0,251199 | 240 / 0,253331 | 240 / 0,242537 | 240 / 0,243259 |

## Quy trình

Dữ liệu là [bản H&M của thí nghiệm trước](../README.md), đối chiếu SHA-256 của 8 tệp Parquet, ma trận số bán và thông tin mã hàng trước khi chạy. Tổng cộng 31.788.324 giao dịch trong 734 ngày, mỗi dòng tính một chiếc, gộp hai kênh theo article_id. Giữ ngày không bán từ sau lần bán đầu tiên. Dự báo số chiếc bán quan sát trong ngày t khi có ít nhất 7 ngày lịch sử, với dữ liệu đến hết t−1 và thứ của t. Trong test, cập nhật lịch sử sau mỗi ngày, giữ nguyên model và α suốt đợt.

### Bốn cấu hình được huấn luyện mới

| Số cột | Lịch sử | Thứ trong tuần |
|--:|:--|:--|
| 7 | 6 biến cơ sở | weekday dạng số 0–6 |
| 12 | 6 biến cơ sở | dow1–dow6 |
| 22 | 6 cơ sở + 15 bổ sung | weekday dạng số 0–6 |
| 27 | 6 cơ sở + 15 bổ sung | dow1–dow6 |

- Sáu cột đầu theo thứ tự là `log_mean7`, `log_mean28`, `log_lag1`, `log_lag7`, `share_sold28`, `log_periods`. Cả bốn bộ dùng cùng trung bình và độ lệch chuẩn của train từng đợt từ [models.json](../models.json) để chuẩn hóa đúng sáu cột này như [lần chạy 12 cột](../lightgbm_walk/README.md). Giữ nguyên thang đo sau biến đổi của 15 cột bổ sung và thứ trong tuần. Đầu vào cây là float32. Thứ hai có giá trị 0 hoặc cả sáu chỉ báo bằng 0.
- Thêm 15 cột theo thứ tự của [gbm_features](../../../../../apps/ai/forecast/sku24h/features.py) gồm log độ trễ 2–6, log trung bình 14 ngày và cùng thứ, log độ lệch chuẩn 7 và 28 ngày, log mức cao nhất 7 và 28 ngày, số ngày có bán trong tuần, số ngày từ lần bán cuối trong cửa sổ, xu hướng và log trung bình trọng số mũ. Tên theo đúng thứ tự ở [results.json](results.json). Đoạn lịch sử dài nhất là 28 ngày. Khi chưa đủ 14 ngày, xu hướng bằng 0.
- [Model sản phẩm](../../../../../apps/ai/forecast/sku24h/lgbm.py) nhận 22 cột đã biến đổi theo công thức gốc, không chuẩn hóa thêm sáu cột như ở đây, và dùng α phụ thuộc μ. Nghiên cứu dùng α cố định riêng cho từng model và từng đợt. Dù cùng tên cột, các tệp cây mới không thay thế trực tiếp model sản phẩm.

### Lịch walk-forward

Mọi lượt train bắt đầu từ ngày đích 27/09/2018. Các ngày còn lại trong bảng đều thuộc năm 2020, tính cả hai đầu.

| Đợt | Train đến | Lượt train | Validation | Lượt validation | Test | Lượt test | Chiếc bán khi test |
|:--|:--|--:|:--|--:|:--|--:|--:|
| 1 | 14/01 | 26.903.529 | 15/01–11/02 | 2.273.446 | 12/02–07/04 | 4.783.350 | 1.911.008 |
| 2 | 10/03 | 31.529.501 | 11/03–07/04 | 2.430.824 | 08/04–02/06 | 5.108.582 | 2.277.911 |
| 3 | 05/05 | 36.479.355 | 06/05–02/06 | 2.589.552 | 03/06–28/07 | 5.342.338 | 2.768.148 |
| 4 | 30/06 | 41.711.454 | 01/07–28/07 | 2.699.791 | 29/07–22/09 | 5.625.553 | 2.019.082 |

LightGBM 4.7.0, mục tiêu Poisson, seed 42, 4 luồng, learning rate 0,1, tối đa 31 lá, min_data_in_leaf 100, max_delta_step 2, tối đa 255 khoảng mỗi biến. Không lấy mẫu dòng để thay tập huấn luyện, không bỏ cột. Chọn vòng có Poisson NLL validation thấp nhất trong tối đa 240 cây, dừng sớm nếu 25 vòng không cải thiện. Giữ kỳ vọng μ để chấm lượng bán. Trên cùng validation 28 ngày, chọn α theo NLL của NB2 có phương sai μ + αμ² với log α trong [−12, 5], so sánh với biên Poisson α = 0. Không dùng test để chọn vòng hay hiệu chỉnh.

### Kiểm soát bộ nhớ và giới hạn của phép so sánh

Bộ 7 và 12 dùng lại [thuật toán gộp cơ sở](../design.py) theo các số nguyên xác định sáu biến và thứ. Bộ 22 và 27 chỉ gộp khi **cả chuỗi bán trước ngày đích, độ dài cửa sổ và thứ trùng nhau**, so sánh toàn bộ chuỗi khi khóa băm va chạm. Trong mỗi cặp, thứ tự dòng, nhãn, trọng số, cách tính biến lịch sử và cấu hình giống nhau. Chỉ thay biểu diễn thứ. Không đưa giá trị tương lai vào khóa.

Với nhóm có w lượt và tổng nhãn s, đưa vào LightGBM nhãn s/w và trọng số w. Phần mất mát Poisson phụ thuộc μ là wμ − s log μ. Lưu riêng tần số nhãn gốc để tính chính xác các hằng số trong NLL. Giữ mọi lượt kể cả số 0. Khi chấm test chỉ tái sử dụng dự báo cho các đầu vào bằng nhau, tính lỗi cho từng nhãn thật.

So sánh 7 → 22 và 12 → 27 giữ cố định cách mã hóa thứ. Khi thêm biến, những lịch sử trước đây trùng đầu vào có thể khác nhau. Số nhóm do đó tăng, ảnh hưởng ràng buộc số dòng trong lá và việc xác định biên chia. Cả 16 lượt dùng `bin_construct_sample_cnt = 5.000.000`. Số nhóm train cơ sở dưới giới hạn này, số nhóm mở rộng vượt giới hạn nên LightGBM chỉ dùng tối đa 5 triệu nhóm để dựng biên chia. **Toàn bộ nhóm vẫn tham gia tính mất mát và huấn luyện.** Do đó mức thay đổi đo được phản ánh cả cách LightGBM xử lý các đầu vào mới và phép gộp, không tách tuyệt đối ảnh hưởng của từng biến hay cách chia khoảng.

Các ngày test đã được xem trong nghiên cứu trước. Nhiều mã tái xuất hiện qua các đợt và tập train chồng lấn. Kết quả là so sánh hồi cứu, chưa kiểm định ý nghĩa thống kê. Lượng bán có thể chịu giới hạn tồn kho. [Giới hạn dữ liệu](../lightgbm_walk/CAN_CU_DAC_TRUNG_VA_GIOI_HAN.md) còn bao gồm thiếu giờ mua, trạng thái niêm yết, kích thước gốc và lịch khuyến mãi. Không suy ra mức giảm bán vượt, không mô phỏng tồn kho ở đây.

| Đợt | Nhóm train 7 và 12 | Nhóm train 22 và 27 |
|--:|--:|--:|
| 1 | 3.298.203 | 9.050.951 |
| 2 | 3.545.118 | 9.964.374 |
| 3 | 3.801.186 | 10.784.977 |
| 4 | 4.107.163 | 11.693.266 |

## Kiểm chứng và tái lập

- [Đối chiếu đặc trưng](check_features.py) gọi trực tiếp mã sản phẩm trên 4.422 cửa sổ, gồm đủ độ dài 7 đến 28 ngày. Sai khác lớn nhất bằng 0 và không phát hiện cột thay đổi khi sửa số bán từ t trở đi. So sánh 26.756 lượt với cách gộp bằng từ điển Python cho cùng 10.125 nhóm. Các tập nhỏ này chỉ dùng để kiểm thử.
- [Chấm điểm](evaluate_grid.py) kiểm tra danh sách mã và ngày bằng điều kiện đủ lịch sử, đối chiếu số lượt và số bán hai nhóm với báo cáo trước. Dùng SciPy tính lại các chỉ số từ cùng dự báo và nhãn của toàn bộ 16 lượt, sai khác tuyệt đối lớn nhất 1,53 × 10⁻¹².
- [Kiểm tra tổng hợp](verify_grid.py) xác nhận 4 model 12 cột mới trùng SHA-256 cũ. Chênh lệch điểm từng đợt với lần trước tối đa 6,63 × 10⁻¹². Kiểm tra đầu vào từng cặp, dấu kiểm tổng có trọng số theo sáu cột chung và thứ, tần số nhãn, công thức gộp, 40 hàng điểm và 160 hàng thay đổi. Xem [checks.json](checks.json).

Chạy từ gốc worktree bằng Python 3.12 với [các phiên bản thư viện của lần trước](../lightgbm_walk/requirements.txt). Dùng cache nguồn đã chuẩn bị theo [hướng dẫn H&M](../README.md). Đường dẫn bên dưới là môi trường dùng khi thực nghiệm.

```powershell
$ai = 'D:/DATNCNTT/DATT-ai-driven-cross-platform/apps/ai'
$py = "$ai/.venv-ai12/Scripts/python.exe"
$env:HM_CACHE = "$ai/results/hm_all"
$env:OPENBLAS_NUM_THREADS = '1'
$env:MKL_NUM_THREADS = '1'
$env:OMP_NUM_THREADS = '4'
$dir = 'docs/ai/forecast/hm_full/feature_ablation'
& $py -B -u "$dir/check_features.py"
if ($LASTEXITCODE) { throw 'feature check failed' }
foreach ($family in 'basic','wide') {
    & $py -B -u "$dir/train_grid.py" $family
    if ($LASTEXITCODE) { throw "training failed for $family" }
}
foreach ($script in 'evaluate_grid.py','verify_grid.py') {
    & $py -B -u "$dir/$script"
    if ($LASTEXITCODE) { throw "$script failed" }
}
```

[train_grid.py](train_grid.py) và [extended.py](extended.py) xử lý từng lượt tuần tự. Cache và 16 mô hình LightGBM đã huấn luyện nằm ngoài Git trong `apps/ai/results/hm_all/feature_ablation/`. Tệp `f<ID>-<số cột>.txt` có JSON cùng tên ghi mã băm và hiệu chỉnh. ID 3, 2, 1, 0 lần lượt là đợt 1, 2, 3, 4. Khi chạy lại cùng cấu hình, chương trình chỉ bỏ qua model đã có tệp tiến độ và khớp mã băm. Nếu muốn huấn luyện mới hoàn toàn, dùng worktree có thư mục cache thí nghiệm trống.
