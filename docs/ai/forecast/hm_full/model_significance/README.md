# H&M · Kiểm định Mean7, hồi quy Poisson, hồi quy NB2 và LightGBM 22 cột

**LightGBM 22 cột (LGB22) dự báo tốt nhất trên cả bốn thang đo và có ít chiếc bán vượt nhất trong bốn phương pháp.** So với Mean7, LGB22 giảm 789 chiếc bán vượt nhưng chặn thêm 97.640 lượt khi kho còn hàng và phát sinh thêm 56.465 lần đổi chế độ. Cả ba khác biệt đều có ý nghĩa sau hiệu chỉnh. Chưa đủ bằng chứng về chênh lệch số chiếc thực giao ở bất kỳ cặp nào.

Nghiên cứu hồi cứu trên cùng dữ liệu và mô hình đã có. LGB22 được chọn sau khi xem thí nghiệm đặc trưng. Phần dự báo dùng số bán quan sát, phần tồn kho mô phỏng giờ đặt và lịch cung ứng. Kết luận về tồn kho chỉ áp dụng cho kịch bản này.

## Kết quả chính

Có **32/42 giả thuyết** đạt ngưỡng Holm 5% ở khối 14 ngày, gồm 17/18 dự báo và 15/24 tồn kho. Cả 32 cũng đạt ở khối 7 và 28 ngày. Bảng tóm tắt chỉ ghi thay đổi đạt ngưỡng, theo chiều phương pháp bên phải trừ bên trái. MAE và WAPE cùng một kiểm định.

| Cặp | Dự báo | Mô phỏng | Số đạt trên 7 |
|:--|:--|:--|--:|
| Mean7 → Poisson | Giảm cả bốn điểm | Giảm bán vượt, tăng chặn | 5 |
| Mean7 → NB2 | Giảm cả bốn điểm | Giảm bán vượt, tăng chặn và đổi chế độ | 6 |
| Mean7 → LGB22 | Giảm cả bốn điểm | Giảm bán vượt, tăng chặn và đổi chế độ | 6 |
| Poisson → NB2 | Tăng MAE/WAPE, giảm NLL | Giảm bán vượt, tăng đổi chế độ | 4 |
| Poisson → LGB22 | Giảm cả bốn điểm | Giảm bán vượt, tăng chặn và đổi chế độ | 6 |
| NB2 → LGB22 | Giảm cả bốn điểm | Giảm bán vượt, tăng đổi chế độ | 5 |

### Dự báo · 224 ngày kiểm tra

| Phương pháp | MAE | WAPE | Brier | NLL |
|:--|--:|--:|--:|--:|
| Mean7 | 0,342393 | 79,5693% | 0,016538 | 0,385143 |
| Poisson | 0,290380 | 67,4819% | 0,015428 | 0,345527 |
| NB2 | 0,313007 | 72,7402% | 0,015353 | 0,304650 |
| LGB22 | 0,261497 | 60,7698% | 0,014659 | 0,292844 |

- LGB22 có WAPE thấp hơn Mean7 **18,80 điểm phần trăm**, thấp hơn Poisson **6,71 điểm** và thấp hơn NB2 **11,97 điểm**. Cả ba cặp đều có p Holm 0,00084 cho sai số tuyệt đối, Brier và NLL. P thô đã chạm mức nhỏ nhất phân giải được với 49.999 lần lặp.
- Giữa hai hồi quy, Poisson cho sai số số lượng thấp hơn, còn NB2 gán xác suất tốt hơn cho số bán quan sát theo NLL. Chênh lệch Brier −0,0000743 của NB2 so với Poisson chưa đạt ngưỡng (p Holm 0,21240). Chất lượng phân phối và độ chính xác về số lượng cần được đọc riêng.

### Chuyển đổi tồn kho · 734 ngày

| Phương pháp | Bán vượt | Chặn khi còn hàng | Giao thành công | Hụt ròng | Đổi chế độ |
|:--|--:|--:|--:|--:|--:|
| Mean7 | 4.731 | 131.545 | 27.125.232 | 1.286 | 79.334 |
| Poisson | 4.619 | 169.393 | 27.124.809 | 1.709 | 83.416 |
| NB2 | 4.101 | 203.089 | 27.120.572 | 5.946 | 121.282 |
| LGB22 | 3.942 | 229.185 | 27.121.286 | 5.232 | 135.799 |

Đối chứng luôn chung giao 27.126.518 chiếc, bán vượt 5.887 chiếc và không chặn khi còn hàng. Luôn riêng giao 26.993.957 chiếc, không bán vượt và chặn 3.452.741 lượt. Hai đối chứng dùng kiểm tra và tính hụt, không đưa vào sáu cặp kiểm định.

- **Bán vượt** giảm dần từ Mean7, Poisson, NB2 đến LGB22. Cả 6 cặp đều có ý nghĩa. Mức giảm nhỏ nhất của LGB22 là 159 chiếc so với NB2, KTC 95% giảm 64 đến 242 chiếc, p Holm 0,01562. Quy mô tương ứng khoảng 5 chiếc trên một triệu yêu cầu.
- **Chặn khi còn hàng** có thứ tự ngược lại. LGB22 chặn thêm 97.640 lượt so với Mean7 và 59.792 so với Poisson, cả hai có p Holm 0,00084. So với NB2, LGB22 chặn thêm 26.096 lượt, p thô 0,00800 nhưng p Holm 0,07020. Chênh lệch chặn giữa NB2 và Poisson cũng sát ngưỡng (0,05060). Không làm tròn hai kết quả này thành có ý nghĩa.
- **Giao thành công** cao nhất theo số đếm là Mean7. LGB22 giao ít hơn Mean7 3.946 chiếc và Poisson 3.523 chiếc, nhiều hơn NB2 714 chiếc. P Holm lần lượt 0,18590, 0,21240 và 0,63348. Lượt chặn và hụt giao đo hai tác động khác nhau, nên 97.640 lượt chặn thêm không thể được hiểu là mất 97.640 chiếc bán ra.
- **Đổi chế độ** nhiều nhất ở LGB22. Chênh lệch so với ba phương pháp còn lại đều đạt ngưỡng. Tần suất đổi và thời gian duy trì riêng cũng khác nhau. Ví dụ, LGB22 có 82.064 lượt mã-ngày dùng riêng khi còn hàng, ít hơn Poisson (95.118), dù đổi nhiều hơn 52.383 lần.

### Diễn giải cho đồ án

Nếu mục tiêu ưu tiên là chất lượng dự báo và giảm nhận bán vượt, kết quả ủng hộ LGB22 trong bốn quy trình. Nếu ưu tiên giảm lượt bị chặn, Mean7 có lợi thế được kiểm định so với cả ba phương pháp còn lại. NB2 có thể là phương án trung gian về bán vượt và tần suất đổi so với LGB22. Chưa thể quy đổi thành lợi nhuận hoặc chọn một phương án tối ưu chung khi chưa biết chi phí hủy, giá trị một lượt bị chặn và chi phí đổi chế độ. Hệ số 20 của Go là tham số ra quyết định. Nó không phải tỷ lệ thiệt hại thực đã đo ở H&M.

### Chi tiết kiểm định chính

Δ là mức bên phải trừ bên trái. Số âm là mức giảm trên mọi chỉ tiêu. KTC 95% riêng từng cặp và p thô dùng khối 14 ngày. Các cột Holm 14, 7, 28 là p đã hiệu chỉnh theo mỗi độ dài, **in đậm khi ≤ 0,05**. Khoảng cho số đếm được làm tròn tới đơn vị. KTC chưa hiệu chỉnh có thể không chứa 0 dù p Holm trên 0,05.

#### Dự báo

| Cặp | Chỉ tiêu | Δ | KTC 95% | p thô | Holm 14 | Holm 7 | Holm 28 |
|:--|:--|--:|:--|--:|--:|--:|--:|
| Mean7 → Poisson | MAE | -0,0520132 | [-0,0601691 đến -0,0452438] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → Poisson | WAPE (điểm %) | -12,08743 | [-13,60836 đến -10,75087] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → Poisson | Brier | -0,0011100 | [-0,0013244 đến -0,0009005] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → Poisson | NLL | -0,0396164 | [-0,0444618 đến -0,0350595] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → NB2 | MAE | -0,0293863 | [-0,0365042 đến -0,0221183] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → NB2 | WAPE (điểm %) | -6,82914 | [-8,16884 đến -5,34974] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → NB2 | Brier | -0,0011844 | [-0,0014461 đến -0,0009293] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → NB2 | NLL | -0,0804925 | [-0,0975543 đến -0,0669141] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → LGB22 | MAE | -0,0808959 | [-0,0914487 đến -0,0722708] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → LGB22 | WAPE (điểm %) | -18,79953 | [-20,85071 đến -17,10503] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → LGB22 | Brier | -0,0018784 | [-0,0021450 đến -0,0016347] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → LGB22 | NLL | -0,0922990 | [-0,1096341 đến -0,0785281] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson → NB2 | MAE | +0,0226269 | [+0,0165513 đến +0,0290938] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson → NB2 | WAPE (điểm %) | +5,25829 | [+3,82220 đến +6,88643] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson → NB2 | Brier | -0,0000743 | [-0,0001497 đến +0,0000018] | 0,05526 | 0,21240 | 0,18360 | 0,10800 |
| Poisson → NB2 | NLL | -0,0408761 | [-0,0553885 đến -0,0299924] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson → LGB22 | MAE | -0,0288827 | [-0,0320216 đến -0,0261325] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson → LGB22 | WAPE (điểm %) | -6,71209 | [-7,47210 đến -6,09473] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson → LGB22 | Brier | -0,0007683 | [-0,0008569 đến -0,0006829] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson → LGB22 | NLL | -0,0526827 | [-0,0674045 đến -0,0416127] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| NB2 → LGB22 | MAE | -0,0515095 | [-0,0602104 đến -0,0433710] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| NB2 → LGB22 | WAPE (điểm %) | -11,97039 | [-14,20696 đến -10,04447] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| NB2 → LGB22 | Brier | -0,0006940 | [-0,0007971 đến -0,0005853] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| NB2 → LGB22 | NLL | -0,0118066 | [-0,0125760 đến -0,0110268] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |

#### Mô phỏng

| Cặp | Chỉ tiêu | Δ | KTC 95% | p thô | Holm 14 | Holm 7 | Holm 28 |
|:--|:--|--:|:--|--:|--:|--:|--:|
| Mean7 → Poisson | Bán vượt | -112 | [-169 đến -56] | 0,00004 | **0,00084** | **0,00144** | **0,00672** |
| Mean7 → Poisson | Chặn | +37.848 | [+28.168 đến +48.410] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → Poisson | Hụt giao | +423 | [-394 đến +1.267] | 0,31674 | 0,63348 | 0,70468 | 0,54696 |
| Mean7 → Poisson | Đổi chế độ | +4.082 | [+1.044 đến +7.106] | 0,00780 | 0,07020 | **0,01560** | 0,16840 |
| Mean7 → NB2 | Bán vượt | -630 | [-798 đến -478] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → NB2 | Chặn | +71.544 | [+49.973 đến +100.160] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → NB2 | Hụt giao | +4.660 | [+729 đến +8.262] | 0,01574 | 0,11018 | 0,10500 | 0,11998 |
| Mean7 → NB2 | Đổi chế độ | +41.948 | [+33.560 đến +50.701] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → LGB22 | Bán vượt | -789 | [-943 đến -641] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → LGB22 | Chặn | +97.640 | [+78.123 đến +121.042] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → LGB22 | Hụt giao | +3.946 | [+65 đến +7.516] | 0,03718 | 0,18590 | 0,16490 | 0,16840 |
| Mean7 → LGB22 | Đổi chế độ | +56.465 | [+47.540 đến +65.621] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson → NB2 | Bán vượt | -518 | [-665 đến -390] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson → NB2 | Chặn | +33.696 | [+16.735 đến +57.536] | 0,00506 | 0,05060 | **0,04086** | 0,05080 |
| Poisson → NB2 | Hụt giao | +4.237 | [+485 đến +7.738] | 0,02202 | 0,13212 | 0,13392 | 0,13176 |
| Poisson → NB2 | Đổi chế độ | +37.866 | [+30.371 đến +45.788] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson → LGB22 | Bán vượt | -677 | [-812 đến -549] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson → LGB22 | Chặn | +59.792 | [+45.751 đến +77.099] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson → LGB22 | Hụt giao | +3.523 | [-171 đến +6.987] | 0,05310 | 0,21240 | 0,18360 | 0,16840 |
| Poisson → LGB22 | Đổi chế độ | +52.383 | [+43.683 đến +61.537] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| NB2 → LGB22 | Bán vượt | -159 | [-242 đến -64] | 0,00142 | **0,01562** | **0,00836** | **0,01606** |
| NB2 → LGB22 | Chặn | +26.096 | [+5.864 đến +41.455] | 0,00800 | 0,07020 | 0,05664 | 0,08190 |
| NB2 → LGB22 | Hụt giao | -714 | [-2.395 đến +802] | 0,37994 | 0,63348 | 0,70468 | 0,54696 |
| NB2 → LGB22 | Đổi chế độ | +14.517 | [+10.164 đến +19.108] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |

Độ nhạy cho 34, 32 và 32 kết quả đạt ngưỡng ở khối 7, 14 và 28 ngày. Hai trường hợp chỉ đạt ở khối 7 ngày là đổi chế độ giữa Mean7 và Poisson, và chặn giữa Poisson và NB2. Không thay quyết định chính theo hai kết quả này.

## Phân tích phụ · Họ Holm riêng

Ở khối 14 ngày có **32/42** giả thuyết phụ đạt ngưỡng, **31/42** đứng vững ở cả ba độ dài. Khối 7 ngày có 33 kết quả đạt, khối 28 ngày có 31.

### Dự báo trên mã có bán gần đây

| Phương pháp | MAE | WAPE | Brier | NLL |
|:--|--:|--:|--:|--:|
| Mean7 | 0,958683 | 67,9055% | 0,051697 | 1,086042 |
| Poisson | 0,879836 | 62,3206% | 0,049421 | 1,042721 |
| NB2 | 0,985169 | 69,7816% | 0,049391 | 0,935549 |
| LGB22 | 0,841533 | 59,6076% | 0,047179 | 0,915043 |

LGB22 tiếp tục giảm cả bốn điểm so với ba phương pháp khác. NB2 có WAPE quan sát cao hơn Mean7 trong nhóm này, chưa đủ bằng chứng về sai số tuyệt đối (p Holm 0,29984). So với Poisson, NB2 vẫn cải thiện NLL nhưng Brier chưa khác rõ (p Holm 1).

| Cặp | Chỉ tiêu | Δ | KTC 95% | p thô | Holm 14 | Holm 7 | Holm 28 |
|:--|:--|--:|:--|--:|--:|--:|--:|
| Mean7 → Poisson | MAE | -0,0788477 | [-0,1058179 đến -0,0565194] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → Poisson | WAPE (điểm %) | -5,58495 | [-7,09697 đến -4,22381] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → Poisson | Brier | -0,0022757 | [-0,0029779 đến -0,0015972] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → Poisson | NLL | -0,0433211 | [-0,0588550 đến -0,0289757] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → NB2 | MAE | +0,0264860 | [+0,0014313 đến +0,0528073] | 0,04062 | 0,29984 | 0,12456 | 0,27664 |
| Mean7 → NB2 | WAPE (điểm %) | +1,87606 | [+0,09863 đến +3,88812] | 0,04062 | 0,29984 | 0,12456 | 0,27664 |
| Mean7 → NB2 | Brier | -0,0023059 | [-0,0031675 đến -0,0014757] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → NB2 | NLL | -0,1504932 | [-0,2077104 đến -0,1057211] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → LGB22 | MAE | -0,1171499 | [-0,1526302 đến -0,0883740] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → LGB22 | WAPE (điểm %) | -8,29797 | [-10,17254 đến -6,70211] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → LGB22 | Brier | -0,0045173 | [-0,0054268 đến -0,0037173] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → LGB22 | NLL | -0,1709996 | [-0,2290517 đến -0,1254580] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson → NB2 | MAE | +0,1053337 | [+0,0826871 đến +0,1302821] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson → NB2 | WAPE (điểm %) | +7,46100 | [+5,92224 đến +9,21667] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson → NB2 | Brier | -0,0000302 | [-0,0002783 đến +0,0002169] | 0,81162 | 1,00000 | 1,00000 | 1,00000 |
| Poisson → NB2 | NLL | -0,1071721 | [-0,1559930 đến -0,0708757] | 0,00006 | **0,00114** | **0,00096** | **0,00084** |
| Poisson → LGB22 | MAE | -0,0383022 | [-0,0493646 đến -0,0287674] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson → LGB22 | WAPE (điểm %) | -2,71303 | [-3,29862 đến -2,20399] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson → LGB22 | Brier | -0,0022417 | [-0,0025912 đến -0,0019133] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson → LGB22 | NLL | -0,1276784 | [-0,1775392 đến -0,0905439] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| NB2 → LGB22 | MAE | -0,1436359 | [-0,1768176 đến -0,1133831] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| NB2 → LGB22 | WAPE (điểm %) | -10,17403 | [-12,32180 đến -8,31552] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| NB2 → LGB22 | Brier | -0,0022114 | [-0,0025878 đến -0,0018262] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| NB2 → LGB22 | NLL | -0,0205063 | [-0,0235505 đến -0,0173575] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |

### Mô phỏng trên 224 ngày cuối đủ lịch sử

| Phương pháp | Bán vượt | Chặn khi còn hàng | Giao thành công | Hụt ròng | Đổi chế độ |
|:--|--:|--:|--:|--:|--:|
| Mean7 | 966 | 40.118 | 7.742.622 | 377 | 24.572 |
| Poisson | 976 | 47.059 | 7.742.615 | 384 | 22.899 |
| NB2 | 824 | 56.330 | 7.740.624 | 2.375 | 34.191 |
| LGB22 | 769 | 61.537 | 7.741.824 | 1.175 | 38.366 |

Trong 8.976.149 yêu cầu đủ điều kiện, LGB22 vẫn bán vượt ít nhất và chặn nhiều nhất. So với NB2, LGB22 giảm 55 chiếc bán vượt và tăng 5.207 lượt chặn (cả hai p Holm 0,00720). Chênh lệch chặn đạt ngưỡng ở cửa sổ phụ dù chưa đạt trên toàn kỳ. Hai kiểm định này không trực tiếp kiểm định sự thay đổi hiệu ứng theo thời gian. Poisson chặn ít hơn NB2 9.271 lượt với p Holm 0,03672 ở khối 14 ngày nhưng không đạt ở khối 28 ngày. Vẫn chưa có cặp nào cho thấy khác biệt về giao thành công.

| Cặp | Chỉ tiêu | Δ | KTC 95% | p thô | Holm 14 | Holm 7 | Holm 28 |
|:--|:--|--:|:--|--:|--:|--:|--:|
| Mean7 → Poisson | Bán vượt | +10 | [-18 đến +39] | 0,51398 | 1,00000 | 1,00000 | 1,00000 |
| Mean7 → Poisson | Chặn | +6.941 | [+3.029 đến +11.732] | 0,00322 | **0,03672** | **0,01188** | **0,01482** |
| Mean7 → Poisson | Hụt giao | +7 | [-413 đến +430] | 0,97518 | 1,00000 | 1,00000 | 1,00000 |
| Mean7 → Poisson | Đổi chế độ | -1.673 | [-3.064 đến -409] | 0,01366 | 0,13660 | **0,03120** | 0,15760 |
| Mean7 → NB2 | Bán vượt | -142 | [-226 đến -70] | 0,00096 | **0,01248** | **0,00156** | **0,02544** |
| Mean7 → NB2 | Chặn | +16.212 | [+10.776 đến +22.386] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → NB2 | Hụt giao | +1.998 | [+142 đến +3.903] | 0,03748 | 0,29984 | 0,23254 | 0,51254 |
| Mean7 → NB2 | Đổi chế độ | +9.619 | [+5.576 đến +13.585] | 0,00002 | **0,00084** | **0,00084** | **0,00390** |
| Mean7 → LGB22 | Bán vượt | -197 | [-287 đến -117] | 0,00006 | **0,00114** | **0,00084** | **0,00114** |
| Mean7 → LGB22 | Chặn | +21.419 | [+15.563 đến +27.551] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → LGB22 | Hụt giao | +798 | [-792 đến +2.479] | 0,33892 | 1,00000 | 1,00000 | 1,00000 |
| Mean7 → LGB22 | Đổi chế độ | +13.794 | [+9.405 đến +18.642] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson → NB2 | Bán vượt | -152 | [-232 đến -82] | 0,00028 | **0,00476** | **0,00084** | **0,01372** |
| Poisson → NB2 | Chặn | +9.271 | [+3.787 đến +15.606] | 0,00306 | **0,03672** | **0,00360** | 0,10296 |
| Poisson → NB2 | Hụt giao | +1.991 | [+56 đến +4.039] | 0,05014 | 0,30084 | 0,25464 | 0,51254 |
| Poisson → NB2 | Đổi chế độ | +11.292 | [+7.049 đến +15.708] | 0,00002 | **0,00084** | **0,00084** | **0,00114** |
| Poisson → LGB22 | Bán vượt | -207 | [-298 đến -124] | 0,00004 | **0,00084** | **0,00084** | **0,00084** |
| Poisson → LGB22 | Chặn | +14.478 | [+8.979 đến +20.671] | 0,00004 | **0,00084** | **0,00084** | **0,00084** |
| Poisson → LGB22 | Hụt giao | +791 | [-869 đến +2.600] | 0,37294 | 1,00000 | 1,00000 | 1,00000 |
| Poisson → LGB22 | Đổi chế độ | +15.467 | [+10.515 đến +21.181] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| NB2 → LGB22 | Bán vượt | -55 | [-86 đến -27] | 0,00048 | **0,00720** | **0,00084** | **0,00272** |
| NB2 → LGB22 | Chặn | +5.207 | [+2.313 đến +7.915] | 0,00050 | **0,00720** | **0,00140** | **0,00288** |
| NB2 → LGB22 | Hụt giao | -1.200 | [-2.370 đến -247] | 0,02708 | 0,24372 | 0,21664 | 0,25380 |
| NB2 → LGB22 | Đổi chế độ | +4.175 | [+2.197 đến +6.432] | 0,00028 | **0,00476** | **0,00120** | **0,00084** |

## Dữ liệu và cách kiểm định

### Bốn quy trình được so sánh

- **Mean7 làm trơn** dùng (tổng số chiếc 7 ngày trước + 0,5) / 7, với phân phối Poisson.
- **Poisson Regression** và **Negative Binomial Regression (NB2)** dùng liên kết log, 6 biến lịch sử chuẩn hóa và 6 chỉ báo thứ. NB2 ước lượng độ phân tán theo đợt, phương sai μ + αμ². Xem [thiết kế](../design.py), [hồi quy](../train.py) và [cách tính điểm](../score.py).
- **LGB22** là LightGBM 22 cột của [nghiên cứu đặc trưng](../feature_ablation/README.md), gồm 21 biến lịch sử và thứ dạng số. Mục tiêu Poisson cho μ, chọn số cây và hiệu chỉnh α của NB2 bằng 28 ngày validation trước mỗi đợt. So với các hồi quy, cả đầu vào, hàm dự báo và cách ước lượng phân phối có thể khác. Không thể quy toàn bộ chênh lệch cho thuật toán cây.

Giữ nguyên các mô hình cũ. Dự báo ngày t dùng dữ liệu H&M đến hết t−1 và lịch ngày t. Bốn đợt kiểm tra liên tiếp 56 ngày từ 12/02 đến 22/09/2020, đủ 20.859.823 lượt mã theo ngày và 8.976.149 chiếc. Brier trung bình đều sai số xác suất đạt các ngưỡng 1, 2, 3, 5, 10 và 12 chiếc. NLL là trung bình âm log xác suất của quan sát. Nhóm phụ giữ mã có bán trong tối đa 28 ngày trước đích, gồm 6.326.007 lượt mã theo ngày và 8.930.991 chiếc.

### Mô phỏng tồn kho

Phát lại [luật Go của sản phẩm](../stock_mode_go/README.md) tại `180ca63c` từ 20/09/2018 đến 22/09/2020, 31.788.324 yêu cầu một chiếc. Dùng `stock_mode_cost_v2`, hệ số 20, trễ 300 giây, phần trễ đẩy p95 giả định 0, hệ số giờ cao điểm 2, ngưỡng chống đổi qua lại ±0,001. Cùng seed 19830921 cộng chỉ số mã, hai kênh và giờ giả lập trong 12 giờ. Tồn ban đầu 4 chiếc mỗi mã. Nhập mỗi 2 ngày theo lượng thiếu của sổ tham chiếu cho mục tiêu 3 ngày, tối thiểu 2 chiếc. Giữ cùng lượng nhập giữa các nhánh. Giả định khuyến nghị được áp dụng thành công mỗi sáng. Không tự điều chuyển trong ngày. Nghiên cứu cố định từng nguồn dự báo, không chạy cơ chế chọn nguồn dự phòng hay luồng phê duyệt của sản phẩm.

Cả 62 ngày khởi động lẫn các ngày mã chưa đủ 7 ngày lịch sử đều nằm trong phân tích chính. Bốn nhánh cùng dùng chung ở các lượt này. Sau khởi động có 12 đợt 56 ngày. Mỗi nhánh tính lại đặc trưng và tỷ trọng hai kênh theo lượng chính nhánh đó giao đến hôm trước. Tồn dư, chế độ và lịch sử giao liên tục qua ranh giới đợt. Phân tích phụ chỉ xét các mã đủ lịch sử trong 224 ngày cuối. Tồn đầu cửa sổ này có thể khác nhau.

- Bán vượt đếm chiếc đã nhận khi kho hết, phải hủy. Chặn đếm lượt mua không được nhận khi kênh hết hạn mức nhưng kho còn hàng. Cùng một chiếc có thể làm nhiều lượt bị chặn rồi vẫn bán được.
- Hụt ròng bằng số giao của luôn chung trừ số giao của phương pháp. Chênh lệch số giao giữa hai phương pháp đổi dấu so với chênh lệch hụt, khoảng [L, U] thành [−U, −L]. Không cộng lượt chặn với hụt giao. Đổi chế độ đếm hai chiều chung và riêng, không tính chia lại hạn mức mà vẫn giữ riêng.

### Suy luận và nguồn phương pháp

1. [Kế hoạch](PLAN.md) chốt trước khi tính p, sau khi biết kết quả gộp cũ. Mỗi ngày giữ toàn bộ mã và bốn phương pháp trong cùng một lần rút. Cách làm này giữ các cú sốc chung trong ngày và một phần phụ thuộc giữa các ngày, tránh xem từng giao dịch là một quan sát độc lập. Áp dụng [lấy mẫu khối tròn của Politis và Romano](https://statistics.stanford.edu/technical-reports/circular-block-resampling-procedure-stationary-data). Chọn đều có hoàn lại điểm đầu các khối liên tiếp, cho vòng từ cuối về đầu, ghép rồi cắt đủ số ngày gốc. Khối chính 14 ngày giữ hai chu kỳ tuần. Dùng PCG64 với SeedSequence([19830921, số ngày, độ dài khối]).
2. H0 là kỳ vọng chênh lệch tử số ngày bằng 0. T là tổng chênh lệch tử số. Dùng [nguyên tắc căn giữa dưới H0](https://ardabney.github.io/TAMU-Intro-Stats/chap-hypothesis-testing.html) và [quy ước cộng một khi mô phỏng](https://www.math.csi.cuny.edu/~mvj/MTH410/lectures/L12.html). Với 49.999 lượt, p hai phía = (1 + số lượt |T* − T| ≥ |T|) / 50.000. Độ phân giải nhỏ nhất 0,00002. Đây là xấp xỉ bootstrap. Hiệu chỉnh cộng một tránh báo p bằng 0.
3. Mỗi mẫu tính lại tỷ số từ tổng tử và tổng mẫu tương ứng. MAE, Brier, NLL chia cho lượt mã theo ngày. WAPE chia cho số chiếc, nhân 100. MAE và WAPE có cùng tử và mỗi mẫu số dương dùng chung giữa các phương pháp nên dùng chung một kiểm định. KTC 95% là hai phân vị 2,5% và 97,5% của hiệu ứng, riêng từng cặp, không đồng thời. Khoảng phân vị và kiểm định căn giữa có thể khác kết luận khi phân phối bất đối xứng. Quyết định dựa vào p Holm.
4. Ở mỗi độ dài, áp dụng [Holm (1979)](https://www.ime.usp.br/~abe/lista/pdf4R8xPVzCnX.pdf#page=2) cho một họ chính gồm 18 giả thuyết dự báo và 24 mô phỏng, bác bỏ khi p Holm ≤ 0,05. Kiểm soát xác suất có ít nhất một bác bỏ sai trong họ dựa trên giả định các p đơn lẻ hợp lệ. Phần phụ dùng một họ 42 riêng cũng ở 5%. Hai họ có chồng lấp dữ liệu. Khối 7 và 28 ngày là độ nhạy, không dùng để chọn kết quả. “Đứng vững” nghĩa là đạt ngưỡng ở cả ba độ dài.

### Giới hạn

Đây là kiểm định hồi cứu. Bộ 22 được chọn sau khi xem các [kết quả đặc trưng](../feature_significance/README.md). Holm trong nghiên cứu này không hiệu chỉnh việc chọn 22 hay mọi thử nghiệm đã làm trước đó. Không bác bỏ H0 chưa chứng minh tương đương. Ý nghĩa thống kê cần đặt cạnh số chiếc, lượt chặn, chi phí và độ phức tạp vận hành.

Khối tròn giả định biến động theo thời gian đủ ổn định và phụ thuộc dài hơn khối đủ yếu. Mùa vụ, thay đổi danh mục, khởi động, thay mô hình theo đợt, tồn chuyển tiếp và ranh giới giả giữa cuối và đầu chuỗi có thể ảnh hưởng suy luận. 224 ngày chỉ tương đương 16 khối 14 ngày. Bootstrap dùng chuỗi kết quả đã chạy, không dựng lại kho dưới một chuỗi nhu cầu giả định khác. Kết quả có điều kiện trên mô hình, mã hàng và kịch bản hiện tại, chưa phản ánh biến động do huấn luyện lại hoặc đổi seed, lịch cung ứng, độ trễ. H&M cung cấp giao dịch quan sát được. Tồn, giờ đặt, số bán vượt và cơ hội bị chặn là mô phỏng.

## Kiểm chứng và tái lập

- [replay_models.py](replay_models.py) xác minh tám tệp Parquet, ma trận giao dịch, số theo kênh và các đợt. Chạy trực tiếp Go test qua overlay với 369 ca chuẩn và 2.048 ca đối chiếu dịch vụ. Phát lại nhánh chi phí cũ, ghi chênh lệch bộ đếm sau khi xử lý xong từng ngày. Kiểm tra số giao theo kênh, tồn cuối từng mã, tổng yêu cầu và 9 cửa sổ có sẵn của [stock_mode_go](../stock_mode_go/results.json), gồm cả đợt gộp 8 kỳ đầu và từng đợt trong 4 kỳ cuối. Mỗi kỳ đầu được tách thêm trong [stock_periods.json](stock_periods.json), vì báo cáo Go cũ chỉ có tổng của 8 kỳ đó.
- Nhánh 12 cột trong lần phát lại chỉ dùng để kiểm tra đối chiếu. Chương trình thay toàn bộ nhánh đó bằng sổ ngày 22 cột từ [feature_significance](../feature_significance/daily_stock.csv) trước khi xuất dữ liệu kiểm định. Đối chiếu số yêu cầu, lượt mã theo ngày và cả hai đối chứng luôn chung, luôn riêng theo từng ngày và tình trạng đủ lịch sử. So lại 17 cửa sổ của LGB22 và đối chứng với [feature_stock_mode](../feature_stock_mode/results.json).
- [score_models.py](score_models.py) xác minh tên, thứ tự 22 cột và mã băm 12 tệp cây cùng hệ số α. Chấm lại ba phương pháp cơ sở, giữ nguyên thứ tự cộng ban đầu và cộng riêng theo ngày. Đối chiếu điểm [ba phương pháp](../results.json) và [LGB22](../feature_ablation/results.json) theo đợt và gộp ở cả hai nhóm. Kiểm tra số lượt, số chiếc theo từng ngày với [sổ dự báo 22 cột](../feature_significance/daily_forecast.csv).
- [inference.py](inference.py) cộng khối bằng tổng tích lũy. [verify.py](verify.py) dựng tường minh các chỉ số ngày cho tất cả mẫu rồi nhân với ma trận tần số, đối chiếu p thô, KTC và kiểm tra Holm theo từng bước. Xem [kiểm tra dự báo](forecast_checks.json), [kiểm tra mô phỏng](stock_checks.json) và [kiểm tra suy luận](checks.json).

[daily_forecast.csv](daily_forecast.csv) lưu tử số và mẫu số của hai nhóm. [daily_stock.csv](daily_stock.csv) tách mỗi ngày thành hai phần theo `eligible`. Toàn kỳ cộng cả hai, phần phụ chỉ lấy 1 từ 12/02/2020. [comparisons.csv](comparisons.csv) và [results.json](results.json) có 288 dòng, gồm hai họ × ba độ dài × sáu cặp × tám thang đo. Hai dòng MAE và WAPE chung `test_id`. Có cả mức gốc và mức thay đổi trên một triệu yêu cầu cho mô phỏng.

Để tái lập kiểm định từ các sổ ngày, dùng Python 3.12 và NumPy 1.26.2, giữ hai tên cuối trong vòng lặp bên dưới. Để tạo lại sổ ngày, cần Go, [môi trường Python](../lightgbm_walk/requirements.txt), [cache H&M](../README.md), các tệp model của [stock_mode_go](../stock_mode_go/README.md) và [feature_stock_mode](../feature_stock_mode/README.md), các sổ ngày đã kiểm chứng của [feature_significance](../feature_significance/README.md). Chạy từ thư mục gốc worktree.

```powershell
$ai = 'D:/DATNCNTT/DATT-ai-driven-cross-platform/apps/ai'
$py = "$ai/.venv-ai12/Scripts/python.exe"
$env:HM_CACHE = "$ai/results/hm_all"
$env:OPENBLAS_NUM_THREADS = '1'
$env:MKL_NUM_THREADS = '1'
$env:OMP_NUM_THREADS = '4'
$dir = 'docs/ai/forecast/hm_full/model_significance'
foreach ($script in 'replay_models.py','score_models.py','inference.py','verify.py') {
    & $py -B -u "$dir/$script"
    if ($LASTEXITCODE) { throw "$script failed" }
}
```

Tệp thực thi, lô tiến độ và bộ đếm trước khi thay sổ 22 cột nằm trong `apps/ai/results/hm_all/model_significance/` ngoài Git. Dùng cache thí nghiệm trống nếu muốn phát lại toàn bộ từ đầu.

**Kết quả đối chiếu.** Ba phương pháp cơ sở khớp tuyệt đối điểm cũ khi cộng cùng thứ tự. Qua bốn đợt và gộp, sai lệch tối đa khi cộng theo ngày là 4,92 × 10⁻¹³ trên thang gốc. Cả hai đối chứng trùng từng ngày, mọi cửa sổ lưu trước đều khớp. Tất cả p thô và Holm của 288 dòng trùng khớp trong kiểm tra độc lập, chênh lệch đầu mút KTC tối đa 5,16 × 10⁻¹⁴.
