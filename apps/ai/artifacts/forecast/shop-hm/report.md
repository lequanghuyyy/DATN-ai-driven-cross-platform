# Báo cáo mô hình dự báo shop – shop-3399a44d

Dữ liệu: 183 SKU, 734 ngày (2018-09-20 → 2020-09-22), nhu cầu = gross. Validation/test: 12 ngày gốc mỗi phần (cách 7 ngày).

## Mô hình được chọn: **SES**
Điểm validation (thấp hơn tốt hơn, 1.0 = bằng SES): SES 1.026 | TSB 1.021 | MA91 1.564 | GLM lịch+giá trên SES 1.027 | LightGBM nhỏ 1.069 | LSTM nhỏ tiền huấn luyện 1.051 | Ensemble 1.028. Cổng chọn: điểm ≤ 0.98 mới thay SES; ứng viên tốt nhất `tsb` đạt 1.021 → **giữ SES**.

## WAPE trên test (chỉ để báo cáo)
| SES | TSB | MA91 | GLM lịch+giá trên SES | LightGBM nhỏ | LSTM nhỏ tiền huấn luyện | Ensemble | **Mô hình cuối** |
|---|---|---|---|---|---|---|---|
| 0.568 | 0.590 | 0.853 | 0.567 | 0.590 | 0.563 | 0.575 | **0.568** |

Hơn SES: Δ WAPE = +0.00 điểm, khoảng 90% [+0.00; +0.00], thắng 0/12 ngày gốc.
Chỉ 12 ngày gốc nên khoảng tin cậy rộng; đừng đọc quá mức.

## Khoảng 80% và tồn kho (mức phục vụ 95%)
Bao phủ test 85.5% (mục tiêu 80%).
| Cách | Tỉ lệ đáp ứng | Tồn so với SES | Tồn dư / nhu cầu |
|---|---|---|---|
| SES | 97.1% | +0.0% | 351% |
| Mô hình cuối (k·dự báo) | 97.1% | +0.0% | 351% |
| Mô hình cuối (phân vị 95%) | 98.3% | -27.0% | 229% |

## Hệ số GLM (đã chuẩn hoá; dương = tăng nhu cầu so với mức SES)
c_dd_next7=-0.00, c_mega_next7=-0.00, c_bf_next7=+0.00, c_hol_next7=-0.00, c_gift_next7=-0.00, c_tet_pre_next7=+0.00, c_tet_off_next7=+0.00, c_mega_prev7=+0.00, c_tet_off_prev7=+0.00, pr_vs_max91=+0.01, g_trend=-0.00, g_share=-0.00

## Giới hạn
- Dự báo tổng 7 ngày kế tiếp cho từng SKU, không dự báo trong ngày; buffer đồng bộ (phút–giờ) cần quy đổi và phải kiểm bằng simulator.
- SKU có dưới 56 ngày lịch sử hoặc không bán trong 91 ngày không được dự báo bằng mô hình học (dịch vụ trả SES dự phòng hoặc bỏ qua).
- Nhu cầu bị che khi hết hàng không được tách; đơn huỷ bị loại khỏi nhu cầu.
