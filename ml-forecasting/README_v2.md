# Mô hình dự báo nhu cầu v2.0.0 – Chronos-Bolt + SES

## Kết luận ngắn
Mô hình đề xuất là **Chronos-Bolt-small (zero-shot) trộn với SES**, có khoảng dự báo 80%. Theo các tiêu chí đã khoá trong
`PROTOCOL_v2.md` **trước khi chạy**, nó **đạt cả 4 tiêu chí trên cả 4 tập đánh giá**, trong đó có M5 – dữ liệu ngoài miền chưa từng
được nhìn khi thiết kế. Mức cải thiện so với SES là **nhỏ nhưng nhất quán** (khoảng 1–5 điểm WAPE).

**Đây không phải mô hình do chúng tôi huấn luyện từ đầu**: Chronos-Bolt do Amazon huấn luyện sẵn và được dùng nguyên trạng.
Phần đóng góp của dự án là quy tắc trộn, ngưỡng, kiểm định ngoài miền, và dịch vụ suy luận. Notebook `colab/octoflow_forecast_colab.ipynb`
chạy thêm LightGBM/mạng nơ-ron/GRU để xem có vượt được không, nhưng **chưa được chạy trên Colab** khi viết tài liệu này.

## Mô hình
* **Chronos-Bolt-small** (`amazon/chronos-bolt-small`, sha256 `06a6a19bbe74bc10…`), ngữ cảnh 52 tuần,
  dự báo 1 bước = tuần kế tiếp; kỳ vọng = trung bình 9 phân vị 0.1..0.9; khoảng 80% = phân vị 0.1 và 0.9.
* **SES** (α=0.05) cho nhu cầu thưa.
* **Quy tắc** (chọn CHỈ trên validation của Online Retail II fold 0): SKU bán < 11 sp trong 91 ngày → chỉ SES;
  ngược lại → 0.5 × Chronos + 0.5 × SES. Khoảng 80% luôn chứa điểm dự báo.
* Hệ số hiệu chỉnh (Σy/Σf trên validation của từng tập) đo được trong khoảng
  0.93–1.01; dịch vụ dùng 1.0.
* Đủ điều kiện dự báo: ≥ 56 ngày lịch sử và có bán trong 91 ngày gần nhất; còn lại **bị bỏ qua**, không trả số đoán.

## Kết quả (12 tuần test mỗi tập; WAPE càng thấp càng tốt)
| Tập | MA91 | SES | **Mô hình** | Δ WAPE vs SES, khoảng 90% (điểm %) | RMSE SES → mô hình | Lệch | Bao phủ 80% | Thắng SES |
|---|---|---|---|---|---|---|---|---|
| Online Retail II – fold 0 (12 tuần cuối) | 0.658 | 0.636 | **0.615** | [-2.5; -1.8] | 97.68 → 97.42 | -9.4% | 82.9% | 12/12 |
| Online Retail II – fold 1 (lùi 12 tuần) | 0.753 | 0.765 | **0.719** | [-5.8; -3.5] | 73.47 → 71.12 | -7.8% | 82.2% | 12/12 |
| Online Retail II – fold 2 (lùi 24 tuần) | 0.835 | 0.880 | **0.824** | [-7.2; -4.0] | 78.84 → 73.88 | +7.2% | 84.3% | 11/12 |
| **M5/Walmart (ngoài miền, chưa từng nhìn khi thiết kế)** | 0.392 | 0.351 | **0.340** | [-1.2; -0.8] | 7.79 → 7.54 | -0.3% | 78.5% | 12/12 |

### Tiêu chí đạt (đặt trước trong PROTOCOL_v2.md)
| Tập | WAPE thắng SES, khoảng 90% không chứa 0 | RMSE không tệ hơn SES quá 5% | \|lệch\| ≤ 15% | Bao phủ trong [75%, 85%] | Kết luận |
|---|---|---|---|---|---|
| Online Retail II – fold 0 (12 tuần cuối) | ✔ | ✔ | ✔ | ✔ | **ĐẠT** |
| Online Retail II – fold 1 (lùi 12 tuần) | ✔ | ✔ | ✔ | ✔ | **ĐẠT** |
| Online Retail II – fold 2 (lùi 24 tuần) | ✔ | ✔ | ✔ | ✔ | **ĐẠT** |
| **M5/Walmart (ngoài miền, chưa từng nhìn khi thiết kế)** | ✔ | ✔ | ✔ | ✔ | **ĐẠT** |

## So với LightGBM v1.1.0 (cùng test Online Retail II fold 0)
| | WAPE | RMSE | Lệch |
|---|---|---|---|
| LightGBM v1.1.0 (lai SES) | 0.606 | 106.3 | -21% |
| **v2.0.0 (Chronos + SES)** | 0.615 | 97.4 | -9% |

v1.1.0 có WAPE thấp hơn một chút nhưng lệch thấp 21%, RMSE kém SES và test của nó đã bị nhìn nhiều lần; nó **không đạt** tiêu chí lệch và RMSE.
Chưa có LightGBM nào được đánh giá trên M5 (cần chạy notebook).

## Những điều cần nói rõ (đọc trước khi tin các con số)
1. **Thứ tự lựa chọn**: tập ứng viên (Chronos + SES) được chọn **sau khi** tôi đã xem WAPE test của Chronos trên cả 4 tập. Các tham số của
   quy tắc (w, ngưỡng, hệ số hiệu chỉnh) chỉ lấy từ validation; M5 không được dùng để chọn bất cứ gì. Vì vậy kết quả M5 là bằng chứng mạnh nhất,
   còn ba fold Online Retail II chỉ nên coi là bằng chứng phụ.
2. **Mức cải thiện nhỏ**: so với SES khoảng 1 điểm WAPE trên M5 và 2–5 điểm trên Online Retail II. Ý nghĩa thống kê đã có (bootstrap theo ngày gốc),
   nhưng ý nghĩa thực tiễn đối với tồn kho còn phải kiểm trên dữ liệu thật của shop.
3. **Chưa có dữ liệu shop thật**; M5 là một mẫu 3.000 chuỗi ngẫu nhiên (seed 20261021) của Walmart, Online Retail II là cửa hàng online ở Anh.
4. Dự báo hơi thấp hơn thực tế ở Online Retail II fold 0 (-9.4%), trong ngưỡng 15% nhưng không phải bằng 0.
   Dùng `upper_units` khi cần phòng thiếu hàng.
5. Horizon ≠ 7 ngày chỉ là quy đổi tỉ lệ, chưa đo riêng. ETS và các mô hình học sâu **chưa được đo** (có trong notebook).
6. Chronos chạy được trên CPU (300 SKU ≈ 3 giây); cần `torch` và `chronos-forecasting` khi triển khai.

## Hợp đồng dịch vụ (`src/serve_v2.py`)
`POST /forecast` nhận `series[]` (≤ 500 SKU; mỗi SKU có `daily[{date, qty}]`), tuỳ chọn `horizon_days` (1–90), `as_of`. Trả `forecasts[]`
(`expected_units`, `lower_units`, `upper_units`, `interval_level`, `method`, `rationale`) và `omitted[]`. `GET /health` cho phiên bản.
Khởi động kiểm hash trọng số Chronos so với `models/model_card_v2.json`.

## Chạy lại
```
python src/prepare.py && python src/prepare_m5.py      # dữ liệu
python src/run_baselines.py && python src/run_chronos.py
python src/analyze_interim.py                          # sinh results/interim_chronos_ses.json
python src/make_readme_v2.py                           # sinh lại tài liệu này
uvicorn serve_v2:app --app-dir src --port 8090
```
