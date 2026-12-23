# Khi nào LightGBM22 có chi phí thấp hơn Mean7?

**Nếu chọn lại k theo tỷ lệ chi phí r trên tám đợt đầu, LightGBM22 có điểm thấp hơn Mean7 trong bốn đợt kiểm tra khi r > 65/9 ≈ 7,2222.** Trong 18 tỷ lệ đã kiểm định, lợi thế này đạt ý nghĩa sau hiệu chỉnh Holm tại **30, 50 và 100**. Cả ba kết quả giữ được khi thay độ dài khối. Ở r = 10, 15 và 20, điểm đã thấp hơn nhưng chưa đủ bằng chứng sau hiệu chỉnh.

**Nếu giữ nguyên k đã chọn tại r = 3**, LightGBM22 có lợi thế quan sát khi 0 ≤ r < 287/186 ≈ 1,5430. Không mốc kiểm định nào trong khoảng này cho thấy lợi thế có ý nghĩa thống kê. Tại r = 3, cả hai cách cho cùng kết quả, Mean7 thấp hơn 271 điểm, p Holm bằng 1.

[Phụ lục đủ bốn mô hình, 18 tỷ lệ, hai cách và hai cửa sổ](TABLES.md) · [Kế hoạch](PLAN.md) · [Kiểm chứng](checks.json)

## 1. Hai câu hỏi và phạm vi dữ liệu

r là chi phí giả định cho một chiếc nhận bán vượt, tính theo chi phí một chiếc hụt giao ròng. Điểm = r × bán vượt + số giao của luôn chung − số giao của mô hình. Giữ nguyên dấu trong từng cửa sổ. Ký hiệu **Δ = điểm LightGBM22 − điểm Mean7**. Δ âm có lợi cho LightGBM22. Số lượt chặn khi kho còn hàng được báo riêng vì một chiếc có thể bị chặn nhiều lần rồi vẫn bán được.

- **A, giữ cấu hình.** Nếu chỉ thay cách định giá kết quả, quỹ đạo kho giữ nguyên. Dùng [khóa r = 3](../model22_k_search/locked.json) với k lần lượt là 30, 30, 15, 5 cho Mean7 làm trơn, hồi quy Poisson22, hồi quy NB2-22 và LightGBM22 hiệu chỉnh NB2.
- **B, chọn cấu hình theo chi phí.** Với mỗi r và từng mô hình, lấy k có điểm thấp nhất trên 8 đợt đầu đủ điều kiện từ 21/11/2018 đến 11/02/2020, 448 ngày và 18.802.846 yêu cầu. Lưới k gồm 1, 2, 3, 5, 10, 15, 20, 30, 50. Khi hòa ưu tiên 3, sau đó lấy k nhỏ hơn. Giữ nguyên quỹ đạo của k đã chọn từ đầu. Các lần đổi k trong bảng xảy ra khi so sánh các giả định r khác nhau, không đổi k giữa chừng trong một lần phát lại.

Dùng [sổ 36 cấu hình đã kiểm tra](../model22_k_search/README.md), 31.788.324 yêu cầu trong 734 ngày từ 20/09/2018 đến 22/09/2020. Mỗi dòng H&M được coi là một yêu cầu một chiếc. Luật Go tại 180ca63c, trễ 300 giây, không tự chuyển, hai kênh, cùng seed 19830921 và lịch nhập. Dự báo và phân bổ dùng lịch sử giao của từng nhánh đến hết ngày trước. Xem [cách dựng và kiểm tra mô phỏng](../model22_k_search/METHOD.md). Không cần huấn luyện hoặc phát lại vì mỗi cặp mô hình và k đã có sổ riêng.

Kết quả chính dùng 224 ngày đủ lịch sử từ 12/02 đến 22/09/2020 với 8.976.149 yêu cầu và 20.859.823 lượt mã–ngày. Toàn kỳ có thêm phần chọn và 4.009.329 yêu cầu thiếu lịch sử, gồm 62 ngày đầu cùng các mã chưa đủ 7 ngày về sau. Phần thiếu lịch sử giống nhau ở mọi nhánh, nên triệt tiêu trong Δ. Hai cửa sổ lồng nhau, không cộng kết quả.

## 2. Khoảng r chính xác

| Cửa sổ | Cách | LightGBM22 thấp hơn | Bằng điểm | Mean7 thấp hơn |
|:--|:--|:--|:--|:--|
| 224 ngày chính | A | 0 ≤ r < 287/186 | 287/186 | r > 287/186 |
| 224 ngày chính | B | r > 65/9 | Không có | 0 ≤ r ≤ 65/9 |
| 734 ngày thăm dò | A | 0 ≤ r < 810/581 | 810/581 ≈ 1,3941 | r > 810/581 |
| 734 ngày thăm dò | B | r > 6.881/827 ≈ 8,3204 | 6.881/827 | 0 ≤ r < 6.881/827 |

Đây là khoảng theo **điểm quan sát**. Kiểm định chỉ áp dụng tại 18 mốc đã định trước. Xem [khoảng đã gộp](intervals.csv), [từng khoảng mở và điểm biên](segments.csv) và [các mốc chuyển k của cả bốn mô hình](TABLES.md).

### Vì sao chiều so sánh đảo ngược?

Với A, LightGBM22 dùng k = 5, bán vượt 1.080 chiếc và hụt giao 170 chiếc. Mean7 dùng k = 30, bán vượt 894 và hụt giao 457. Do đó **Δ = 186r − 287** trong 224 ngày và **581r − 810** trong 734 ngày. Khi chi phí bán vượt cao, 186 chiếc bán vượt thêm trên kỳ kiểm tra lấn át lợi ích 287 chiếc giao thêm.

Với B, ở **r = 65/9** trên tập chọn, LightGBM22 hòa giữa k = 30 và 50. Điểm hai nhánh lần lượt là 2.236r + 5.639 và 1.930r + 7.849. Quy tắc hòa chọn 30. Mean7 đã chọn 50. Ngay tại biên, Δ kiểm tra = 734 − 89r = 821/9 ≈ +91,22. Ngay bên phải, LightGBM22 chuyển sang 50, Δ = 1.214 − 174r với giới hạn phải −128/3 ≈ −42,67. **Đây là bước nhảy do đổi cấu hình, không phải hai mô hình bằng điểm.** Toàn kỳ sau bước nhảy có Δ = 6.881 − 827r nên cần r cao hơn để bù số giao giảm.

Khi cả hai dùng k = 50, dưới đây là đánh đổi trong 224 ngày.

| Phương pháp | Bán vượt | Hụt giao ròng | Giao thành công | Chặn khi còn tồn | Lần đổi chế độ |
|:--|--:|--:|--:|--:|--:|
| Mean7 | 764 | 616 | 7.742.383 | 67.312 | 47.929 |
| LightGBM22 | 590 | 1.830 | 7.741.169 | 101.145 | 75.030 |
| LightGBM22 trừ Mean7 | −174 | +1.214 | −1.214 | +33.833 | +27.101 |

Ở r = 30, tránh 174 chiếc bán vượt có giá trị 5.220 điểm, trừ đi 1.214 chiếc giao ít hơn còn **4.006 điểm lợi ích**, khoảng 0,446 điểm trên 1.000 yêu cầu. Nếu doanh nghiệp còn tính chi phí đổi chế độ hoặc lượt bị chặn, cần đánh giá lại với hàm chi phí đó.

## 3. Điểm và k ở các mốc tiêu biểu, cách B trên 224 ngày

Mỗi ô mô hình ghi **k / điểm**. k được chọn độc lập trên tập chọn. Kiểm định chỉ so LightGBM22 và Mean7.

| r | Mean7 | Poisson22 | NB2-22 | LightGBM22 | Δ |
|--:|--:|--:|--:|--:|--:|
| 1 | 3 / 1.250 | 3 / 1.304 | 2 / 1.283 | 2 / 1.323 | +73 |
| 3 | 30 / 3.139 | 30 / 3.226 | 15 / 3.880 | 5 / 3.410 | +271 |
| 6 | 50 / 5.200 | 50 / 5.381 | 30 / 6.336 | 20 / 5.789 | +589 |
| 10 | 50 / 8.256 | 50 / 8.357 | 50 / 8.447 | 50 / 7.730 | −526 |
| 15 | 50 / 12.076 | 50 / 12.077 | 50 / 11.387 | 50 / 10.680 | −1.396 |
| 20 | 50 / 15.896 | 50 / 15.797 | 50 / 14.327 | 50 / 13.630 | −2.266 |
| 30 | 50 / 23.536 | 50 / 23.237 | 50 / 20.207 | 50 / 19.530 | −4.006 |
| 50 | 50 / 38.816 | 50 / 38.117 | 50 / 31.967 | 50 / 31.330 | −7.486 |
| 100 | 50 / 77.016 | 50 / 75.317 | 50 / 61.367 | 50 / 60.830 | −16.186 |

## 4. Ý nghĩa thống kê

### Kết quả chính, cách B

| r | Δ điểm | KTC 95% riêng, khối 14 | p thô | p Holm 14 | p Holm 7 | p Holm 28 |
|--:|--:|:--|--:|--:|--:|--:|
| 3 | +271 | −321 đến 828 | 0,35280 | 1 | 1 | 1 |
| 10 | −526 | −2.523,05 đến 1.353 | 0,59538 | 1 | 1 | 1 |
| 15 | −1.396 | −3.261,05 đến 341 | 0,12948 | 1 | 1 | 1 |
| 20 | −2.266 | −4.063 đến −600 | 0,01006 | 0,26156 | 0,42328 | 0,10868 |
| **30** | **−4.006** | −5.916 đến −2.302 | 0,00004 | **0,00136** | 0,00464 | 0,00072 |
| **50** | **−7.486** | −10.338 đến −5.079 | 0,00002 | **0,00072** | 0,00072 | 0,00072 |
| **100** | **−16.186** | −22.401,05 đến −10.903,95 | 0,00002 | **0,00072** | 0,00072 | 0,00072 |

Ở r = 20, KTC riêng không chứa 0 và p thô dưới 5%, nhưng p Holm vẫn trên 5% sau khi xét cả họ. Mốc 30 là **mốc nhỏ nhất đã kiểm định** có lợi cho LightGBM22 sau Holm. Không suy ra ngưỡng ý nghĩa liên tục hoặc kết quả cho mọi tỷ lệ cao hơn.

Với **A**, ở 0, 0,25, 0,5, 0,75, 1 và 1,5, các điểm thấp hơn của LightGBM22 đều có p Holm = 1. Ngược lại, tại 10, 15, 20, 30, 50 và 100, **Mean7** thấp hơn có ý nghĩa với cả ba độ dài khối. Kết quả phụ thuộc mạnh vào việc có được chỉnh k theo r hay không.

### Toàn kỳ 734 ngày, thăm dò riêng

Với B, tại r = 10, 15 và 20, LightGBM22 có lợi thế quan sát nhưng chưa đạt mức 5% sau Holm. Các mốc lớn hơn cho kết quả sau.

| r | Δ điểm | KTC 95% riêng, khối 14 | p thô | p Holm 14 | p Holm 7 | p Holm 28 |
|--:|--:|:--|--:|--:|--:|--:|
| 30 | −17.929 | −29.350,05 đến −8.706,90 | 0,00188 | 0,04888 | 0,06344 | 0,02340 |
| 50 | −34.469 | −49.874,10 đến −21.875,95 | 0,00010 | 0,00280 | 0,00232 | 0,00116 |
| 100 | −75.819 | −101.709 đến −53.895,80 | 0,00002 | 0,00072 | 0,00072 | 0,00072 |

Mốc 30 ở toàn kỳ nhạy với độ dài khối, khối 7 ngày không đạt mức 5%. Chỉ 50 và 100 giữ lợi thế có ý nghĩa ở cả ba độ dài. Với A, không mốc nào cho thấy LightGBM22 có lợi thế có ý nghĩa. Mean7 có lợi thế có ý nghĩa ở 5, 6, 10, 15, 20, 30, 50 và 100. Toàn kỳ dùng lại 448 ngày chọn k, vì vậy ưu tiên kết quả 224 ngày khi diễn giải.

## 5. Quy trình và giới hạn

- [analyze.py](analyze.py) kiểm tra SHA-256, đọc sổ và tái tạo 612 dòng tổng theo [thí nghiệm nguồn](../model22_k_search/checks.json). Mỗi k cho một đường thẳng theo r. Xác định các giao điểm cùng đạt cực tiểu trên tập chọn, xét riêng từng điểm và khoảng mở bằng phân số. Trong mỗi khoảng có k cố định, tìm thêm nghiệm Δ = 0 hợp lệ. Hợp các đoạn cùng dấu, giữ đúng biên. Các trường optimal trong [segments.csv](segments.csv) ghi tập k hòa tối ưu với B và k đã khóa với A.
- Dùng [hàm bootstrap của nghiên cứu trước](../model22_significance/inference.py), 49.999 lần theo khối ngày tròn, ghép cặp chung 36 chênh lệch, PCG64 với SeedSequence([19830921, n, L]). Chọn đều điểm đầu, nối khối rồi cắt đủ n ngày. T là tổng Δ. p hai phía = (1 + số lần |T* − T| ≥ |T|) / 50.000. KTC phân vị 95% riêng từng mốc, không đồng thời. Holm 5% gộp A và B × 18 tỷ lệ, kể cả mốc trùng, riêng từng cửa sổ và độ dài khối. Khối chính 14 ngày và hai kiểm tra 7, 28 ngày.
- [check.py](check.py) kiểm tra lại trên tập giao điểm rộng hơn, gồm mọi cặp k trong từng mô hình ở tập chọn và mọi cặp k LightGBM22 với Mean7 ở tập chấm. Kiểm tra cả biên, giữa khoảng và đuôi. Dựng trực tiếp chênh lệch từ số giao và bán vượt, lấy lại đúng chỉ số ngày bằng ma trận tần số, kiểm tra KTC, p và Holm độc lập cho đủ 216 dòng. [Bảng điểm](grid.csv) · [Kiểm định](tests.csv) · [JSON tổng hợp](results.json).
- Các đợt đã được xem trong nghiên cứu trước. Suy luận có điều kiện trên cấu hình đã chọn, không tái chọn k trong từng mẫu. Khối ngày chỉ phản ánh một phần phụ thuộc thời gian, không bao quát mọi ảnh hưởng từ mùa vụ hay tồn chuyển tiếp dài ngày. k = 50 là biên trên của lưới. Chưa đánh giá k cao hơn. Đây là giả định chi phí và mô phỏng trên một lịch cấp hàng, một seed. Không thể suy ra chi phí thực của H&M, sự tương đương từ p lớn hay ưu thế với các mô hình còn lại từ kiểm định này.

### Tái lập

Dùng Python và NumPy của nghiên cứu trước, chạy ở gốc worktree. Chỉ cần mã và sổ cũ trong thư mục tài liệu, không cần cache mô hình hay Docker.

```powershell
$py = 'D:/DATNCNTT/DATT-ai-driven-cross-platform/apps/ai/.venv-ai12/Scripts/python.exe'
$env:OPENBLAS_NUM_THREADS = '1'
$env:MKL_NUM_THREADS = '1'
$dir = 'docs/ai/forecast/hm_full/model22_r_k_sensitivity'
foreach ($script in 'analyze.py','tables.py','check.py') {
    & $py -B -u "$dir/$script"
    if ($LASTEXITCODE) { throw "$script failed" }
}
```
