# Kết quả EX02-seeds (chạy 2026-10-26, Colab T4) – M5 và H&M

Giao thức: `PROTOCOL_EX02_seeds.md`. Số liệu thô: `results/ex02_seeds_m5.json`. Lần chạy đầu chỉ có M5; H&M được chạy lại sau khi sửa ô nhập token Kaggle. Số liệu thô: `results/ex02_seeds_{m5,hm}.json`, tóm tắt `results/ex02_seeds_report.json`. M5 chạy lại cho kết quả giống hệt (đến số thập phân thứ 3).

## M5, 6 seed huấn luyện (0–5), 30 lần rút panel D

| Seed | WAPE trung vị | Tỉ lệ vs SES | CI 90% của hiệu | Thắng/thua SES | Bias trung vị |
|---|---|---|---|---|---|
| 0 | 0,3510 | 0,933 | [−0,0267; −0,0193] | 28/2 | −0,075 |
| 1 | 0,3499 | 0,933 | [−0,0277; −0,0203] | 28/2 | −0,059 |
| 2 | 0,3502 | 0,932 | [−0,0271; −0,0204] | 28/2 | −0,064 |
| 3 | 0,3491 | 0,936 | [−0,0272; −0,0190] | 27/3 | −0,073 |
| 4 | 0,3498 | 0,932 | [−0,0267; −0,0197] | 29/1 | −0,069 |
| 5 | 0,3493 | 0,935 | [−0,0263; −0,0189] | 27/3 | −0,077 |
| SES | 0,3697 | 1,000 | – | – | +0,017 |

* Tiêu chí 1 (≥ 5/6 seed tốt hơn SES): **đạt, 6/6**.
* Tiêu chí 2 (chênh tỉ lệ WAPE giữa các seed ≤ 0,05): **đạt**, khoảng 0,932–0,936 (chênh 0,004). Seed 0 tái lập đúng số của EX02 (0,3510).
* Tiêu chí 3 (bias): âm ở mọi seed, −5,9% đến −7,7%. LSTM trên M5 dự báo thấp hơn thực tế khoảng 6–8%.
* Kết luận cho M5: mức thắng SES khoảng 7% **không phải do may mắn của seed**.

## H&M, 6 seed huấn luyện (0–5), 30 lần rút panel D

| Seed | WAPE trung vị | Tỉ lệ vs SES | CI 90% của hiệu | Thắng/thua SES | Bias trung vị |
|---|---|---|---|---|---|
| 0 | 0,4427 | 0,727 | [−0,1724; −0,1361] | 30/0 | −0,003 |
| 1 | 0,4325 | 0,713 | [−0,1782; −0,1398] | 30/0 | −0,035 |
| 2 | 0,4405 | 0,736 | [−0,1688; −0,1330] | 30/0 | +0,001 |
| 3 | 0,4358 | 0,740 | [−0,1671; −0,1275] | 30/0 | −0,048 |
| 4 | 0,4343 | 0,741 | [−0,1685; −0,1300] | 30/0 | −0,031 |
| 5 | 0,4412 | 0,723 | [−0,1758; −0,1379] | 30/0 | −0,033 |
| SES | 0,5984 | 1,000 | – | – | +0,328 |
| Naive | 0,5314 | 0,907 | [−0,0761; −0,0458] | 26/4 | +0,204 |

* Tiêu chí 1: **đạt, 6/6** seed tốt hơn SES. Tiêu chí 2: **đạt**, tỉ lệ WAPE từ 0,713 đến 0,741 (chênh 0,028 < 0,05). Tiêu chí 3: bias gần 0 đến −5%, nhỏ hơn M5.
* Mọi seed đều thắng SES ở 30/30 lần rút, và thắng cả naive. Seed 3 dừng sớm ở epoch 9 nhưng kết quả kiểm vẫn trong khoảng của các seed khác.

## Kết luận
LSTM nhỏ thắng SES bền theo seed ở cả hai nguồn: giảm khoảng 7% WAPE trên tạp hoá (M5) và khoảng 26–29% trên thời trang (H&M). Giới hạn đã nêu ở `RESULTS_EX02.md` vẫn đúng: mức thắng lớn trên H&M gắn với việc SES lệch +33% (mã giảm dần theo vòng đời, naive cũng thắng SES), nên chưa suy ra được mức thắng tương tự cho Teelab/YaMe; và đây vẫn là dữ liệu H&M/M5, không phải doanh số thật.
