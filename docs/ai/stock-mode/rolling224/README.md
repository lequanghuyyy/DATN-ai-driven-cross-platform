# Dự báo nào giúp phân bổ tồn kho tốt hơn trên H&M?

**OctoFlow · 12/02–22/09/2020 · Bốn đợt cuốn chiếu 56 ngày**

Khi chỉ thay dự báo kỳ vọng nhu cầu, **LightGBM đạt 0,29665 điểm trên 1.000 yêu cầu**, thấp hơn Mean7 làm trơn 0,01976 điểm (6,25%), thấp hơn hồi quy Poisson 4,42% và thấp hơn hồi quy NB2 6,63%. Cả ba chênh lệch gộp đều có p Holm = 0,0006. Mức giảm tuyệt đối nhỏ. LightGBM đứng đầu ba trong bốn đợt. Đợt đầu Mean7 có điểm thấp nhất và chưa phân biệt được bốn mô hình bằng kiểm định ghép cặp.

[Thiết kế đã khóa](PROTOCOL.md) · [Tái lập](replay.md) · [Điểm và khoảng tin cậy](scores.csv) · [Toàn bộ 30 so sánh](paired.csv) · [Sổ theo ô](cells.csv) · [Độ bền](sensitivity.csv)

## So sánh trên cùng điều kiện

Mỗi sáng, bốn nhánh cùng chọn dùng chung hay chia riêng tồn kho, dùng đúng hạn mức sẽ cấp để tính chi phí. Tất cả biết trễ nền, không biết trước sự cố, không tự chuyển trong ngày. Mỗi nhánh dùng lịch sử giao thành công của chính mình. Cùng đơn, lịch nhập từ S0 luôn chung, tồn khởi tạo và 24 điều kiện × 4 seed. Hồi quy Poisson, hồi quy NB2 và LightGBM đều dùng 22 đặc trưng. **Phân phối quyết định của cả bốn là NB2** với cùng độ phân tán xác định từ giai đoạn xác thực của từng đợt. Hệ số quyết định k = 5, hệ số chấm r = 3.

Điểm = 1.000 × (3 × số nhận vượt + số giao của S0 − số giao của nhánh) / số yêu cầu. **Càng thấp càng tốt.** Cộng số đếm trước khi chia để mỗi yêu cầu có trọng số bằng nhau. Mỗi ô có cùng số yêu cầu trong một đợt. Các số đếm trong bảng vận hành đã cộng 96 lượt phát lại.

| Đợt năm 2020 | Fold | SKU | Cụm | Yêu cầu gốc | Mean7 | Poisson | NB2 | LightGBM |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| 12/02–07/04 | 3 | 7.935 | 4.501 | 707.660 | **0,26915** | 0,27211 | 0,27260 | 0,26974 |
| 08/04–02/06 | 2 | 7.767 | 4.356 | 849.623 | 0,26324 | 0,26839 | 0,27776 | **0,24825** |
| 03/06–28/07 | 1 | 2.609 | 1.396 | 734.296 | 0,42816 | 0,39928 | 0,41430 | **0,38084** |
| 29/07–22/09 | 0 | 8.505 | 4.637 | 831.737 | 0,31230 | 0,30726 | 0,31163 | **0,29468** |
| **Gộp 224 ngày** | | **15.491** | **8.176** | **3.123.316** | **0,31642** | **0,31036** | **0,31771** | **0,29665** |

Dòng gộp đếm SKU và cụm duy nhất. Mỗi đợt chọn lại mẫu theo cùng tiêu chí và khởi tạo lại trạng thái. Giữ cả 418, 656, 2 và 274 SKU không có đơn kiểm tra theo thứ tự thời gian. Đợt tháng 6–7 có ít cụm hơn và mức chênh lớn nhất với Mean7. Thay đổi thành phần mẫu và thời điểm cùng xảy ra.

![Hiệu số điểm của LightGBM so với ba đối chứng theo đợt và khi gộp, kèm khoảng tin cậy 95%](deltas.svg)

## Điểm gộp và đánh đổi vận hành

| Mô hình | Điểm | Khoảng 95% | Giao | Nhận vượt | Giao hụt so với S0 | Tử số thiệt hại |
|---|---:|---:|---:|---:|---:|---:|
| Mean7 làm trơn | 0,31642 | 0,30038 đến 0,33343 | 248.610.799 | 28.971 | 7.961 | 94.874 |
| Poisson | 0,31036 | 0,29469 đến 0,32666 | 248.611.449 | 28.582 | 7.311 | 93.057 |
| NB2 | 0,31771 | 0,30137 đến 0,33472 | 248.611.173 | 29.225 | 7.587 | 95.262 |
| LightGBM | **0,29665** | 0,28162 đến 0,31228 | 248.611.235 | 27.141 | 7.525 | 88.948 |

S0 giao 248.618.760 trên 299.838.336 lượt yêu cầu phát lại. So với Mean7, LightGBM nhận vượt ít hơn 1.830 chiếc và giao thêm 436 chiếc, giảm 3 × 1.830 + 436 = 5.926 đơn vị thiệt hại quy đổi. So với Poisson, LightGBM **giao ít hơn 214 chiếc** nhưng nhận vượt ít hơn 1.441 chiếc. Với r = 3, phần giảm nhận vượt đủ bù phần hụt giao. Không cộng số chặn vào điểm vì chiếc bị chặn có thể được giao sau đó.

## Sáu so sánh chính

Δ bằng điểm mô hình bên trái trừ bên phải. Tỷ lệ tương đối chia Δ cho điểm bên phải. Tính từ số đếm chưa làm tròn. Khoảng tin cậy là khoảng riêng từng đại lượng. Quyết định kiểm định dựa vào p hai phía đã hiệu chỉnh Holm cho sáu cặp gộp.

| Cặp | Δ trên 1.000 | Khoảng 95% của Δ | Δ tương đối | Khoảng 95% tương đối | p Holm |
|---|---:|---:|---:|---:|---:|
| LightGBM − Mean7 | −0,01976 | −0,02434 đến −0,01566 | −6,25% | −7,57% đến −5,02% | 0,0006 |
| LightGBM − Poisson | −0,01370 | −0,01619 đến −0,01132 | −4,42% | −5,15% đến −3,68% | 0,0006 |
| LightGBM − NB2 | −0,02106 | −0,02441 đến −0,01785 | −6,63% | −7,54% đến −5,71% | 0,0006 |
| Poisson − Mean7 | −0,00606 | −0,01021 đến −0,00223 | −1,92% | −3,17% đến −0,72% | 0,0058 |
| NB2 − Mean7 | +0,00129 | −0,00235 đến +0,00480 | +0,41% | −0,74% đến +1,52% | 0,4742 |
| NB2 − Poisson | +0,00735 | +0,00551 đến +0,00936 | +2,37% | +1,79% đến +2,98% | 0,0006 |

Năm cặp đạt ngưỡng 5%. Chưa thấy khác biệt rõ giữa NB2 và Mean7. Các khoảng điểm riêng của hai mô hình có thể chồng lấn dù khoảng của hiệu số ghép cặp không chứa 0. Kiểm định dùng chênh lệch trên chính những cụm được phát lại cùng nhau.

## LightGBM so với Mean7 theo đợt

| Đợt | Δ trên 1.000 | Khoảng 95% của Δ | Δ tương đối | Khoảng 95% tương đối | p Holm |
|---|---:|---:|---:|---:|---:|
| 12/02–07/04 | +0,00059 | −0,00403 đến +0,00518 | +0,22% | −1,48% đến +1,94% | 1,0000 |
| 08/04–02/06 | −0,01499 | −0,02377 đến −0,00757 | −5,70% | −8,75% đến −2,97% | 0,0072 |
| 03/06–28/07 | −0,04732 | −0,06064 đến −0,03499 | −11,05% | −13,57% đến −8,47% | 0,0024 |
| 29/07–22/09 | −0,01762 | −0,02456 đến −0,01115 | −5,64% | −7,68% đến −3,62% | 0,0024 |

Họ phụ hiệu chỉnh Holm chung cho 24 so sánh theo đợt, trong đó 13 cặp đạt 5%. Kỳ cuối tái lập đúng [G1 và M1](../evaluation/results.md) kể cả số đếm. p gốc vẫn là 0,0001, p Holm khác do số phép so sánh trong họ. [Bảng đầy đủ](paired.csv) lưu cả những cặp chưa đạt ngưỡng và các khoảng tương đối cho từng kỳ.

## Độ bền và sự phụ thuộc

- **Cụm lặp.** Có 14.890 lượt cụm nhưng chỉ 8.176 cụm khác nhau. Số cụm xuất hiện đúng 1, 2, 3, 4 đợt lần lượt là 4.089, 2.190, 1.167 và 730. Có 7.205 SKU lặp qua các đợt. [Ma trận giao nhau](checks.json) cho thấy riêng hai đợt đầu trùng 2.988 cụm.
- **Lượt lặp.** Mỗi SKU dùng chung yêu cầu giữa 96 ô và dùng chung chuỗi ngẫu nhiên giữa các điều kiện của mỗi seed. Kiểm tra mô tả bổ sung sau khi tính điểm cho thấy tương quan Pearson giữa các cặp seed của tổng thiệt hại từng cụm từ 0,731 đến 0,805 trên bốn mô hình. Tổng này cộng 24 điều kiện và mọi kỳ của cụm, kể cả cụm không bán. Độ lớn của cụm cũng góp phần vào tương quan.
- **Suy luận.** Lấy lại mẫu 9.999 lần theo cụm sản phẩm. Ở kết quả gộp, mỗi lần rút một cụm mang theo mọi đợt, SKU, nhánh và lượt phát lại của nó. Ở kết quả từng đợt chỉ lấy cụm của đợt đó. Mọi cặp dùng chung lượt rút. Độ phân giải p gốc thấp nhất là 0,0001.
- **Thay trọng số và bỏ một đợt.** Trung bình đều bốn đợt cho LightGBM 0,29838 và Mean7 0,31821. LightGBM vẫn có điểm thấp nhất khi bỏ lần lượt từng đợt và khi xét riêng từng seed.
- **Theo trễ.** Ở 30 giây không có sự cố, Poisson thấp nhất (0,03717), sát LightGBM (0,03722). Ở một giờ, LightGBM đạt 0,76262 so với Mean7 0,82360. Điều kiện một giờ đóng góp khoảng 77% chênh lệch gộp của hai mô hình trên lưới này. [Các lát cắt](sensitivity.csv) chỉ dùng để mô tả.

## Phạm vi kết luận

Kết quả mô tả tác động của việc thay dự báo trong một quy tắc cụ thể. Độ phân tán chung lấy từ hiệu chuẩn LightGBM của từng kỳ, nên thứ hạng có thể thay đổi với cách hiệu chuẩn khác. Số bán H&M thay cho nhu cầu. Không quan sát khách bỏ đi khi hết hàng. Giờ mua, tồn, nhập hàng, sự cố và trễ là giả lập. Khoảng tin cậy có điều kiện theo mô hình, ngày và kịch bản đã chọn, không bao phủ cú sốc chung giữa các cụm, cửa hàng khác hay việc huấn luyện lại. Đây là bằng chứng hồi cứu, không suy ra lợi nhuận hoặc tỷ lệ hủy thực tế.

[Sổ 224 ngày tìm k](../../forecast/hm_full/model22_k_search/METHOD.md) dùng 8.976.149 yêu cầu đủ điều kiện, giữ trạng thái từ mô phỏng 734 ngày, nhập hai ngày một lần, trễ 300 giây và chia theo tỷ trọng. Phân phối quyết định trong sổ đó phụ thuộc mô hình. Thí nghiệm này dùng 3.123.316 yêu cầu, đặt lại mỗi đợt, nhập theo chu kỳ 14 ngày và dùng chung quy tắc chia theo dự báo. Hai sổ dùng chung nguồn H&M và trả lời hai câu hỏi khác nhau. Không ghép số đếm hay coi là hai mẫu kiểm chứng độc lập.

## Trả lời ngắn trước hội đồng

> Chúng em giữ cố định cách chia tồn, độ trễ đầu vào và chi phí, chỉ thay mô hình dự báo nhu cầu. Trên 224 ngày H&M, LightGBM giảm khoảng 0,020 điểm thiệt hại trên 1.000 yêu cầu so với Mean7, tương đương 6,25%. Kết quả gộp có ý nghĩa sau hiệu chỉnh Holm, nhưng đợt đầu Mean7 nhỉnh hơn. Lợi ích tập trung ở tình huống đồng bộ chậm. Đây là mức giảm điểm trong mô phỏng, chưa phải mức tăng doanh thu.
