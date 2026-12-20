# Kết quả AI-02 trên tập test (chạy một lần sau khi khoá protocol)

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

## H&M (2 kênh): 8505 mã, 4637 cụm, 56 ngày

### Chi phí trung bình 24 điều kiện

| Cấu hình | Hệ số 1 | Hệ số 3 | Hệ số 10 | Bán vượt / 1000 | Bị chặn khi kho còn / 1000 | Ngày chia riêng | Lượt ghi / đơn | Chuyển trong ngày / 100 mã-ngày | Chuyển buổi sáng / 100 mã-ngày |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| Luôn tồn chung | 0,255 | 0,765 [0,712; 0,819] | 2,549 | 0,255 | 0,000 | 0,0% | 0,91 | 0,0 | 0,0 |
| **Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm** | 0,080 | 0,137 [0,126; 0,148] | 0,334 | 0,028 | 1,823 | 9,9% | 0,75 | 0,5 | 0,0 |
| Luật AI-01 hệ số 20 · giữ phần qua đêm (như sản phẩm) · không chuyển trong ngày · LightGBM + nhị thức âm | 5,844 | 5,934 [5,232; 6,675] | 6,247 | 0,045 | 17,274 | 5,4% | 0,79 | 0,0 | 0,0 |
| Luật AI-01 hệ số 20 · giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có) · không chuyển trong ngày · LightGBM + nhị thức âm | 2,818 | 2,907 [2,422; 3,437] | 3,218 | 0,044 | 11,525 | 5,3% | 0,80 | 0,0 | 0,3 |
| Luật AI-01 hệ số 20 · chia lại theo tỉ lệ mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm | 0,142 | 0,231 [0,214; 0,250] | 0,544 | 0,045 | 3,822 | 5,3% | 0,82 | 0,0 | 0,0 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm | 0,133 | 0,222 [0,205; 0,241] | 0,535 | 0,045 | 3,252 | 5,3% | 0,82 | 0,0 | 0,0 |
| Luật AI-01 hệ số 20 · giữ + chuyển buổi sáng, ngưỡng 0,05 · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 0,147 | 0,203 [0,190; 0,217] | 0,401 | 0,028 | 2,360 | 9,9% | 0,70 | 0,7 | 0,3 |
| Luật AI-01 hệ số 20 · chia lại theo tỉ lệ mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 0,085 | 0,141 [0,130; 0,152] | 0,338 | 0,028 | 1,872 | 9,9% | 0,75 | 0,6 | 0,0 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · TB7 + nhị thức âm | 0,083 | 0,138 [0,127; 0,149] | 0,332 | 0,028 | 1,799 | 10,1% | 0,75 | 0,6 | 0,0 |
| Luật AI-01 hệ số 40 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · TB7 + Poisson | 0,086 | 0,149 [0,136; 0,161] | 0,369 | 0,031 | 1,900 | 10,7% | 0,76 | 0,6 | 0,0 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm · tỉ lệ kênh `rw3` | 0,079 | 0,136 [0,126; 0,147] | 0,337 | 0,029 | 1,760 | 9,9% | 0,76 | 0,5 | 0,0 |

### Các phép so định trước (đề xuất trừ cấu hình so sánh, âm = đề xuất tốt hơn)

| So với | Hệ số 1 | Hệ số 3 | Kết luận ở hệ số 3 | Hệ số 10 |
|---|---:|---:|---|---:|
| K1 so với sản phẩm hiện tại | -5,764 [-6,505; -5,060] | -5,797 [-6,538; -5,094] | rõ thấp hơn | -5,913 [-6,656; -5,204] |
| K2 so với AI-02 hiện có (duyệt ngay) | -2,738 [-3,263; -2,255] | -2,770 [-3,297; -2,284] | rõ thấp hơn | -2,885 [-3,416; -2,397] |
| K3 so với tốt nhất không chuyển trong ngày | -0,053 [-0,066; -0,043] | -0,086 [-0,099; -0,075] | rõ thấp hơn | -0,201 [-0,222; -0,181] |
| so với như AI-01 giả định | -0,061 [-0,074; -0,052] | -0,095 [-0,108; -0,083] | rõ thấp hơn | -0,211 [-0,232; -0,190] |
| so với tốt nhất không chia lại mỗi sáng | -0,066 [-0,075; -0,058] | -0,066 [-0,075; -0,058] | rõ thấp hơn | -0,067 [-0,075; -0,059] |
| so với tiết kiệm lượt ghi | trùng đề xuất | | | |
| K5 so với cùng cách, mô hình TB7 + nhị thức âm | -0,002 [-0,004; -0,001] | -0,001 [-0,004; +0,002] | chưa phân biệt được | +0,002 [-0,007; +0,010] |
| K5 phụ: so với cùng cách, TB7 + Poisson | -0,005 [-0,009; -0,001] | -0,012 [-0,019; -0,005] | rõ thấp hơn | -0,035 [-0,059; -0,012] |
| K4 chia tối ưu trừ chia theo tỉ lệ (cùng cách trong ngày) | | -0,004 [-0,005; -0,003] | rõ thấp hơn | |
| K7 đề xuất với tỉ lệ kênh `rw3` trừ đề xuất với `rw7` | | -0,000 [-0,003; +0,002] | chưa phân biệt được | |

### Theo tình trạng đồng bộ (chi phí hệ số 3)

| Cấu hình | trễ 30 giây | trễ 5 phút | trễ 60 phút | trễ 30 giây + sự cố |
|---|---:|---:|---:|---:|
| Luôn tồn chung | 0,036 | 0,357 | 2,554 | 0,112 |
| Luật AI-01 hệ số 20 · giữ phần qua đêm (như sản phẩm) · không chuyển trong ngày · LightGBM + nhị thức âm | 3,192 | 6,060 | 11,237 | 3,247 |
| Luật AI-01 hệ số 20 · giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có) · không chuyển trong ngày · LightGBM + nhị thức âm | 1,497 | 2,675 | 5,910 | 1,545 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm | 0,034 | 0,231 | 0,542 | 0,081 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 0,024 | 0,107 | 0,365 | 0,051 |
| **Đề xuất trừ sản phẩm hiện tại** | -3,168 [-3,774; -2,663] | -5,952 [-6,814; -5,200] | -10,872 [-12,328; -9,508] | -3,195 [-3,802; -2,685] |

### Theo mức bán của mã (chiếc/ngày, chi phí hệ số 3, chỉ số điểm)

| Cấu hình | 0,2–1 | 1–5 | 5–20 | 20+ |
|---|---:|---:|---:|---:|
| Số mã | 2577 | 3476 | 2123 | 329 |
| Luôn tồn chung | 0,787 | 0,768 | 0,721 | 0,857 |
| Luật AI-01 hệ số 20 · giữ phần qua đêm (như sản phẩm) · không chuyển trong ngày · LightGBM + nhị thức âm | 3,024 | 4,815 | 6,544 | 6,966 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 0,492 | 0,204 | 0,085 | 0,053 |

### Luôn chia riêng: tách riêng tác dụng của cách giữ phần (chi phí hệ số 3; ở đây không có bán vượt nên chi phí = số giao ít hơn tồn chung)

| Đầu kỳ \ trong ngày | không chuyển trong ngày | chuyển khi một kênh hết | chuyển khi một kênh còn ≤ 1 | chuyển khi một kênh còn ≤ 2 |
|---|---:|---:|---:|---:|
| giữ phần qua đêm (như sản phẩm) | 59,245 | 2,698 | 2,452 | 2,377 |
| giữ + chuyển buổi sáng, ngưỡng 0,05 | 22,694 | 1,172 | 1,015 | 0,950 |
| giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có) | 24,905 | 1,543 | 1,335 | 1,265 |
| giữ + chuyển buổi sáng, ngưỡng 0,5 | 27,829 | 1,703 | 1,469 | 1,396 |
| chia lại theo tỉ lệ mỗi sáng | 1,374 | 0,643 | 0,626 | 0,619 |
| chia lại tối ưu theo dự báo mỗi sáng | 1,260 | 0,625 | 0,613 | 0,608 |

Chênh so với giữ phần qua đêm, không chuyển (cách sản phẩm đang làm khi luôn chia riêng):

- Luôn chia riêng · chia lại theo tỉ lệ mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm: -57,871 [-62,016; -54,090]
- Luôn chia riêng · chia lại tối ưu theo dự báo mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm: -57,985 [-62,138; -54,193]
- Luôn chia riêng · giữ phần qua đêm (như sản phẩm) · chuyển khi một kênh hết · LightGBM + nhị thức âm: -56,547 [-60,456; -52,896]
- Luôn chia riêng · chia lại theo tỉ lệ mỗi sáng · chuyển khi một kênh hết · LightGBM + nhị thức âm: -58,601 [-62,776; -54,795]
- Luôn chia riêng · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh hết · LightGBM + nhị thức âm: -58,620 [-62,795; -54,811]
- Luôn chia riêng · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 1 · LightGBM + nhị thức âm: -58,632 [-62,807; -54,823]
- LightGBM trừ TB7 (cùng chia lại tối ưu theo dự báo mỗi sáng, không chuyển trong ngày): -0,012 [-0,016; -0,007]
- LightGBM trừ TB7 (cùng chia lại tối ưu theo dự báo mỗi sáng, chuyển khi một kênh hết): -0,002 [-0,002; -0,001]
- LightGBM trừ TB7 (cùng giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có), không chuyển trong ngày): +0,154 [+0,109; +0,200]

## M5 California (4 cửa hàng): 2473 mã, 2473 cụm, 28 ngày

### Chi phí trung bình 24 điều kiện

| Cấu hình | Hệ số 1 | Hệ số 3 | Hệ số 10 | Bán vượt / 1000 | Bị chặn khi kho còn / 1000 | Ngày chia riêng | Lượt ghi / đơn | Chuyển trong ngày / 100 mã-ngày | Chuyển buổi sáng / 100 mã-ngày |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| Luôn tồn chung | 0,762 | 2,285 [2,208; 2,365] | 7,618 | 0,762 | 0,000 | 0,0% | 2,69 | 0,0 | 0,0 |
| **Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm** | 0,436 | 0,554 [0,512; 0,598] | 0,966 | 0,059 | 6,922 | 16,1% | 2,11 | 7,0 | 0,0 |
| Luật AI-01 hệ số 20 · giữ phần qua đêm (như sản phẩm) · không chuyển trong ngày · LightGBM + nhị thức âm | 9,593 | 9,839 [9,104; 10,674] | 10,701 | 0,123 | 22,196 | 9,3% | 2,33 | 0,0 | 0,0 |
| Luật AI-01 hệ số 20 · giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có) · không chuyển trong ngày · LightGBM + nhị thức âm | 5,315 | 5,564 [5,035; 6,145] | 6,433 | 0,124 | 16,412 | 9,1% | 2,34 | 0,0 | 1,8 |
| Luật AI-01 hệ số 20 · chia lại theo tỉ lệ mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm | 0,553 | 0,802 [0,746; 0,862] | 1,673 | 0,124 | 8,004 | 8,9% | 2,37 | 0,0 | 0,0 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm | 0,521 | 0,770 [0,716; 0,826] | 1,642 | 0,125 | 7,422 | 8,9% | 2,36 | 0,0 | 0,0 |
| Luật AI-01 hệ số 20 · giữ + chuyển buổi sáng, ngưỡng 0,05 · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 0,751 | 0,868 [0,806; 0,932] | 1,277 | 0,058 | 8,591 | 16,1% | 2,07 | 8,2 | 1,9 |
| Luật AI-01 hệ số 20 · chia lại theo tỉ lệ mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 0,449 | 0,566 [0,524; 0,611] | 0,978 | 0,059 | 6,922 | 16,1% | 2,11 | 7,3 | 0,0 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · TB7 + nhị thức âm | 0,464 | 0,576 [0,534; 0,622] | 0,969 | 0,056 | 7,169 | 17,9% | 2,07 | 7,8 | 0,0 |
| Luật AI-01 hệ số 40 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · TB7 + Poisson | 0,430 | 0,580 [0,535; 0,630] | 1,107 | 0,075 | 7,430 | 16,8% | 2,15 | 6,3 | 0,0 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm · tỉ lệ kênh `co14_30` | 0,423 | 0,540 [0,500; 0,584] | 0,949 | 0,058 | 6,865 | 16,1% | 2,11 | 7,1 | 0,0 |

### Các phép so định trước (đề xuất trừ cấu hình so sánh, âm = đề xuất tốt hơn)

| So với | Hệ số 1 | Hệ số 3 | Kết luận ở hệ số 3 | Hệ số 10 |
|---|---:|---:|---|---:|
| K1 so với sản phẩm hiện tại | -9,156 [-9,970; -8,443] | -9,285 [-10,095; -8,567] | rõ thấp hơn | -9,735 [-10,553; -9,003] |
| K2 so với AI-02 hiện có (duyệt ngay) | -4,879 [-5,450; -4,358] | -5,010 [-5,581; -4,485] | rõ thấp hơn | -5,467 [-6,047; -4,941] |
| K3 so với tốt nhất không chuyển trong ngày | -0,085 [-0,102; -0,068] | -0,216 [-0,241; -0,193] | rõ thấp hơn | -0,676 [-0,742; -0,619] |
| so với như AI-01 giả định | -0,117 [-0,139; -0,097] | -0,248 [-0,278; -0,223] | rõ thấp hơn | -0,707 [-0,776; -0,648] |
| so với tốt nhất không chia lại mỗi sáng | -0,315 [-0,345; -0,287] | -0,314 [-0,344; -0,286] | rõ thấp hơn | -0,311 [-0,341; -0,283] |
| so với tiết kiệm lượt ghi | trùng đề xuất | | | |
| K5 so với cùng cách, mô hình TB7 + nhị thức âm | -0,028 [-0,034; -0,022] | -0,022 [-0,032; -0,014] | rõ thấp hơn | -0,003 [-0,031; +0,021] |
| K5 phụ: so với cùng cách, TB7 + Poisson | +0,007 [-0,005; +0,018] | -0,026 [-0,052; -0,003] | rõ thấp hơn | -0,141 [-0,222; -0,068] |
| K4 chia tối ưu trừ chia theo tỉ lệ (cùng cách trong ngày) | | -0,013 [-0,017; -0,008] | rõ thấp hơn | |
| K7 đề xuất với tỉ lệ kênh `co14_30` trừ đề xuất với `rw7` | | -0,014 [-0,019; -0,009] | rõ thấp hơn | |

### Theo tình trạng đồng bộ (chi phí hệ số 3)

| Cấu hình | trễ 30 giây | trễ 5 phút | trễ 60 phút | trễ 30 giây + sự cố |
|---|---:|---:|---:|---:|
| Luôn tồn chung | 0,118 | 1,100 | 7,701 | 0,223 |
| Luật AI-01 hệ số 20 · giữ phần qua đêm (như sản phẩm) · không chuyển trong ngày · LightGBM + nhị thức âm | 6,387 | 14,811 | 11,674 | 6,484 |
| Luật AI-01 hệ số 20 · giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có) · không chuyển trong ngày · LightGBM + nhị thức âm | 4,615 | 7,562 | 5,369 | 4,709 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm | 0,123 | 0,788 | 1,979 | 0,190 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 0,083 | 0,481 | 1,521 | 0,130 |
| **Đề xuất trừ sản phẩm hiện tại** | -6,303 [-7,351; -5,394] | -14,330 [-15,662; -13,060] | -10,153 [-11,033; -9,295] | -6,354 [-7,406; -5,438] |

### Theo mức bán của mã (chiếc/ngày, chi phí hệ số 3, chỉ số điểm)

| Cấu hình | 0,2–1 | 1–5 | 5–20 | 20+ |
|---|---:|---:|---:|---:|
| Số mã | 240 | 1325 | 755 | 153 |
| Luôn tồn chung | 2,419 | 2,229 | 2,204 | 2,423 |
| Luật AI-01 hệ số 20 · giữ phần qua đêm (như sản phẩm) · không chuyển trong ngày · LightGBM + nhị thức âm | 8,095 | 12,009 | 11,693 | 6,026 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 2,140 | 1,219 | 0,446 | 0,133 |

### Luôn chia riêng: tách riêng tác dụng của cách giữ phần (chi phí hệ số 3; ở đây không có bán vượt nên chi phí = số giao ít hơn tồn chung)

| Đầu kỳ \ trong ngày | không chuyển trong ngày | chuyển khi một kênh hết | chuyển khi một kênh còn ≤ 1 | chuyển khi một kênh còn ≤ 2 |
|---|---:|---:|---:|---:|
| giữ phần qua đêm (như sản phẩm) | 36,635 | 3,461 | 3,042 | 2,922 |
| giữ + chuyển buổi sáng, ngưỡng 0,05 | 13,503 | 2,180 | 1,914 | 1,814 |
| giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có) | 15,571 | 2,493 | 2,138 | 2,025 |
| giữ + chuyển buổi sáng, ngưỡng 0,5 | 18,110 | 2,779 | 2,384 | 2,268 |
| chia lại theo tỉ lệ mỗi sáng | 4,153 | 1,493 | 1,385 | 1,349 |
| chia lại tối ưu theo dự báo mỗi sáng | 3,786 | 1,440 | 1,353 | 1,322 |

Chênh so với giữ phần qua đêm, không chuyển (cách sản phẩm đang làm khi luôn chia riêng):

- Luôn chia riêng · chia lại theo tỉ lệ mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm: -32,482 [-35,080; -30,098]
- Luôn chia riêng · chia lại tối ưu theo dự báo mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm: -32,849 [-35,476; -30,448]
- Luôn chia riêng · giữ phần qua đêm (như sản phẩm) · chuyển khi một kênh hết · LightGBM + nhị thức âm: -33,174 [-35,847; -30,709]
- Luôn chia riêng · chia lại theo tỉ lệ mỗi sáng · chuyển khi một kênh hết · LightGBM + nhị thức âm: -35,142 [-37,882; -32,599]
- Luôn chia riêng · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh hết · LightGBM + nhị thức âm: -35,195 [-37,937; -32,656]
- Luôn chia riêng · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 1 · LightGBM + nhị thức âm: -35,282 [-38,026; -32,736]
- LightGBM trừ TB7 (cùng chia lại tối ưu theo dự báo mỗi sáng, không chuyển trong ngày): -0,039 [-0,050; -0,027]
- LightGBM trừ TB7 (cùng chia lại tối ưu theo dự báo mỗi sáng, chuyển khi một kênh hết): -0,008 [-0,011; -0,005]
- LightGBM trừ TB7 (cùng giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có), không chuyển trong ngày): +0,054 [+0,003; +0,109]

## M5 Texas (3 cửa hàng): 2577 mã, 2577 cụm, 28 ngày

### Chi phí trung bình 24 điều kiện

| Cấu hình | Hệ số 1 | Hệ số 3 | Hệ số 10 | Bán vượt / 1000 | Bị chặn khi kho còn / 1000 | Ngày chia riêng | Lượt ghi / đơn | Chuyển trong ngày / 100 mã-ngày | Chuyển buổi sáng / 100 mã-ngày |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| Luôn tồn chung | 0,694 | 2,083 [1,983; 2,193] | 6,945 | 0,694 | 0,000 | 0,0% | 1,83 | 0,0 | 0,0 |
| **Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm** | 0,407 | 0,582 [0,526; 0,644] | 1,195 | 0,088 | 4,895 | 11,8% | 1,47 | 3,7 | 0,0 |
| Luật AI-01 hệ số 20 · giữ phần qua đêm (như sản phẩm) · không chuyển trong ngày · LightGBM + nhị thức âm | 8,131 | 8,404 [7,559; 9,369] | 9,359 | 0,136 | 18,011 | 7,3% | 1,58 | 0,0 | 0,0 |
| Luật AI-01 hệ số 20 · giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có) · không chuyển trong ngày · LightGBM + nhị thức âm | 4,187 | 4,463 [3,876; 5,151] | 5,429 | 0,138 | 12,748 | 7,1% | 1,59 | 0,0 | 1,0 |
| Luật AI-01 hệ số 20 · chia lại theo tỉ lệ mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm | 0,515 | 0,793 [0,722; 0,870] | 1,766 | 0,139 | 5,993 | 7,0% | 1,61 | 0,0 | 0,0 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm | 0,502 | 0,781 [0,711; 0,857] | 1,754 | 0,139 | 5,830 | 7,0% | 1,61 | 0,0 | 0,0 |
| Luật AI-01 hệ số 20 · giữ + chuyển buổi sáng, ngưỡng 0,05 · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 0,586 | 0,761 [0,694; 0,832] | 1,373 | 0,087 | 5,501 | 11,8% | 1,43 | 4,3 | 1,0 |
| Luật AI-01 hệ số 20 · chia lại theo tỉ lệ mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 0,412 | 0,587 [0,530; 0,650] | 1,200 | 0,088 | 4,889 | 11,8% | 1,47 | 3,8 | 0,0 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · TB7 + nhị thức âm | 0,434 | 0,595 [0,538; 0,658] | 1,159 | 0,081 | 5,154 | 13,6% | 1,44 | 4,2 | 0,0 |
| Luật AI-01 hệ số 40 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · TB7 + Poisson | 0,428 | 0,604 [0,545; 0,670] | 1,221 | 0,088 | 5,462 | 12,9% | 1,49 | 3,6 | 0,0 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm · tỉ lệ kênh `co7_10` | 0,392 | 0,568 [0,514; 0,629] | 1,186 | 0,088 | 4,847 | 11,8% | 1,46 | 3,7 | 0,0 |

### Các phép so định trước (đề xuất trừ cấu hình so sánh, âm = đề xuất tốt hơn)

| So với | Hệ số 1 | Hệ số 3 | Kết luận ở hệ số 3 | Hệ số 10 |
|---|---:|---:|---|---:|
| K1 so với sản phẩm hiện tại | -7,724 [-8,661; -6,896] | -7,822 [-8,762; -6,992] | rõ thấp hơn | -8,164 [-9,106; -7,321] |
| K2 so với AI-02 hiện có (duyệt ngay) | -3,781 [-4,446; -3,202] | -3,881 [-4,548; -3,300] | rõ thấp hơn | -4,234 [-4,909; -3,651] |
| K3 so với tốt nhất không chuyển trong ngày | -0,096 [-0,113; -0,079] | -0,199 [-0,226; -0,174] | rõ thấp hơn | -0,559 [-0,634; -0,497] |
| so với như AI-01 giả định | -0,108 [-0,127; -0,091] | -0,211 [-0,239; -0,186] | rõ thấp hơn | -0,571 [-0,646; -0,508] |
| so với tốt nhất không chia lại mỗi sáng | -0,179 [-0,202; -0,159] | -0,179 [-0,202; -0,158] | rõ thấp hơn | -0,178 [-0,202; -0,156] |
| so với tiết kiệm lượt ghi | trùng đề xuất | | | |
| K5 so với cùng cách, mô hình TB7 + nhị thức âm | -0,027 [-0,037; -0,017] | -0,013 [-0,026; -0,002] | rõ thấp hơn | +0,036 [+0,007; +0,066] |
| K5 phụ: so với cùng cách, TB7 + Poisson | -0,021 [-0,033; -0,009] | -0,022 [-0,038; -0,005] | rõ thấp hơn | -0,026 [-0,074; +0,022] |
| K4 chia tối ưu trừ chia theo tỉ lệ (cùng cách trong ngày) | | -0,005 [-0,008; -0,002] | rõ thấp hơn | |
| K7 đề xuất với tỉ lệ kênh `co7_10` trừ đề xuất với `rw7` | | -0,014 [-0,020; -0,008] | rõ thấp hơn | |

### Theo tình trạng đồng bộ (chi phí hệ số 3)

| Cấu hình | trễ 30 giây | trễ 5 phút | trễ 60 phút | trễ 30 giây + sự cố |
|---|---:|---:|---:|---:|
| Luôn tồn chung | 0,093 | 0,970 | 7,068 | 0,202 |
| Luật AI-01 hệ số 20 · giữ phần qua đêm (như sản phẩm) · không chuyển trong ngày · LightGBM + nhị thức âm | 5,182 | 10,566 | 12,515 | 5,352 |
| Luật AI-01 hệ số 20 · giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có) · không chuyển trong ngày · LightGBM + nhị thức âm | 3,525 | 5,011 | 5,641 | 3,678 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm | 0,094 | 0,692 | 2,166 | 0,170 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 0,069 | 0,446 | 1,686 | 0,126 |
| **Đề xuất trừ sản phẩm hiện tại** | -5,113 [-6,131; -4,164] | -10,120 [-11,455; -8,962] | -10,829 [-12,134; -9,707] | -5,226 [-6,246; -4,283] |

### Theo mức bán của mã (chiếc/ngày, chi phí hệ số 3, chỉ số điểm)

| Cấu hình | 0,2–1 | 1–5 | 5–20 | 20+ |
|---|---:|---:|---:|---:|
| Số mã | 674 | 1402 | 420 | 81 |
| Luôn tồn chung | 2,309 | 1,956 | 2,084 | 2,180 |
| Luật AI-01 hệ số 20 · giữ phần qua đêm (như sản phẩm) · không chuyển trong ngày · LightGBM + nhị thức âm | 7,900 | 9,417 | 10,646 | 4,465 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 2,154 | 1,080 | 0,333 | 0,085 |

### Luôn chia riêng: tách riêng tác dụng của cách giữ phần (chi phí hệ số 3; ở đây không có bán vượt nên chi phí = số giao ít hơn tồn chung)

| Đầu kỳ \ trong ngày | không chuyển trong ngày | chuyển khi một kênh hết | chuyển khi một kênh còn ≤ 1 | chuyển khi một kênh còn ≤ 2 |
|---|---:|---:|---:|---:|
| giữ phần qua đêm (như sản phẩm) | 37,314 | 4,110 | 3,705 | 3,602 |
| giữ + chuyển buổi sáng, ngưỡng 0,05 | 13,044 | 2,380 | 2,110 | 2,019 |
| giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có) | 15,784 | 3,101 | 2,748 | 2,652 |
| giữ + chuyển buổi sáng, ngưỡng 0,5 | 19,425 | 3,774 | 3,388 | 3,289 |
| chia lại theo tỉ lệ mỗi sáng | 4,631 | 1,903 | 1,799 | 1,769 |
| chia lại tối ưu theo dự báo mỗi sáng | 4,343 | 1,859 | 1,775 | 1,750 |

Chênh so với giữ phần qua đêm, không chuyển (cách sản phẩm đang làm khi luôn chia riêng):

- Luôn chia riêng · chia lại theo tỉ lệ mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm: -32,683 [-36,043; -29,760]
- Luôn chia riêng · chia lại tối ưu theo dự báo mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm: -32,971 [-36,396; -29,999]
- Luôn chia riêng · giữ phần qua đêm (như sản phẩm) · chuyển khi một kênh hết · LightGBM + nhị thức âm: -33,204 [-36,752; -30,167]
- Luôn chia riêng · chia lại theo tỉ lệ mỗi sáng · chuyển khi một kênh hết · LightGBM + nhị thức âm: -35,411 [-39,054; -32,276]
- Luôn chia riêng · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh hết · LightGBM + nhị thức âm: -35,456 [-39,099; -32,316]
- Luôn chia riêng · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 1 · LightGBM + nhị thức âm: -35,539 [-39,198; -32,402]
- LightGBM trừ TB7 (cùng chia lại tối ưu theo dự báo mỗi sáng, không chuyển trong ngày): -0,039 [-0,052; -0,026]
- LightGBM trừ TB7 (cùng chia lại tối ưu theo dự báo mỗi sáng, chuyển khi một kênh hết): -0,007 [-0,011; -0,003]
- LightGBM trừ TB7 (cùng giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có), không chuyển trong ngày): +0,192 [+0,125; +0,261]

## M5 Wisconsin (3 cửa hàng): 2566 mã, 2566 cụm, 28 ngày

### Chi phí trung bình 24 điều kiện

| Cấu hình | Hệ số 1 | Hệ số 3 | Hệ số 10 | Bán vượt / 1000 | Bị chặn khi kho còn / 1000 | Ngày chia riêng | Lượt ghi / đơn | Chuyển trong ngày / 100 mã-ngày | Chuyển buổi sáng / 100 mã-ngày |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| Luôn tồn chung | 0,650 | 1,951 [1,874; 2,027] | 6,502 | 0,650 | 0,000 | 0,0% | 1,83 | 0,0 | 0,0 |
| **Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm** | 0,339 | 0,490 [0,453; 0,532] | 1,018 | 0,075 | 4,507 | 12,5% | 1,48 | 3,8 | 0,0 |
| Luật AI-01 hệ số 20 · giữ phần qua đêm (như sản phẩm) · không chuyển trong ngày · LightGBM + nhị thức âm | 6,879 | 7,123 [6,570; 7,746] | 7,977 | 0,122 | 16,914 | 7,6% | 1,60 | 0,0 | 0,0 |
| Luật AI-01 hệ số 20 · giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có) · không chuyển trong ngày · LightGBM + nhị thức âm | 3,454 | 3,702 [3,326; 4,123] | 4,570 | 0,124 | 12,025 | 7,4% | 1,60 | 0,0 | 1,1 |
| Luật AI-01 hệ số 20 · chia lại theo tỉ lệ mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm | 0,468 | 0,720 [0,671; 0,776] | 1,603 | 0,126 | 6,050 | 7,3% | 1,62 | 0,0 | 0,0 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm | 0,457 | 0,710 [0,663; 0,763] | 1,593 | 0,126 | 5,634 | 7,3% | 1,62 | 0,0 | 0,0 |
| Luật AI-01 hệ số 20 · giữ + chuyển buổi sáng, ngưỡng 0,05 · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 0,503 | 0,654 [0,609; 0,705] | 1,183 | 0,076 | 5,378 | 12,5% | 1,45 | 4,5 | 1,1 |
| Luật AI-01 hệ số 20 · chia lại theo tỉ lệ mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 0,343 | 0,494 [0,456; 0,535] | 1,022 | 0,075 | 4,517 | 12,5% | 1,48 | 4,0 | 0,0 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · TB7 + nhị thức âm | 0,353 | 0,494 [0,458; 0,536] | 0,988 | 0,071 | 4,655 | 13,8% | 1,47 | 4,2 | 0,0 |
| Luật AI-01 hệ số 40 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · TB7 + Poisson | 0,364 | 0,527 [0,489; 0,569] | 1,096 | 0,081 | 4,974 | 13,2% | 1,52 | 3,7 | 0,0 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm · tỉ lệ kênh `co14_10` | 0,334 | 0,485 [0,449; 0,527] | 1,016 | 0,076 | 4,488 | 12,5% | 1,48 | 3,9 | 0,0 |

### Các phép so định trước (đề xuất trừ cấu hình so sánh, âm = đề xuất tốt hơn)

| So với | Hệ số 1 | Hệ số 3 | Kết luận ở hệ số 3 | Hệ số 10 |
|---|---:|---:|---|---:|
| K1 so với sản phẩm hiện tại | -6,540 [-7,154; -5,994] | -6,633 [-7,247; -6,086] | rõ thấp hơn | -6,959 [-7,569; -6,405] |
| K2 so với AI-02 hiện có (duyệt ngay) | -3,114 [-3,518; -2,734] | -3,211 [-3,617; -2,835] | rõ thấp hơn | -3,552 [-3,960; -3,171] |
| K3 so với tốt nhất không chuyển trong ngày | -0,118 [-0,137; -0,099] | -0,219 [-0,245; -0,196] | rõ thấp hơn | -0,574 [-0,634; -0,518] |
| so với như AI-01 giả định | -0,129 [-0,150; -0,110] | -0,230 [-0,257; -0,206] | rõ thấp hơn | -0,585 [-0,645; -0,528] |
| so với tốt nhất không chia lại mỗi sáng | -0,163 [-0,181; -0,148] | -0,164 [-0,182; -0,148] | rõ thấp hơn | -0,164 [-0,183; -0,147] |
| so với tiết kiệm lượt ghi | trùng đề xuất | | | |
| K5 so với cùng cách, mô hình TB7 + nhị thức âm | -0,014 [-0,019; -0,009] | -0,004 [-0,013; +0,005] | chưa phân biệt được | +0,030 [+0,003; +0,057] |
| K5 phụ: so với cùng cách, TB7 + Poisson | -0,025 [-0,033; -0,017] | -0,037 [-0,055; -0,020] | rõ thấp hơn | -0,078 [-0,138; -0,020] |
| K4 chia tối ưu trừ chia theo tỉ lệ (cùng cách trong ngày) | | -0,003 [-0,007; -0,000] | rõ thấp hơn | |
| K7 đề xuất với tỉ lệ kênh `co14_10` trừ đề xuất với `rw7` | | -0,005 [-0,009; -0,001] | rõ thấp hơn | |

### Theo tình trạng đồng bộ (chi phí hệ số 3)

| Cấu hình | trễ 30 giây | trễ 5 phút | trễ 60 phút | trễ 30 giây + sự cố |
|---|---:|---:|---:|---:|
| Luôn tồn chung | 0,099 | 0,891 | 6,583 | 0,229 |
| Luật AI-01 hệ số 20 · giữ phần qua đêm (như sản phẩm) · không chuyển trong ngày · LightGBM + nhị thức âm | 4,518 | 9,974 | 9,393 | 4,607 |
| Luật AI-01 hệ số 20 · giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có) · không chuyển trong ngày · LightGBM + nhị thức âm | 2,979 | 4,684 | 4,073 | 3,070 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm | 0,112 | 0,692 | 1,826 | 0,208 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 0,074 | 0,404 | 1,331 | 0,152 |
| **Đề xuất trừ sản phẩm hiện tại** | -4,444 [-5,250; -3,709] | -9,570 [-10,613; -8,628] | -8,063 [-8,711; -7,491] | -4,455 [-5,256; -3,725] |

### Theo mức bán của mã (chiếc/ngày, chi phí hệ số 3, chỉ số điểm)

| Cấu hình | 0,2–1 | 1–5 | 5–20 | 20+ |
|---|---:|---:|---:|---:|
| Số mã | 630 | 1275 | 562 | 99 |
| Luôn tồn chung | 2,327 | 2,029 | 1,811 | 2,019 |
| Luật AI-01 hệ số 20 · giữ phần qua đêm (như sản phẩm) · không chuyển trong ngày · LightGBM + nhị thức âm | 7,060 | 8,750 | 8,225 | 4,134 |
| Luật AI-01 hệ số 20 · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 2 · LightGBM + nhị thức âm | 2,163 | 0,940 | 0,315 | 0,093 |

### Luôn chia riêng: tách riêng tác dụng của cách giữ phần (chi phí hệ số 3; ở đây không có bán vượt nên chi phí = số giao ít hơn tồn chung)

| Đầu kỳ \ trong ngày | không chuyển trong ngày | chuyển khi một kênh hết | chuyển khi một kênh còn ≤ 1 | chuyển khi một kênh còn ≤ 2 |
|---|---:|---:|---:|---:|
| giữ phần qua đêm (như sản phẩm) | 31,303 | 3,297 | 2,965 | 2,880 |
| giữ + chuyển buổi sáng, ngưỡng 0,05 | 10,922 | 2,053 | 1,855 | 1,786 |
| giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có) | 13,078 | 2,618 | 2,354 | 2,281 |
| giữ + chuyển buổi sáng, ngưỡng 0,5 | 15,864 | 3,100 | 2,806 | 2,726 |
| chia lại theo tỉ lệ mỗi sáng | 3,366 | 1,510 | 1,440 | 1,417 |
| chia lại tối ưu theo dự báo mỗi sáng | 3,219 | 1,493 | 1,435 | 1,416 |

Chênh so với giữ phần qua đêm, không chuyển (cách sản phẩm đang làm khi luôn chia riêng):

- Luôn chia riêng · chia lại theo tỉ lệ mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm: -27,937 [-30,399; -25,687]
- Luôn chia riêng · chia lại tối ưu theo dự báo mỗi sáng · không chuyển trong ngày · LightGBM + nhị thức âm: -28,084 [-30,550; -25,820]
- Luôn chia riêng · giữ phần qua đêm (như sản phẩm) · chuyển khi một kênh hết · LightGBM + nhị thức âm: -28,007 [-30,448; -25,780]
- Luôn chia riêng · chia lại theo tỉ lệ mỗi sáng · chuyển khi một kênh hết · LightGBM + nhị thức âm: -29,793 [-32,302; -27,474]
- Luôn chia riêng · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh hết · LightGBM + nhị thức âm: -29,810 [-32,329; -27,491]
- Luôn chia riêng · chia lại tối ưu theo dự báo mỗi sáng · chuyển khi một kênh còn ≤ 1 · LightGBM + nhị thức âm: -29,868 [-32,389; -27,546]
- LightGBM trừ TB7 (cùng chia lại tối ưu theo dự báo mỗi sáng, không chuyển trong ngày): -0,025 [-0,037; -0,015]
- LightGBM trừ TB7 (cùng chia lại tối ưu theo dự báo mỗi sáng, chuyển khi một kênh hết): -0,004 [-0,007; -0,001]
- LightGBM trừ TB7 (cùng giữ + chuyển buổi sáng, ngưỡng 0,25 (AI-02 hiện có), không chuyển trong ngày): +0,113 [+0,056; +0,171]

## Ước lượng tỉ lệ bán của từng kênh (điểm log trên mỗi chiếc, thấp hơn là tốt)

| Bộ | Chia đều | Cộng thẳng 28 ngày | Cách đang dùng `rw7` | Cách chọn trên validation | Chênh (chọn − rw7) |
|---|---:|---:|---:|---:|---:|
| H&M (2 kênh) | 0,6931 | 0,4244 | 0,4120 | `rw3` 0,4132 | +0,0012 [+0,0004; +0,0021] |
| M5 California (4 cửa hàng) | 1,3863 | 1,3047 | 1,3054 | `co14_30` 1,2988 | -0,0066 [-0,0075; -0,0058] |
| M5 Texas (3 cửa hàng) | 1,0986 | 1,0703 | 1,0674 | `co7_10` 1,0608 | -0,0067 [-0,0076; -0,0059] |
| M5 Wisconsin (3 cửa hàng) | 1,0986 | 1,0250 | 1,0255 | `co14_10` 1,0207 | -0,0048 [-0,0054; -0,0042] |
