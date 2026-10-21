# Mô hình dự báo nhu cầu 7 ngày theo SKU (v1.1.0)

## Tóm tắt
* Dự báo **tổng số lượng bán 7 ngày tới** cho từng SKU, kèm **khoảng 80%** (phân vị 10%–90%). Đầu ra khớp struct `Forecast` của Go.
* Trên 12 tuần test (35.845 dòng, 3.298 SKU), WAPE **0.606**, so với SES 0.636 và trung bình 91 ngày 0.658.
  Thắng SES ở 11/12 ngày gốc và MA91 ở 12/12.
* Khoảng 80% bao phủ **83.4%** (đúng mục tiêu), ổn định theo nhóm mức bán.
* **Đổi lại**: điểm dự báo **thấp hơn thực tế 21%** trên test và RMSE (106.3) kém SES (97.7).
  Đừng dùng riêng `expected_units` làm mức tồn tối thiểu; dùng `upper_units` hoặc cộng thêm tồn đệm.
* Mô hình chỉ đọc lịch sử bán, **không bao giờ ghi vào tồn kho**. SKU không đủ bằng chứng thì bị bỏ qua, không trả số đoán.

## Dữ liệu
UCI **Online Retail II** (id 502, CC BY 4.0): 1.067.371 dòng giao dịch bán lẻ/sỉ của một cửa hàng online ở Anh, 12/2009–12/2011.
Sau khi bỏ hoá đơn huỷ, số lượng/giá ≤ 0 và mã không phải hàng hoá: 1.036.877 dòng, 4.878 SKU, 739 ngày lịch.
Mục tiêu = tổng số lượng theo ngày lịch và SKU (ngày không có đơn = 0). Băm SHA-256 bảng chuẩn hoá: `data/processed/manifest.json`.
**Không có dữ liệu của shop thật** trong huấn luyện.

## Cách đánh giá (rolling origin, mỗi tuần một ngày gốc)
| Tập | Ngày gốc | Dùng để |
|---|---|---|
| Train | 91 → 563 | huấn luyện; nhãn kết thúc trước validation |
| Validation | 12 ngày gốc, 2011-06-24 → 2011-09-09 | chọn hàm mất mát, siêu tham số, ngưỡng lai, đặc trưng, early stopping |
| Test | 12 ngày gốc, 2011-09-16 → 2011-12-09 | báo cáo kết quả |

Đủ điều kiện (chung cho mọi mô hình): ≥ 56 ngày lịch sử và có bán trong 91 ngày gần nhất. Mô hình cuối refit trên train+validation.
Đặc trưng chỉ dùng dữ liệu ≤ ngày gốc.

**Việc phải nói rõ về tính độc lập của test.** Tôi đã xem test nhiều hơn một lần: lần đầu cho LightGBM có đặc trưng lịch (hoà với SES),
sau đó thấy nó yếu ở nhóm SKU bán ít và ở hai tuần cuối. Hai quyết định tiếp theo — (1) tách nhóm SKU bán ít sang SES,
(2) bỏ đặc trưng lịch — đều xuất phát từ quan sát đó, dù ngưỡng và quy tắc nhận được tính/đặt trên validation
(với (2), quy tắc "nhận nếu WAPE validation kém không quá 0.005" được viết trước khi chạy). Vì vậy con số test dưới đây
**lạc quan hơn một chút** so với một test hoàn toàn chưa bị nhìn trước; hãy coi nó là bằng chứng sơ bộ.

## Kết quả trên test
| Mô hình | WAPE | MAE | RMSE | Lệch |
|---|---|---|---|---|
| Trung bình 91 ngày | 0.658 | 32.1 | 104.8 | -18.8% |
| SES (α=0.05) | 0.636 | 31.1 | 97.7 | -5.1% |
| LightGBM thuần (mọi SKU) | 0.609 | 29.7 | 106.3 | -20.5% |
| **Mô hình cuối: SES nếu bán 91 ngày < 101 sp, ngược lại LightGBM** | 0.606 | 29.6 | 106.3 | -21.3% |

Hiệu WAPE (mô hình cuối − baseline), bootstrap 2.000 lần theo ngày gốc:
* so với SES: trung bình -0.0304, khoảng 90% [-0.0432, -0.0176]
* so với MA91: trung bình -0.0521, khoảng 90% [-0.0591, -0.0454]

### Theo mức bán 91 ngày (WAPE) và độ bao phủ khoảng 80%
| Nhóm | Số dòng | MA91 | SES | LightGBM | Cuối | Bao phủ |
|---|---|---|---|---|---|---|
| 1-20 | 8817 | 1.088 | 1.099 | 1.258 | 1.099 | 88% |
| 21-100 | 7913 | 0.974 | 0.946 | 0.988 | 0.946 | 86% |
| 101-500 | 9548 | 0.801 | 0.775 | 0.748 | 0.748 | 81% |
| >500 | 9567 | 0.611 | 0.59 | 0.557 | 0.557 | 79% |

LightGBM thuần thua SES ở nhóm SKU bán ít (cả trên validation lẫn test) — đó là lý do có quy tắc lai.

### Theo ngày gốc (WAPE)
| Ngày gốc | MA91 | SES | Cuối |
|---|---|---|---|
| 2011-09-16 | 0.691 | 0.661 | 0.627 |
| 2011-09-23 | 0.664 | 0.682 | 0.606 |
| 2011-09-30 | 0.681 | 0.651 | 0.627 |
| 2011-10-07 | 0.723 | 0.749 | 0.703 |
| 2011-10-14 | 0.677 | 0.654 | 0.617 |
| 2011-10-21 | 0.752 | 0.751 | 0.671 |
| 2011-10-28 | 0.679 | 0.651 | 0.613 |
| 2011-11-04 | 0.617 | 0.591 | 0.58 |
| 2011-11-11 | 0.586 | 0.517 | 0.545 |
| 2011-11-18 | 0.596 | 0.568 | 0.551 |
| 2011-11-25 | 0.579 | 0.572 | 0.54 |
| 2011-12-02 | 0.704 | 0.674 | 0.644 |

## Những gì đã thử
* Hàm mất mát (validation): tweedie 1.1/1.3/1.5, poisson, l1, l2 và biến thể chuẩn hoá theo quy mô SKU. Tweedie 1.5 tốt nhất cho giá trị kỳ vọng.
  Tìm ngẫu nhiên 10 cấu hình cây chỉ cải thiện 0.7109 → 0.7074 (trong mức nhiễu).
* Bỏ giá tuyệt đối (GBP) và tổng thị trường tuyệt đối: validation gần như không đổi (0.711 vs 0.712), nên mô hình **chuyển được sang VND**.
  Thay bằng thứ hạng giá trong danh mục và chỉ số mùa vụ cả cửa hàng (tỉ lệ).
* Trộn LightGBM với SES: validation chọn trọng số 1.0 (trộn không giúp) → bỏ.
* Bỏ đặc trưng lịch (`doy`, `month`, `days_to_xmas`): validation lai 0.695 so với 0.699 khi có lịch → nhận.
  Lý do chính là chuyển miền (mùa Giáng sinh của cửa hàng Anh không phải quy luật của shop khác). Bản có lịch (v1.0) lưu ở `models/v1.0_calendar/`.
* Chưa thử: LSTM/GRU, ARIMA/ETS đầy đủ theo SKU, đặc trưng khách hàng (app không có). Kế hoạch đồ án có mục LSTM nhỏ; kết quả ở đây
  cho thấy nhu cầu thưa với nhiều đơn sỉ đột biến là phần khó, nhưng việc LSTM có đổi kết luận hay không **chưa được kiểm**.

## Hạn chế (đọc trước khi dùng)
1. **Chuyển miền**: huấn luyện trên cửa hàng Anh (GBP, nhiều khách sỉ). Chưa kiểm trên dữ liệu shop thật; nên huấn luyện lại hoặc ít nhất đo lại khi có lịch sử bán của shop.
2. **Lệch âm** (-21% trên test): dự báo thấp hơn thực tế khi nhu cầu cả cửa hàng tăng. RMSE kém SES.
3. Test chỉ 12 tuần, một cửa hàng, và đã bị nhìn trước (xem trên).
4. Thử với chuỗi tổng hợp bán rất đều (8–14 sp/ngày, không ngày nào bằng 0) cho dự báo ~97 sp/tuần trong khi nhịp bán là ~77: dữ liệu loại này
   hiếm trong tập huấn luyện nên mô hình ngoại suy kém. Chuỗi thật thường thưa hơn, nhưng đây là dấu hiệu cần theo dõi.
5. SKU mới (< 56 ngày) và SKU không bán trong 91 ngày bị **bỏ qua**.
6. Horizon ≠ 7 ngày chỉ là quy đổi tỉ lệ từ dự báo 7 ngày, chưa đo riêng.
7. Đặc trưng `shop_idx*`, `price_*` cần Go gửi `shop_daily_totals` và `catalog_prices`; thiếu thì dịch vụ chạy nhưng báo `degraded_features`.

## Hợp đồng dịch vụ
`GET /health` — trạng thái, phiên bản.
`POST /forecast` — `series[]` (≤ 500 SKU, mỗi SKU có `daily[{date, qty, orders?, price?}]`), tuỳ chọn `horizon_days` (1–90),
`as_of`, `shop_daily_totals`, `catalog_prices`. Trả `forecasts[]` (`expected_units`, `lower_units`, `upper_units`, `interval_level`, `method`, `rationale`),
`omitted[]` (SKU không đủ lịch sử) và `degraded_features`. Dữ liệu sai trả 422. Dịch vụ từ chối khởi động nếu băm tệp mô hình không khớp `model_card.json`.

## Chạy lại
```
python -m venv .venv && .venv/Scripts/pip install -r requirements.txt
# tải https://archive.ics.uci.edu/static/public/502/online+retail+ii.zip vào data/raw/online_retail_ii.zip
python src/prepare.py     # chuẩn hoá + manifest
python src/train.py       # validation: chọn cấu hình
python src/tune.py        # siêu tham số trên validation
python src/final.py       # refit + đo test bản có lịch (v1.0)
python src/segments.py    # ngưỡng lai trên validation
python src/hybrid.py      # đo bản lai có lịch
python src/nocal.py       # bản không lịch (v1.1)
python src/finalize.py    # đóng gói v1.1.0, đo khoảng 80% và bootstrap
python src/make_readme.py # sinh lại README này
uvicorn serve:app --app-dir src --port 8090
```
Seed cố định (`seed=7`, tìm kiếm `20261021`).
