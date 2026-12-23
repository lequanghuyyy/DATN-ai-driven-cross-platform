# CHẠY THỬ trên validation, chỉ để kiểm tra script, KHÔNG phải kết quả test

Chi phí tính trên 1.000 chiếc khách muốn mua = hệ số × bán vượt + số giao ít hơn so với luôn tồn chung. Thấp hơn là tốt hơn. Khoảng trong ngoặc vuông là khoảng tin cậy 95% (lấy lại mẫu theo cụm sản phẩm, ghép cặp). M5 d_1942–d_1969 là test chưa ai mở; H&M test đã mở cho AI-01.

## Cấu hình đã khoá trước test

- **de_xuat**: Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm (`Q|toiuu|som2|lgbm_nb@20.0`)
- **san_pham_hien_tai**: Luật AI-01 hệ số 20 · giữ phần qua đêm (như sản phẩm) · không chuyển trong ngày · LightGBM + nhị thức âm (`Q|giu|khong|lgbm_nb@20.0`)
- **ai02_hien_tai**: Luật AI-01 hệ số 20 · giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có) · không chuyển trong ngày · LightGBM + nhị thức âm (`Q|sang0.25|khong|lgbm_nb@20.0`)
- **nhu_ai01**: Luật AI-01 hệ số 20 · chia lại theo tỉ lệ mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm (`Q|chialai|khong|lgbm_nb@20.0`)
- **tot_nhat_khong_chuyen_trong_ngay**: Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm (`Q|toiuu|khong|lgbm_nb@20.0`)
- **tot_nhat_khong_chia_lai**: Luật AI-01 hệ số 20 · giữ + chuyển buổi sáng, ngưỡng 0,05 · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm (`Q|sang0.05|som2|lgbm_nb@20.0`)
- **tiet_kiem_luot_ghi**: Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm (`Q|toiuu|som2|lgbm_nb@20.0`)
- **chia_toi_uu**: Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm (`Q|toiuu|som2|lgbm_nb@20.0`)
- **chia_ti_le**: Luật AI-01 hệ số 20 · chia lại theo tỉ lệ mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm (`Q|chialai|som2|lgbm_nb@20.0`)
- **de_xuat_tb7_nb**: Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · TB7 + nhị thức âm (`Q|toiuu|som2|tb7_nb@20.0`)
- **de_xuat_tb7**: Luật AI-01 hệ số 40 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · TB7 + Poisson (`Q|toiuu|som2|tb7@40.0`)

## H&M (2 kênh): 8505 mã, 4637 cụm, 28 ngày

### Chi phí trung bình 24 điều kiện

| Cấu hình | Hệ số 1 | Hệ số 3 | Hệ số 10 | Bán vượt / 1000 | Bị chặn khi kho còn / 1000 | Ngày chia riêng | Lượt ghi / đơn | Chuyển trong ngày / 100 mã-ngày | Chuyển buổi sáng / 100 mã-ngày |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| Luôn tồn chung | 0,223 | 0,669 [0,622; 0,720] | 2,231 | 0,223 | 0,000 | 0,0% | 0,95 | 0,0 | 0,0 |
| **Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm** | 0,085 | 0,133 [0,121; 0,146] | 0,302 | 0,024 | 1,657 | 10,0% | 0,82 | 1,0 | 0,0 |
| Luật AI-01 hệ số 20 · giữ phần qua đêm (như sản phẩm) · không chuyển trong ngày · LightGBM + nhị thức âm | 5,118 | 5,193 [4,621; 5,819] | 5,457 | 0,038 | 14,897 | 5,6% | 0,85 | 0,0 | 0,0 |
| Luật AI-01 hệ số 20 · giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có) · không chuyển trong ngày · LightGBM + nhị thức âm | 2,988 | 3,063 [2,583; 3,579] | 3,324 | 0,037 | 10,406 | 5,6% | 0,86 | 0,0 | 0,5 |
| Luật AI-01 hệ số 20 · chia lại theo tỉ lệ mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm | 0,151 | 0,226 [0,209; 0,244] | 0,487 | 0,037 | 3,549 | 5,6% | 0,87 | 0,0 | 0,0 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm | 0,141 | 0,215 [0,199; 0,233] | 0,477 | 0,037 | 3,116 | 5,6% | 0,87 | 0,0 | 0,0 |
| Luật AI-01 hệ số 20 · giữ + chuyển buổi sáng, ngưỡng 0,05 · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 0,150 | 0,198 [0,184; 0,214] | 0,366 | 0,024 | 2,052 | 10,0% | 0,79 | 1,2 | 0,5 |
| Luật AI-01 hệ số 20 · chia lại theo tỉ lệ mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 0,088 | 0,137 [0,124; 0,150] | 0,305 | 0,024 | 1,690 | 10,0% | 0,81 | 1,0 | 0,0 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · TB7 + nhị thức âm | 0,089 | 0,136 [0,124; 0,150] | 0,301 | 0,024 | 1,651 | 11,1% | 0,80 | 1,0 | 0,0 |
| Luật AI-01 hệ số 40 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · TB7 + Poisson | 0,088 | 0,138 [0,126; 0,152] | 0,311 | 0,025 | 1,748 | 10,3% | 0,82 | 1,0 | 0,0 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm · tỉ lệ kênh `rw3` | 0,080 | 0,128 [0,117; 0,141] | 0,298 | 0,024 | 1,568 | 10,1% | 0,82 | 0,9 | 0,0 |

### Các phép so định trước (đề xuất trừ cấu hình so sánh, âm = đề xuất tốt hơn)

| So với | Hệ số 1 | Hệ số 3 | Kết luận ở hệ số 3 | Hệ số 10 |
|---|---:|---:|---|---:|
| K1 so với sản phẩm hiện tại | -5,033 [-5,652; -4,459] | -5,060 [-5,679; -4,485] | rõ thấp hơn | -5,155 [-5,778; -4,578] |
| K2 so với AI-02 hiện có (duyệt ngay) | -2,903 [-3,413; -2,423] | -2,929 [-3,440; -2,448] | rõ thấp hơn | -3,023 [-3,540; -2,538] |
| K3 so với tốt nhất không chuyển trong ngày | -0,056 [-0,064; -0,048] | -0,082 [-0,091; -0,073] | rõ thấp hơn | -0,176 [-0,191; -0,159] |
| so với như AI-01 giả định | -0,066 [-0,074; -0,058] | -0,092 [-0,102; -0,083] | rõ thấp hơn | -0,186 [-0,201; -0,168] |
| so với tốt nhất không chia lại mỗi sáng | -0,065 [-0,076; -0,054] | -0,065 [-0,075; -0,054] | rõ thấp hơn | -0,064 [-0,075; -0,054] |
| so với tiết kiệm lượt ghi | trùng đề xuất | | | |
| K5 so với cùng cách, mô hình TB7 + nhị thức âm | -0,004 [-0,006; -0,002] | -0,003 [-0,007; +0,000] | chưa phân biệt được | +0,001 [-0,011; +0,011] |
| K5 phụ: so với cùng cách, TB7 + Poisson | -0,003 [-0,007; +0,001] | -0,005 [-0,011; +0,001] | chưa phân biệt được | -0,010 [-0,030; +0,008] |
| K4 chia tối ưu trừ chia theo tỉ lệ (cùng cách trong ngày) | | -0,003 [-0,005; -0,002] | rõ thấp hơn | |
| K7 đề xuất với tỉ lệ kênh `rw3` trừ đề xuất với `rw7` | | -0,005 [-0,008; -0,002] | rõ thấp hơn | |

### Theo tình trạng đồng bộ (chi phí hệ số 3)

| Cấu hình | trễ 30 giây | trễ 5 phút | trễ 60 phút | trễ 30 giây + sự cố |
|---|---:|---:|---:|---:|
| Luôn tồn chung | 0,032 | 0,312 | 2,244 | 0,091 |
| Luật AI-01 hệ số 20 · giữ phần qua đêm (như sản phẩm) · không chuyển trong ngày · LightGBM + nhị thức âm | 2,395 | 4,956 | 10,976 | 2,445 |
| Luật AI-01 hệ số 20 · giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có) · không chuyển trong ngày · LightGBM + nhị thức âm | 1,356 | 2,781 | 6,713 | 1,402 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm | 0,033 | 0,209 | 0,551 | 0,069 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 0,022 | 0,098 | 0,363 | 0,049 |
| **Đề xuất trừ sản phẩm hiện tại** | -2,373 [-2,715; -2,033] | -4,858 [-5,540; -4,233] | -10,613 [-12,098; -9,234] | -2,396 [-2,743; -2,054] |

### Theo mức bán của mã (chiếc/ngày, chi phí hệ số 3, chỉ số điểm)

| Cấu hình | 0,2–1 | 1–5 | 5–20 | 20+ |
|---|---:|---:|---:|---:|
| Số mã | 2577 | 3476 | 2123 | 329 |
| Luôn tồn chung | 0,922 | 0,786 | 0,617 | 0,595 |
| Luật AI-01 hệ số 20 · giữ phần qua đêm (như sản phẩm) · không chuyển trong ngày · LightGBM + nhị thức âm | 3,541 | 4,770 | 5,692 | 4,843 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 0,700 | 0,225 | 0,068 | 0,054 |

### Luôn chia riêng: tách riêng tác dụng của cách giữ phần (chi phí hệ số 3; ở đây không có bán vượt nên chi phí = số giao ít hơn tồn chung)

| Đầu kỳ \ trong ngày | không chuyển trong ngày | chuyển khi một kênh hết | chuyển khi một kênh còn ≤ 1 | chuyển khi một kênh còn ≤ 2 |
|---|---:|---:|---:|---:|
| giữ phần qua đêm (như sản phẩm) | 50,278 | 1,375 | 1,084 | 0,989 |
| giữ + chuyển buổi sáng, ngưỡng 0,05 | 24,611 | 0,899 | 0,690 | 0,602 |
| giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có) | 26,399 | 1,134 | 0,872 | 0,774 |
| giữ + chuyển buổi sáng, ngưỡng 0,5 | 28,434 | 1,248 | 0,964 | 0,863 |
| chia lại theo tỉ lệ mỗi sáng | 1,073 | 0,383 | 0,362 | 0,355 |
| chia lại tối ưu theo dự báo mỗi sáng | 0,962 | 0,365 | 0,351 | 0,345 |

Chênh so với giữ phần qua đêm, không chuyển (cách sản phẩm đang làm khi luôn chia riêng):

- Luôn chia riêng · chia lại theo tỉ lệ mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm: -49,205 [-53,342; -45,488]
- Luôn chia riêng · chia lại tối ưu theo dự báo mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm: -49,316 [-53,467; -45,578]
- Luôn chia riêng · giữ phần qua đêm (như sản phẩm) · chuyển khi một kênh hết · LightGBM + nhị thức âm: -48,903 [-52,997; -45,186]
- Luôn chia riêng · chia lại theo tỉ lệ mỗi sáng · chuyển khi một kênh hết · LightGBM + nhị thức âm: -49,895 [-54,044; -46,116]
- Luôn chia riêng · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh hết · LightGBM + nhị thức âm: -49,913 [-54,065; -46,131]
- Luôn chia riêng · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 1 · LightGBM + nhị thức âm: -49,927 [-54,080; -46,144]
- LightGBM trừ TB7 (cùng chia lại tối ưu theo dự báo mỗi sáng, không chuyển trong ngày): -0,026 [-0,035; -0,017]
- LightGBM trừ TB7 (cùng chia lại tối ưu theo dự báo mỗi sáng, chuyển khi một kênh hết): -0,004 [-0,006; -0,002]
- LightGBM trừ TB7 (cùng giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có), không chuyển trong ngày): +0,010 [-0,031; +0,053]

## M5 California (4 cửa hàng): 2473 mã, 2473 cụm, 28 ngày

### Chi phí trung bình 24 điều kiện

| Cấu hình | Hệ số 1 | Hệ số 3 | Hệ số 10 | Bán vượt / 1000 | Bị chặn khi kho còn / 1000 | Ngày chia riêng | Lượt ghi / đơn | Chuyển trong ngày / 100 mã-ngày | Chuyển buổi sáng / 100 mã-ngày |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| Luôn tồn chung | 0,710 | 2,130 [2,052; 2,208] | 7,101 | 0,710 | 0,000 | 0,0% | 2,76 | 0,0 | 0,0 |
| **Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm** | 0,453 | 0,577 [0,536; 0,623] | 1,011 | 0,062 | 6,522 | 15,9% | 2,20 | 6,4 | 0,0 |
| Luật AI-01 hệ số 20 · giữ phần qua đêm (như sản phẩm) · không chuyển trong ngày · LightGBM + nhị thức âm | 9,711 | 9,953 [9,223; 10,718] | 10,800 | 0,121 | 20,996 | 9,1% | 2,43 | 0,0 | 0,0 |
| Luật AI-01 hệ số 20 · giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có) · không chuyển trong ngày · LightGBM + nhị thức âm | 5,156 | 5,401 [4,923; 5,928] | 6,258 | 0,122 | 15,150 | 8,9% | 2,44 | 0,0 | 1,8 |
| Luật AI-01 hệ số 20 · chia lại theo tỉ lệ mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm | 0,552 | 0,801 [0,746; 0,857] | 1,674 | 0,125 | 7,543 | 8,7% | 2,46 | 0,0 | 0,0 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm | 0,530 | 0,779 [0,726; 0,833] | 1,650 | 0,124 | 7,062 | 8,7% | 2,46 | 0,0 | 0,0 |
| Luật AI-01 hệ số 20 · giữ + chuyển buổi sáng, ngưỡng 0,05 · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 0,785 | 0,907 [0,844; 0,976] | 1,335 | 0,061 | 7,999 | 15,9% | 2,16 | 7,6 | 1,8 |
| Luật AI-01 hệ số 20 · chia lại theo tỉ lệ mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 0,461 | 0,585 [0,544; 0,629] | 1,019 | 0,062 | 6,517 | 15,9% | 2,20 | 6,8 | 0,0 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · TB7 + nhị thức âm | 0,473 | 0,588 [0,545; 0,635] | 0,988 | 0,057 | 6,753 | 17,8% | 2,16 | 7,2 | 0,0 |
| Luật AI-01 hệ số 40 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · TB7 + Poisson | 0,435 | 0,578 [0,537; 0,624] | 1,077 | 0,071 | 7,004 | 16,8% | 2,25 | 5,8 | 0,0 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm · tỉ lệ kênh `co14_30` | 0,437 | 0,561 [0,522; 0,604] | 0,994 | 0,062 | 6,405 | 15,9% | 2,20 | 6,6 | 0,0 |

### Các phép so định trước (đề xuất trừ cấu hình so sánh, âm = đề xuất tốt hơn)

| So với | Hệ số 1 | Hệ số 3 | Kết luận ở hệ số 3 | Hệ số 10 |
|---|---:|---:|---|---:|
| K1 so với sản phẩm hiện tại | -9,257 [-10,008; -8,543] | -9,375 [-10,127; -8,658] | rõ thấp hơn | -9,789 [-10,553; -9,059] |
| K2 so với AI-02 hiện có (duyệt ngay) | -4,703 [-5,224; -4,238] | -4,824 [-5,347; -4,356] | rõ thấp hơn | -5,247 [-5,773; -4,762] |
| K3 so với tốt nhất không chuyển trong ngày | -0,076 [-0,094; -0,058] | -0,201 [-0,223; -0,178] | rõ thấp hơn | -0,638 [-0,692; -0,580] |
| so với như AI-01 giả định | -0,099 [-0,118; -0,080] | -0,224 [-0,247; -0,200] | rõ thấp hơn | -0,662 [-0,718; -0,603] |
| so với tốt nhất không chia lại mỗi sáng | -0,331 [-0,369; -0,297] | -0,329 [-0,368; -0,295] | rõ thấp hơn | -0,323 [-0,362; -0,288] |
| so với tiết kiệm lượt ghi | trùng đề xuất | | | |
| K5 so với cùng cách, mô hình TB7 + nhị thức âm | -0,020 [-0,027; -0,014] | -0,010 [-0,020; -0,002] | rõ thấp hơn | +0,023 [-0,002; +0,048] |
| K5 phụ: so với cùng cách, TB7 + Poisson | +0,018 [+0,007; +0,030] | -0,000 [-0,017; +0,016] | chưa phân biệt được | -0,066 [-0,112; -0,020] |
| K4 chia tối ưu trừ chia theo tỉ lệ (cùng cách trong ngày) | | -0,007 [-0,012; -0,003] | rõ thấp hơn | |
| K7 đề xuất với tỉ lệ kênh `co14_30` trừ đề xuất với `rw7` | | -0,017 [-0,023; -0,011] | rõ thấp hơn | |

### Theo tình trạng đồng bộ (chi phí hệ số 3)

| Cấu hình | trễ 30 giây | trễ 5 phút | trễ 60 phút | trễ 30 giây + sự cố |
|---|---:|---:|---:|---:|
| Luôn tồn chung | 0,093 | 1,004 | 7,222 | 0,202 |
| Luật AI-01 hệ số 20 · giữ phần qua đêm (như sản phẩm) · không chuyển trong ngày · LightGBM + nhị thức âm | 6,214 | 15,198 | 12,051 | 6,347 |
| Luật AI-01 hệ số 20 · giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có) · không chuyển trong ngày · LightGBM + nhị thức âm | 4,240 | 7,391 | 5,610 | 4,364 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm | 0,102 | 0,797 | 2,037 | 0,179 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 0,081 | 0,481 | 1,601 | 0,146 |
| **Đề xuất trừ sản phẩm hiện tại** | -6,133 [-7,052; -5,292] | -14,717 [-16,054; -13,511] | -10,450 [-11,301; -9,661] | -6,202 [-7,101; -5,349] |

### Theo mức bán của mã (chiếc/ngày, chi phí hệ số 3, chỉ số điểm)

| Cấu hình | 0,2–1 | 1–5 | 5–20 | 20+ |
|---|---:|---:|---:|---:|
| Số mã | 240 | 1325 | 755 | 153 |
| Luôn tồn chung | 2,326 | 2,326 | 2,147 | 1,965 |
| Luật AI-01 hệ số 20 · giữ phần qua đêm (như sản phẩm) · không chuyển trong ngày · LightGBM + nhị thức âm | 8,151 | 12,674 | 12,066 | 5,408 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 2,312 | 1,319 | 0,446 | 0,164 |

### Luôn chia riêng: tách riêng tác dụng của cách giữ phần (chi phí hệ số 3; ở đây không có bán vượt nên chi phí = số giao ít hơn tồn chung)

| Đầu kỳ \ trong ngày | không chuyển trong ngày | chuyển khi một kênh hết | chuyển khi một kênh còn ≤ 1 | chuyển khi một kênh còn ≤ 2 |
|---|---:|---:|---:|---:|
| giữ phần qua đêm (như sản phẩm) | 37,049 | 2,998 | 2,585 | 2,462 |
| giữ + chuyển buổi sáng, ngưỡng 0,05 | 14,010 | 2,144 | 1,868 | 1,768 |
| giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có) | 16,122 | 2,472 | 2,132 | 2,017 |
| giữ + chuyển buổi sáng, ngưỡng 0,5 | 18,699 | 2,773 | 2,397 | 2,279 |
| chia lại theo tỉ lệ mỗi sáng | 4,284 | 1,517 | 1,402 | 1,366 |
| chia lại tối ưu theo dự báo mỗi sáng | 3,968 | 1,469 | 1,376 | 1,346 |

Chênh so với giữ phần qua đêm, không chuyển (cách sản phẩm đang làm khi luôn chia riêng):

- Luôn chia riêng · chia lại theo tỉ lệ mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm: -32,766 [-34,846; -30,704]
- Luôn chia riêng · chia lại tối ưu theo dự báo mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm: -33,082 [-35,193; -30,994]
- Luôn chia riêng · giữ phần qua đêm (như sản phẩm) · chuyển khi một kênh hết · LightGBM + nhị thức âm: -34,051 [-36,234; -31,965]
- Luôn chia riêng · chia lại theo tỉ lệ mỗi sáng · chuyển khi một kênh hết · LightGBM + nhị thức âm: -35,532 [-37,783; -33,371]
- Luôn chia riêng · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh hết · LightGBM + nhị thức âm: -35,580 [-37,834; -33,405]
- Luôn chia riêng · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 1 · LightGBM + nhị thức âm: -35,673 [-37,935; -33,492]
- LightGBM trừ TB7 (cùng chia lại tối ưu theo dự báo mỗi sáng, không chuyển trong ngày): -0,032 [-0,044; -0,019]
- LightGBM trừ TB7 (cùng chia lại tối ưu theo dự báo mỗi sáng, chuyển khi một kênh hết): -0,006 [-0,010; -0,002]
- LightGBM trừ TB7 (cùng giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có), không chuyển trong ngày): -0,035 [-0,089; +0,018]

## M5 Texas (3 cửa hàng): 2577 mã, 2577 cụm, 28 ngày

### Chi phí trung bình 24 điều kiện

| Cấu hình | Hệ số 1 | Hệ số 3 | Hệ số 10 | Bán vượt / 1000 | Bị chặn khi kho còn / 1000 | Ngày chia riêng | Lượt ghi / đơn | Chuyển trong ngày / 100 mã-ngày | Chuyển buổi sáng / 100 mã-ngày |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| Luôn tồn chung | 0,662 | 1,986 [1,890; 2,086] | 6,619 | 0,662 | 0,000 | 0,0% | 1,86 | 0,0 | 0,0 |
| **Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm** | 0,390 | 0,574 [0,521; 0,631] | 1,217 | 0,092 | 4,447 | 11,7% | 1,51 | 3,4 | 0,0 |
| Luật AI-01 hệ số 20 · giữ phần qua đêm (như sản phẩm) · không chuyển trong ngày · LightGBM + nhị thức âm | 8,546 | 8,835 [7,904; 9,913] | 9,844 | 0,144 | 17,424 | 7,2% | 1,61 | 0,0 | 0,0 |
| Luật AI-01 hệ số 20 · giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có) · không chuyển trong ngày · LightGBM + nhị thức âm | 4,327 | 4,617 [3,958; 5,391] | 5,635 | 0,145 | 12,075 | 7,0% | 1,62 | 0,0 | 1,1 |
| Luật AI-01 hệ số 20 · chia lại theo tỉ lệ mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm | 0,504 | 0,796 [0,731; 0,866] | 1,818 | 0,146 | 5,477 | 6,9% | 1,64 | 0,0 | 0,0 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm | 0,488 | 0,780 [0,717; 0,847] | 1,802 | 0,146 | 5,257 | 6,9% | 1,64 | 0,0 | 0,0 |
| Luật AI-01 hệ số 20 · giữ + chuyển buổi sáng, ngưỡng 0,05 · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 0,563 | 0,747 [0,681; 0,816] | 1,393 | 0,092 | 5,093 | 11,7% | 1,48 | 4,0 | 1,0 |
| Luật AI-01 hệ số 20 · chia lại theo tỉ lệ mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 0,402 | 0,586 [0,533; 0,645] | 1,231 | 0,092 | 4,476 | 11,8% | 1,51 | 3,5 | 0,0 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · TB7 + nhị thức âm | 0,410 | 0,582 [0,529; 0,638] | 1,184 | 0,086 | 4,696 | 13,4% | 1,49 | 3,9 | 0,0 |
| Luật AI-01 hệ số 40 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · TB7 + Poisson | 0,406 | 0,586 [0,533; 0,643] | 1,218 | 0,090 | 5,017 | 12,9% | 1,53 | 3,3 | 0,0 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm · tỉ lệ kênh `co7_10` | 0,377 | 0,562 [0,511; 0,618] | 1,212 | 0,093 | 4,412 | 11,7% | 1,51 | 3,5 | 0,0 |

### Các phép so định trước (đề xuất trừ cấu hình so sánh, âm = đề xuất tốt hơn)

| So với | Hệ số 1 | Hệ số 3 | Kết luận ở hệ số 3 | Hệ số 10 |
|---|---:|---:|---|---:|
| K1 so với sản phẩm hiện tại | -8,156 [-9,208; -7,259] | -8,261 [-9,320; -7,362] | rõ thấp hơn | -8,627 [-9,695; -7,711] |
| K2 so với AI-02 hiện có (duyệt ngay) | -3,937 [-4,694; -3,288] | -4,044 [-4,807; -3,393] | rõ thấp hơn | -4,418 [-5,179; -3,771] |
| K3 so với tốt nhất không chuyển trong ngày | -0,098 [-0,118; -0,079] | -0,206 [-0,232; -0,180] | rõ thấp hơn | -0,585 [-0,652; -0,518] |
| so với như AI-01 giả định | -0,114 [-0,136; -0,093] | -0,223 [-0,250; -0,194] | rõ thấp hơn | -0,601 [-0,670; -0,535] |
| so với tốt nhất không chia lại mỗi sáng | -0,173 [-0,197; -0,151] | -0,174 [-0,198; -0,152] | rõ thấp hơn | -0,176 [-0,201; -0,153] |
| so với tiết kiệm lượt ghi | trùng đề xuất | | | |
| K5 so với cùng cách, mô hình TB7 + nhị thức âm | -0,021 [-0,028; -0,013] | -0,009 [-0,020; +0,002] | chưa phân biệt được | +0,034 [+0,000; +0,068] |
| K5 phụ: so với cùng cách, TB7 + Poisson | -0,016 [-0,028; -0,004] | -0,013 [-0,033; +0,006] | chưa phân biệt được | -0,001 [-0,062; +0,054] |
| K4 chia tối ưu trừ chia theo tỉ lệ (cùng cách trong ngày) | | -0,013 [-0,019; -0,007] | rõ thấp hơn | |
| K7 đề xuất với tỉ lệ kênh `co7_10` trừ đề xuất với `rw7` | | -0,011 [-0,017; -0,006] | rõ thấp hơn | |

### Theo tình trạng đồng bộ (chi phí hệ số 3)

| Cấu hình | trễ 30 giây | trễ 5 phút | trễ 60 phút | trễ 30 giây + sự cố |
|---|---:|---:|---:|---:|
| Luôn tồn chung | 0,109 | 0,956 | 6,652 | 0,226 |
| Luật AI-01 hệ số 20 · giữ phần qua đêm (như sản phẩm) · không chuyển trong ngày · LightGBM + nhị thức âm | 5,482 | 12,074 | 12,213 | 5,569 |
| Luật AI-01 hệ số 20 · giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có) · không chuyển trong ngày · LightGBM + nhị thức âm | 3,702 | 5,817 | 5,165 | 3,786 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm | 0,103 | 0,707 | 2,125 | 0,184 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 0,077 | 0,438 | 1,633 | 0,146 |
| **Đề xuất trừ sản phẩm hiện tại** | -5,405 [-6,766; -4,228] | -11,636 [-13,064; -10,268] | -10,581 [-11,607; -9,633] | -5,422 [-6,781; -4,235] |

### Theo mức bán của mã (chiếc/ngày, chi phí hệ số 3, chỉ số điểm)

| Cấu hình | 0,2–1 | 1–5 | 5–20 | 20+ |
|---|---:|---:|---:|---:|
| Số mã | 674 | 1402 | 420 | 81 |
| Luôn tồn chung | 2,587 | 2,098 | 1,872 | 1,915 |
| Luật AI-01 hệ số 20 · giữ phần qua đêm (như sản phẩm) · không chuyển trong ngày · LightGBM + nhị thức âm | 7,408 | 9,974 | 11,818 | 4,385 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 2,357 | 1,118 | 0,299 | 0,073 |

### Luôn chia riêng: tách riêng tác dụng của cách giữ phần (chi phí hệ số 3; ở đây không có bán vượt nên chi phí = số giao ít hơn tồn chung)

| Đầu kỳ \ trong ngày | không chuyển trong ngày | chuyển khi một kênh hết | chuyển khi một kênh còn ≤ 1 | chuyển khi một kênh còn ≤ 2 |
|---|---:|---:|---:|---:|
| giữ phần qua đêm (như sản phẩm) | 38,288 | 3,659 | 3,262 | 3,157 |
| giữ + chuyển buổi sáng, ngưỡng 0,05 | 13,008 | 2,251 | 1,986 | 1,893 |
| giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có) | 15,569 | 2,808 | 2,447 | 2,347 |
| giữ + chuyển buổi sáng, ngưỡng 0,5 | 19,327 | 3,375 | 2,994 | 2,894 |
| chia lại theo tỉ lệ mỗi sáng | 4,378 | 1,769 | 1,671 | 1,638 |
| chia lại tối ưu theo dự báo mỗi sáng | 4,010 | 1,712 | 1,629 | 1,605 |

Chênh so với giữ phần qua đêm, không chuyển (cách sản phẩm đang làm khi luôn chia riêng):

- Luôn chia riêng · chia lại theo tỉ lệ mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm: -33,911 [-37,217; -30,935]
- Luôn chia riêng · chia lại tối ưu theo dự báo mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm: -34,278 [-37,610; -31,248]
- Luôn chia riêng · giữ phần qua đêm (như sản phẩm) · chuyển khi một kênh hết · LightGBM + nhị thức âm: -34,630 [-38,046; -31,556]
- Luôn chia riêng · chia lại theo tỉ lệ mỗi sáng · chuyển khi một kênh hết · LightGBM + nhị thức âm: -36,519 [-40,082; -33,367]
- Luôn chia riêng · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh hết · LightGBM + nhị thức âm: -36,577 [-40,144; -33,415]
- Luôn chia riêng · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 1 · LightGBM + nhị thức âm: -36,659 [-40,238; -33,495]
- LightGBM trừ TB7 (cùng chia lại tối ưu theo dự báo mỗi sáng, không chuyển trong ngày): -0,040 [-0,057; -0,024]
- LightGBM trừ TB7 (cùng chia lại tối ưu theo dự báo mỗi sáng, chuyển khi một kênh hết): -0,007 [-0,011; -0,004]
- LightGBM trừ TB7 (cùng giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có), không chuyển trong ngày): +0,034 [-0,045; +0,114]

## M5 Wisconsin (3 cửa hàng): 2566 mã, 2566 cụm, 28 ngày

### Chi phí trung bình 24 điều kiện

| Cấu hình | Hệ số 1 | Hệ số 3 | Hệ số 10 | Bán vượt / 1000 | Bị chặn khi kho còn / 1000 | Ngày chia riêng | Lượt ghi / đơn | Chuyển trong ngày / 100 mã-ngày | Chuyển buổi sáng / 100 mã-ngày |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| Luôn tồn chung | 0,641 | 1,922 [1,835; 2,009] | 6,407 | 0,641 | 0,000 | 0,0% | 1,84 | 0,0 | 0,0 |
| **Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm** | 0,327 | 0,472 [0,436; 0,514] | 0,979 | 0,072 | 4,527 | 13,4% | 1,48 | 3,8 | 0,0 |
| Luật AI-01 hệ số 20 · giữ phần qua đêm (như sản phẩm) · không chuyển trong ngày · LightGBM + nhị thức âm | 8,297 | 8,541 [7,718; 9,455] | 9,395 | 0,122 | 17,932 | 8,1% | 1,60 | 0,0 | 0,0 |
| Luật AI-01 hệ số 20 · giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có) · không chuyển trong ngày · LightGBM + nhị thức âm | 4,240 | 4,485 [3,881; 5,193] | 5,345 | 0,123 | 12,476 | 7,9% | 1,61 | 0,0 | 1,2 |
| Luật AI-01 hệ số 20 · chia lại theo tỉ lệ mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm | 0,456 | 0,704 [0,656; 0,758] | 1,572 | 0,124 | 6,050 | 7,8% | 1,63 | 0,0 | 0,0 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm | 0,438 | 0,686 [0,638; 0,739] | 1,554 | 0,124 | 5,670 | 7,8% | 1,63 | 0,0 | 0,0 |
| Luật AI-01 hệ số 20 · giữ + chuyển buổi sáng, ngưỡng 0,05 · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 0,510 | 0,655 [0,610; 0,706] | 1,161 | 0,072 | 5,379 | 13,4% | 1,45 | 4,4 | 1,2 |
| Luật AI-01 hệ số 20 · chia lại theo tỉ lệ mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 0,333 | 0,478 [0,442; 0,519] | 0,984 | 0,072 | 4,530 | 13,4% | 1,48 | 3,9 | 0,0 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · TB7 + nhị thức âm | 0,341 | 0,478 [0,442; 0,520] | 0,957 | 0,068 | 4,664 | 14,9% | 1,46 | 4,1 | 0,0 |
| Luật AI-01 hệ số 40 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · TB7 + Poisson | 0,345 | 0,512 [0,473; 0,554] | 1,099 | 0,084 | 4,844 | 14,4% | 1,52 | 3,6 | 0,0 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm · tỉ lệ kênh `co14_10` | 0,321 | 0,464 [0,429; 0,504] | 0,967 | 0,072 | 4,519 | 13,3% | 1,48 | 3,8 | 0,0 |

### Các phép so định trước (đề xuất trừ cấu hình so sánh, âm = đề xuất tốt hơn)

| So với | Hệ số 1 | Hệ số 3 | Kết luận ở hệ số 3 | Hệ số 10 |
|---|---:|---:|---|---:|
| K1 so với sản phẩm hiện tại | -7,970 [-8,875; -7,147] | -8,069 [-8,973; -7,246] | rõ thấp hơn | -8,416 [-9,325; -7,589] |
| K2 so với AI-02 hiện có (duyệt ngay) | -3,912 [-4,624; -3,308] | -4,013 [-4,723; -3,408] | rõ thấp hơn | -4,367 [-5,076; -3,749] |
| K3 so với tốt nhất không chuyển trong ngày | -0,111 [-0,130; -0,092] | -0,214 [-0,237; -0,189] | rõ thấp hơn | -0,575 [-0,633; -0,522] |
| so với như AI-01 giả định | -0,128 [-0,149; -0,107] | -0,231 [-0,257; -0,205] | rõ thấp hơn | -0,593 [-0,653; -0,539] |
| so với tốt nhất không chia lại mỗi sáng | -0,183 [-0,205; -0,162] | -0,183 [-0,205; -0,162] | rõ thấp hơn | -0,183 [-0,205; -0,161] |
| so với tiết kiệm lượt ghi | trùng đề xuất | | | |
| K5 so với cùng cách, mô hình TB7 + nhị thức âm | -0,013 [-0,019; -0,008] | -0,006 [-0,015; +0,003] | chưa phân biệt được | +0,022 [-0,005; +0,049] |
| K5 phụ: so với cùng cách, TB7 + Poisson | -0,018 [-0,027; -0,008] | -0,040 [-0,063; -0,019] | rõ thấp hơn | -0,120 [-0,203; -0,047] |
| K4 chia tối ưu trừ chia theo tỉ lệ (cùng cách trong ngày) | | -0,006 [-0,009; -0,002] | rõ thấp hơn | |
| K7 đề xuất với tỉ lệ kênh `co14_10` trừ đề xuất với `rw7` | | -0,008 [-0,012; -0,003] | rõ thấp hơn | |

### Theo tình trạng đồng bộ (chi phí hệ số 3)

| Cấu hình | trễ 30 giây | trễ 5 phút | trễ 60 phút | trễ 30 giây + sự cố |
|---|---:|---:|---:|---:|
| Luôn tồn chung | 0,085 | 0,895 | 6,487 | 0,220 |
| Luật AI-01 hệ số 20 · giữ phần qua đêm (như sản phẩm) · không chuyển trong ngày · LightGBM + nhị thức âm | 5,912 | 11,700 | 10,506 | 6,047 |
| Luật AI-01 hệ số 20 · giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có) · không chuyển trong ngày · LightGBM + nhị thức âm | 3,722 | 5,552 | 4,823 | 3,844 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm | 0,092 | 0,681 | 1,784 | 0,187 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 0,064 | 0,393 | 1,303 | 0,128 |
| **Đề xuất trừ sản phẩm hiện tại** | -5,848 [-7,023; -4,800] | -11,307 [-12,543; -10,113] | -9,203 [-10,053; -8,441] | -5,919 [-7,083; -4,876] |

### Theo mức bán của mã (chiếc/ngày, chi phí hệ số 3, chỉ số điểm)

| Cấu hình | 0,2–1 | 1–5 | 5–20 | 20+ |
|---|---:|---:|---:|---:|
| Số mã | 630 | 1275 | 562 | 99 |
| Luôn tồn chung | 2,349 | 2,094 | 1,958 | 1,668 |
| Luật AI-01 hệ số 20 · giữ phần qua đêm (như sản phẩm) · không chuyển trong ngày · LightGBM + nhị thức âm | 7,662 | 9,394 | 10,207 | 5,559 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 2,329 | 1,000 | 0,258 | 0,086 |

### Luôn chia riêng: tách riêng tác dụng của cách giữ phần (chi phí hệ số 3; ở đây không có bán vượt nên chi phí = số giao ít hơn tồn chung)

| Đầu kỳ \ trong ngày | không chuyển trong ngày | chuyển khi một kênh hết | chuyển khi một kênh còn ≤ 1 | chuyển khi một kênh còn ≤ 2 |
|---|---:|---:|---:|---:|
| giữ phần qua đêm (như sản phẩm) | 35,879 | 3,097 | 2,725 | 2,627 |
| giữ + chuyển buổi sáng, ngưỡng 0,05 | 13,334 | 1,953 | 1,728 | 1,647 |
| giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có) | 15,448 | 2,411 | 2,109 | 2,020 |
| giữ + chuyển buổi sáng, ngưỡng 0,5 | 18,436 | 2,850 | 2,502 | 2,408 |
| chia lại theo tỉ lệ mỗi sáng | 3,378 | 1,374 | 1,295 | 1,269 |
| chia lại tối ưu theo dự báo mỗi sáng | 3,099 | 1,334 | 1,270 | 1,250 |

Chênh so với giữ phần qua đêm, không chuyển (cách sản phẩm đang làm khi luôn chia riêng):

- Luôn chia riêng · chia lại theo tỉ lệ mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm: -32,501 [-35,503; -29,848]
- Luôn chia riêng · chia lại tối ưu theo dự báo mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm: -32,780 [-35,810; -30,111]
- Luôn chia riêng · giữ phần qua đêm (như sản phẩm) · chuyển khi một kênh hết · LightGBM + nhị thức âm: -32,782 [-35,810; -30,087]
- Luôn chia riêng · chia lại theo tỉ lệ mỗi sáng · chuyển khi một kênh hết · LightGBM + nhị thức âm: -34,505 [-37,588; -31,746]
- Luôn chia riêng · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh hết · LightGBM + nhị thức âm: -34,545 [-37,638; -31,784]
- Luôn chia riêng · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 1 · LightGBM + nhị thức âm: -34,609 [-37,704; -31,841]
- LightGBM trừ TB7 (cùng chia lại tối ưu theo dự báo mỗi sáng, không chuyển trong ngày): -0,022 [-0,034; -0,011]
- LightGBM trừ TB7 (cùng chia lại tối ưu theo dự báo mỗi sáng, chuyển khi một kênh hết): -0,004 [-0,008; -0,000]
- LightGBM trừ TB7 (cùng giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có), không chuyển trong ngày): -0,003 [-0,069; +0,067]

## Ước lượng tỉ lệ bán của từng kênh (điểm log trên mỗi chiếc, thấp hơn là tốt)

| Bộ | Chia đều | Cộng thẳng 28 ngày | Cách đang dùng `rw7` | Cách chọn trên validation | Chênh (chọn − rw7) |
|---|---:|---:|---:|---:|---:|
| H&M (2 kênh) | 0,6931 | 0,4780 | 0,4525 | `rw3` 0,4442 | — |
| M5 California (4 cửa hàng) | 1,3863 | 1,2890 | 1,2901 | `co14_30` 1,2853 | — |
| M5 Texas (3 cửa hàng) | 1,0986 | 1,0603 | 1,0571 | `co7_10` 1,0522 | — |
| M5 Wisconsin (3 cửa hàng) | 1,0986 | 1,0234 | 1,0217 | `co14_10` 1,0182 | — |
