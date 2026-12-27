# Dịch vụ dự báo nhu cầu (Python) – tài liệu mô hình

> **Cập nhật 27/12/2026.** Trang này mô tả dịch vụ dự báo theo tuần `POST /forecast`, dùng cho kỳ 7, 14 và 30 ngày. Dự báo 24 giờ theo SKU (AI-01) dùng `POST /forecast/skus` với LightGBM 22 đặc trưng và NB2, xem [mô hình 24 giờ](hm_full/final/README.md) và [cách AI-02 dùng dự báo này](../stock-mode/README.md).

Mã: `apps/ai/forecast/`. Dịch vụ HTTP: `uvicorn forecast.serve:app` (đặt `SHOP_MODEL_DIR` trỏ tới artifact; mặc định `apps/ai/artifacts/forecast/default`, chỉ dùng SES).
**Dự báo chỉ là gợi ý; không bao giờ ghi vào tồn kho.** Go gọi dịch vụ, kiểm đầu ra rồi mới áp chính sách.

## Hợp đồng `POST /forecast`
Yêu cầu: `horizon_days` (1–90, mặc định 7), `as_of` (tuỳ chọn), `series[]` (tối đa 1000) mỗi phần tử gồm `sku`, `daily[]` (`date`, `qty ≥ 0`, `orders`, `price`), `product_id`, `category`, `size`. Nên gửi **mọi** biến thể đang bán (đặc trưng "tổng cả shop" và "cùng sản phẩm" tính từ các chuỗi được gửi).
Trả về `forecasts[]`: `sku`, `method`, `expected_units`, `lower_units`, `upper_units` (khoảng 80%), `q95_units`, `rationale`; `omitted[]` (lý do `insufficient_history`); `model`, `version`, `simulated_training_data`. Bất biến: `0 ≤ lower ≤ expected ≤ upper ≤ q95`. Horizon khác 7 ngày chỉ quy đổi tỉ lệ tuyến tính (mô hình học tuần kế tiếp) và đánh dấu `scaled_to_horizon`.
Quy tắc SKU: ≥ 56 ngày lịch sử và có bán trong 91 ngày → mô hình đã chọn; 14–55 ngày hoặc không bán 91 ngày → `ses_fallback` (khoảng rộng); dưới 14 ngày → bỏ qua. Đầu vào sai (qty âm, ngày sai, horizon ngoài 1–90) → 422.

## Cổng chọn mô hình
Ứng viên: SES, TSB, MA91, GLM nhân tính, LightGBM nhỏ, `prior` tiền huấn luyện, LSTM nhỏ (tuỳ chọn, `--lstm`), Chronos+SES (tuỳ chọn), ensemble. Mô hình thay SES **chỉ khi điểm trên validation của chính shop ≤ 0,98** (điểm = trung bình WAPE/WAPE_SES và RMSE/RMSE_SES). Cần ≥ 148 ngày lịch sử để chọn; ít hơn thì artifact chỉ gồm SES (`fallback_only`).
Huấn luyện: `python -m forecast.train --sales sales_daily.csv --variants variants.csv --out <thư mục>` (CSV xuất từ `sql/extract_sales.sql`); artifact mặc định: `python -m forecast.train --default --out artifacts/forecast/default`.

## Kết quả đã đo (pre-registered, thu nhỏ shop 40 SKU / 330 ngày, panel D, 30 lần rút, mở một lần)
| Phép đo | `prior` | WAPE trung vị (mô hình / SES) | Tỉ lệ trung vị vs SES | Đạt c1–c3 |
|---|---|---|---|---|
| v5 – M5 (tạp hoá Mỹ) | M5 | 0,358 / 0,364 | **0,968** (CI loại 0) | **Đạt** |
| v5 – M5, không prior | không | 0,367 / 0,364 | 1,000 | Trượt c1 |
| v6 – H&M (thời trang Thuỵ Điển) | H&M | 0,569 / 0,569 | 1,000 (CI chứa 0) | Trượt c1, c3 |
| v6 – H&M | M5 | 0,561 / 0,569 | 1,000 | Trượt c1, c3 |
| v6 – H&M, không prior | không | 0,562 / 0,569 | 1,000 | Trượt c1, c3 |
Giao thức: `PROTOCOL_v5.md`, `PROTOCOL_v6.md`; số liệu thô: `results/`.
**Kết luận trung thực:** mô hình học thắng SES nhẹ (~3%) trên tạp hoá, **không thắng trên dữ liệu thời trang**; ở thời trang mọi phương pháp dự báo cao hơn thực tế ~30% (độ lệch trung vị +30%, chưa tách được nguyên nhân: vòng đời sản phẩm ngắn hoặc giai đoạn COVID). Vì vậy mặc định của hệ thống là SES + khoảng dự báo/`q95`, và cổng chỉ đổi khi mô hình thắng trên dữ liệu thật của shop.

## EX02 (naive / ARIMA / LSTM)
Giao thức: `PROTOCOL_EX02.md`. Mã: `forecast/ex02.py`, notebook Colab: `apps/ai/notebooks/octoflow_ex02_forecast_compare.ipynb` (LSTM cần GPU hoặc CPU chậm). **Đã chạy ngày 25/10/2026**, thêm 6 seed ngày 26/10. LSTM nhỏ giảm WAPE so với SES khoảng 7% trên M5 và 26–29% trên H&M. Xem [kết quả](RESULTS_EX02.md) và [kết quả theo seed](RESULTS_EX02_seeds.md), số liệu thô ở `results/ex02_*.json`. Trên shop H&M thử nghiệm, cổng vẫn giữ SES làm mặc định và LSTM là lựa chọn của người bán, xem [phép thử dịch vụ](RESULTS_SERVING_BACKTEST.md).

## Giới hạn
Dịch vụ này dự báo tổng 7 ngày theo SKU, không dự báo trong ngày; nhu cầu bị che khi hết hàng không được tách; đơn huỷ bị loại khỏi nhu cầu. Chưa có dữ liệu doanh số thật của shop; phép đo dùng M5 và H&M thu nhỏ. Dữ liệu huấn luyện mô phỏng được đánh dấu `simulated_training_data` trong `/health` và mọi phản hồi.
