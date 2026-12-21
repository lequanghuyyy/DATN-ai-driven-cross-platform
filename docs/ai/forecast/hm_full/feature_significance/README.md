# H&M · Kiểm định ghép cặp các bộ đặc trưng LightGBM

**Có bằng chứng cho lợi ích dự báo của 15 biến lịch sử bổ sung. Chưa có đủ bằng chứng để chọn 22 hay 27 cột theo các chỉ tiêu đã kiểm định.** Với luật tồn kho Go, bộ 22 giảm chặn khi còn hàng và giảm chuyển chế độ so với 7 cột, đồng thời tăng bán vượt. Không cặp nào cho thấy chênh lệch có ý nghĩa về số chiếc thực giao sau hiệu chỉnh.

Đã chấm lại toàn bộ 20.859.823 lượt mã theo ngày trong 224 ngày và mô phỏng lại 31.788.324 yêu cầu trong 734 ngày, không huấn luyện lại. Bốn bộ đều dùng LightGBM với NB2. Bộ 7 và 12 dùng 6 biến lịch sử, bộ 22 và 27 dùng 21 biến lịch sử. Bộ 7 và 22 dùng thứ dạng số, bộ 12 và 27 dùng sáu chỉ báo.

## Kết quả chính

Kiểm định hai phía bằng bootstrap ghép cặp khối tròn 14 ngày với 49.999 lần lặp, hiệu chỉnh Holm mức 5% cho cả 42 giả thuyết chính. **20/42** đạt ngưỡng và cùng đứng vững ở khối 7 và 28 ngày. Trong đó có 12/18 giả thuyết dự báo và 8/24 giả thuyết tồn kho.

| Cặp | Dự báo đạt ngưỡng | Tồn kho đạt ngưỡng | Tổng trên 7 |
|:--|:--|:--|--:|
| 7 → 12 | Không có | Không có | 0 |
| 7 → 22 | Giảm MAE/WAPE, Brier, NLL | Tăng bán vượt, giảm chặn, giảm đổi chế độ | 6 |
| 7 → 27 | Giảm MAE/WAPE, Brier, NLL | Tăng bán vượt, giảm đổi chế độ | 5 |
| 12 → 22 | Giảm MAE/WAPE, Brier, NLL | Tăng bán vượt, giảm đổi chế độ | 5 |
| 12 → 27 | Giảm MAE/WAPE, Brier, NLL | Giảm đổi chế độ | 4 |
| 22 → 27 | Không có | Không có | 0 |

**Quy mô thực tế**

- **7 → 22** giữ nguyên cách biểu diễn thứ. WAPE giảm từ 61,4561% xuống 60,7698%. Mô phỏng ghi nhận bán vượt tăng từ 3.882 lên 3.942 chiếc, chặn giảm từ 232.851 xuống 229.185 lượt, chuyển chế độ giảm từ 140.786 xuống 135.799 lần. Trên mỗi triệu yêu cầu, chênh lệch tương ứng là +1,89 chiếc, −115,33 lượt và −156,88 lần. Giao thêm 131 chiếc, KTC 95% từ −336 đến +602 chiếc, p Holm 1,00000.
- **12 → 27** cũng giữ nguyên cách biểu diễn thứ. WAPE giảm 0,72265 điểm phần trăm, giảm 5.060 lần đổi chế độ. Dù số chặn giảm 3.974 lượt, độ bất định lớn và p Holm bằng 0,97274. Không suy ra rằng mọi bộ mở rộng đều giảm chặn một cách ổn định.
- **22 → 27** chỉ đổi cách mã hóa thứ. WAPE giảm 0,00235 điểm phần trăm. Bán vượt giảm 14 chiếc, chặn giảm 127 lượt, giao ít hơn 132 chiếc và đổi chế độ thêm 413 lần. Khoảng ước lượng cho chênh lệch số giao từ −507 đến +225 chiếc. Chưa đủ cơ sở thống kê để khẳng định bộ nào tốt hơn. Nếu giữ 22 cột vì đơn giản hơn hoặc vì số giao quan sát được, đó là lựa chọn vận hành.
- **7 → 12** cũng chỉ đổi cách mã hóa thứ. Chỉ riêng Brier vượt ngưỡng ở khối 7 ngày (p Holm 0,04356), không đạt ở 14 hoặc 28 ngày. Đây là giả thuyết tăng thêm duy nhất khi đổi độ dài khối chính sang 7 ngày.

### Cách đọc bảng

Δ bằng bộ bên phải trừ bộ bên trái. Tất cả chỉ tiêu bên dưới càng thấp càng tốt. Khoảng tin cậy (KTC) 95% và p thô dùng khối 14 ngày. Ba cột cuối là p đã hiệu chỉnh Holm ở từng độ dài, **in đậm khi ≤ 0,05**. KTC tính riêng từng cặp, không đồng thời. Khoảng số đếm làm tròn đến đơn vị. Cột WAPE báo mức thay đổi theo điểm phần trăm.

### Dự báo chính · 224 ngày, 8.976.149 chiếc

| Cặp | Chỉ tiêu | Δ | KTC 95% | p thô | Holm 14 | Holm 7 | Holm 28 |
|:--|:--|--:|:--|--:|--:|--:|--:|
| 7 → 12 | MAE | +0,0001464 | [-0,0001037 đến +0,0004475] | 0,29540 | 1,00000 | 1,00000 | 1,00000 |
| 7 → 12 | WAPE (điểm %) | +0,03403 | [-0,02338 đến +0,10495] | 0,29540 | 1,00000 | 1,00000 | 1,00000 |
| 7 → 12 | Brier | +0,0000070 | [+0,0000019 đến +0,0000127] | 0,00952 | 0,19040 | **0,04356** | 0,54264 |
| 7 → 12 | NLL | +0,0000200 | [-0,0000298 đến +0,0000751] | 0,45542 | 1,00000 | 1,00000 | 1,00000 |
| 7 → 22 | MAE | -0,0029531 | [-0,0037194 đến -0,0023509] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| 7 → 22 | WAPE (điểm %) | -0,68627 | [-0,86971 đến -0,53272] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| 7 → 22 | Brier | -0,0000896 | [-0,0001100 đến -0,0000732] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| 7 → 22 | NLL | -0,0031426 | [-0,0035481 đến -0,0027634] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| 7 → 27 | MAE | -0,0029632 | [-0,0036217 đến -0,0024578] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| 7 → 27 | WAPE (điểm %) | -0,68863 | [-0,83894 đến -0,56720] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| 7 → 27 | Brier | -0,0000858 | [-0,0001060 đến -0,0000686] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| 7 → 27 | NLL | -0,0031893 | [-0,0035630 đến -0,0028317] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| 12 → 22 | MAE | -0,0030995 | [-0,0040846 đến -0,0023591] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| 12 → 22 | WAPE (điểm %) | -0,72030 | [-0,95906 đến -0,53187] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| 12 → 22 | Brier | -0,0000966 | [-0,0001161 đến -0,0000808] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| 12 → 22 | NLL | -0,0031626 | [-0,0035769 đến -0,0027826] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| 12 → 27 | MAE | -0,0031096 | [-0,0039865 đến -0,0024845] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| 12 → 27 | WAPE (điểm %) | -0,72265 | [-0,92817 đến -0,56803] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| 12 → 27 | Brier | -0,0000929 | [-0,0001113 đến -0,0000773] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| 12 → 27 | NLL | -0,0032092 | [-0,0035857 đến -0,0028579] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| 22 → 27 | MAE | -0,0000101 | [-0,0002112 đến +0,0001739] | 0,91646 | 1,00000 | 1,00000 | 1,00000 |
| 22 → 27 | WAPE (điểm %) | -0,00235 | [-0,04634 đến +0,04200] | 0,91646 | 1,00000 | 1,00000 | 1,00000 |
| 22 → 27 | Brier | +0,0000037 | [-0,0000006 đến +0,0000081] | 0,08700 | 1,00000 | 1,00000 | 1,00000 |
| 22 → 27 | NLL | -0,0000466 | [-0,0001365 đến +0,0000326] | 0,28718 | 1,00000 | 1,00000 | 1,00000 |

### Tồn kho chính · 734 ngày từ 20/09/2018 đến 22/09/2020

| Cặp | Chỉ tiêu | Δ | KTC 95% | p thô | Holm 14 | Holm 7 | Holm 28 |
|:--|:--|--:|:--|--:|--:|--:|--:|
| 7 → 12 | Bán vượt | +11 | [-7 đến +29] | 0,25148 | 1,00000 | 1,00000 | 1,00000 |
| 7 → 12 | Chặn | +181 | [-1.125 đến +1.678] | 0,79980 | 1,00000 | 1,00000 | 1,00000 |
| 7 → 12 | Hụt giao | 0 | [-268 đến +270] | 1,00000 | 1,00000 | 1,00000 | 1,00000 |
| 7 → 12 | Đổi chế độ | +486 | [+114 đến +864] | 0,01060 | 0,20140 | 0,32794 | 0,53800 |
| 7 → 22 | Bán vượt | +60 | [+35 đến +86] | 0,00004 | **0,00104** | **0,00104** | **0,00084** |
| 7 → 22 | Chặn | -3.666 | [-5.764 đến -1.511] | 0,00080 | **0,01840** | **0,02070** | **0,01702** |
| 7 → 22 | Hụt giao | -131 | [-602 đến +336] | 0,58028 | 1,00000 | 1,00000 | 1,00000 |
| 7 → 22 | Đổi chế độ | -4.987 | [-5.904 đến -4.083] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| 7 → 27 | Bán vượt | +46 | [+21 đến +72] | 0,00056 | **0,01344** | **0,01824** | **0,00960** |
| 7 → 27 | Chặn | -3.793 | [-7.586 đến -948] | 0,02772 | 0,49896 | 0,39780 | 0,54264 |
| 7 → 27 | Hụt giao | +1 | [-442 đến +445] | 0,99810 | 1,00000 | 1,00000 | 1,00000 |
| 7 → 27 | Đổi chế độ | -4.574 | [-5.592 đến -3.559] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| 12 → 22 | Bán vượt | +49 | [+26 đến +73] | 0,00008 | **0,00200** | **0,00250** | **0,00300** |
| 12 → 22 | Chặn | -3.847 | [-6.573 đến -1.131] | 0,00548 | 0,12056 | 0,05376 | 0,19320 |
| 12 → 22 | Hụt giao | -131 | [-636 đến +356] | 0,60640 | 1,00000 | 1,00000 | 1,00000 |
| 12 → 22 | Đổi chế độ | -5.473 | [-6.458 đến -4.507] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| 12 → 27 | Bán vượt | +35 | [+11 đến +61] | 0,00736 | 0,15456 | 0,14400 | 0,19008 |
| 12 → 27 | Chặn | -3.974 | [-8.787 đến -514] | 0,05722 | 0,97274 | 0,72318 | 1,00000 |
| 12 → 27 | Hụt giao | +1 | [-488 đến +480] | 0,99840 | 1,00000 | 1,00000 | 1,00000 |
| 12 → 27 | Đổi chế độ | -5.060 | [-6.086 đến -4.052] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| 22 → 27 | Bán vượt | -14 | [-37 đến +8] | 0,23424 | 1,00000 | 1,00000 | 1,00000 |
| 22 → 27 | Chặn | -127 | [-3.579 đến +2.534] | 0,93682 | 1,00000 | 1,00000 | 1,00000 |
| 22 → 27 | Hụt giao | +132 | [-225 đến +507] | 0,47576 | 1,00000 | 1,00000 | 1,00000 |
| 22 → 27 | Đổi chế độ | +413 | [+8 đến +863] | 0,05740 | 0,97274 | 1,00000 | 1,00000 |

Ví dụ, 22 → 27 có KTC phân vị cho số lần đổi chế độ từ +8 đến +863, trong khi p thô 0,05740. KTC phân vị và kiểm định hai phía bằng khoảng cách tuyệt đối sau căn giữa không phải hai phép đảo chính xác của nhau khi phân phối bất đối xứng. Kết luận dùng p Holm theo kế hoạch.

## Phân tích phụ

**12/42** giả thuyết đạt ngưỡng 5% trong họ phụ ở khối 14 ngày và giữ kết quả ở cả ba độ dài. Trong nhóm có bán gần đây, bốn cặp từ bộ cơ sở sang mở rộng đều giảm Brier và NLL, chưa đủ bằng chứng về MAE/WAPE. Với mô phỏng 224 ngày cuối, chỉ bốn chênh lệch số lần đổi chế độ giữa hai nhóm đạt ngưỡng, giảm từ 1.002 đến 1.169 lần.

Bộ 27 chặn nhiều hơn 22 cột 895 lượt ở giai đoạn cuối, trái chiều với chênh lệch cả kỳ (p Holm phụ 0,23490). Ở khối 28 ngày có thêm chênh lệch bán vượt 7 → 22 đạt ngưỡng (p Holm 0,02880). Kết quả này không đứng vững khi dùng khối 7 và 14 ngày.

### Dự báo phụ · Có bán trong tối đa 28 ngày trước

| Cặp | Chỉ tiêu | Δ | KTC 95% | p thô | Holm 14 | Holm 7 | Holm 28 |
|:--|:--|--:|:--|--:|--:|--:|--:|
| 7 → 12 | MAE | +0,0005735 | [-0,0002366 đến +0,0015819] | 0,20614 | 1,00000 | 1,00000 | 1,00000 |
| 7 → 12 | WAPE (điểm %) | +0,04062 | [-0,01653 đến +0,11128] | 0,20614 | 1,00000 | 1,00000 | 1,00000 |
| 7 → 12 | Brier | +0,0000234 | [+0,0000065 đến +0,0000431] | 0,00874 | 0,24472 | 0,05160 | 0,72792 |
| 7 → 12 | NLL | +0,0001088 | [-0,0000456 đến +0,0002837] | 0,18300 | 1,00000 | 1,00000 | 1,00000 |
| 7 → 22 | MAE | -0,0015881 | [-0,0041432 đến +0,0003998] | 0,15774 | 1,00000 | 1,00000 | 1,00000 |
| 7 → 22 | WAPE (điểm %) | -0,11249 | [-0,27883 đến +0,03010] | 0,15774 | 1,00000 | 1,00000 | 1,00000 |
| 7 → 22 | Brier | -0,0002808 | [-0,0003519 đến -0,0002241] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| 7 → 22 | NLL | -0,0054502 | [-0,0065508 đến -0,0045136] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| 7 → 27 | MAE | -0,0012923 | [-0,0036445 đến +0,0006557] | 0,22750 | 1,00000 | 1,00000 | 1,00000 |
| 7 → 27 | WAPE (điểm %) | -0,09154 | [-0,24290 đến +0,05021] | 0,22750 | 1,00000 | 1,00000 | 1,00000 |
| 7 → 27 | Brier | -0,0002681 | [-0,0003385 đến -0,0002089] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| 7 → 27 | NLL | -0,0054525 | [-0,0065569 đến -0,0044795] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| 12 → 22 | MAE | -0,0021617 | [-0,0053573 đến +0,0000938] | 0,10392 | 1,00000 | 1,00000 | 1,00000 |
| 12 → 22 | WAPE (điểm %) | -0,15312 | [-0,36522 đến +0,00700] | 0,10392 | 1,00000 | 1,00000 | 1,00000 |
| 12 → 22 | Brier | -0,0003042 | [-0,0003733 đến -0,0002485] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| 12 → 22 | NLL | -0,0055589 | [-0,0065992 đến -0,0046581] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| 12 → 27 | MAE | -0,0018658 | [-0,0048142 đến +0,0002656] | 0,13466 | 1,00000 | 1,00000 | 1,00000 |
| 12 → 27 | WAPE (điểm %) | -0,13216 | [-0,32546 đến +0,02013] | 0,13466 | 1,00000 | 1,00000 | 1,00000 |
| 12 → 27 | Brier | -0,0002915 | [-0,0003572 đến -0,0002372] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| 12 → 27 | NLL | -0,0055613 | [-0,0065944 đến -0,0046515] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| 22 → 27 | MAE | +0,0002958 | [-0,0001843 đến +0,0007552] | 0,20584 | 1,00000 | 1,00000 | 1,00000 |
| 22 → 27 | WAPE (điểm %) | +0,02095 | [-0,01245 đến +0,05416] | 0,20584 | 1,00000 | 1,00000 | 1,00000 |
| 22 → 27 | Brier | +0,0000127 | [-0,0000016 đến +0,0000272] | 0,07620 | 1,00000 | 1,00000 | 1,00000 |
| 22 → 27 | NLL | -0,0000024 | [-0,0002034 đến +0,0001712] | 0,97888 | 1,00000 | 1,00000 | 1,00000 |

### Tồn kho phụ · 224 ngày cuối đủ lịch sử

| Cặp | Chỉ tiêu | Δ | KTC 95% | p thô | Holm 14 | Holm 7 | Holm 28 |
|:--|:--|--:|:--|--:|--:|--:|--:|
| 7 → 12 | Bán vượt | +11 | [+1 đến +22] | 0,04954 | 1,00000 | 1,00000 | 1,00000 |
| 7 → 12 | Chặn | -229 | [-881 đến +438] | 0,49046 | 1,00000 | 1,00000 | 1,00000 |
| 7 → 12 | Hụt giao | +20 | [-118 đến +158] | 0,77520 | 1,00000 | 1,00000 | 1,00000 |
| 7 → 12 | Đổi chế độ | -161 | [-332 đến -12] | 0,04782 | 1,00000 | 1,00000 | 1,00000 |
| 7 → 22 | Bán vượt | +17 | [+6 đến +28] | 0,00322 | 0,09660 | 0,12644 | **0,02880** |
| 7 → 22 | Chặn | -543 | [-1.488 đến +417] | 0,26286 | 1,00000 | 1,00000 | 1,00000 |
| 7 → 22 | Hụt giao | +155 | [+8 đến +290] | 0,03250 | 0,87750 | 1,00000 | 0,51912 |
| 7 → 22 | Đổi chế độ | -1.169 | [-1.749 đến -658] | 0,00014 | **0,00434** | **0,00124** | **0,00320** |
| 7 → 27 | Bán vượt | +11 | [-2 đến +24] | 0,11542 | 1,00000 | 1,00000 | 1,00000 |
| 7 → 27 | Chặn | +352 | [-702 đến +1.525] | 0,53116 | 1,00000 | 1,00000 | 1,00000 |
| 7 → 27 | Hụt giao | +182 | [-28 đến +402] | 0,09750 | 1,00000 | 1,00000 | 1,00000 |
| 7 → 27 | Đổi chế độ | -1.163 | [-1.709 đến -683] | 0,00008 | **0,00256** | **0,00084** | **0,00434** |
| 12 → 22 | Bán vượt | +6 | [-5 đến +18] | 0,34596 | 1,00000 | 1,00000 | 1,00000 |
| 12 → 22 | Chặn | -314 | [-1.486 đến +892] | 0,59740 | 1,00000 | 1,00000 | 1,00000 |
| 12 → 22 | Hụt giao | +135 | [-35 đến +304] | 0,11516 | 1,00000 | 1,00000 | 1,00000 |
| 12 → 22 | Đổi chế độ | -1.008 | [-1.492 đến -580] | 0,00006 | **0,00198** | **0,00084** | **0,00136** |
| 12 → 27 | Bán vượt | 0 | [-10 đến +9] | 1,00000 | 1,00000 | 1,00000 | 1,00000 |
| 12 → 27 | Chặn | +581 | [-688 đến +2.039] | 0,40006 | 1,00000 | 1,00000 | 1,00000 |
| 12 → 27 | Hụt giao | +162 | [-54 đến +427] | 0,18412 | 1,00000 | 1,00000 | 1,00000 |
| 12 → 27 | Đổi chế độ | -1.002 | [-1.446 đến -612] | 0,00002 | **0,00084** | **0,00084** | **0,00198** |
| 22 → 27 | Bán vượt | -6 | [-14 đến +2] | 0,18256 | 1,00000 | 1,00000 | 1,00000 |
| 22 → 27 | Chặn | +895 | [+247 đến +1.566] | 0,00810 | 0,23490 | 0,32760 | 0,07946 |
| 22 → 27 | Hụt giao | +27 | [-146 đến +216] | 0,77376 | 1,00000 | 1,00000 | 1,00000 |
| 22 → 27 | Đổi chế độ | +6 | [-114 đến +128] | 0,92978 | 1,00000 | 1,00000 | 1,00000 |

## Cách đọc và phạm vi suy luận

- [Kế hoạch](PLAN.md) được chốt trước khi tính p, sau khi đã xem điểm và số đếm các nghiên cứu trước. Mỗi cặp A → B báo cáo chênh lệch B trừ A. Số âm có lợi cho B trên mọi thước đo trong bảng. Hụt giao ròng bằng số giao của luôn chung trừ số giao của chính sách. Muốn đọc theo số giao thành công, đổi dấu chênh lệch và đổi [L, U] thành [−U, −L]. Không kiểm định thêm lần nữa.
- [Dự báo](../feature_ablation/README.md) dùng 16 model thuộc bốn đợt cuối, giữ α NB2 đã hiệu chỉnh từng đợt. Đích mỗi lần là ngày tiếp theo, dùng lịch sử H&M đến t−1 và thứ của ngày t. Brier là trung bình bình phương sai số xác suất đạt các ngưỡng 1, 2, 3, 5, 10 và 12 chiếc. MAE, Brier và NLL chia tổng mất mát cho tổng lượt mã theo ngày. WAPE chia tổng sai số tuyệt đối cho tổng số chiếc, nhân 100. Chênh lệch WAPE tính bằng điểm phần trăm.
- [Tồn kho](../feature_stock_mode/README.md) dùng lại đủ 48 model trong 12 đợt, chạy trực tiếp Go tại `180ca63c`, hệ số 20, độ trễ 300 giây, không tự điều chuyển. Dùng cùng seed 19830921 cộng chỉ số mã khi tạo đơn, hai kênh, 4 chiếc ban đầu mỗi mã và cùng lịch nhập. Mỗi nhánh tính lại dự báo, tỷ trọng kênh và quyết định bằng lịch sử giao của chính mình. Giữ tồn dư và chế độ qua các đợt. Bán vượt đếm chiếc đã nhận khi kho hết. Chặn đếm lượt cạn hạn mức kênh dù kho còn hàng. Một chiếc có thể liên quan nhiều lượt chặn rồi vẫn giao được. Không cộng lượt chặn với hụt giao.
- Cửa sổ chính của mô phỏng gồm cả 62 ngày khởi động và những ngày mã chưa đủ 7 ngày lịch sử. Tại các lượt này bốn bộ cùng dùng tồn chung nên chênh lệch bằng 0. Phần phụ chỉ lấy mã đủ lịch sử trong 224 ngày cuối, từ 12/02 đến 22/09/2020. Tồn đầu kỳ có thể khác nhau do các quyết định trước đó. Phần phụ của dự báo giữ các mã có bán ít nhất một chiếc trong tối đa 28 ngày trước đích, tổng 6.326.007 lượt mã theo ngày và 8.930.991 chiếc. Hai phân tích phụ chồng lấp với chính, không phải mẫu độc lập để xác nhận.

### Kiểm định theo khối ngày

1. Gom tất cả mã của một ngày thành một hàng cho mỗi bộ, giữ nguyên quan hệ ghép cặp. Cùng ngày có chung thứ, mùa vụ, lượng khách và cú sốc cung cầu. Không xem 31,8 triệu giao dịch hay 4 đợt là các lần thử độc lập.
2. Lấy 49.999 mẫu khối ngày liên tiếp có hoàn lại, có thể vòng từ cuối về đầu. Khối chính 14 ngày giữ hai chu kỳ tuần. Ghép các khối rồi cắt đúng độ dài ban đầu. Mỗi lần dùng chung chỉ số cho bốn bộ trong cửa sổ. Chỉ lấy mẫu lại kết quả ngày sau khi đã mô phỏng liên tục. Không ghép các đơn rời rạc để chạy lại kho.
3. Với mỗi cặp, T là tổng chênh lệch tử số theo ngày. Giả thuyết gốc là kỳ vọng chênh lệch này bằng 0. Giá trị p hai phía bằng (1 + số mẫu có |T* − T| ≥ |T|) / 50.000. Mức nhỏ nhất báo được là 0,00002. Các mẫu số dự báo dương, chung giữa hai bộ. MAE và WAPE dùng chung một kiểm định vì cùng tử số. Mỗi lượt tính lại hiệu ứng bằng tổng tử chia tổng mẫu thích hợp. KTC 95% lấy phân vị 2,5% và 97,5% của hiệu ứng, riêng từng cặp, **không đồng thời** và không điều chỉnh Holm. KTC không chứa 0 vẫn có thể đi kèm p Holm trên 0,05.
4. Ở mỗi độ dài, hiệu chỉnh Holm trên **42 giả thuyết chính** gồm 18 dự báo và 24 mô phỏng. Dùng một họ 42 giả thuyết riêng cho phần phụ, cũng ở 5%. Ngưỡng bác bỏ là p Holm ≤ 0,05. Khối 7 và 28 ngày chỉ đánh giá độ nhạy. “Đứng vững” nghĩa là đạt ngưỡng ở cả ba độ dài, không phải ba lần xác nhận độc lập.

### Giới hạn

Ước lượng phụ thuộc vào giả định rằng các khối ngày đại diện được cho biến động quanh hiệu ứng trung bình và phần phụ thuộc dài hơn khối đủ yếu. Xu hướng, mùa vụ, mã mới, khởi động, đổi model sau mỗi 56 ngày và tồn chuyển tiếp có thể vi phạm giả định này. Nối vòng tạo ra một ranh giới nhân tạo. Lấy mẫu trên kết quả đã chạy giữ tác động của tồn trong từng ngày, không tái tạo quỹ đạo tồn dưới chuỗi nhu cầu mới. Chỉ có 224 ngày dự báo, tương đương 16 khối 14 ngày và 8 khối 28 ngày.

Suy luận có điều kiện trên model đã học, tập mã, một seed và một kịch bản cung ứng. Không đo bất định do huấn luyện lại, lịch nhập khác, trễ khác hay quần thể mã khác. Số bán quan sát được dùng làm nhu cầu, giờ đặt và tồn là giả lập. Các kỳ đã được xem trước. Kết quả mang tính hồi cứu. Không bác bỏ H0 không chứng minh tương đương, còn ý nghĩa thống kê không tự quyết định giá trị kinh doanh.

### Tài liệu phương pháp

- [Diebold và Mariano, Comparing Predictive Accuracy, NBER, 1994](https://www.nber.org/system/files/working_papers/t0169/t0169.pdf) trình bày cơ sở so sánh chênh lệch hàm mất mát giữa hai dự báo cùng thời điểm khi sai số có tương quan. Nghiên cứu này dùng chênh lệch ghép cặp theo ngày và tính p bằng bootstrap.
- [Politis và Romano, A Circular Block-Resampling Procedure for Stationary Data, Stanford, 1991](https://statistics.stanford.edu/technical-reports/circular-block-resampling-procedure-stationary-data) trình bày phương pháp lấy mẫu theo khối tròn cho chuỗi dừng. [Tài liệu về bootstrap chuỗi thời gian](https://arch.readthedocs.io/en/latest/bootstrap/timeseries-bootstraps.html) mô tả cách nối cuối chuỗi với đầu chuỗi. Nhóm chọn 14 ngày để bao phủ hai chu kỳ tuần, rồi kiểm tra độ nhạy ở một và bốn tuần. Độ dài khối này là lựa chọn thiết kế của thí nghiệm, chưa được chứng minh tối ưu cho H&M.
- [Holm, A Simple Sequentially Rejective Multiple Test Procedure, 1979](https://www.jstor.org/stable/4615733) và [tài liệu thống kê của R](https://stat.ethz.ch/R-manual/R-devel/library/stats/html/p.adjust.html) giải thích cách kiểm soát xác suất bác bỏ nhầm ít nhất một giả thuyết đúng trong một nhóm phép thử. Việc hiệu chỉnh Holm vẫn cần các giá trị p đầu vào hợp lệ. Vì vậy, giới hạn của giả định về phụ thuộc thời gian ở trên vẫn áp dụng.

## Đối chiếu đã thực hiện

- Kiểm tra mã băm dữ liệu và 48 model. Điểm dự báo theo thứ tự cộng cũ khớp tuyệt đối cả bốn đợt và gộp ở hai nhóm. Sai lệch tuyệt đối lớn nhất khi cộng lại theo ngày là 1,51 × 10⁻¹² trên thang điểm gốc. Đối chiếu riêng điều kiện có bán gần đây và mẫu số theo ngày.
- Đạt 369 ca chuẩn Go cùng 2.048 ca đối chiếu chế độ và hạn mức. Mô phỏng khớp mọi trường ở cả 17 cửa sổ trước cho 4 bộ và 2 đối chứng. Mỗi ngày cân bằng số yêu cầu. Mỗi mã cân bằng chênh lệch tồn với hụt giao.
- Tính lại tất cả 288 dòng bằng cách đếm tần số ngày thay cho tổng khối, kiểm tra cả khối cuối chưa đầy và quấn vòng. Tất cả p thô trùng khớp, kiểm tra Holm độc lập cho kết quả giống nhau. Sai lệch lớn nhất giữa các đầu mút KTC là 5,56 × 10⁻¹⁴.

## Tệp và cách chạy lại

- [daily_forecast.csv](daily_forecast.csv) có tử số ba mất mát, lượt mã và số chiếc cho từng ngày, từng bộ và từng nhóm. [daily_stock.csv](daily_stock.csv) tách mỗi ngày thành `eligible=0` và `eligible=1` cho bốn bộ và hai đối chứng. Cộng hai phần khi tính toàn kỳ. Chỉ dùng phần 1 từ ngày 12/02/2020 khi tính mô phỏng phụ.
- [comparisons.csv](comparisons.csv) và [results.json](results.json) chứa hiệu ứng, hai mức gốc, KTC, p, chiều giảm và độ nhạy. Với mô phỏng có thêm mức chênh trên một triệu yêu cầu. Tổng 288 dòng báo cáo vì có 2 họ × 3 độ dài × 6 cặp × 8 thang đo. Hai dòng MAE và WAPE có cùng `test_id`.
- [forecast_checks.json](forecast_checks.json), [stock_checks.json](stock_checks.json) và [checks.json](checks.json) lưu kiểm tra đối chiếu và SHA-256.

Để tính lại kiểm định từ hai CSV ngày, dùng Python 3.12 và NumPy 1.26.2. Từ gốc worktree, giữ hai tên cuối trong vòng lặp bên dưới và thiết lập đường dẫn Python. Để tạo lại cả hai CSV, chạy đủ bốn lệnh. Hai bước đầu cần Go, [môi trường Python](../lightgbm_walk/requirements.txt), mã nghiên cứu cùng [48 model và cache H&M đã chuẩn bị](../feature_stock_mode/README.md).

```powershell
$ai = 'D:/DATNCNTT/DATT-ai-driven-cross-platform/apps/ai'
$py = "$ai/.venv-ai12/Scripts/python.exe"
$env:HM_CACHE = "$ai/results/hm_all"
$env:OPENBLAS_NUM_THREADS = '1'
$env:MKL_NUM_THREADS = '1'
$env:OMP_NUM_THREADS = '4'
$dir = 'docs/ai/forecast/hm_full/feature_significance'
foreach ($script in 'collect_stock.py','collect_forecast.py','inference.py','verify.py') {
    & $py -B -u "$dir/$script"
    if ($LASTEXITCODE) { throw "$script failed" }
}
```

[collect_stock.py](collect_stock.py) ghi thêm sổ ngày sau khi hàm xử lý đơn của mô phỏng cũ hoàn tất mỗi ngày. [collect_forecast.py](collect_forecast.py) chấm từng nhãn quan sát và cộng theo hai thứ tự. [inference.py](inference.py) dùng tổng tích lũy cho từng khối. [verify.py](verify.py) dựng tường minh dãy ngày được chọn rồi tính lại bằng ma trận tần số. Các lô phát lại, Go test và tệp trung gian trong `apps/ai/results/hm_all/feature_significance/` được Git bỏ qua. Muốn tạo mới toàn bộ lô, dùng thư mục cache thí nghiệm trống trong worktree.
