# H&M · So sánh Mean7, Poisson, NB2 và LightGBM sau khi đưa hai hồi quy lên 22 cột

**LightGBM 22 cột vẫn dự báo tốt nhất và bán vượt ít nhất trong bốn phương pháp.** Cho hai hồi quy cùng đầu vào giúp thu hẹp khoảng cách WAPE với LightGBM, từ 6,71 xuống 2,70 điểm phần trăm cho Poisson và từ 11,97 xuống 4,51 điểm cho NB2. Cả hai khoảng cách còn lại đều có ý nghĩa thống kê theo kiểm định đã chọn.

Trong mô phỏng toàn kỳ, so với NB2-22, LightGBM giảm 176 chiếc bán vượt nhưng chặn thêm 36.461 lượt mua khi kho còn hàng. Cả hai thay đổi đều đạt ngưỡng sau hiệu chỉnh. Số giao chênh 566 chiếc theo hướng có lợi cho NB2-22, chưa đủ bằng chứng về khác biệt số giao.

Đã huấn luyện mới 24 mô hình hồi quy qua 12 đợt mở rộng. Mean7 làm trơn và LightGBM 22 cột với NB2 từng đợt được giữ nguyên. Dùng toàn bộ dữ liệu [H&M đã kiểm chứng](../README.md), gồm 31.788.324 giao dịch trong 734 ngày. Cửa sổ dự báo chính là bốn đợt cuối, cửa sổ mô phỏng chính là toàn kỳ.

## Kết quả chính

### Dự báo 24 giờ trên 224 ngày

| Phương pháp | MAE | WAPE | Brier | NLL |
|:--|--:|--:|--:|--:|
| Mean7 | 0,342393 | 79,5693% | 0,016538 | 0,385143 |
| Poisson22 | 0,273116 | 63,4699% | 0,015323 | 0,329439 |
| NB2-22 | 0,280901 | 65,2790% | 0,015029 | 0,297485 |
| LGB22 | 0,261497 | 60,7698% | 0,014659 | 0,292844 |

Cả **18/18 giả thuyết dự báo** đạt ngưỡng ở cả ba độ dài khối. MAE và WAPE cùng một giả thuyết. Mọi p Holm dự báo ở khối chính bằng 0,00084. Đây là các giá trị đã điều chỉnh, p thô có thể khác nhau.

- So với Poisson22, LGB22 giảm WAPE 2,70006 điểm phần trăm, KTC 95% cho mức giảm từ 2,26227 đến 3,23317 điểm. So với NB2-22, mức giảm là 4,50918 điểm, khoảng từ 4,02584 đến 5,07440 điểm.
- Giữa hai hồi quy, Poisson22 giảm WAPE 1,80912 điểm so với NB2-22. NB2-22 có Brier thấp hơn 0,0002946 và NLL thấp hơn 0,0319538. Xếp hạng về sai số số lượng khác xếp hạng về xác suất.
- NLL của LGB22 thấp hơn NB2-22 khoảng 0,00464. Dù khác biệt đạt ngưỡng, mức cải thiện tuyệt đối nhỏ hơn nhiều so với khoảng cách giữa LGB22 và Poisson22 (0,03660).

### Chuyển đổi tồn kho trên 734 ngày

| Phương pháp | Bán vượt | Chặn khi còn hàng | Giao thành công | Hụt ròng | Đổi chế độ |
|:--|--:|--:|--:|--:|--:|
| Mean7 | 4.731 | 131.545 | 27.125.232 | 1.286 | 79.334 |
| Poisson22 | 4.523 | 183.515 | 27.124.551 | 1.967 | 98.131 |
| NB2-22 | 4.118 | 192.724 | 27.121.852 | 4.666 | 133.613 |
| LGB22 | 3.942 | 229.185 | 27.121.286 | 5.232 | 135.799 |

Luôn chung giao 27.126.518 chiếc, bán vượt 5.887, không chặn khi còn hàng. Luôn riêng giao 26.993.957 chiếc, không bán vượt và chặn 3.452.741 lượt. Hai đối chứng dùng kiểm tra và tính hụt, không nằm trong sáu cặp kiểm định.

- **Bán vượt** giảm dần theo thứ tự Mean7, Poisson22, NB2-22, LGB22. Khác biệt của cả 6 cặp đều đạt ngưỡng. So với NB2-22, LGB22 giảm 176 chiếc, khoảng từ 102 đến 248, tương ứng chênh lệch quan sát khoảng 5,54 chiếc trên một triệu yêu cầu.
- **Chặn khi kho còn hàng** tăng theo thứ tự trên. Năm trong sáu cặp đạt ngưỡng. Chênh lệch 9.209 lượt giữa Poisson22 và NB2-22 chưa đạt (p Holm 0,59088). LGB22 chặn thêm 36.461 lượt so với NB2-22, khoảng từ 25.585 đến 50.038 lượt, xấp xỉ 1.147 lượt thêm trên một triệu yêu cầu.
- **Giao thành công** nhiều nhất theo số đếm là Mean7. Không cặp nào đạt ngưỡng sau Holm. LGB22 giao ít hơn NB2-22 566 chiếc, KTC riêng cho chênh lệch số giao từ −2.146 đến +927, p Holm 0,62732. Mất cơ hội tại thời điểm đặt hàng và hụt giao cuối kỳ không thể thay thế cho nhau.
- **Đổi chế độ** tăng rõ khi chuyển từ Mean7 hoặc Poisson22 sang NB2-22 hoặc LGB22. Riêng LGB22 so với NB2-22 có thêm 2.186 lần, khoảng từ −1.921 đến +6.592, p Holm 0,62732.

### Đối chiếu mô tả với hồi quy 12 cột

Dùng cùng ngày và lịch cấp hàng của [lần trước](../model_significance/README.md). Chênh lệch là 22 cột trừ 12 cột. Đây là so sánh mô tả riêng, không dùng p của sáu cặp mới để kết luận về việc tăng số cột.

| Hồi quy | WAPE cũ | WAPE mới | Δ điểm % | Δ MAE | Δ Brier | Δ NLL |
|:--|--:|--:|--:|--:|--:|--:|
| Poisson | 67,4819% | 63,4699% | −4,0120 | −0,017264 | −0,000105 | −0,016088 |
| NB2 | 72,7402% | 65,2790% | −7,4612 | −0,032106 | −0,000325 | −0,007165 |

| Hồi quy | Δ bán vượt | Δ chặn | Δ giao | Δ hụt | Δ đổi chế độ |
|:--|--:|--:|--:|--:|--:|
| Poisson | −96 | +14.122 | −258 | +258 | +14.715 |
| NB2 | +17 | −10.365 | +1.280 | −1.280 | +12.331 |

Hai hồi quy đều cải thiện cả bốn điểm dự báo nhưng thay đổi vận hành khác nhau. NB2-22 giao thêm 1.280 chiếc và chặn ít hơn 10.365 lượt so với NB2 cũ, đồng thời bán vượt thêm 17 chiếc. Bộ mới thêm 15 biến lịch sử, thay sáu chỉ báo thứ bằng một biến số và thay thang chuẩn hóa khi phạt L2. Không thể tách riêng tác động của từng thay đổi bằng hai hàng này. Xem [250 dòng đối chiếu](change_12_to_22.csv).

### Ý nghĩa đối với đồ án

Cùng 22 biến giúp kiểm soát khác biệt về thông tin đầu vào. LGB22 vẫn có lợi thế về dự báo và giảm nhận vượt. Lợi thế này đi kèm nhiều lượt bị chặn hơn cả hai hồi quy. Nếu ưu tiên giảm bán vượt và chất lượng dự báo, LGB22 có căn cứ để tiếp tục sử dụng. Nếu cần ít chặn hơn LGB22, NB2-22 đáng cân nhắc vì bán vượt ít hơn Poisson22 và có điểm xác suất tốt hơn. Mean7 phù hợp nhất trong bốn phương pháp khi ưu tiên giảm chặn. Không suy ra lợi nhuận tối ưu nếu chưa có chi phí thực tế. Các mô hình vẫn khác dạng hàm và cách ước lượng độ phân tán.

## Sáu cặp kiểm định chính

Có **34/42** giả thuyết đạt ngưỡng Holm 5%, gồm 18 dự báo và 16 tồn kho. Cùng 34 giả thuyết đạt ngưỡng với khối 7, 14 và 28 ngày. Δ tính theo cột bên phải trừ bên trái, âm là giảm. KTC và p thô dùng khối 14 ngày. KTC riêng từng cặp chưa hiệu chỉnh có thể không chứa 0 dù p Holm trên 0,05. Cột Holm 14, 7 và 28 in đậm p ≤ 0,05. Khoảng số đếm làm tròn đến đơn vị.

### Dự báo chính

| Cặp | Chỉ tiêu | Δ | KTC 95% | p thô | Holm 14 | Holm 7 | Holm 28 |
|:--|:--|--:|:--|--:|--:|--:|--:|
| Mean7 → Poisson22 | MAE | -0,0692773 | [-0,0780961 đến -0,0619856] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → Poisson22 | WAPE (điểm %) | -16,09946 | [-17,99051 đến -14,46977] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → Poisson22 | Brier | -0,0012146 | [-0,0014134 đến -0,0010338] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → Poisson22 | NLL | -0,0557040 | [-0,0611434 đến -0,0508630] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → NB2-22 | MAE | -0,0614925 | [-0,0700098 đến -0,0543800] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → NB2-22 | WAPE (điểm %) | -14,29034 | [-16,08128 đến -12,78569] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → NB2-22 | Brier | -0,0015092 | [-0,0017604 đến -0,0012754] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → NB2-22 | NLL | -0,0876577 | [-0,1047772 đến -0,0740932] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → LGB22 | MAE | -0,0808959 | [-0,0914487 đến -0,0722708] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → LGB22 | WAPE (điểm %) | -18,79953 | [-20,85071 đến -17,10503] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → LGB22 | Brier | -0,0018784 | [-0,0021450 đến -0,0016347] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → LGB22 | NLL | -0,0922990 | [-0,1096341 đến -0,0785281] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson22 → NB2-22 | MAE | +0,0077848 | [+0,0068417 đến +0,0087148] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson22 → NB2-22 | WAPE (điểm %) | +1,80912 | [+1,54510 đến +2,10563] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson22 → NB2-22 | Brier | -0,0002946 | [-0,0003783 đến -0,0002081] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson22 → NB2-22 | NLL | -0,0319538 | [-0,0459932 đến -0,0214985] | 0,00006 | **0,00084** | **0,00084** | **0,00084** |
| Poisson22 → LGB22 | MAE | -0,0116186 | [-0,0144937 đến -0,0092219] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson22 → LGB22 | WAPE (điểm %) | -2,70006 | [-3,23317 đến -2,26227] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson22 → LGB22 | Brier | -0,0006638 | [-0,0007572 đến -0,0005737] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson22 → LGB22 | NLL | -0,0365951 | [-0,0508052 đến -0,0259223] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| NB2-22 → LGB22 | MAE | -0,0194034 | [-0,0223857 đến -0,0167440] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| NB2-22 → LGB22 | WAPE (điểm %) | -4,50918 | [-5,07440 đến -4,02584] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| NB2-22 → LGB22 | Brier | -0,0003692 | [-0,0004375 đến -0,0003006] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| NB2-22 → LGB22 | NLL | -0,0046413 | [-0,0052338 đến -0,0039953] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |

### Mô phỏng chính

| Cặp | Chỉ tiêu | Δ | KTC 95% | p thô | Holm 14 | Holm 7 | Holm 28 |
|:--|:--|--:|:--|--:|--:|--:|--:|
| Mean7 → Poisson22 | Bán vượt | -208 | [-278 đến -142] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → Poisson22 | Chặn | +51.970 | [+41.155 đến +63.676] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → Poisson22 | Hụt giao | +681 | [-132 đến +1.483] | 0,10000 | 0,59088 | 0,55344 | 0,53232 |
| Mean7 → Poisson22 | Đổi chế độ | +18.797 | [+15.928 đến +21.691] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → NB2-22 | Bán vượt | -613 | [-759 đến -474] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → NB2-22 | Chặn | +61.179 | [+46.700 đến +77.907] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → NB2-22 | Hụt giao | +3.380 | [-965 đến +7.132] | 0,09848 | 0,59088 | 0,55344 | 0,53232 |
| Mean7 → NB2-22 | Đổi chế độ | +54.279 | [+44.853 đến +64.072] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → LGB22 | Bán vượt | -789 | [-943 đến -641] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → LGB22 | Chặn | +97.640 | [+78.123 đến +121.042] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → LGB22 | Hụt giao | +3.946 | [+65 đến +7.516] | 0,03718 | 0,29744 | 0,26384 | 0,29600 |
| Mean7 → LGB22 | Đổi chế độ | +56.465 | [+47.540 đến +65.621] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson22 → NB2-22 | Bán vượt | -405 | [-523 đến -298] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson22 → NB2-22 | Chặn | +9.209 | [-1.509 đến +21.818] | 0,11550 | 0,59088 | 0,55344 | 0,55160 |
| Poisson22 → NB2-22 | Hụt giao | +2.699 | [-1.275 đến +6.186] | 0,15204 | 0,59088 | 0,55344 | 0,55160 |
| Poisson22 → NB2-22 | Đổi chế độ | +35.482 | [+28.105 đến +43.297] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson22 → LGB22 | Bán vượt | -581 | [-701 đến -466] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson22 → LGB22 | Chặn | +45.670 | [+32.080 đến +62.538] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson22 → LGB22 | Hụt giao | +3.265 | [-258 đến +6.584] | 0,06102 | 0,42714 | 0,39592 | 0,38598 |
| Poisson22 → LGB22 | Đổi chế độ | +37.668 | [+30.364 đến +45.442] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| NB2-22 → LGB22 | Bán vượt | -176 | [-248 đến -102] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| NB2-22 → LGB22 | Chặn | +36.461 | [+25.585 đến +50.038] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| NB2-22 → LGB22 | Hụt giao | +566 | [-927 đến +2.146] | 0,46684 | 0,62732 | 0,55344 | 0,85812 |
| NB2-22 → LGB22 | Đổi chế độ | +2.186 | [-1.921 đến +6.592] | 0,31366 | 0,62732 | 0,55344 | 0,85812 |

## Phân tích phụ với họ Holm riêng

Cùng **33/42** kết quả đạt ngưỡng ở cả ba độ dài khối, gồm 18 dự báo và 15 mô phỏng. Cửa sổ phụ có chồng lấp dữ liệu chính.

### Nhóm có bán trong tối đa 28 ngày trước

| Phương pháp | MAE | WAPE | Brier | NLL |
|:--|--:|--:|--:|--:|
| Mean7 | 0,958683 | 67,9055% | 0,051697 | 1,086042 |
| Poisson22 | 0,869695 | 61,6023% | 0,049350 | 1,028862 |
| NB2-22 | 0,899467 | 63,7111% | 0,048387 | 0,926922 |
| LGB22 | 0,841533 | 59,6076% | 0,047179 | 0,915043 |

LGB22 vẫn có bốn điểm thấp nhất. WAPE thấp hơn Poisson22 khoảng 1,99 điểm phần trăm và thấp hơn NB2-22 khoảng 4,10 điểm phần trăm.

| Cặp | Chỉ tiêu | Δ | KTC 95% | p thô | Holm 14 | Holm 7 | Holm 28 |
|:--|:--|--:|:--|--:|--:|--:|--:|
| Mean7 → Poisson22 | MAE | -0,0889884 | [-0,1185223 đến -0,0649372] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → Poisson22 | WAPE (điểm %) | -6,30324 | [-7,95826 đến -4,86552] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → Poisson22 | Brier | -0,0023470 | [-0,0030063 đến -0,0017620] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → Poisson22 | NLL | -0,0571799 | [-0,0746518 đến -0,0422266] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → NB2-22 | MAE | -0,0592164 | [-0,0875803 đến -0,0360747] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → NB2-22 | WAPE (điểm %) | -4,19442 | [-5,85252 đến -2,72585] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → NB2-22 | Brier | -0,0033091 | [-0,0041603 đến -0,0025491] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → NB2-22 | NLL | -0,1591207 | [-0,2165901 đến -0,1141073] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → LGB22 | MAE | -0,1171499 | [-0,1526302 đến -0,0883740] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → LGB22 | WAPE (điểm %) | -8,29797 | [-10,17254 đến -6,70211] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → LGB22 | Brier | -0,0045173 | [-0,0054268 đến -0,0037173] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → LGB22 | NLL | -0,1709996 | [-0,2290517 đến -0,1254580] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson22 → NB2-22 | MAE | +0,0297720 | [+0,0270986 đến +0,0325707] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson22 → NB2-22 | WAPE (điểm %) | +2,10881 | [+1,82485 đến +2,43075] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson22 → NB2-22 | Brier | -0,0009621 | [-0,0012542 đến -0,0006705] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson22 → NB2-22 | NLL | -0,1019408 | [-0,1490371 đến -0,0672585] | 0,00010 | **0,00160** | **0,00084** | **0,00084** |
| Poisson22 → LGB22 | MAE | -0,0281615 | [-0,0377699 đến -0,0202236] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson22 → LGB22 | WAPE (điểm %) | -1,99474 | [-2,53267 đến -1,52173] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson22 → LGB22 | Brier | -0,0021703 | [-0,0025088 đến -0,0018543] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson22 → LGB22 | NLL | -0,1138197 | [-0,1617270 đến -0,0785019] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| NB2-22 → LGB22 | MAE | -0,0579335 | [-0,0679916 đến -0,0493496] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| NB2-22 → LGB22 | WAPE (điểm %) | -4,10355 | [-4,66238 đến -3,61809] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| NB2-22 → LGB22 | Brier | -0,0012082 | [-0,0014318 đến -0,0009796] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| NB2-22 → LGB22 | NLL | -0,0118789 | [-0,0137815 đến -0,0096652] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |

### Mô phỏng 224 ngày cuối đủ điều kiện

| Phương pháp | Bán vượt | Chặn khi còn hàng | Giao thành công | Hụt ròng | Đổi chế độ |
|:--|--:|--:|--:|--:|--:|
| Mean7 | 966 | 40.118 | 7.742.622 | 377 | 24.572 |
| Poisson22 | 938 | 52.900 | 7.742.543 | 456 | 28.853 |
| NB2-22 | 824 | 52.722 | 7.741.470 | 1.529 | 37.743 |
| LGB22 | 769 | 61.537 | 7.741.824 | 1.175 | 38.366 |

Trong 8.976.149 yêu cầu đủ lịch sử, LGB22 giảm 55 chiếc bán vượt và tăng 8.815 lượt chặn so với NB2-22 (p Holm lần lượt 0,00308 và 0,00084). LGB22 giao thêm 354 chiếc ở cửa sổ này, ngược chiều toàn kỳ, nhưng chưa có bằng chứng về khác biệt số giao (p Holm 1). Mức bán vượt thấp hơn 28 chiếc của Poisson22 so với Mean7 cũng chưa đạt ngưỡng ở kỳ phụ.

| Cặp | Chỉ tiêu | Δ | KTC 95% | p thô | Holm 14 | Holm 7 | Holm 28 |
|:--|:--|--:|:--|--:|--:|--:|--:|
| Mean7 → Poisson22 | Bán vượt | -28 | [-67 đến +5] | 0,12906 | 1,00000 | 0,84996 | 1,00000 |
| Mean7 → Poisson22 | Chặn | +12.782 | [+8.076 đến +19.434] | 0,00034 | **0,00408** | **0,00084** | **0,00364** |
| Mean7 → Poisson22 | Hụt giao | +79 | [-345 đến +507] | 0,71538 | 1,00000 | 1,00000 | 1,00000 |
| Mean7 → Poisson22 | Đổi chế độ | +4.281 | [+3.265 đến +5.298] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → NB2-22 | Bán vượt | -142 | [-219 đến -77] | 0,00046 | **0,00506** | **0,00084** | **0,01430** |
| Mean7 → NB2-22 | Chặn | +12.604 | [+8.765 đến +16.661] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → NB2-22 | Hụt giao | +1.152 | [-364 đến +2.655] | 0,13194 | 1,00000 | 0,87664 | 1,00000 |
| Mean7 → NB2-22 | Đổi chế độ | +13.171 | [+8.877 đến +17.513] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → LGB22 | Bán vượt | -197 | [-287 đến -117] | 0,00006 | **0,00102** | **0,00084** | **0,00102** |
| Mean7 → LGB22 | Chặn | +21.419 | [+15.563 đến +27.551] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Mean7 → LGB22 | Hụt giao | +798 | [-792 đến +2.479] | 0,33892 | 1,00000 | 1,00000 | 1,00000 |
| Mean7 → LGB22 | Đổi chế độ | +13.794 | [+9.405 đến +18.642] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| Poisson22 → NB2-22 | Bán vượt | -114 | [-173 đến -63] | 0,00022 | **0,00308** | **0,00084** | **0,00504** |
| Poisson22 → NB2-22 | Chặn | -178 | [-5.599 đến +4.473] | 0,94520 | 1,00000 | 1,00000 | 1,00000 |
| Poisson22 → NB2-22 | Hụt giao | +1.073 | [-337 đến +2.577] | 0,14650 | 1,00000 | 0,87664 | 1,00000 |
| Poisson22 → NB2-22 | Đổi chế độ | +8.890 | [+5.087 đến +12.947] | 0,00004 | **0,00084** | **0,00084** | **0,00270** |
| Poisson22 → LGB22 | Bán vượt | -169 | [-245 đến -101] | 0,00004 | **0,00084** | **0,00084** | **0,00084** |
| Poisson22 → LGB22 | Chặn | +8.637 | [+3.498 đến +14.080] | 0,00180 | **0,01800** | **0,00320** | **0,02080** |
| Poisson22 → LGB22 | Hụt giao | +719 | [-805 đến +2.431] | 0,38580 | 1,00000 | 1,00000 | 1,00000 |
| Poisson22 → LGB22 | Đổi chế độ | +9.513 | [+5.377 đến +14.269] | 0,00014 | **0,00210** | **0,00084** | **0,00364** |
| NB2-22 → LGB22 | Bán vượt | -55 | [-83 đến -31] | 0,00022 | **0,00308** | **0,00084** | **0,00224** |
| NB2-22 → LGB22 | Chặn | +8.815 | [+5.886 đến +12.070] | 0,00002 | **0,00084** | **0,00084** | **0,00084** |
| NB2-22 → LGB22 | Hụt giao | -354 | [-1.048 đến +354] | 0,32608 | 1,00000 | 1,00000 | 1,00000 |
| NB2-22 → LGB22 | Đổi chế độ | +623 | [-897 đến +2.114] | 0,41936 | 1,00000 | 1,00000 | 1,00000 |

## Đầu vào và huấn luyện

### Những gì được giữ cố định

- Mean7 làm trơn dự báo (tổng số chiếc 7 ngày trước + 0,5) / 7 và dùng phân phối Poisson. LGB22 dùng 12 model LightGBM mục tiêu Poisson đã lưu, cùng α NB2 hiệu chỉnh trên validation từng đợt. Cả hai nhánh được tính lại, so sánh từng ngày với [nghiên cứu cũ](../model_significance/README.md).
- Poisson22 và NB2-22 dùng đúng X22 của [LightGBM 22 cột](../feature_ablation/README.md). Đầu vào gồm 21 biến lịch sử và một biến thứ trong tuần dạng số từ 0 đến 6, thứ hai là 0. Cả ba nhánh tiếp nhận cùng thông tin. Hồi quy có log kỳ vọng tuyến tính theo các biến này, nên riêng hiệu ứng của thứ là một xu hướng tuyến tính từ thứ hai đến chủ nhật. Cây có thể tạo nhiều ngưỡng và tương tác.
- Dữ liệu đích của train bắt đầu ngày 27/09/2018. Từng đợt mở rộng train đến trước 28 ngày validation liền kề đợt kiểm tra. Dùng số bán trước t, thứ của t, chỉ nhận mã đã có 7 ngày lịch sử. Chấm điểm 24 giờ trên bốn đợt cuối từ 12/02 đến 22/09/2020. Có 20.859.823 lượt mã-ngày và 8.976.149 chiếc. Nhóm phụ có bán trong tối đa 28 ngày trước đích gồm 6.326.007 lượt và 8.930.991 chiếc. Brier trung bình đều trên các ngưỡng đạt 1, 2, 3, 5, 10, 12 chiếc. NLL là âm log xác suất gán cho lượng bán quan sát, lấy trung bình trên các lượt.

### Cách tính hệ số

1. [inputs.py](inputs.py) dựng lại các nhóm cùng lịch sử và cùng thứ từ ma trận H&M. Đối chiếu toàn bộ trọng số, tổng nhãn, histogram nhãn và từng giá trị X22 trong 12 tập train và 12 tập validation với cache. Số 0 vẫn tham gia. Không lấy mẫu để huấn luyện. Riêng train cuối có 41.711.454 lượt, gộp thành 11.693.266 nhóm.
2. Sáu cột đầu được chuẩn hóa theo train trước khi chuyển thành float32 giống LightGBM, các cột khác giữ thang ban đầu. Hai hồi quy chuẩn hóa tiếp từng cột X22 để phạt L2 theo thang so sánh được. Trung bình và độ lệch chuẩn tổng thể dùng số lần xuất hiện của mỗi nhóm trên train. Phép biến đổi đó giữ nguyên khi tính validation, dự báo và mô phỏng. [models.json](models.json) ghi thứ tự cột, `mean` và `scale` cho sáu cột gốc, `center22` và `scale22` cho 22 cột, hệ số và lịch sử lựa chọn. Có thể tính μ bằng exp(intercept + tổng hệ số nhân với từng cột đã chuẩn hóa).
3. [fit22.py](fit22.py) tối thiểu hóa NLL trung bình cộng λ‖β‖²/2, chỉ phạt 22 hệ số. Không phạt hệ số chặn hoặc độ phân tán. Poisson có phương sai μ. NB2 có phương sai μ + αμ², ước lượng log α cùng hệ số trên train. Các hạng phụ thuộc vào kỳ vọng dùng số lượng và tổng nhãn từng nhóm. Các hạng chỉ phụ thuộc nhãn hoặc nhãn và α dùng histogram đầy đủ, bao gồm log giai thừa và log gamma. Do đó không thay nhãn gốc bằng một số đếm trung bình trong hàm khối xác suất.
4. Dùng BFGS với đạo hàm giải tích và khởi tạo từ nghiệm đã có của kỳ trước, có đường dự phòng L-BFGS-B. Mỗi đợt thử λ thuộc danh sách 0,0001, 0,001, 0,01, 0,1 và 1 theo [train.py](../train.py). Chọn NLL validation nhỏ nhất khi bỏ hạng phạt. Không dùng điểm test để chọn hay huấn luyện lại trên validation. Cả 120 lần tối ưu đều hội tụ. Tám đợt đầu phục vụ mô phỏng, bốn đợt cuối phục vụ cả hai bài toán.

| Đợt kiểm tra | Lượt train | λ Poisson | λ NB2 | α NB2 |
|:--|--:|--:|--:|--:|
| 21/11/2018 – 15/01/2019 | 682.973 | 0,01 | 0,001 | 0,553413 |
| 16/01 – 12/03/2019 | 2.738.469 | 0,01 | 0,0001 | 0,542151 |
| 13/03 – 07/05/2019 | 5.155.054 | 0,0001 | 0,0001 | 0,502686 |
| 08/05 – 02/07/2019 | 7.959.463 | 0,001 | 0,0001 | 0,470173 |
| 03/07 – 27/08/2019 | 11.166.810 | 0,001 | 0,0001 | 0,436603 |
| 28/08 – 22/10/2019 | 14.662.895 | 0,0001 | 0,0001 | 0,421915 |
| 23/10 – 17/12/2019 | 18.449.440 | 0,0001 | 0,0001 | 0,406969 |
| 18/12/2019 – 11/02/2020 | 22.554.542 | 0,0001 | 0,0001 | 0,427199 |
| 12/02 – 07/04/2020 | 26.903.529 | 0,0001 | 0,0001 | 0,457845 |
| 08/04 – 02/06/2020 | 31.529.501 | 0,0001 | 0,0001 | 0,448726 |
| 03/06 – 28/07/2020 | 36.479.355 | 0,001 | 0,001 | 0,452630 |
| 29/07 – 22/09/2020 | 41.711.454 | 0,0001 | 0,0001 | 0,455118 |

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

Đây là kiểm định hồi cứu. Bộ 22 của LightGBM được chọn sau khi xem các [kết quả đặc trưng](../feature_significance/README.md). Nhiều đợt chọn mức phạt nhỏ nhất của lưới nên chưa xác lập tối ưu ngoài lưới. Holm trong nghiên cứu này không hiệu chỉnh việc chọn 22 hay mọi thử nghiệm đã làm trước đó. Không bác bỏ H0 chưa chứng minh tương đương. Ý nghĩa thống kê cần đặt cạnh số chiếc, lượt chặn, chi phí và độ phức tạp vận hành.

Khối tròn giả định biến động theo thời gian đủ ổn định và phụ thuộc dài hơn khối đủ yếu. Mùa vụ, thay đổi danh mục, khởi động, thay mô hình theo đợt, tồn chuyển tiếp và ranh giới giả giữa cuối và đầu chuỗi có thể ảnh hưởng suy luận. 224 ngày chỉ tương đương 16 khối 14 ngày. Bootstrap dùng chuỗi kết quả đã chạy, không dựng lại kho dưới một chuỗi nhu cầu giả định khác. Kết quả có điều kiện trên mô hình, mã hàng và kịch bản hiện tại, chưa phản ánh biến động do huấn luyện lại hoặc đổi seed, lịch cung ứng, độ trễ. H&M cung cấp giao dịch quan sát được. Tồn, giờ đặt, số bán vượt và cơ hội bị chặn là mô phỏng.

## Kiểm tra và tái lập

- [inputs.json](inputs.json) ghi mã băm, số nhóm, số quan sát, số chiếc và số nhãn 0. [check_fit.py](check_fit.py) lấy riêng 12.288 quan sát từ các tập train để kiểm chứng bằng [hàm đặc trưng sản phẩm](../../../../../apps/ai/forecast/sku24h/features.py). Đầu vào trùng từng cột. So hàm mục tiêu gộp với log xác suất SciPy trên từng nhãn gốc cho 120 ứng viên. Sai lệch lớn nhất 1,12 × 10⁻¹⁵. Kiểm tra sai phân trung tâm cho 564 thành phần gradient của các nghiệm đã chọn, kể cả hệ số chặn và log α. Sai lệch tối đa 2,72 × 10⁻⁹. Thành phần gradient train lớn nhất khi kết thúc là 1,98 × 10⁻⁷. Xem [fit_checks.json](fit_checks.json).
- [paired_forecast.py](paired_forecast.py) ghi [tổng ngày](daily_forecast.csv), [điểm từng đợt](forecast_periods.json) và [kiểm tra](forecast_checks.json). Sai lệch lớn nhất của trung bình mất mát từng ngày so với Mean7 và LGB22 cũ là 1,78 × 10⁻¹³. [paired_stock.py](paired_stock.py) ghi [sổ ngày](daily_stock.csv), [17 cửa sổ](stock_periods.json) và [kiểm tra](stock_checks.json). Mỗi ngày trong sổ tồn có hai phần theo cờ đủ lịch sử. Gộp cả hai phần cho toàn kỳ, chỉ dùng phần 1 từ 12/02/2020 cho cửa sổ phụ. Không cộng chồng các cửa sổ.
- [crosscheck.py](crosscheck.py) so sánh hồi quy cũ và mới theo từng đợt và tổng, kiểm tra khoảng dự báo thực tế qua Go test overlay và SciPy. [inference.py](inference.py) tính bằng tổng tích lũy, [verify.py](verify.py) dựng các ngày được chọn, nhân ma trận tần số và kiểm tra Holm độc lập. [CSV](comparisons.csv) và [JSON](results.json) có 288 dòng (hai họ × ba độ dài × sáu cặp × tám thang). MAE và WAPE chung `test_id`. Mỗi dòng có mức gốc, chênh lệch, khoảng, p thô và p Holm. Với mô phỏng có cả chênh lệch trên một triệu yêu cầu. [checks.json](checks.json) lưu kết quả đối chiếu và mã băm.

Chạy từ gốc worktree với Python 3.12, [các thư viện đã dùng](../lightgbm_walk/requirements.txt), Go, [dữ liệu H&M](../README.md), cache `rows-<fold>-22` và model của [feature_stock_mode](../feature_stock_mode/README.md) cùng [feature_ablation](../feature_ablation/README.md). Cần các bảng kết quả đã kiểm chứng của [model_significance](../model_significance/README.md) để đối chiếu. Nếu chỉ chạy lại kiểm định từ sổ ngày, giữ hai tên cuối của vòng lặp, dùng NumPy 1.26.2.

```powershell
$ai = 'D:/DATNCNTT/DATT-ai-driven-cross-platform/apps/ai'
$py = "$ai/.venv-ai12/Scripts/python.exe"
$env:HM_CACHE = "$ai/results/hm_all"
$env:OPENBLAS_NUM_THREADS = '1'
$env:MKL_NUM_THREADS = '1'
$env:OMP_NUM_THREADS = '4'
$env:NUMBA_NUM_THREADS = '4'
$dir = 'docs/ai/forecast/hm_full/model22_significance'
foreach ($script in 'inputs.py','fit22.py','check_fit.py','paired_forecast.py','paired_stock.py','crosscheck.py','inference.py','verify.py') {
    & $py -B -u "$dir/$script"
    if ($LASTEXITCODE) { throw "$script failed" }
}
```

Các tệp tiến độ BFGS, Go test, Numba và lô mô phỏng trong `apps/ai/results/hm_all/model22_significance/` được Git bỏ qua. Chạy cùng cấu hình có thể tiếp tục theo đợt hoặc theo lô. Muốn tính mới hoàn toàn hoặc đổi mã và tham số, dùng cache thí nghiệm trống.

**Kết quả kiểm tra cuối.** Đạt 369 ca chuẩn và 2.048 ca đối chiếu dịch vụ Go. Hai nhánh cố định và hai đối chứng khớp theo từng ngày ở cả hai nhóm đủ và chưa đủ lịch sử (5.872 hàng) và cả 17 cửa sổ. Kiểm tra từng mã về cân bằng tồn, kiểm tra số giao và tổng yêu cầu. Mọi μ đã dùng đều dương, hữu hạn, không cắt ngọn. Với [576 ca cực trị](extremes.json), kết quả Go hữu hạn, sai khác lớn nhất so với SciPy là 1,27 × 10⁻¹³ về xác suất và 5,79 × 10⁻¹¹ về số bán kỳ vọng có giới hạn tồn. Cả 288 dòng kiểm định khớp p thô và Holm khi tính lại độc lập. Sai lệch đầu mút KTC tối đa 6,36 × 10⁻¹⁴.
