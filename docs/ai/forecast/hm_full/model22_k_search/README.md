# Chọn hệ số chuyển đổi tồn kho trên H&M khi r = 3

**Tám đợt đầu chọn k = 30 cho Mean7 làm trơn và Poisson22, 15 cho NB2-22, 5 cho LightGBM22. Nếu phải dùng một k chung, chọn 10.** Trong 224 ngày kiểm tra, cả bốn lựa chọn riêng đều giảm điểm so với k = 20. Ba lựa chọn giảm điểm so với k = 3, riêng NB2-22 tăng 125. **Không tương phản nào trong tám tương phản chính đạt ý nghĩa thống kê ở mức 5%.** Kết quả chỉ xác định mức thấp nhất trên lưới ở giai đoạn chọn.

[Quy tắc chốt trước](PLAN.md) · [Khóa lựa chọn](locked.json) · [Cách chạy](METHOD.md) · [Kiểm chứng](checks.json)

## 1. So sánh trên 224 ngày kiểm tra

Mỗi cấu hình đi qua cùng 31.788.324 yêu cầu trong 734 ngày. Sau khởi động và tám đợt chọn, bốn đợt từ 12/02 đến 22/09/2020 có **8.976.149 yêu cầu trên 20.859.823 lượt mã–ngày đủ điều kiện**. Giữ nguyên tồn và lịch sử giao riêng của từng nhánh từ đầu. Không đặt lại kho hoặc đổi k ngày 12/02.

Điểm = **3 × số chiếc nhận bán vượt tồn + (số giao của luôn chung − số giao của nhánh)**. Điểm càng thấp càng tốt. Δ lấy điểm k riêng trừ điểm mốc trong cùng mô hình. Tỷ lệ chi phí giả định r = 3 giữ nguyên khi chấm mọi k.

| Phương pháp | k riêng | Điểm riêng | Trên 1.000 yêu cầu | Điểm k = 3 | Δ với 3 | Điểm k = 20 | Δ với 20 |
|:--|--:|--:|--:|--:|--:|--:|--:|
| Mean7 làm trơn | 30 | **3.139** | 0,3497 | 3.640 | −501 | 3.275 | −136 |
| Poisson22 | 30 | 3.226 | 0,3594 | 3.616 | −390 | 3.270 | −44 |
| NB2-22 | 15 | 3.880 | 0,4323 | 3.755 | +125 | 4.001 | −121 |
| LightGBM22 + NB2 | 5 | 3.410 | 0,3799 | 3.630 | −220 | 3.482 | −72 |

### Điều gì thay đổi khi chọn k riêng?

| Phương pháp | Bán vượt | Hụt ròng | Chặn khi còn hàng | Giao thành công | Lần đổi chế độ |
|:--|--:|--:|--:|--:|--:|
| Mean7, k = 30 | 894 | 457 | 50.901 | 7.742.542 | 33.076 |
| Poisson22, k = 30 | 848 | 682 | 65.105 | 7.742.317 | 37.647 |
| NB2-22, k = 15 | 900 | 1.180 | 42.369 | 7.741.819 | 28.570 |
| LightGBM22, k = 5 | 1.080 | 170 | 23.800 | 7.742.829 | 11.966 |

- **Mean7** có điểm quan sát thấp nhất trong bốn lựa chọn riêng. So với k = 3, tránh 301 chiếc bán vượt nhưng giao ít hơn 402 chiếc và chặn thêm 38.251 lượt. Lợi ích theo tỷ lệ giả định là 3 × 301 − 402 = 501 điểm. So với k = 20, tránh 72 chiếc bán vượt, giao ít hơn 80 chiếc và chặn thêm 10.783 lượt.
- **Poisson22** bán vượt ít nhất trong bốn lựa chọn riêng. So với k = 20, tránh 90 chiếc bán vượt nhưng giao ít hơn 226 chiếc và chặn thêm 12.205 lượt. Mức giảm 44 điểm chỉ bằng khoảng 0,0049 điểm trên 1.000 yêu cầu.
- **NB2-22** tránh 329 chiếc bán vượt so với k = 3 nhưng giao ít hơn 1.112 chiếc. Số giao giảm vượt giá trị quy đổi 987 điểm. So với k = 20, nhánh này nhận vượt thêm 76 chiếc nhưng giao thêm 349 chiếc.
- **LightGBM22** giao được nhiều nhất và chặn ít nhất trong bốn lựa chọn riêng. So với k = 20, giao thêm 1.005 chiếc và chặn ít hơn 37.737 lượt nhưng bán vượt thêm 311 chiếc. So với k = 3, bán vượt ít hơn 66 chiếc và giao thêm 22 chiếc dù chặn thêm 8.029 lượt.

Luôn chung giao 7.742.999 chiếc trong cùng cửa sổ. Một chiếc còn ở kênh kia có thể liên quan đến nhiều lượt mua bị chặn, rồi vẫn được bán sau đó. Vì vậy cần báo cáo số lượt chặn riêng, không cộng nó vào hụt ròng. Bảng đầy đủ của cả bốn cấu hình mỗi mô hình nằm trong [comparison.csv](comparison.csv).

## 2. Kiểm định ghép cặp theo ngày

Dùng bootstrap khối tròn 14 ngày, 49.999 lần, cùng lịch ngày lấy lại cho cả tám chênh lệch. Kiểm định hai phía với phân phối căn giữa theo H0 và hiệu chỉnh cộng 1. KTC 95% theo phân vị cho từng chênh lệch tổng điểm 224 ngày, không đồng thời. Holm kiểm soát mức 5% cho tám phép so sánh. Không có cấu hình đã chọn nào trùng mốc.

| Phương pháp | k riêng − mốc | Δ điểm | KTC 95% | p thô | p Holm |
|:--|:--|--:|:--|--:|--:|
| Mean7 | 30 so với 3 | −501 | [−1.225, 278] | 0,19170 | 1 |
| Mean7 | 30 so với 20 | −136 | [−383, 122] | 0,29220 | 1 |
| Poisson22 | 30 so với 3 | −390 | [−1.266, 461] | 0,36624 | 1 |
| Poisson22 | 30 so với 20 | −44 | [−417, 329] | 0,82022 | 1 |
| NB2-22 | 15 so với 3 | +125 | [−1.180, 1.454] | 0,85138 | 1 |
| NB2-22 | 15 so với 20 | −121 | [−570, 341] | 0,60110 | 1 |
| LightGBM22 | 5 so với 3 | −220 | [−497, 78] | 0,13286 | 1 |
| LightGBM22 | 5 so với 20 | −72 | [−1.626, 1.467,05] | 0,92602 | 1 |

Cả tám KTC chứa 0. p thô nhỏ nhất ở khối 14 là 0,13286, nhân 8 đã vượt 1 nên mọi p Holm đều bằng 1. Với khối 7 và 28 ngày, p Holm nhỏ nhất lần lượt là 1 và 0,82432. **Không đủ bằng chứng để khẳng định cải thiện hoặc kết luận các cấu hình tương đương.** Các phép kiểm định này so k trong từng mô hình. Thứ hạng giữa mô hình chỉ mô tả. Xem [24 kết quả CSV](tests.csv) và [JSON](tests.json).

### Mức dao động giữa các đợt

Mỗi ô ghi Δ với k = 3 / Δ với k = 20. Số âm có lợi cho k riêng.

| Đợt năm 2020 | Mean7 | Poisson22 | NB2-22 | LightGBM22 |
|:--|--:|--:|--:|--:|
| 12/02–07/04 | −256 / −109 | −247 / −29 | −320 / +60 | −135 / +608 |
| 08/04–02/06 | +66 / −11 | −79 / −43 | +242 / −23 | +30 / −165 |
| 03/06–28/07 | −151 / +15 | +106 / +143 | +242 / −94 | −20 / −417 |
| 29/07–22/09 | −160 / −31 | −170 / −115 | −39 / −64 | −95 / −98 |

Ví dụ, LightGBM22 so với 20 tăng 608 điểm ở đợt đầu rồi giảm tổng cộng 680 điểm ở ba đợt sau. Hụt giao từng đợt có thể âm vì lượng hàng đầu đợt khác nhau. Trong đợt 12/02–07/04, NB2-22 với k = 15 giao nhiều hơn luôn chung 201 chiếc nhờ tồn chuyển tiếp. Không cắt chênh lệch này về 0.

## 3. Cách chọn và kết quả nếu cần một hệ số chung

Giai đoạn chọn gồm 448 ngày từ 21/11/2018 đến 11/02/2020 với 18.802.846 yêu cầu đủ điều kiện. Mỗi cột chọn điểm nhỏ nhất trên chín mức. Cột cuối cộng bốn mô hình với trọng số bằng nhau. Không có hòa ở cực tiểu. Xem [validation.csv](validation.csv).

| k | Mean7 | Poisson22 | NB2-22 | LightGBM22 | Tổng bốn |
|--:|--:|--:|--:|--:|--:|
| 1 | 11.089 | 10.851 | 11.365 | 11.094 | 44.399 |
| 2 | 10.904 | 10.650 | 11.116 | 10.813 | 43.483 |
| 3 | 10.779 | 10.499 | 10.977 | 10.597 | 42.852 |
| 5 | 10.607 | 10.331 | 10.739 | **10.483** | 42.160 |
| 10 | 10.288 | 10.274 | 10.742 | 10.684 | **41.988** |
| 15 | 10.097 | 10.190 | **10.691** | 11.113 | 42.091 |
| 20 | 10.116 | 10.178 | 10.931 | 11.488 | 42.713 |
| 30 | **9.821** | **9.997** | 11.559 | 12.347 | 43.724 |
| 50 | 9.931 | 10.231 | 13.216 | 13.639 | 47.017 |

### Áp dụng k chung = 10 trên 224 ngày kiểm tra

| Phương pháp | Điểm | Δ với 3 | Δ với 20 | Bán vượt | Hụt ròng | Chặn | Giao |
|:--|--:|--:|--:|--:|--:|--:|--:|
| Mean7 | 3.437 | −203 | +162 | 1.086 | 179 | 26.353 | 7.742.820 |
| Poisson22 | 3.594 | −22 | +324 | 1.063 | 405 | 37.726 | 7.742.594 |
| NB2-22 | 3.687 | −68 | −314 | 1.007 | 666 | 29.682 | 7.742.333 |
| LightGBM22 | 3.376 | −254 | −106 | 940 | 556 | 39.602 | 7.742.443 |

Tổng điểm bốn mô hình là **14.094** với k chung, giảm 547 so với k = 3 (14.641) nhưng tăng 66 so với k = 20 (14.028). Chọn k riêng đạt tổng 13.655, thấp hơn k chung 439 điểm. Riêng NB2-22 và LightGBM22 có điểm với k chung thấp hơn k riêng lần lượt 193 và 34. Đây là tổng dùng so sánh cùng bốn chính sách giả định trên một tập đơn. Không cộng các nhánh để suy ra số yêu cầu thực. Phân tích k chung chỉ mô tả.

## 4. Toàn kỳ 734 ngày, chỉ mô tả

| Phương pháp | k riêng | Bán vượt | Hụt ròng | Chặn | Giao | Điểm riêng | Điểm k = 10 | Điểm k = 3 | Điểm k = 20 |
|:--|--:|--:|--:|--:|--:|--:|--:|--:|--:|
| Mean7 | 30 | 4.424 | 1.776 | 168.485 | 27.124.742 | 15.048 | 15.813 | 16.507 | 15.479 |
| Poisson22 | 30 | 4.224 | 2.639 | 224.077 | 27.123.879 | 15.311 | 15.956 | 16.203 | 15.536 |
| NB2-22 | 15 | 4.412 | 3.423 | 153.831 | 27.123.095 | 16.659 | 16.517 | 16.820 | 17.020 |
| LightGBM22 | 5 | 5.005 | 966 | 81.381 | 27.125.552 | 15.981 | 16.148 | 16.315 | 17.058 |

Toàn kỳ = 4.009.329 yêu cầu thiếu điều kiện + 18.802.846 dùng chọn + 8.976.149 dùng kiểm tra. Nhóm thiếu điều kiện gồm 62 ngày đầu và các mã chưa đủ 7 ngày lịch sử về sau. Tất cả cùng giao 3.229.014 chiếc, bán vượt 696 và có 2.088 điểm trong nhóm này. Toàn kỳ chứa dữ liệu đã dùng chọn k nên không dùng để khẳng định lợi ích ngoài mẫu. Chẳng hạn NB2-22 giảm 161 điểm so với k = 3 trên toàn kỳ nhưng tăng 125 điểm trong kỳ kiểm tra.

## 5. Kiểm chứng và giới hạn

- Đã phát lại đủ 36 quỹ đạo với trễ 300 giây, hai kênh, cùng lịch nhập, không tự chuyển, dùng Go tại 180ca63c. Dùng lại các mô hình theo đúng 12 đợt. Cả 18 lô gốc của từng mốc 3 và 20 khớp đủ 14 chỉ số ngày theo nhóm lịch sử và mô hình. Hai sổ nguồn khớp cả đối chứng luôn chung và luôn riêng. Kiểm tra độc lập từ CSV khớp 612 dòng tổng hợp và toàn bộ khoảng, p thô, p Holm ở cả ba độ dài khối.
- [Sổ đủ điều kiện](daily_eligible.csv) có 672 ngày × 36 nhánh. [Sổ thiếu điều kiện](daily_cold.csv) lưu một lần mỗi ngày vì giống nhau giữa các nhánh. [CSV](periods.csv) và [JSON](periods.json) ghi cả chín k trong 17 cửa sổ có giao nhau. Không cộng chồng các cửa sổ. [Phương pháp](METHOD.md) giải thích quy tắc Go, giả định, nguồn và lệnh tái lập.
- Đây là mô phỏng hồi cứu trên giao dịch H&M. Các đợt đã được xem trong nghiên cứu trước. Tồn, giờ mua, tỷ lệ chi phí và quy trình áp dụng khuyến nghị đều là giả định. Chỉ có một seed và lịch cấp hàng. Không thể suy ra số bán vượt hay chi phí thực tế của H&M.
- Bootstrap giữ ghép cặp và phụ thuộc ngắn hạn trong khối. Nó không tái hiện mọi ảnh hưởng dài hạn của tồn chuyển tiếp, mùa vụ, thay mô hình giữa các đợt hoặc bất định do chọn k. Kết quả có điều kiện trên các quỹ đạo đã chạy. Chưa đủ căn cứ để thay hệ số mặc định chỉ từ chênh lệch điểm này.
