# Độ nhạy chi phí bán vượt và mất bán trên H&M

**Với luật Go hiện tại (k = 20), nếu mất bán là hụt giao ròng, Mean7 dẫn đầu bốn mô hình khi r dưới 3,777, Poisson dẫn đầu trong khoảng tiếp theo đến 5,033 và LightGBM dẫn đầu trên mốc đó.** Nếu tính từng lượt bị chặn là một cơ hội mất riêng biệt, Mean7 vẫn dẫn đầu bốn mô hình từ r = 0 đến 100. Khi tính cả hai đối chứng, luôn chung có điểm thấp nhất trong khoảng này theo lượt bị chặn.

Phân tích trên 31.788.324 yêu cầu mô phỏng trong 734 ngày từ 20/09/2018 đến 22/09/2020. Không có tỷ lệ nào dưới đây được coi là chi phí thực của H&M. Dữ liệu mua là dữ liệu quan sát, còn giờ đặt, tồn, đồng bộ, nhận vượt và chặn mua đều do mô phỏng.

## 1. Hai cách đo mất bán

**r** là chi phí một chiếc nhận bán vượt chia cho chi phí một đơn vị mất bán, với mẫu số dương. **k** là hệ số bên trong quyết định chuyển tồn chung hay riêng của Go. Giữ k cố định và thay r chỉ thay cách chấm cùng các đơn đã mô phỏng. Thay k có thể làm thay đổi chế độ, số giao, lịch sử dự báo và số tồn những ngày sau.

Mỗi cách đánh giá chỉ dùng **một** trong hai số hạng mất bán. Gọi O là số chiếc đã nhận bán vượt tồn phải hủy.

- Theo **hụt giao ròng**, điểm bằng r × O + G, với G bằng số giao nếu luôn chung trừ số giao của phương án, giữ nguyên dấu. Đây là chênh lệch lượng giao trong khoảng đang xét.
- Theo **lượt bị chặn**, điểm bằng r × O + B, với B là số lần khách không mua được ở kênh đã hết phần dù kho còn hàng. Nhiều lượt có thể liên quan đến cùng một chiếc. Chiếc đó có thể bán sau. B không phải số khách mất vĩnh viễn.

Điểm trên 1.000 yêu cầu bằng tổng điểm nhân 1.000 rồi chia số yêu cầu của cửa sổ. Cùng mẫu số nên thứ hạng giữ nguyên. Đây là điểm quy đổi, không phải doanh thu hay số tiền. Không có dữ liệu xác định r thực tế, và đơn vị của mẫu số khác nhau giữa hai cách tính.

### Số đếm ở k = 20, toàn bộ 734 ngày

| Mã | Chính sách | Nhận vượt O | Hụt giao G | Chặn khi còn tồn B |
|:--|:--|--:|--:|--:|
| M | Mean7 làm trơn | 4.731 | 1.286 | 131.545 |
| P | Hồi quy Poisson | 4.619 | 1.709 | 169.393 |
| N | Hồi quy NB2 | 4.101 | 5.946 | 203.089 |
| L | LightGBM + NB2 | 3.893 | 5.363 | 233.032 |
| C | Luôn chung | 5.887 | 0 | 0 |
| R | Luôn riêng | 0 | 132.561 | 3.452.741 |

![Khoảng tỷ lệ chi phí có điểm thấp nhất](cost-ranges.png)

## 2. Ngưỡng hòa điểm chính xác trên toàn miền r ≥ 0

Các khoảng dưới đây **bao gồm hai đầu hữu hạn**. Tại mỗi mốc chung, hai phương án liền nhau hòa hạng nhất. Dùng phân số khi quyết định gần ranh giới. Cột số thập phân chỉ để đọc nhanh.

### Mất bán theo hụt giao ròng

| Thứ tự khi tăng r | Chỉ bốn mô hình | Thêm hai đối chứng | Mốc vào hạng nhất khi xét sáu |
|:--|:--|:--|--:|
| Luôn chung | — | [0, 643/578] | 0 |
| Mean7 | [0, 423/112] | [643/578, 423/112] | 1,112457 |
| Poisson | [423/112, 609/121] | [423/112, 609/121] | 3,776786 |
| LightGBM | [609/121, ∞) | [609/121, 127198/3893] | 5,033058 |
| Luôn riêng | — | [127198/3893, ∞) | 32,673517 |

**NB2 bị LightGBM trội cả hai thành phần** vì LightGBM nhận vượt ít hơn 208 chiếc và hụt giao ít hơn 583 chiếc. NB2 luôn đắt hơn 208r + 583 điểm trong phép tính này. Poisson chỉ dẫn đầu ở một khoảng hẹp. Ví dụ r = 5, Poisson đạt 24.804 điểm, thấp hơn LightGBM đúng 24 điểm. Khi tăng lên r = 6, LightGBM thấp hơn Poisson 702 điểm.

### Mất bán theo lượt bị chặn

| Thứ tự khi tăng r | Chỉ bốn mô hình | Thêm hai đối chứng | Mốc vào hạng nhất khi xét sáu |
|:--|:--|:--|--:|
| Luôn chung | — | [0, 203089/1786] | 0 |
| Mean7 | [0, 11924/105] | Không có | — |
| NB2 | [11924/105, 29943/208] | [203089/1786, 29943/208] | 113,711646 |
| LightGBM | [29943/208, ∞) | [29943/208, 3219709/3893] | 143,956731 |
| Luôn riêng | — | [3219709/3893, ∞) | 827,050861 |

Mốc Mean7 và NB2 trong nhóm bốn là 11924/105 ≈ 113,561905. Ở định nghĩa này, **không có cặp nào trội cả hai thành phần**. Dù vậy, Poisson không đứng đầu ở bất kỳ r nào. Khi thêm hai đối chứng, Mean7 cũng không đứng đầu. Có phương án đánh đổi được cả hai mặt nhưng vẫn luôn thua ít nhất một đối thủ theo tổng điểm tuyến tính.

## 3. Xếp hạng tại các tỷ lệ minh họa, k = 20

M, P, N, L lần lượt là Mean7, Poisson, NB2 và LightGBM. C là luôn chung, R là luôn riêng. Ký hiệu < nghĩa là ít điểm hơn. [Bảng điểm](scores.csv) có tổng, điểm trên 1.000 và cả hai hạng của từng phương án, kể cả phương án không đứng đầu.

### Theo hụt giao ròng

| r | Xếp hạng từ thấp đến cao | Tốt nhất trong 4 mô hình | Tổng điểm tốt nhất trong 6 | Điểm / 1.000 |
|--:|:--|:--|--:|--:|
| 0 | C < M < P < L < N < R | M | 0 | 0,0000 |
| 1 | C < M < P < L < N < R | M | 5.887 | 0,1852 |
| 2 | M < P < C < L < N < R | M | 10.748 | 0,3381 |
| 3 | M < P < L < C < N < R | M | 15.479 | 0,4869 |
| 4 | P < M < L < N < C < R | P | 20.185 | 0,6350 |
| 5 | P < L < M < N < C < R | P | 24.804 | 0,7803 |
| 6 | L < P < M < N < C < R | L | 28.721 | 0,9035 |
| 10 | L < N < P < M < C < R | L | 44.293 | 1,3934 |
| 20 | L < N < P < M < C < R | L | 83.223 | 2,6180 |
| 30 | L < N < R < P < M < C | L | 122.153 | 3,8427 |
| 50 | R < L < N < P < M < C | L | 132.561 | 4,1701 |
| 100 | R < L < N < P < M < C | L | 132.561 | 4,1701 |

### Theo lượt bị chặn

| r | Xếp hạng từ thấp đến cao | Tốt nhất trong 4 mô hình | Tổng điểm tốt nhất trong 6 | Điểm / 1.000 |
|--:|:--|:--|--:|--:|
| 0 | C < M < P < N < L < R | M | 0 | 0,0000 |
| 1 | C < M < P < N < L < R | M | 5.887 | 0,1852 |
| 2 | C < M < P < N < L < R | M | 11.774 | 0,3704 |
| 3 | C < M < P < N < L < R | M | 17.661 | 0,5556 |
| 4 | C < M < P < N < L < R | M | 23.548 | 0,7408 |
| 5 | C < M < P < N < L < R | M | 29.435 | 0,9260 |
| 6 | C < M < P < N < L < R | M | 35.322 | 1,1112 |
| 10 | C < M < P < N < L < R | M | 58.870 | 1,8519 |
| 20 | C < M < P < N < L < R | M | 117.740 | 3,7039 |
| 30 | C < M < P < N < L < R | M | 176.610 | 5,5558 |
| 50 | C < M < P < N < L < R | M | 294.350 | 9,2597 |
| 100 | C < M < N < L < P < R | M | 588.700 | 18,5194 |

## 4. Độ ổn định theo thời gian, k = 20

Cửa sổ đủ lịch sử gồm 27.778.995 yêu cầu. Trong đó 224 ngày cuối (12/02–22/09/2020) có 8.976.149 yêu cầu, tương ứng 20.859.823 lượt mã hàng theo ngày. Các cửa sổ lồng nhau, không cộng dồn.

- **Đủ lịch sử.** Cả bốn mô hình đã cùng dùng chung ở phần khởi động, nên loại phần này bớt 696 chiếc nhận vượt của mỗi mô hình, không đổi chênh lệch giữa chúng. Các mốc hòa trong nhóm bốn giống toàn kỳ. Nếu thêm đối chứng và tính lượt chặn, C chuyển sang N tại 203089/1786, N sang L tại 29943/208, L sang R tại 2461837/3197 ≈ 770,046.
- **224 ngày cuối.** Trong bốn mô hình, theo hụt ròng chỉ còn Mean7 rồi LightGBM, đổi tại 663/203 ≈ 3,266. Poisson bị Mean7 trội và NB2 bị LightGBM trội. Theo lượt chặn cũng là Mean7 rồi LightGBM, đổi tại 21733/203 ≈ 107,059. Khi xét sáu theo lượt chặn, thứ tự là C, L, R với hai mốc 20617/188 ≈ 109,665 và 813605/763 ≈ 1.066,324.
- **Ảnh hưởng của tồn chuyển tiếp.** Luôn riêng có G = −21.702 ở phần đủ lịch sử và G = −11.898 ở 224 ngày cuối, cùng O = 0. Vì vậy luôn riêng đứng đầu về điểm hụt ròng có dấu tại mọi r ≥ 0 trong hai cửa sổ này. Luôn riêng từng giao ít hơn 154.263 chiếc ở phần khởi động nên có hàng dư để giao sau. Trên toàn kỳ, G = 132.561. Điểm âm không phải lợi nhuận. Không dùng riêng cửa sổ có tồn đầu kỳ khác nhau để kết luận luôn riêng hiệu quả nhất.

### Kiểm tra từng đợt 56 ngày trong bốn mô hình

| Ngày năm 2020 | Theo hụt ròng khi tăng r | Theo lượt chặn khi tăng r |
|:--|:--|:--|
| 12/02–07/04 | L ở mọi r | M → L tại 4735/23 |
| 08/04–02/06 | P → L tại 79/10 | M → L tại 670/7 |
| 03/06–28/07 | M → L tại 768/71 | M → N tại 4927/60, N → L tại 1933/11 |
| 29/07–22/09 | P → L tại 59/18 | M → L tại 454/5 |

Ở r = 3, theo hụt ròng bốn đợt lần lượt chọn L, P, M, P. Chấm gộp chọn M. Đây là kiểm tra độ ổn định trên dữ liệu hồi cứu với một seed và một lịch nhập, không phải bốn phép thử độc lập.

## 5. Thực nghiệm thay hệ số điều khiển từ 20 xuống 3

Đã chạy lại cả 105.542 mã trong danh mục. Bảng ghi số đếm mới với k = 3. Hai đối chứng giữ nguyên kết quả khi thay k.

| Phương án | Nhận vượt | Hụt giao ròng | Chặn khi còn hàng | Giao thành công | Đổi chế độ |
|:--|--:|--:|--:|--:|--:|
| Mean7 | 5.432 | 211 | 40.314 | 27.126.307 | 20.983 |
| Poisson | 5.318 | 370 | 62.095 | 27.126.148 | 25.598 |
| NB2 | 5.476 | 831 | 30.908 | 27.125.687 | 14.358 |
| LightGBM | 5.280 | 419 | 51.556 | 27.126.099 | 25.139 |
| Luôn chung | 5.887 | 0 | 0 | 27.126.518 | 0 |
| Luôn riêng | 0 | 132.561 | 3.452.741 | 26.993.957 | 0 |

Giảm k làm cả bốn mô hình ít đổi chế độ, tăng số nhận vượt và giảm số lượt bị chặn. Ví dụ, với LightGBM, k = 3 làm tăng 1.387 chiếc nhận vượt, giao thêm 4.944 chiếc và tránh 181.476 lượt bị chặn so với k = 20. Khi thay r trên cùng kết quả k = 20 thì ba số đếm này hoàn toàn không đổi.

### Đặt cùng một tỷ lệ đánh giá cho cả hai cấu hình

Mỗi ô ghi **tổng điểm (điểm trên 1.000 yêu cầu)**. Điểm thấp hơn tốt hơn.

| Mô hình | Hụt ròng r = 3, k = 20 | Hụt ròng r = 3, k = 3 | Hụt ròng r = 20, k = 20 | Hụt ròng r = 20, k = 3 |
|:--|--:|--:|--:|--:|
| Mean7 | 15.479 (0,487) | 16.507 (0,519) | 95.906 (3,017) | 108.851 (3,424) |
| Poisson | 15.566 (0,490) | 16.324 (0,514) | 94.089 (2,960) | 106.730 (3,358) |
| NB2 | 18.249 (0,574) | 17.259 (0,543) | 87.966 (2,767) | 110.351 (3,471) |
| LightGBM | 17.042 (0,536) | 16.259 (0,511) | 83.223 (2,618) | 106.019 (3,335) |

Ở r = 3, LightGBM giảm 783 điểm khi chuyển sang k = 3, nhưng vẫn cao hơn Mean7 ở k = 20 đúng 780 điểm. Khi r = 20, cả bốn mô hình đều có điểm theo hụt ròng thấp hơn ở k = 20.
| Mô hình | Lượt chặn r = 3, k = 20 | Lượt chặn r = 3, k = 3 | Lượt chặn r = 20, k = 20 | Lượt chặn r = 20, k = 3 |
|:--|--:|--:|--:|--:|
| Mean7 | 145.738 (4,585) | 56.610 (1,781) | 226.165 (7,115) | 148.954 (4,686) |
| Poisson | 183.250 (5,765) | 78.049 (2,455) | 261.773 (8,235) | 168.455 (5,299) |
| NB2 | 215.392 (6,776) | 47.336 (1,489) | 285.109 (8,969) | 140.428 (4,418) |
| LightGBM | 244.711 (7,698) | 67.396 (2,120) | 310.892 (9,780) | 157.156 (4,944) |

Theo lượt chặn, ở r = 3 và r = 20, k = 3 cải thiện cả bốn mô hình. Luôn chung vẫn có điểm thấp hơn tất cả các mô hình ở hai mức này.

### Khi nào hai cấu hình hòa nhau ở cùng một mô hình?

Ở cả hai định nghĩa cho trọn 734 ngày, dưới mốc tương ứng k = 3 ít điểm hơn, trên mốc k = 20 ít điểm hơn. Đây là giao điểm giữa hai lần mô phỏng của **cùng mô hình**, không phải giao điểm giữa hai mô hình.

| Mô hình | Theo hụt ròng | Theo lượt chặn |
|:--|--:|--:|
| Mean7 | 1075/701 | 91231/701 |
| Poisson | 1339/699 | 35766/233 |
| NB2 | 93/25 | 172181/1375 |
| LightGBM | 4944/1387 | 181476/1387 |

Với k = 3, theo hụt ròng, nhóm bốn mô hình đổi từ Mean7 sang LightGBM tại 26/19. Nếu thêm đối chứng, luôn chung dẫn đầu đến 211/455, sau đó là Mean7 rồi LightGBM, trước khi luôn riêng dẫn đầu từ 66071/2640. Theo lượt chặn, nhóm bốn đổi từ NB2 sang LightGBM tại 5162/49. Nếu thêm đối chứng, thứ tự C → N → L → R có ba mốc 30908/411, 5162/49 và 680237/1056. Hai phương án liền nhau hòa tại mốc chung.

Chỉ hai cấu hình k được thử. Không thể từ đó kết luận đã tìm được k tối ưu hoặc cần đặt k bằng r. Hơn nữa, chưa tính chi phí thay chế độ, lỗi đồng bộ, khách quay lại hoặc tác động kinh doanh dài hạn.

## 6. Kiểm toán và tái lập

Nguồn k = 20 là [kết quả Go đã kiểm chứng](../stock_mode_go/results.json), chỉ lấy nhánh `cost`. Tệp [k3.json](k3.json) là lần phát lại đầy đủ mới. Cả hai dùng H&M từ 20/09/2018 đến 22/09/2020, seed 19830921, cùng giờ đặt giả lập theo hai kênh, 4 chiếc ban đầu, nhập mỗi 2 ngày với mục tiêu 3 ngày, trễ 300 giây, p95 cộng thêm 0, không tự điều chuyển. [Giao thức chi tiết](../stock_mode_go/README.md) mô tả cách chọn nguồn dự báo riêng từng phương pháp, áp dụng khuyến nghị hằng ngày và cập nhật lịch sử giao của từng nhánh.

[replay_k3.py](replay_k3.py) tạo bản thử nghiệm riêng ngoài Git, truyền k = 3 vào hàm quyết định Go và phép đối chiếu dịch vụ. Không thay mặc định sản phẩm. Kiểm tra 369 trường hợp golden và 2.048 ca so với dịch vụ ở k = 3. Kiểm tra mã băm dữ liệu và 12 model, cân bằng tồn cuối từng mã, số giao và số yêu cầu. Đối chứng luôn chung, luôn riêng và cả phần khởi động khớp lần chạy k = 20. Mô phỏng không huấn luyện lại và không chạy kênh thật.

[sensitivity.py](sensitivity.py) tính giao điểm của hai hàm aᵢr + bᵢ bằng (bⱼ − bᵢ)/(aᵢ − aⱼ) nếu hệ số góc khác nhau. Với từng phương án, giao các bất đẳng thức “điểm không cao hơn mọi đối thủ” với r ≥ 0. Dùng phân số chính xác và giữ các đầu mút hòa. [check.py](check.py) kiểm tra độc lập bằng cách chấm ngay tại từng giao điểm, giữa hai giao điểm, tại 0 và sau giao điểm cuối. Kiểm tra cả điểm, xếp hạng và mức chênh giữa hai cấu hình.

- [scores.csv](scores.csv) chứa điểm của từng chính sách theo k, cửa sổ, định nghĩa và r. Hạng 1 tốt nhất. Hai đối chứng để trống hạng nhóm bốn.
- [crossings.csv](crossings.csv) ghi mọi giao điểm từng cặp không âm, kể cả cặp hòa khi một phương án khác tốt hơn. Hai cờ `optimum_four` và `optimum_six` cho biết cặp đó có đồng hạng nhất hay không.
- [intervals.json](intervals.json) chứa khoảng đóng của từng phương án đứng đầu, phương án bị trội và phương án không bao giờ đứng đầu. `null` ở đầu phải nghĩa là không bị chặn trên.
- [k3_minus_k20.csv](k3_minus_k20.csv) ghi thay đổi khi dùng k = 3 thay k = 20. Hai cột `delta_at_3` và `delta_at_20` là chênh điểm ở r = 3 và r = 20. Số âm có lợi cho k = 3.

Từ gốc worktree, chạy lại phân tích bằng Python 3.12 với hai JSON đã lưu. [Biểu đồ](chart.py) dùng Matplotlib 3.8.2. Nếu cần tái chạy cả mô phỏng, chuẩn bị môi trường và cache như [lần chạy Go](../stock_mode_go/README.md), sau đó chạy thêm dòng chú thích trước bước phân tích.

```powershell
$ai = 'D:/DATNCNTT/DATT-ai-driven-cross-platform/apps/ai'
$py = "$ai/.venv-ai12/Scripts/python.exe"
$env:HM_CACHE = "$ai/results/hm_all"
$env:OPENBLAS_NUM_THREADS = '1'
$env:MKL_NUM_THREADS = '1'
$env:OMP_NUM_THREADS = '4'
$dir = 'docs/ai/forecast/hm_full/cost_sensitivity'
# & $py -B -u "$dir/replay_k3.py"
foreach ($script in 'sensitivity.py', 'check.py', 'chart.py') {
    & $py -B "$dir/$script"
    if ($LASTEXITCODE) { throw "$script failed" }
}
```
