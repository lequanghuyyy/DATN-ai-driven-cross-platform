# H&M · Độ nhạy chi phí sau khi dùng cùng 22 đặc trưng

**Nếu tính mất đơn bằng hụt giao ròng, ở hệ số sản phẩm k = 20, LightGBM 22 có điểm thấp nhất trong bốn mô hình khi r > 3265/581 ≈ 5,620.** Ở r = 20, lợi thế của LightGBM so với cả ba mô hình còn lại đạt ngưỡng sau hiệu chỉnh Holm. Ở r = 3, Mean7 chỉ hơn Poisson22 57 điểm trên 31.788.324 yêu cầu và chưa có bằng chứng về khác biệt.

**Nếu tính từng lượt bị chặn khi còn hàng**, ở r = 3 và 20, luôn chung có điểm thấp nhất khi thêm hai đối chứng. Trong bốn mô hình, Mean7 đứng đầu với k = 20, NB2-22 đứng đầu với k = 3. Chọn cách đo mất bán có thể làm thay đổi cả mô hình lẫn cấu hình được ưu tiên.

**r** dùng chấm chi phí sau khi mô phỏng. **k** là hệ số dùng ra quyết định trong Go. Hai số có thể khác nhau. Không có quan sát xác định r thực của H&M. Đây là mô phỏng hồi cứu, không phải chi phí, mức bán vượt hay số đơn bị mất thực tế.

## 1. Đổi k làm thay đổi điều gì?

Phát lại 734 ngày cho k = 3, so với sổ đã kiểm chứng của k = 20. Cùng đơn, độ trễ 300 giây và lịch nhập. Không tự điều chuyển trong ngày. Mỗi phương pháp có lịch sử giao riêng.

| k | Chính sách | Bán vượt | Chặn khi còn hàng | Giao thành công | Hụt ròng | Đổi chế độ |
|--:|:--|--:|--:|--:|--:|--:|
| 20 | Mean7 làm trơn | 4.731 | 131.545 | 27.125.232 | 1.286 | 79.334 |
| 20 | Poisson22 | 4.523 | 183.515 | 27.124.551 | 1.967 | 98.131 |
| 20 | NB2-22 | 4.118 | 192.724 | 27.121.852 | 4.666 | 133.613 |
| 20 | LightGBM 22 | 3.942 | 229.185 | 27.121.286 | 5.232 | 135.799 |
| 3 | Mean7 làm trơn | 5.432 | 40.314 | 27.126.307 | 211 | 20.983 |
| 3 | Poisson22 | 5.266 | 65.724 | 27.126.113 | 405 | 29.749 |
| 3 | NB2-22 | 5.545 | 25.318 | 27.126.333 | 185 | 15.024 |
| 3 | LightGBM 22 | 5.270 | 52.089 | 27.126.013 | 505 | 24.081 |
| Cả hai | Luôn chung | 5.887 | 0 | 27.126.518 | 0 | 0 |
| Cả hai | Luôn riêng | 0 | 3.452.741 | 26.993.957 | 132.561 | 0 |

Khi hạ k, cả bốn mô hình đều tăng bán vượt, giảm chặn, giao nhiều hơn và đổi chế độ ít hơn. Ví dụ, LightGBM nhận vượt thêm 1.328 chiếc, chặn ít hơn 177.096 lượt và giao thêm 4.727 chiếc. Sự chênh lệch giữa hai số cuối cho thấy vì sao không nên xem mỗi lần chặn là một chiếc chắc chắn mất.

### Tổng điểm tại hai tỷ lệ đã chốt

Cột hụt dùng r × bán vượt + hụt giao ròng. Cột chặn thay hụt bằng lượt bị chặn. Điểm thấp hơn tốt hơn. In đậm phương án thấp nhất trong bốn mô hình theo từng k. Xem [bảng đủ 12 mức r](TABLES.md) cho cả tổng và điểm trên 1.000 yêu cầu.

| k | Phương pháp | Hụt, r = 3 | Hụt, r = 20 | Chặn, r = 3 | Chặn, r = 20 |
|:--|:--|--:|--:|--:|--:|
| 20 | Mean7 | **15.479** | 95.906 | **145.738** | **226.165** |
| 20 | Poisson22 | 15.536 | 92.427 | 197.084 | 273.975 |
| 20 | NB2-22 | 17.020 | 87.026 | 205.078 | 275.084 |
| 20 | LightGBM 22 | 17.058 | **84.072** | 241.011 | 308.025 |
| 3 | Mean7 | 16.507 | 108.851 | 56.610 | 148.954 |
| 3 | Poisson22 | **16.203** | **105.725** | 81.522 | 171.044 |
| 3 | NB2-22 | 16.820 | 111.085 | **41.953** | **136.218** |
| 3 | LightGBM 22 | 16.315 | 105.905 | 67.899 | 157.489 |
| Cả hai | Luôn chung | 17.661 | 117.740 | 17.661 | 117.740 |
| Cả hai | Luôn riêng | 132.561 | 132.561 | 3.452.741 | 3.452.741 |

### Ngưỡng so sánh cùng mô hình giữa k = 3 và k = 20

Các thay đổi lấy k = 3 trừ k = 20. Tại mỗi ngưỡng dưới đây, hai cấu hình hòa trên cả kỳ. Dưới ngưỡng, k = 3 có điểm thấp hơn. Trên ngưỡng, k = 20 có điểm thấp hơn. Không áp dụng quy tắc này cho hai đối chứng vốn giống nhau ở mọi r.

| Mô hình | Δ bán vượt | Δ giao | Δ chặn | Hòa theo hụt | Hòa theo chặn |
|:--|--:|--:|--:|--:|--:|
| Mean7 | +701 | +1.075 | −91.231 | 1075/701 ≈ 1,534 | 91231/701 ≈ 130,144 |
| Poisson22 | +743 | +1.562 | −117.791 | 1562/743 ≈ 2,102 | 117791/743 ≈ 158,534 |
| NB2-22 | +1.427 | +4.481 | −167.406 | 4481/1427 ≈ 3,140 | 167406/1427 ≈ 117,313 |
| LightGBM 22 | +1.328 | +4.727 | −177.096 | 4727/1328 ≈ 3,559 | 22137/166 ≈ 133,355 |

Với LightGBM, chênh lệch điểm theo hụt là 1.328r − 4.727. Khi r = 3, k = 3 thấp hơn 743 điểm. Khi r = 20, k = 3 cao hơn 21.833 điểm. Theo chặn, chênh lệch là 1.328r − 177.096. Khi r = 20, k = 3 lại thấp hơn 150.536 điểm. Đây là tác động của định nghĩa tổn thất đối với cùng một lượt mô phỏng.

![Chênh lệch điểm khi đổi k và khoảng tin cậy](change-k.png)

## 2. Mô hình nào có điểm thấp nhất trên toàn miền r ≥ 0?

Mỗi chuỗi đọc từ trái sang phải khi r tăng từ 0. Tại số ghi giữa hai phương án, cả hai có điểm thấp nhất bằng nhau. Xem [bảng phân số chính xác kể cả hai đối chứng](TABLES.md) và [mọi giao điểm](crossings.csv). Các mốc chỉ là kết quả số học của dữ liệu mô phỏng.

| k | Cách đo | Chuỗi đứng đầu trong bốn phương pháp |
|--:|:--|:--|
| 20 | Hụt giao | Mean7 → 681/208 ≈ 3,274 → Poisson22 → 3265/581 ≈ 5,620 → LightGBM 22 |
| 20 | Chặn | Mean7 → 61179/613 ≈ 99,803 → NB2-22 → 36461/176 ≈ 207,165 → LightGBM 22 |
| 3 | Hụt giao | NB2-22 → 26/113 ≈ 0,230 → Mean7 → 97/83 ≈ 1,169 → Poisson22 |
| 3 | Chặn | NB2-22 → 26771/275 ≈ 97,349 → LightGBM 22 → 13635/4 = 3.408,75 → Poisson22 |

Ở k = 20 theo hụt, NB2-22 không có khoảng đứng đầu. Với k = 3 theo hụt, Poisson22 vừa bán vượt ít hơn LightGBM 4 chiếc vừa hụt ít hơn 100 chiếc, nên có điểm thấp hơn LightGBM trên toàn miền. Ưu thế số học này chưa cho thấy chênh lệch có ý nghĩa ở r = 3 hoặc 20.

| k | Cách đo | Chuỗi đứng đầu khi thêm hai đối chứng, mốc làm tròn |
|--:|:--|:--|
| 20 | Hụt giao | Chung → 1,112 → Mean7 → 3,274 → Poisson22 → 5,620 → LightGBM 22 → 32,301 → Riêng |
| 20 | Chặn | Chung → 108,945 → NB2-22 → 207,165 → LightGBM 22 → 817,746 → Riêng |
| 3 | Hụt giao | Chung → 0,464 → Mean7 → 1,169 → Poisson22 → 25,096 → Riêng |
| 3 | Chặn | Chung → 74,029 → NB2-22 → 97,349 → LightGBM 22 → 645,285 → Riêng |

Khi dùng số chặn, luôn chung đứng đầu ở cả r = 3 và 20 vì giả định luôn chung không có hạn mức riêng gây chặn. Nếu chi phí bán vượt rất cao, luôn riêng dẫn đầu do giả định khóa hạn mức thành công, không bán vượt.

## 3. Mức độ chắc chắn của chênh lệch điểm

**44/64** kiểm định đạt ngưỡng Holm 5% ở khối chính 14 ngày. Cùng 44 kiểm định đạt ở 7 và 28 ngày. KTC dưới đây là khoảng 95% riêng từng cặp, không đồng thời.

- **Hụt giao, r = 3.** Không có kiểm định nào trong 16 kiểm định đạt ngưỡng. Ở k = 20, Poisson22 trừ Mean7 là +57 điểm, chỉ khoảng 0,0018 trên 1.000 yêu cầu, KTC −731 đến +821, p Holm 1. Ở k = 3, LightGBM trừ Poisson22 là +112, KTC −394 đến +625, p Holm 1. Chưa có cơ sở để chọn chỉ vì đứng đầu ở tỷ lệ này.
- **Hụt giao, r = 20.** 14/16 đạt ngưỡng. Ở k = 20, LightGBM thấp hơn NB2-22 2.954 điểm (KTC giảm 1.124 đến 4.695, p Holm 0,03444), thấp hơn Poisson22 8.355 (0,00816) và Mean7 11.834 (0,00128). Ở k = 3, LightGBM cao hơn Poisson22 180 điểm, KTC −573 đến +929, p Holm 1. Khi giữ r = 20, hạ k làm điểm theo hụt xấu đi ở cả bốn phương pháp (p Holm 0,00128 từng cặp).
- **Chặn, r = 3 và 20.** 15/16 đạt ngưỡng ở mỗi tỷ lệ. Ở k = 20, chỉ cặp Poisson22 và NB2-22 chưa đạt ở cả hai tỷ lệ. Hạ k làm điểm theo chặn giảm ở cả bốn phương pháp với cả hai r (p Holm 0,00128 cho mỗi so sánh đổi k). Đây là một họ kiểm định khác về nội dung so với chấm riêng từng chỉ số gốc.

## 4. Độ ổn định theo thời gian và phiên bản

- **Chưa đủ lịch sử.** 4.009.329 yêu cầu trong 62 ngày đầu hoặc khi mã chưa đủ 7 ngày lịch sử. Cả bốn phương pháp cùng dùng chung, bán vượt 696 chiếc, không có chặn do hạn mức. Vì vậy khi chuyển từ toàn kỳ sang 27.778.995 yêu cầu đủ điều kiện, mọi điểm của bốn mô hình giảm cùng 696r, thứ tự giữ nguyên. Hai cửa sổ có giao nhau.
- **224 ngày cuối đủ lịch sử.** 8.976.149 yêu cầu từ 12/02 đến 22/09/2020. Ở k = 20 theo hụt, các ngưỡng chuyển từ 3,274 và 5,620 thành 2,821 và 4,254. Ở r = 3, Poisson22 chỉ thấp hơn Mean7 5 điểm (3.270 so với 3.275). Ở r = 20, LightGBM vẫn dẫn đầu với 16.555 điểm. Ở k = 3 và r = 20, LightGBM cũng đứng đầu kỳ cuối (23.112 so với 23.268 của Poisson22), đảo chiều so với cả kỳ.
- **Từng đợt.** Ở k = 20 theo hụt và r = 3, Mean7 đứng đầu 5/12 đợt, Poisson22 và LightGBM mỗi phương pháp 3 đợt, NB2-22 1 đợt. Khi r = 20, LightGBM đứng đầu 11/12 đợt. Theo chặn ở cả hai r, Mean7 đứng đầu 12/12 đợt với k = 20, NB2-22 đứng đầu 12/12 với k = 3. Các so sánh này chỉ mô tả bốn mô hình.
- **Tồn chuyển tiếp.** Luôn riêng giao ít hơn luôn chung 154.263 chiếc lúc chưa đủ lịch sử. Sang phần đủ lịch sử nó mang theo lượng tồn khác và có G = −21.702, trong 224 ngày cuối G = −11.898. Hụt ròng âm ở một cửa sổ không có nghĩa phương án này bán nhiều hơn trên toàn kỳ. Cả kỳ vẫn hụt 132.561 chiếc. Không cộng các bảng tổng lồng nhau.
- **So với 12 cột.** Với k = 20 theo hụt, các ngưỡng Mean7 sang Poisson rồi LightGBM trước đây khoảng 3,777 và 5,033. Phiên bản mới mở rộng khoảng đứng đầu của Poisson về cả hai phía. Với k = 3, LightGBM 12 từng đứng đầu sau 26/19, nay Poisson22 đứng đầu sau 97/83. Ở k = 20 và r = 20 theo hụt, Poisson22 giảm 1.662 điểm so với bản 12 cột, NB2-22 giảm 940, LightGBM 22 tăng 849. Đây là so sánh mô tả, không thuộc 64 kiểm định.

## Cách đọc kết quả và phạm vi áp dụng

**k** là hệ số đầu vào của luật Go `stock_mode_cost_v2`. Mỗi sáng, Go dùng dự báo 24 giờ, độ phân tán, tỷ trọng kênh, tồn và chế độ trước để so sánh tổn thất kỳ vọng giữa tồn chung và riêng. Thay k có thể làm khác hạn mức, lượng giao và dự báo các ngày sau. Lượt k = 3 chạy lại toàn bộ chuỗi bằng [mã mô phỏng 22 cột](../model22_significance/paired_stock.py), chỉ thay hệ số trong [Go test overlay](../cost_sensitivity/replay_k3.py) và kiểm tra dịch vụ với cùng cấu hình. Lượt k = 20 dùng [sổ ngày đã xác minh](../model22_significance/daily_stock.csv). Không dùng điểm mô phỏng của các model 12 cột để suy ra số đếm mới.

**r** là tỷ lệ giả định giữa chi phí hủy một chiếc bán vượt và chi phí một đơn vị mất bán. Với k cố định, r chỉ dùng chấm sau khi mô phỏng. Gọi O là số chiếc bán vượt phải hủy, G là số giao của luôn chung trừ số giao của nhánh, B là số lượt mua bị chặn do kênh khách chọn hết hạn mức trong khi kho còn hàng.

- Mục tiêu theo hụt ròng là r × O + G. Giữ dấu của G, kể cả khi âm trong một cửa sổ.
- Mục tiêu theo chặn là r × O + B. Nhiều lượt có thể bị chặn vì cùng một chiếc còn tồn ở kênh kia. Chiếc đó vẫn có thể được bán sau. Không cộng B và G.
- Điểm thấp hơn tốt hơn. Điểm trên 1.000 bằng 1.000 lần tổng chia số yêu cầu. Hai cách chấm có đơn vị mất bán khác nhau. Cùng số r không bảo đảm cùng giá trị kinh tế giữa hai cách.

### Điều kiện giữ nguyên

Dùng [H&M](../README.md) từ 20/09/2018 đến 22/09/2020, hai kênh, một yêu cầu một chiếc, giờ đặt giả lập trong 12 giờ với seed 19830921 cộng chỉ số mã. Khởi tạo 4 chiếc khi mã xuất hiện. Sổ tham chiếu xác định lượng nhập mỗi 2 ngày để đạt mục tiêu 3 ngày theo trung bình nhu cầu tối đa 28 ngày trước, tối thiểu 2 chiếc. Dùng cùng lượng nhập, trễ 300 giây, p95 bổ sung bằng 0, hệ số giờ cao điểm 2, ngưỡng chống đảo qua lại ±0,001, không tự điều chuyển trong ngày. Dùng Go tại `180ca63c`, giả định áp dụng thành công khuyến nghị mỗi sáng. Sản phẩm mặc định đưa khuyến nghị và có bộ chọn nguồn dự báo, nghiên cứu cố định từng nguồn.

Giữ [12 đợt và các hệ số đã học](../model22_significance/models.json). Mean7 dùng (tổng giao 7 ngày trước + 0,5) / 7. Hai hồi quy dùng 22 biến và liên kết log. LightGBM dùng đúng 22 cột và α NB2 hiệu chỉnh từng đợt. Mỗi nhánh có lịch sử giao riêng đến t−1. Sau 62 ngày khởi động có 12 đợt 56 ngày. Các mã chưa đủ 7 ngày lịch sử vẫn dùng chung ở bốn mô hình. Cả hai đối chứng hoạt động từ đầu. Giữ tồn, lịch sử và chế độ qua từng đợt.

### Kiểm định và giới hạn

[Kế hoạch chốt trước khi tính p](PLAN.md) dùng [bootstrap khối tròn ghép cặp](https://statistics.stanford.edu/technical-reports/circular-block-resampling-procedure-stationary-data) theo ngày toàn kỳ. Giữ mọi mô hình và cả hai k cùng ngày. Rút 49.999 mẫu gồm các khối có hoàn lại, cho phép quấn vòng, cắt đủ 734 ngày. H0 là kỳ vọng chênh lệch điểm ngày bằng 0. Với T là tổng chênh lệch, p hai phía = (1 + số mẫu có |T* − T| ≥ |T|) / 50.000. KTC 95% theo phân vị riêng từng cặp, không đồng thời. Khi báo điểm trên 1.000, tính lại mẫu số trong mỗi lượt.

Hiệu chỉnh [Holm](https://www.ime.usp.br/~abe/lista/pdf4R8xPVzCnX.pdf#page=2) chung 5% cho 48 cặp trong từng k, r và cách đo, cộng 16 so sánh cùng phương pháp khi đổi k. Khối chính 14 ngày. Lặp lại cùng họ 64 kiểm định riêng cho 7 và 28 ngày. Giữ kết luận chính theo khối 14 ngày. Không kiểm định giao điểm, lựa chọn tối ưu trên toàn đường, đối chứng hoặc các kỳ phụ. Hòa là kết quả số học trên chuỗi quan sát. KTC riêng có thể không chứa 0 dù p Holm trên 0,05.

Phân tích hồi cứu này sử dụng model và kỳ đã xem, một seed, một lịch cung ứng, một độ trễ. Bootstrap lấy lại khối kết quả sau khi chạy, không mô phỏng kho dưới chuỗi nhu cầu khác. Khởi động, thay đổi mùa, mã mới, tồn chuyển tiếp và phụ thuộc dài hơn khối có thể ảnh hưởng suy luận. Không bác bỏ H0 chưa chứng minh tương đương. Đây chỉ là so sánh k = 3 và 20. Chưa tối ưu k hay ước lượng chi phí thực tế của H&M.

## Kiểm chứng và tái lập

- [replay3.py](replay3.py) kiểm tra SHA-256 các tệp cũ, phiên bản Go, dữ liệu và các mô hình. Đạt 369 ca chuẩn và 2.048 ca so với dịch vụ ở k = 3. Sổ [k = 3](daily_k3.csv) ghi riêng hai phần đủ/chưa đủ lịch sử mỗi ngày. [Cấu hình và mã băm](replay_checks.json) có cả hai sổ. Hai đối chứng khớp từng ngày và cả hai phần với k = 20. Mean7 khớp mọi bộ đếm lưu trước trên chín cửa sổ của từng k.
- [analyze.py](analyze.py) tạo [số đếm 17 cửa sổ](periods.json), [4.896 dòng điểm và hạng](scores.csv), [khoảng tối ưu và phương án bị trội](intervals.json), [1.020 cặp đường theo cửa sổ](crossings.csv), [k = 3 trừ k = 20](k3_minus_k20.csv) và [22 cột trừ 12 cột](new_minus_12.csv). Mỗi đường có dạng ar + b. Lấy giao của các bất đẳng thức không cao hơn từng đối thủ với r ≥ 0 để tìm khoảng tốt nhất. Hai đầu hữu hạn đều được tính, kể cả chỉ hòa tại một điểm. Trong CSV, `none` là không giao trên miền, `all` là trùng toàn miền, `null` trong JSON khoảng là không có cận trên. Hai nhóm bốn và sáu dùng chung các giao điểm của từng cặp, khác nhau ở cờ đạt tối thiểu.
- [bootstrap.py](bootstrap.py) ghi [CSV](tests.csv) và [JSON](tests.json). [audit.py](audit.py) cộng độc lập từ các sổ, kiểm tra điểm, thứ hạng, các hiệu số, 3.248 phép đối chiếu tại mốc và các khoảng, dựng ma trận tần số của ngày lấy lại để tính điểm và kiểm tra Holm. Toàn bộ 192 dòng suy luận trùng p, Holm và hai đầu mút KTC. Xem [checks.json](checks.json).
- [TABLES.md](TABLES.md) trình bày các ngưỡng chính xác, lưới r, phân kỳ và 64 kiểm định. Chạy từ gốc worktree với [môi trường của nghiên cứu 22 cột](../model22_significance/README.md), Go và matplotlib 3.8.2. Chỉ bước đầu cần model và cache H&M lớn. Khi dùng lại cả hai sổ đã lưu, bỏ tên đầu trong vòng lặp. Tệp Go thử nghiệm và lô tiến độ nằm ngoài Git trong `apps/ai/results/hm_all/model22_cost_sensitivity/`. Dùng thư mục cache thí nghiệm trống để tính lại toàn bộ k = 3 từ đầu.

```powershell
$ai = 'D:/DATNCNTT/DATT-ai-driven-cross-platform/apps/ai'
$py = "$ai/.venv-ai12/Scripts/python.exe"
$env:HM_CACHE = "$ai/results/hm_all"
$env:OPENBLAS_NUM_THREADS = '1'
$env:MKL_NUM_THREADS = '1'
$env:OMP_NUM_THREADS = '4'
$env:NUMBA_NUM_THREADS = '4'
$dir = 'docs/ai/forecast/hm_full/model22_cost_sensitivity'
foreach ($script in 'replay3.py','analyze.py','bootstrap.py','tables.py','chart.py','audit.py') {
    & $py -B -u "$dir/$script"
    if ($LASTEXITCODE) { throw "$script failed" }
}
```
