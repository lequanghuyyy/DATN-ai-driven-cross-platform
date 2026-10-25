# Kết quả EX02-seeds (chạy 2026-10-26, Colab T4) – M5 xong, H&M chưa có

Giao thức: `PROTOCOL_EX02_seeds.md`. Số liệu thô: `results/ex02_seeds_m5.json`. Chỉ có **M5**: file gửi về không chứa kết quả H&M (không có `ex02s_hm.json`), nên tiêu chí cho H&M **chưa được kiểm**.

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

## H&M: chưa kiểm
Mức thắng 27% ở EX02 (một seed) vẫn chưa có bằng chứng về độ bền theo seed. Cho đến khi chạy xong, không đưa LSTM-H&M vào dịch vụ.
