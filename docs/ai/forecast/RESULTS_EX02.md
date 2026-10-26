# Kết quả EX02 – so sánh mô hình dự báo (chạy 2026-10-25, Colab T4)

Giao thức: `PROTOCOL_EX02.md` (viết trước khi chạy, không đổi sau khi xem panel D). 30 lần rút (seed 101–130), cùng dòng kiểm cho mọi phương pháp. Số liệu thô: `results/ex02_{m5,hm}.json`, tóm tắt `results/ex02_report.json`. LSTM huấn luyện chỉ trên panel B (M5: 21 epoch, 50 s; H&M: 33 epoch, 14 s), tạo tác ở `apps/ai/artifacts/forecast/lstm/`.

## WAPE trung vị trên 30 lần rút (thấp hơn là tốt hơn)

| Phương pháp | M5 (tạp hoá) | tỉ lệ so SES | H&M (thời trang) | tỉ lệ so SES |
|---|---|---|---|---|
| SES (α=0,1, mặc định dịch vụ) | 0,370 | 1,000 | 0,598 | 1,000 |
| Naive | 0,422 | 1,129 | 0,531 | 0,907 |
| MA91 | 0,408 | 1,080 | 1,266 | 2,128 |
| ARIMA (trên chuỗi tuần) | 0,364 | 0,991 | 0,689 | 1,166 |
| **LSTM nhỏ (toàn cục)** | **0,351** | **0,933** | **0,443** | **0,727** |
| Pipeline có cổng (v5/v6) | 0,358 | 0,961 | 0,569 | 0,950 |

| | M5 | H&M |
|---|---|---|
| LSTM − SES, hiệu WAPE TB (CI 90%) | −0,023 (−0,027; −0,019) | −0,154 (−0,172; −0,136) |
| LSTM thắng / thua SES | 28 / 2 | 30 / 0 |
| LSTM − pipeline (CI 90%, tự tính cùng seed) | −0,008 (−0,012; −0,004), thắng 19/30 | −0,118 (−0,146; −0,090), thắng 28/30 |
| Độ lệch (bias) trung vị: LSTM / SES | −0,075 / +0,017 | −0,003 / +0,328 |
| ms/dòng: LSTM / SES / ARIMA | 0,017 / 0,008 / 71,7 | 0,020 / 0,009 / 68,4 |

## Đối chiếu tiêu chí đặt trước
* "Tốt hơn SES" (trung vị tỉ lệ < 1 và CI 90% không chứa 0): **LSTM đạt ở cả hai nguồn**; ARIMA chỉ đạt ở M5 và mức rất nhỏ (−0,4 điểm); naive chỉ đạt ở H&M.
* "LSTM không kém pipeline": đạt ở cả hai nguồn (hiệu âm, CI không chứa 0).
* Theo quy tắc đã đặt, LSTM **được khuyến nghị** làm ứng viên dự báo. Đây đảo ngược kết luận trước đó của v6 ("mô hình học không thắng SES trên thời trang").

## Cần đọc kèm (hạn chế)
1. **Mức thắng trên H&M có phần lớn là hiệu ứng vòng đời sản phẩm.** SES lệch +33% (dự báo cao hơn thực tế) và naive còn thắng SES: mã H&M bán giảm dần theo thời gian, LSTM nhìn 13 tuần gần nhất nên học được xu hướng giảm. Teelab/YaMe có cả mã bán lâu (basic) lẫn mã theo mùa; chưa có bằng chứng mức giảm giống H&M.
2. **Độ bền theo seed:** M5 đã kiểm 6 seed, 6/6 thắng SES (xem `RESULTS_EX02_seeds.md`). H&M cũng 6/6 seed thắng SES, tỉ lệ WAPE 0,713–0,741.
3. Trên M5, LSTM tốt hơn pipeline chỉ 0,8 điểm WAPE và lệch −7,5% (dự báo thấp hơn thực tế). Với nhu cầu tồn kho đây là hướng ít hại hơn dự báo cao, nhưng cần ghi nhận.
4. Số của pipeline lấy từ v5/v6 (SES chỉnh α theo từng lần rút), không phải SES α=0,1 như bảng, nên so sánh LSTM−pipeline là gần đúng về cùng dòng kiểm chứ không cùng bộ hiệu chỉnh.
5. Panel B và D là hai mẫu ngẫu nhiên 3000 chuỗi từ cùng M5 (có thể trùng khoảng 10% chuỗi), nhưng nhãn huấn luyện kết thúc trước 330 ngày cuối nên LSTM không thấy giai đoạn kiểm.
6. Dữ liệu là M5 (Mỹ, tạp hoá) và H&M (Thuỵ Điển 2018–2020), không phải thời trang Việt. API nhà cung cấp không chạy.

## Cách dùng trong dịch vụ (cập nhật 2026-10-26)
LSTM là **ứng viên của cổng chọn mô hình** (`python -m forecast.train ... --lstm artifacts/forecast/lstm/lstm_m5.pt`), cạnh GLM, LightGBM, prior. Nó chỉ thay SES khi điểm validation của chính shop ≤ 0,98 (hoặc vào ensemble thắng cổng). SKU không đủ điều kiện của LSTM (mới hoặc không bán 91 ngày) dùng SES. Trọng số chỉ được đọc sau khi sha256 khớp (`manifest.lstm_sha256`, `torch.load(weights_only=True)`). Artifact mặc định vẫn là SES. Có hai bộ trọng số (M5 và H&M, seed 0); cả hai đã qua kiểm seed. Chọn bộ nào cho shop thật là quyết định theo ngành hàng, xem model card.
