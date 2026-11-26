# Kết quả EX-ALLOC

Sinh tự động bởi `apps/api/cmd/allocsim`; **không sửa tay**. Giao thức: `PROTOCOL.md` (sha256 `e8aa9b44a7fc`). Cấu hình sha256 `ff21d75aada5`. 30 seed, 24 ô, go1.26.8.

Số trong ngoặc vuông là khoảng tin cậy 95% (phân phối t, ghép cặp theo seed cho các phép so sánh). "Thắng/thua/hoà" theo quy tắc của giao thức: thắng khi hiệu trung bình của giá trị ròng (r=3) dương và khoảng tin cậy loại trừ 0.

Tồn ban đầu: sát = 800, dư = 1000. Nhu cầu kỳ vọng 14 ngày = 840.

## Giả thuyết

| | Dự đoán | Số ô khớp dự đoán | Kết luận |
|---|---|---|---|
| H1 | recent_share thắng equal (giá trị ròng, r=3) ở skewed/shift/skewed_live khi tồn sát; hoà ở balanced | 12/12 | được ủng hộ |
| H2 | forecast_risk bán vượt tồn ít hơn recent_share ở medium và slow_one; hoà ở fast | 8/24 | **không được ủng hộ đầy đủ** |
| H3 | forecast_risk thắng recent_share (giá trị ròng, r=3) ở slow_one; không thắng ở fast | 7/16 | **không được ủng hộ đầy đủ** |

Các ô đi ngược dự đoán:

- H2 · balanced/tight/medium: got same, predicted fewer
- H2 · balanced/tight/slow_one: got same, predicted fewer
- H2 · balanced/ample/medium: got same, predicted fewer
- H2 · balanced/ample/slow_one: got same, predicted fewer
- H2 · skewed/tight/medium: got same, predicted fewer
- H2 · skewed/tight/slow_one: got same, predicted fewer
- H2 · skewed/ample/medium: got same, predicted fewer
- H2 · skewed/ample/slow_one: got same, predicted fewer
- H2 · shift/tight/medium: got same, predicted fewer
- H2 · shift/tight/slow_one: got same, predicted fewer
- H2 · shift/ample/medium: got same, predicted fewer
- H2 · shift/ample/slow_one: got same, predicted fewer
- H2 · skewed_live/tight/medium: got same, predicted fewer
- H2 · skewed_live/tight/slow_one: got same, predicted fewer
- H2 · skewed_live/ample/medium: got same, predicted fewer
- H2 · skewed_live/ample/slow_one: got same, predicted fewer
- H3 · balanced/tight/slow_one: got loss, predicted win
- H3 · balanced/ample/slow_one: got tie, predicted win
- H3 · skewed/tight/slow_one: got loss, predicted win
- H3 · skewed/ample/slow_one: got tie, predicted win
- H3 · shift/tight/fast: got win, predicted not win
- H3 · shift/tight/slow_one: got tie, predicted win
- H3 · shift/ample/slow_one: got tie, predicted win
- H3 · skewed_live/tight/slow_one: got loss, predicted win
- H3 · skewed_live/ample/slow_one: got tie, predicted win

## Toàn bộ các ô

Cột: số bán, bán vượt tồn, mất đơn khi kho còn hàng, tồn dư cuối kỳ, giá trị ròng r=3 (và r=25). Hai cột cuối so với `equal` và với `recent_share` theo giá trị ròng r=3 (hiệu trung bình trong ngoặc).

### balanced · tồn tight · độ trễ fast

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 799 | 0.0 | 8.0 | 1 | 798.5 [797.0; 800.1] | 799 | – | – |
| recent_share | 799 | 0.0 | 7.3 | 1 | 798.5 [797.0; 800.1] | 799 | hoà (+0.0) | – |
| forecast_risk | 798 | 0.0 | 7.2 | 2 | 798.5 [796.9; 800.1] | 798 | hoà (-0.0) | hoà (-0.0) |
| oracle | 799 | 0.0 | 8.0 | 1 | 798.5 [797.0; 800.1] | 799 | hoà (+0.0) | hoà (+0.0) |

### balanced · tồn tight · độ trễ medium

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 799 | 0.0 | 8.0 | 1 | 798.5 [797.0; 800.1] | 799 | – | – |
| recent_share | 799 | 0.0 | 7.3 | 1 | 798.5 [797.0; 800.1] | 799 | hoà (+0.0) | – |
| forecast_risk | 797 | 0.0 | 30.3 | 3 | 797.2 [795.7; 798.7] | 797 | thua (-1.4) | thua (-1.4) |
| oracle | 799 | 0.0 | 8.0 | 1 | 798.5 [797.0; 800.1] | 799 | hoà (+0.0) | hoà (+0.0) |

### balanced · tồn tight · độ trễ slow_one

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 799 | 0.0 | 8.1 | 1 | 798.5 [797.0; 800.1] | 799 | – | – |
| recent_share | 799 | 0.0 | 7.4 | 1 | 798.5 [797.0; 800.1] | 799 | hoà (+0.0) | – |
| forecast_risk | 796 | 0.0 | 34.8 | 4 | 796.4 [795.0; 797.9] | 796 | thua (-2.1) | thua (-2.1) |
| oracle | 799 | 0.0 | 8.1 | 1 | 798.5 [797.0; 800.1] | 799 | hoà (+0.0) | hoà (+0.0) |

### balanced · tồn ample · độ trễ fast

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 838 | 0.0 | 0.0 | 162 | 838.4 [828.0; 848.8] | 838 | – | – |
| recent_share | 838 | 0.0 | 0.0 | 162 | 838.4 [828.0; 848.8] | 838 | hoà (+0.0) | – |
| forecast_risk | 838 | 0.0 | 0.0 | 162 | 838.4 [828.0; 848.8] | 838 | hoà (+0.0) | hoà (+0.0) |
| oracle | 838 | 0.0 | 0.0 | 162 | 838.4 [828.0; 848.8] | 838 | hoà (+0.0) | hoà (+0.0) |

### balanced · tồn ample · độ trễ medium

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 838 | 0.0 | 0.0 | 162 | 838.4 [828.0; 848.8] | 838 | – | – |
| recent_share | 838 | 0.0 | 0.0 | 162 | 838.4 [828.0; 848.8] | 838 | hoà (+0.0) | – |
| forecast_risk | 838 | 0.0 | 0.0 | 162 | 838.4 [828.0; 848.8] | 838 | hoà (+0.0) | hoà (+0.0) |
| oracle | 838 | 0.0 | 0.0 | 162 | 838.4 [828.0; 848.8] | 838 | hoà (+0.0) | hoà (+0.0) |

### balanced · tồn ample · độ trễ slow_one

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 838 | 0.0 | 0.0 | 162 | 838.4 [828.0; 848.8] | 838 | – | – |
| recent_share | 838 | 0.0 | 0.0 | 162 | 838.4 [828.0; 848.8] | 838 | hoà (+0.0) | – |
| forecast_risk | 838 | 0.0 | 0.0 | 162 | 838.4 [828.0; 848.8] | 838 | hoà (+0.0) | hoà (+0.0) |
| oracle | 838 | 0.0 | 0.0 | 162 | 838.4 [828.0; 848.8] | 838 | hoà (+0.0) | hoà (+0.0) |

### skewed · tồn tight · độ trễ fast

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 794 | 0.0 | 37.4 | 6 | 794.3 [791.9; 796.8] | 794 | – | – |
| recent_share | 799 | 0.0 | 9.7 | 1 | 798.8 [797.9; 799.8] | 799 | thắng (+4.5) | – |
| forecast_risk | 799 | 0.0 | 11.3 | 1 | 798.8 [797.9; 799.8] | 799 | thắng (+4.5) | hoà (+0.0) |
| oracle | 799 | 0.0 | 9.5 | 1 | 798.8 [797.8; 799.8] | 799 | thắng (+4.5) | hoà (-0.0) |

### skewed · tồn tight · độ trễ medium

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 794 | 0.0 | 37.4 | 6 | 794.3 [791.9; 796.8] | 794 | – | – |
| recent_share | 799 | 0.0 | 9.7 | 1 | 798.8 [797.9; 799.8] | 799 | thắng (+4.5) | – |
| forecast_risk | 798 | 0.0 | 29.4 | 2 | 797.6 [796.7; 798.5] | 798 | thắng (+3.3) | thua (-1.2) |
| oracle | 799 | 0.0 | 9.5 | 1 | 798.8 [797.8; 799.8] | 799 | thắng (+4.5) | hoà (-0.0) |

### skewed · tồn tight · độ trễ slow_one

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 794 | 0.0 | 37.4 | 6 | 794.3 [791.9; 796.8] | 794 | – | – |
| recent_share | 799 | 0.0 | 9.7 | 1 | 798.8 [797.9; 799.8] | 799 | thắng (+4.5) | – |
| forecast_risk | 798 | 0.0 | 29.4 | 2 | 797.6 [796.7; 798.5] | 798 | thắng (+3.3) | thua (-1.2) |
| oracle | 799 | 0.0 | 9.5 | 1 | 798.8 [797.8; 799.8] | 799 | thắng (+4.5) | hoà (-0.0) |

### skewed · tồn ample · độ trễ fast

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 840 | 0.0 | 0.0 | 160 | 840.1 [830.0; 850.2] | 840 | – | – |
| recent_share | 840 | 0.0 | 0.0 | 160 | 840.1 [830.0; 850.2] | 840 | hoà (+0.0) | – |
| forecast_risk | 840 | 0.0 | 0.0 | 160 | 840.1 [830.0; 850.2] | 840 | hoà (+0.0) | hoà (+0.0) |
| oracle | 840 | 0.0 | 0.0 | 160 | 840.1 [830.0; 850.2] | 840 | hoà (+0.0) | hoà (+0.0) |

### skewed · tồn ample · độ trễ medium

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 840 | 0.0 | 0.0 | 160 | 840.1 [830.0; 850.2] | 840 | – | – |
| recent_share | 840 | 0.0 | 0.0 | 160 | 840.1 [830.0; 850.2] | 840 | hoà (+0.0) | – |
| forecast_risk | 840 | 0.0 | 0.0 | 160 | 840.1 [830.0; 850.2] | 840 | hoà (+0.0) | hoà (+0.0) |
| oracle | 840 | 0.0 | 0.0 | 160 | 840.1 [830.0; 850.2] | 840 | hoà (+0.0) | hoà (+0.0) |

### skewed · tồn ample · độ trễ slow_one

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 840 | 0.0 | 0.0 | 160 | 840.1 [830.0; 850.2] | 840 | – | – |
| recent_share | 840 | 0.0 | 0.0 | 160 | 840.1 [830.0; 850.2] | 840 | hoà (+0.0) | – |
| forecast_risk | 840 | 0.0 | 0.0 | 160 | 840.1 [830.0; 850.2] | 840 | hoà (+0.0) | hoà (+0.0) |
| oracle | 840 | 0.0 | 0.0 | 160 | 840.1 [830.0; 850.2] | 840 | hoà (+0.0) | hoà (+0.0) |

### shift · tồn tight · độ trễ fast

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 794 | 0.0 | 37.4 | 6 | 794.3 [791.9; 796.8] | 794 | – | – |
| recent_share | 798 | 0.0 | 22.2 | 2 | 797.5 [796.0; 799.1] | 798 | thắng (+3.2) | – |
| forecast_risk | 798 | 0.0 | 14.7 | 2 | 798.5 [797.4; 799.6] | 798 | thắng (+4.2) | thắng (+1.0) |
| oracle | 799 | 0.0 | 9.5 | 1 | 798.8 [797.8; 799.8] | 799 | thắng (+4.5) | thắng (+1.3) |

### shift · tồn tight · độ trễ medium

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 794 | 0.0 | 37.4 | 6 | 794.3 [791.9; 796.8] | 794 | – | – |
| recent_share | 798 | 0.0 | 22.2 | 2 | 797.5 [796.0; 799.1] | 798 | thắng (+3.2) | – |
| forecast_risk | 797 | 0.0 | 40.0 | 3 | 797.0 [796.0; 798.1] | 797 | thắng (+2.7) | hoà (-0.5) |
| oracle | 799 | 0.0 | 9.5 | 1 | 798.8 [797.8; 799.8] | 799 | thắng (+4.5) | thắng (+1.3) |

### shift · tồn tight · độ trễ slow_one

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 794 | 0.0 | 37.4 | 6 | 794.3 [791.9; 796.8] | 794 | – | – |
| recent_share | 798 | 0.0 | 22.2 | 2 | 797.5 [796.0; 799.1] | 798 | thắng (+3.2) | – |
| forecast_risk | 797 | 0.0 | 40.0 | 3 | 797.0 [796.0; 798.1] | 797 | thắng (+2.7) | hoà (-0.5) |
| oracle | 799 | 0.0 | 9.5 | 1 | 798.8 [797.8; 799.8] | 799 | thắng (+4.5) | thắng (+1.3) |

### shift · tồn ample · độ trễ fast

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 840 | 0.0 | 0.0 | 160 | 840.1 [830.0; 850.2] | 840 | – | – |
| recent_share | 840 | 0.0 | 0.0 | 160 | 840.1 [830.0; 850.2] | 840 | hoà (+0.0) | – |
| forecast_risk | 840 | 0.0 | 0.0 | 160 | 840.1 [830.0; 850.2] | 840 | hoà (+0.0) | hoà (+0.0) |
| oracle | 840 | 0.0 | 0.0 | 160 | 840.1 [830.0; 850.2] | 840 | hoà (+0.0) | hoà (+0.0) |

### shift · tồn ample · độ trễ medium

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 840 | 0.0 | 0.0 | 160 | 840.1 [830.0; 850.2] | 840 | – | – |
| recent_share | 840 | 0.0 | 0.0 | 160 | 840.1 [830.0; 850.2] | 840 | hoà (+0.0) | – |
| forecast_risk | 840 | 0.0 | 0.0 | 160 | 840.1 [830.0; 850.2] | 840 | hoà (+0.0) | hoà (+0.0) |
| oracle | 840 | 0.0 | 0.0 | 160 | 840.1 [830.0; 850.2] | 840 | hoà (+0.0) | hoà (+0.0) |

### shift · tồn ample · độ trễ slow_one

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 840 | 0.0 | 0.0 | 160 | 840.1 [830.0; 850.2] | 840 | – | – |
| recent_share | 840 | 0.0 | 0.0 | 160 | 840.1 [830.0; 850.2] | 840 | hoà (+0.0) | – |
| forecast_risk | 840 | 0.0 | 0.0 | 160 | 840.1 [830.0; 850.2] | 840 | hoà (+0.0) | hoà (+0.0) |
| oracle | 840 | 0.0 | 0.0 | 160 | 840.1 [830.0; 850.2] | 840 | hoà (+0.0) | hoà (+0.0) |

### skewed_live · tồn tight · độ trễ fast

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 798 | 0.0 | 44.3 | 2 | 798.0 [796.9; 799.1] | 798 | – | – |
| recent_share | 800 | 0.0 | 9.8 | 0 | 800.0 [799.9; 800.0] | 800 | thắng (+2.0) | – |
| forecast_risk | 800 | 0.0 | 9.2 | 0 | 800.0 [799.9; 800.0] | 800 | thắng (+2.0) | hoà (+0.0) |
| oracle | 800 | 0.0 | 8.8 | 0 | 800.0 [799.9; 800.0] | 800 | thắng (+2.0) | hoà (+0.0) |

### skewed_live · tồn tight · độ trễ medium

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 798 | 0.0 | 44.3 | 2 | 798.0 [796.9; 799.1] | 798 | – | – |
| recent_share | 800 | 0.0 | 9.8 | 0 | 800.0 [799.9; 800.0] | 800 | thắng (+2.0) | – |
| forecast_risk | 799 | 0.0 | 37.7 | 1 | 799.0 [798.6; 799.4] | 799 | thắng (+1.0) | thua (-1.0) |
| oracle | 800 | 0.0 | 8.8 | 0 | 800.0 [799.9; 800.0] | 800 | thắng (+2.0) | hoà (+0.0) |

### skewed_live · tồn tight · độ trễ slow_one

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 798 | 0.0 | 44.3 | 2 | 798.0 [796.9; 799.1] | 798 | – | – |
| recent_share | 800 | 0.0 | 9.8 | 0 | 800.0 [799.9; 800.0] | 800 | thắng (+2.0) | – |
| forecast_risk | 799 | 0.0 | 37.7 | 1 | 799.0 [798.6; 799.4] | 799 | thắng (+1.0) | thua (-1.0) |
| oracle | 800 | 0.0 | 8.8 | 0 | 800.0 [799.9; 800.0] | 800 | thắng (+2.0) | hoà (+0.0) |

### skewed_live · tồn ample · độ trễ fast

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 863 | 0.0 | 0.0 | 137 | 862.7 [852.5; 872.9] | 863 | – | – |
| recent_share | 863 | 0.0 | 0.0 | 137 | 862.7 [852.5; 872.9] | 863 | hoà (+0.0) | – |
| forecast_risk | 863 | 0.0 | 0.0 | 137 | 862.7 [852.5; 872.9] | 863 | hoà (+0.0) | hoà (+0.0) |
| oracle | 863 | 0.0 | 0.0 | 137 | 862.7 [852.5; 872.9] | 863 | hoà (+0.0) | hoà (+0.0) |

### skewed_live · tồn ample · độ trễ medium

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 863 | 0.0 | 0.0 | 137 | 862.7 [852.5; 872.9] | 863 | – | – |
| recent_share | 863 | 0.0 | 0.0 | 137 | 862.7 [852.5; 872.9] | 863 | hoà (+0.0) | – |
| forecast_risk | 863 | 0.0 | 0.0 | 137 | 862.7 [852.5; 872.9] | 863 | hoà (+0.0) | hoà (+0.0) |
| oracle | 863 | 0.0 | 0.0 | 137 | 862.7 [852.5; 872.9] | 863 | hoà (+0.0) | hoà (+0.0) |

### skewed_live · tồn ample · độ trễ slow_one

| Nhánh | Bán | Vượt tồn | Mất đơn (còn hàng) | Dư cuối | Ròng r=3 | Ròng r=25 | So với equal | So với recent_share |
|---|---|---|---|---|---|---|---|---|
| equal | 863 | 0.0 | 0.0 | 137 | 862.7 [852.5; 872.9] | 863 | – | – |
| recent_share | 863 | 0.0 | 0.0 | 137 | 862.7 [852.5; 872.9] | 863 | hoà (+0.0) | – |
| forecast_risk | 863 | 0.0 | 0.0 | 137 | 862.7 [852.5; 872.9] | 863 | hoà (+0.0) | hoà (+0.0) |
| oracle | 863 | 0.0 | 0.0 | 137 | 862.7 [852.5; 872.9] | 863 | hoà (+0.0) | hoà (+0.0) |

## Giới hạn

Xem mục 7 của giao thức. Đây là mô phỏng với nhu cầu Poisson độc lập, độ trễ đo hoàn hảo và dự báo là tổng 7 ngày gần nhất; chưa có kết quả nào từ doanh số thật.
