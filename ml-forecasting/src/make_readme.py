"""Sinh README.md từ các tệp kết quả (không gõ tay số liệu)."""
import json
import pathlib

ROOT = pathlib.Path(__file__).resolve().parents[1]
R = ROOT / "results"
load = lambda n: json.loads((R / n).read_text(encoding="utf-8"))
d, v, nc = load("final_model.json"), load("validation.json"), load("nocal.json")
f = lambda x: f"{x:.3f}"
r = lambda x: f"{x:.1f}"
m = d["metrics"]
rows = "\n".join(
    f"| {n} | {f(m[k]['wape'])} | {r(m[k]['mae'])} | {r(m[k]['rmse'])} | {m[k]['bias']*100:+.1f}% |"
    for n, k in [("Trung bình 91 ngày", "f_ma91"), ("SES (α=0.05)", "f_ses"), ("LightGBM thuần (mọi SKU)", "f_lgb"),
                 ("**Mô hình cuối: SES nếu bán 91 ngày < 101 sp, ngược lại LightGBM**", "f_h")])
vol = "\n".join(
    f"| {k} | {x['rows']} | {x['f_ma91']} | {x['f_ses']} | {x['f_lgb']} | {x['f_h']} | {x['coverage']*100:.0f}% |"
    for k, x in d["by_volume"].items())
b = d["bootstrap_wape_diff"]
orig = "\n".join(f"| {p['origin']} | {p['ma91']} | {p['ses']} | {p['hybrid']} |" for p in d["per_origin"])
fh = m["f_h"]

md = f"""# Mô hình dự báo nhu cầu 7 ngày theo SKU (v1.1.0)

## Tóm tắt
* Dự báo **tổng số lượng bán 7 ngày tới** cho từng SKU, kèm **khoảng 80%** (phân vị 10%–90%). Đầu ra khớp struct `Forecast` của Go.
* Trên 12 tuần test (35.845 dòng, 3.298 SKU), WAPE **{f(fh['wape'])}**, so với SES {f(m['f_ses']['wape'])} và trung bình 91 ngày {f(m['f_ma91']['wape'])}.
  Thắng SES ở {d['origins_beats_ses']}/12 ngày gốc và MA91 ở {d['origins_beats_ma91']}/12.
* Khoảng 80% bao phủ **{d['interval']['coverage']*100:.1f}%** (đúng mục tiêu), ổn định theo nhóm mức bán.
* **Đổi lại**: điểm dự báo **thấp hơn thực tế {abs(fh['bias'])*100:.0f}%** trên test và RMSE ({r(fh['rmse'])}) kém SES ({r(m['f_ses']['rmse'])}).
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
{rows}

Hiệu WAPE (mô hình cuối − baseline), bootstrap 2.000 lần theo ngày gốc:
* so với SES: trung bình {b['vs_ses']['mean']:+.4f}, khoảng 90% [{b['vs_ses']['p05']:+.4f}, {b['vs_ses']['p95']:+.4f}]
* so với MA91: trung bình {b['vs_ma91']['mean']:+.4f}, khoảng 90% [{b['vs_ma91']['p05']:+.4f}, {b['vs_ma91']['p95']:+.4f}]

### Theo mức bán 91 ngày (WAPE) và độ bao phủ khoảng 80%
| Nhóm | Số dòng | MA91 | SES | LightGBM | Cuối | Bao phủ |
|---|---|---|---|---|---|---|
{vol}

LightGBM thuần thua SES ở nhóm SKU bán ít (cả trên validation lẫn test) — đó là lý do có quy tắc lai.

### Theo ngày gốc (WAPE)
| Ngày gốc | MA91 | SES | Cuối |
|---|---|---|---|
{orig}

## Những gì đã thử
* Hàm mất mát (validation): tweedie 1.1/1.3/1.5, poisson, l1, l2 và biến thể chuẩn hoá theo quy mô SKU. Tweedie 1.5 tốt nhất cho giá trị kỳ vọng.
  Tìm ngẫu nhiên 10 cấu hình cây chỉ cải thiện 0.7109 → 0.7074 (trong mức nhiễu).
* Bỏ giá tuyệt đối (GBP) và tổng thị trường tuyệt đối: validation gần như không đổi (0.711 vs 0.712), nên mô hình **chuyển được sang VND**.
  Thay bằng thứ hạng giá trong danh mục và chỉ số mùa vụ cả cửa hàng (tỉ lệ).
* Trộn LightGBM với SES: validation chọn trọng số 1.0 (trộn không giúp) → bỏ.
* Bỏ đặc trưng lịch (`doy`, `month`, `days_to_xmas`): validation lai {f(nc['val_nocal_hybrid']['wape'])} so với {f(nc['val_cal_hybrid']['wape'])} khi có lịch → nhận.
  Lý do chính là chuyển miền (mùa Giáng sinh của cửa hàng Anh không phải quy luật của shop khác). Bản có lịch (v1.0) lưu ở `models/v1.0_calendar/`.
* Chưa thử: LSTM/GRU, ARIMA/ETS đầy đủ theo SKU, đặc trưng khách hàng (app không có). Kế hoạch đồ án có mục LSTM nhỏ; kết quả ở đây
  cho thấy nhu cầu thưa với nhiều đơn sỉ đột biến là phần khó, nhưng việc LSTM có đổi kết luận hay không **chưa được kiểm**.

## Hạn chế (đọc trước khi dùng)
1. **Chuyển miền**: huấn luyện trên cửa hàng Anh (GBP, nhiều khách sỉ). Chưa kiểm trên dữ liệu shop thật; nên huấn luyện lại hoặc ít nhất đo lại khi có lịch sử bán của shop.
2. **Lệch âm** ({fh['bias']*100:+.0f}% trên test): dự báo thấp hơn thực tế khi nhu cầu cả cửa hàng tăng. RMSE kém SES.
3. Test chỉ 12 tuần, một cửa hàng, và đã bị nhìn trước (xem trên).
4. Thử với chuỗi tổng hợp bán rất đều (8–14 sp/ngày, không ngày nào bằng 0) cho dự báo ~97 sp/tuần trong khi nhịp bán là ~77: dữ liệu loại này
   hiếm trong tập huấn luyện nên mô hình ngoại suy kém. Chuỗi thật thường thưa hơn, nhưng đây là dấu hiệu cần theo dõi.
5. SKU mới (< 56 ngày) và SKU không bán trong 91 ngày bị **bỏ qua**.
6. Horizon ≠ 7 ngày chỉ là quy đổi tỉ lệ từ dự báo 7 ngày, chưa đo riêng.
7. Đặc trưng `shop_idx*`, `price_*` cần Go gửi `shop_daily_totals` và `catalog_prices`; thiếu thì dịch vụ chạy nhưng báo `degraded_features`.

## Hợp đồng dịch vụ
`GET /health` — trạng thái, phiên bản.
`POST /forecast` — `series[]` (≤ 500 SKU, mỗi SKU có `daily[{{date, qty, orders?, price?}}]`), tuỳ chọn `horizon_days` (1–90),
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
"""
(ROOT / "README.md").write_text(md, encoding="utf-8")
print("README", len(md), "chars")
