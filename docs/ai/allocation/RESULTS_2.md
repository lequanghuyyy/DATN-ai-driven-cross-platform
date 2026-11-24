# Kết quả EX-ALLOC-2

Sinh tự động bởi `apps/api/cmd/allocsim`; **không sửa tay**. Giao thức: `PROTOCOL_2.md` (sha256 `08efe3c9e3e1`). Cấu hình sha256 `fb3d57bf1d1d`. 30 seed, 24 ô, go1.26.8.

Số trong ngoặc vuông là khoảng tin cậy 95% (phân phối t, ghép cặp theo seed cho các phép so sánh). "Thắng/thua/hoà" theo quy tắc của giao thức: thắng khi hiệu trung bình của giá trị ròng (r=3) dương và khoảng tin cậy loại trừ 0.

Tồn ban đầu: sát = 800, dư = 1000. Nhu cầu kỳ vọng 14 ngày = 840.

## Giả thuyết

| | Dự đoán | Số ô khớp dự đoán | Kết luận |
|---|---|---|---|
| H4 | recency_weighted không thua recent_share ở ô nào, và thắng ở shift/tồn sát | 27/27 | được ủng hộ |
| H5 | recency_weighted thắng equal (giá trị ròng, r=3) ở skewed/shift/skewed_live khi tồn sát; hoà ở balanced | 12/12 | được ủng hộ |
| H6 | bán vượt tồn của recency_weighted không khác equal ở mọi ô | 24/24 | được ủng hộ |

Các ô đi ngược dự đoán:

- (không có)

## Toàn bộ các ô

Cột: số bán, bán vượt tồn, mất đơn khi kho còn hàng, tồn dư cuối kỳ, giá trị ròng r=3 (và r=25). Hai cột cuối so với `equal` và với `recent_share` theo giá trị ròng r=3 (hiệu trung bình trong ngoặc).

### balanced · tồn tight · độ trễ fast

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 798 | 0.0 | 7.5 | 2 | 798.4 [796.7; 800.1] | 798 | – | – |
| recent_share | 798 | 0.0 | 7.1 | 2 | 798.5 [796.8; 800.2] | 798 | hoà (+0.0) | – |
| recency_weighted | 798 | 0.0 | 7.1 | 2 | 798.4 [796.7; 800.1] | 798 | hoà (+0.0) | hoà (-0.0) |
| oracle | 798 | 0.0 | 7.5 | 2 | 798.4 [796.7; 800.1] | 798 | hoà (+0.0) | hoà (-0.0) |

### balanced · tồn tight · độ trễ medium

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 798 | 0.0 | 7.5 | 2 | 798.4 [796.7; 800.1] | 798 | – | – |
| recent_share | 798 | 0.0 | 7.1 | 2 | 798.5 [796.8; 800.2] | 798 | hoà (+0.0) | – |
| recency_weighted | 798 | 0.0 | 7.1 | 2 | 798.4 [796.7; 800.1] | 798 | hoà (+0.0) | hoà (-0.0) |
| oracle | 798 | 0.0 | 7.5 | 2 | 798.4 [796.7; 800.1] | 798 | hoà (+0.0) | hoà (-0.0) |

### balanced · tồn tight · độ trễ slow_one

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 798 | 0.0 | 7.5 | 2 | 798.4 [796.7; 800.1] | 798 | – | – |
| recent_share | 798 | 0.0 | 7.1 | 2 | 798.5 [796.8; 800.2] | 798 | hoà (+0.0) | – |
| recency_weighted | 798 | 0.0 | 7.1 | 2 | 798.4 [796.7; 800.1] | 798 | hoà (+0.0) | hoà (-0.0) |
| oracle | 798 | 0.0 | 7.5 | 2 | 798.4 [796.7; 800.1] | 798 | hoà (+0.0) | hoà (-0.0) |

### balanced · tồn ample · độ trễ fast

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 839 | 0.0 | 0.0 | 161 | 839.0 [828.7; 849.3] | 839 | – | – |
| recent_share | 839 | 0.0 | 0.0 | 161 | 839.0 [828.7; 849.3] | 839 | hoà (+0.0) | – |
| recency_weighted | 839 | 0.0 | 0.0 | 161 | 839.0 [828.7; 849.3] | 839 | hoà (+0.0) | hoà (+0.0) |
| oracle | 839 | 0.0 | 0.0 | 161 | 839.0 [828.7; 849.3] | 839 | hoà (+0.0) | hoà (+0.0) |

### balanced · tồn ample · độ trễ medium

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 839 | 0.0 | 0.0 | 161 | 839.0 [828.7; 849.3] | 839 | – | – |
| recent_share | 839 | 0.0 | 0.0 | 161 | 839.0 [828.7; 849.3] | 839 | hoà (+0.0) | – |
| recency_weighted | 839 | 0.0 | 0.0 | 161 | 839.0 [828.7; 849.3] | 839 | hoà (+0.0) | hoà (+0.0) |
| oracle | 839 | 0.0 | 0.0 | 161 | 839.0 [828.7; 849.3] | 839 | hoà (+0.0) | hoà (+0.0) |

### balanced · tồn ample · độ trễ slow_one

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 839 | 0.0 | 0.0 | 161 | 839.0 [828.7; 849.3] | 839 | – | – |
| recent_share | 839 | 0.0 | 0.0 | 161 | 839.0 [828.7; 849.3] | 839 | hoà (+0.0) | – |
| recency_weighted | 839 | 0.0 | 0.0 | 161 | 839.0 [828.7; 849.3] | 839 | hoà (+0.0) | hoà (+0.0) |
| oracle | 839 | 0.0 | 0.0 | 161 | 839.0 [828.7; 849.3] | 839 | hoà (+0.0) | hoà (+0.0) |

### skewed · tồn tight · độ trễ fast

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 794 | 0.0 | 35.2 | 6 | 793.9 [791.3; 796.5] | 794 | – | – |
| recent_share | 799 | 0.0 | 7.2 | 1 | 798.8 [797.9; 799.7] | 799 | thắng (+4.9) | – |
| recency_weighted | 799 | 0.0 | 7.3 | 1 | 798.8 [797.9; 799.7] | 799 | thắng (+4.9) | hoà (+0.0) |
| oracle | 799 | 0.0 | 6.9 | 1 | 798.8 [797.9; 799.8] | 799 | thắng (+5.0) | hoà (+0.0) |

### skewed · tồn tight · độ trễ medium

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 794 | 0.0 | 35.2 | 6 | 793.9 [791.3; 796.5] | 794 | – | – |
| recent_share | 799 | 0.0 | 7.2 | 1 | 798.7 [797.8; 799.6] | 798 | thắng (+4.8) | – |
| recency_weighted | 799 | 0.0 | 7.2 | 1 | 798.7 [797.8; 799.6] | 798 | thắng (+4.8) | hoà (+0.0) |
| oracle | 799 | 0.0 | 6.9 | 1 | 798.7 [797.8; 799.7] | 798 | thắng (+4.9) | hoà (+0.0) |

### skewed · tồn tight · độ trễ slow_one

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 794 | 0.0 | 35.2 | 6 | 793.9 [791.3; 796.5] | 794 | – | – |
| recent_share | 799 | 0.0 | 7.1 | 1 | 798.7 [797.8; 799.6] | 798 | thắng (+4.8) | – |
| recency_weighted | 799 | 0.0 | 7.3 | 1 | 798.8 [797.9; 799.7] | 799 | thắng (+4.9) | hoà (+0.1) |
| oracle | 799 | 0.0 | 6.8 | 1 | 798.7 [797.8; 799.7] | 798 | thắng (+4.9) | hoà (+0.0) |

### skewed · tồn ample · độ trễ fast

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 837 | 0.0 | 0.0 | 163 | 837.5 [827.7; 847.2] | 837 | – | – |
| recent_share | 837 | 0.0 | 0.0 | 163 | 837.5 [827.7; 847.2] | 837 | hoà (+0.0) | – |
| recency_weighted | 837 | 0.0 | 0.0 | 163 | 837.5 [827.7; 847.2] | 837 | hoà (+0.0) | hoà (+0.0) |
| oracle | 837 | 0.0 | 0.0 | 163 | 837.5 [827.7; 847.2] | 837 | hoà (+0.0) | hoà (+0.0) |

### skewed · tồn ample · độ trễ medium

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 837 | 0.0 | 0.0 | 163 | 837.5 [827.7; 847.2] | 837 | – | – |
| recent_share | 837 | 0.0 | 0.0 | 163 | 837.5 [827.7; 847.2] | 837 | hoà (+0.0) | – |
| recency_weighted | 837 | 0.0 | 0.0 | 163 | 837.5 [827.7; 847.2] | 837 | hoà (+0.0) | hoà (+0.0) |
| oracle | 837 | 0.0 | 0.0 | 163 | 837.5 [827.7; 847.2] | 837 | hoà (+0.0) | hoà (+0.0) |

### skewed · tồn ample · độ trễ slow_one

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 837 | 0.0 | 0.0 | 163 | 837.5 [827.7; 847.2] | 837 | – | – |
| recent_share | 837 | 0.0 | 0.0 | 163 | 837.5 [827.7; 847.2] | 837 | hoà (+0.0) | – |
| recency_weighted | 837 | 0.0 | 0.0 | 163 | 837.5 [827.7; 847.2] | 837 | hoà (+0.0) | hoà (+0.0) |
| oracle | 837 | 0.0 | 0.0 | 163 | 837.5 [827.7; 847.2] | 837 | hoà (+0.0) | hoà (+0.0) |

### shift · tồn tight · độ trễ fast

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 794 | 0.0 | 35.2 | 6 | 793.9 [791.3; 796.5] | 794 | – | – |
| recent_share | 797 | 0.0 | 19.4 | 3 | 797.2 [795.6; 798.7] | 797 | thắng (+3.3) | – |
| recency_weighted | 798 | 0.0 | 12.7 | 2 | 798.4 [797.4; 799.4] | 798 | thắng (+4.6) | thắng (+1.3) |
| oracle | 799 | 0.0 | 6.9 | 1 | 798.8 [797.9; 799.8] | 799 | thắng (+5.0) | thắng (+1.7) |

### shift · tồn tight · độ trễ medium

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 794 | 0.0 | 35.2 | 6 | 793.9 [791.3; 796.5] | 794 | – | – |
| recent_share | 797 | 0.0 | 19.4 | 3 | 797.2 [795.6; 798.7] | 797 | thắng (+3.3) | – |
| recency_weighted | 798 | 0.0 | 12.7 | 2 | 798.4 [797.4; 799.4] | 798 | thắng (+4.6) | thắng (+1.3) |
| oracle | 799 | 0.0 | 6.9 | 1 | 798.7 [797.8; 799.7] | 798 | thắng (+4.9) | thắng (+1.6) |

### shift · tồn tight · độ trễ slow_one

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 794 | 0.0 | 35.2 | 6 | 793.9 [791.3; 796.5] | 794 | – | – |
| recent_share | 797 | 0.0 | 19.4 | 3 | 797.2 [795.6; 798.7] | 797 | thắng (+3.3) | – |
| recency_weighted | 798 | 0.0 | 12.7 | 2 | 798.4 [797.4; 799.4] | 798 | thắng (+4.6) | thắng (+1.3) |
| oracle | 799 | 0.0 | 6.8 | 1 | 798.7 [797.8; 799.7] | 798 | thắng (+4.9) | thắng (+1.6) |

### shift · tồn ample · độ trễ fast

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 837 | 0.0 | 0.0 | 163 | 837.5 [827.7; 847.2] | 837 | – | – |
| recent_share | 837 | 0.0 | 0.0 | 163 | 837.5 [827.7; 847.2] | 837 | hoà (+0.0) | – |
| recency_weighted | 837 | 0.0 | 0.0 | 163 | 837.5 [827.7; 847.2] | 837 | hoà (+0.0) | hoà (+0.0) |
| oracle | 837 | 0.0 | 0.0 | 163 | 837.5 [827.7; 847.2] | 837 | hoà (+0.0) | hoà (+0.0) |

### shift · tồn ample · độ trễ medium

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 837 | 0.0 | 0.0 | 163 | 837.5 [827.7; 847.2] | 837 | – | – |
| recent_share | 837 | 0.0 | 0.0 | 163 | 837.5 [827.7; 847.2] | 837 | hoà (+0.0) | – |
| recency_weighted | 837 | 0.0 | 0.0 | 163 | 837.5 [827.7; 847.2] | 837 | hoà (+0.0) | hoà (+0.0) |
| oracle | 837 | 0.0 | 0.0 | 163 | 837.5 [827.7; 847.2] | 837 | hoà (+0.0) | hoà (+0.0) |

### shift · tồn ample · độ trễ slow_one

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 837 | 0.0 | 0.0 | 163 | 837.5 [827.7; 847.2] | 837 | – | – |
| recent_share | 837 | 0.0 | 0.0 | 163 | 837.5 [827.7; 847.2] | 837 | hoà (+0.0) | – |
| recency_weighted | 837 | 0.0 | 0.0 | 163 | 837.5 [827.7; 847.2] | 837 | hoà (+0.0) | hoà (+0.0) |
| oracle | 837 | 0.0 | 0.0 | 163 | 837.5 [827.7; 847.2] | 837 | hoà (+0.0) | hoà (+0.0) |

### skewed_live · tồn tight · độ trễ fast

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 798 | 0.0 | 41.1 | 2 | 797.5 [796.1; 798.9] | 798 | – | – |
| recent_share | 800 | 0.0 | 9.0 | 0 | 799.9 [799.8; 800.0] | 800 | thắng (+2.4) | – |
| recency_weighted | 800 | 0.0 | 9.2 | 0 | 799.9 [799.8; 800.0] | 800 | thắng (+2.4) | hoà (+0.0) |
| oracle | 800 | 0.0 | 7.4 | 0 | 800.0 [800.0; 800.0] | 800 | thắng (+2.5) | hoà (+0.1) |

### skewed_live · tồn tight · độ trễ medium

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 798 | 0.0 | 41.1 | 2 | 797.5 [796.1; 798.9] | 798 | – | – |
| recent_share | 800 | 0.0 | 9.0 | 0 | 799.9 [799.8; 800.0] | 800 | thắng (+2.4) | – |
| recency_weighted | 800 | 0.0 | 9.2 | 0 | 799.9 [799.8; 800.0] | 800 | thắng (+2.4) | hoà (+0.0) |
| oracle | 800 | 0.0 | 7.4 | 0 | 800.0 [800.0; 800.0] | 800 | thắng (+2.5) | hoà (+0.1) |

### skewed_live · tồn tight · độ trễ slow_one

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 798 | 0.0 | 41.1 | 2 | 797.5 [796.1; 798.9] | 798 | – | – |
| recent_share | 800 | 0.0 | 8.9 | 0 | 799.8 [799.6; 800.1] | 799 | thắng (+2.3) | – |
| recency_weighted | 800 | 0.0 | 9.1 | 0 | 799.8 [799.6; 800.1] | 799 | thắng (+2.3) | hoà (+0.0) |
| oracle | 800 | 0.0 | 7.2 | 0 | 799.9 [799.7; 800.1] | 799 | thắng (+2.4) | hoà (+0.1) |

### skewed_live · tồn ample · độ trễ fast

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 860 | 0.0 | 0.0 | 140 | 860.1 [850.3; 869.9] | 860 | – | – |
| recent_share | 860 | 0.0 | 0.0 | 140 | 860.1 [850.3; 869.9] | 860 | hoà (+0.0) | – |
| recency_weighted | 860 | 0.0 | 0.0 | 140 | 860.1 [850.3; 869.9] | 860 | hoà (+0.0) | hoà (+0.0) |
| oracle | 860 | 0.0 | 0.0 | 140 | 860.1 [850.3; 869.9] | 860 | hoà (+0.0) | hoà (+0.0) |

### skewed_live · tồn ample · độ trễ medium

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 860 | 0.0 | 0.0 | 140 | 860.1 [850.3; 869.9] | 860 | – | – |
| recent_share | 860 | 0.0 | 0.0 | 140 | 860.1 [850.3; 869.9] | 860 | hoà (+0.0) | – |
| recency_weighted | 860 | 0.0 | 0.0 | 140 | 860.1 [850.3; 869.9] | 860 | hoà (+0.0) | hoà (+0.0) |
| oracle | 860 | 0.0 | 0.0 | 140 | 860.1 [850.3; 869.9] | 860 | hoà (+0.0) | hoà (+0.0) |

### skewed_live · tồn ample · độ trễ slow_one

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 860 | 0.0 | 0.0 | 140 | 860.1 [850.3; 869.9] | 860 | – | – |
| recent_share | 860 | 0.0 | 0.0 | 140 | 860.1 [850.3; 869.9] | 860 | hoà (+0.0) | – |
| recency_weighted | 860 | 0.0 | 0.0 | 140 | 860.1 [850.3; 869.9] | 860 | hoà (+0.0) | hoà (+0.0) |
| oracle | 860 | 0.0 | 0.0 | 140 | 860.1 [850.3; 869.9] | 860 | hoà (+0.0) | hoà (+0.0) |

## Giới hạn

Xem mục 7 của giao thức. Đây là mô phỏng với nhu cầu Poisson độc lập, độ trễ đo hoàn hảo và dự báo là tổng 7 ngày gần nhất; chưa có kết quả nào từ doanh số thật.
