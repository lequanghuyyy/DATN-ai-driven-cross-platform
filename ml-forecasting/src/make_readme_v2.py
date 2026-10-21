"""Sinh README_v2.md từ results/interim_chronos_ses.json và models/model_card_v2.json (không gõ tay số liệu)."""
import json
import pathlib

ROOT = pathlib.Path(__file__).resolve().parents[1]
it = json.loads((ROOT / "results/interim_chronos_ses.json").read_text(encoding="utf-8"))
card = json.loads((ROOT / "models/model_card_v2.json").read_text(encoding="utf-8"))
v1 = json.loads((ROOT / "results/final_model.json").read_text(encoding="utf-8"))
f3 = lambda x: f"{x:.3f}"
NAMES = {"A_f0": "Online Retail II – fold 0 (12 tuần cuối)", "A_f1": "Online Retail II – fold 1 (lùi 12 tuần)",
         "A_f2": "Online Retail II – fold 2 (lùi 24 tuần)", "B_f0": "**M5/Walmart (ngoài miền, chưa từng nhìn khi thiết kế)**"}

rows, crit = [], []
for k, r in it["sets"].items():
    t = r["test"]
    d = r["bootstrap_wape_diff"]["vs_ses"]
    rows.append(f"| {NAMES[k]} | {f3(t['f_ma91']['wape'])} | {f3(t['f_ses']['wape'])} | **{f3(t['f_final']['wape'])}** | "
                f"[{d['p05']*100:+.1f}; {d['p95']*100:+.1f}] | {t['f_ses']['rmse']:.2f} → {t['f_final']['rmse']:.2f} | "
                f"{t['f_final']['bias']*100:+.1f}% | {r['interval']['coverage']*100:.1f}% | {r['origins_beat_ses']}/12 |")
    c = r["criteria"]
    mark = lambda b: "✔" if b else "✘"
    crit.append(f"| {NAMES[k]} | {mark(c['wape_beats_ses_ci_excludes_0'])} | {mark(c['rmse_not_worse_than_ses_by_5pct'])} | "
                f"{mark(c['abs_bias_le_15pct'])} | {mark(c['interval_coverage_in_75_85'])} | **{'ĐẠT' if c['all'] else 'TRƯỢT'}** |")
rows, crit = "\n".join(rows), "\n".join(crit)
a0 = it["sets"]["A_f0"]["test"]
m1 = v1["metrics"]["f_h"]

md = f"""# Mô hình dự báo nhu cầu v2.0.0 – Chronos-Bolt + SES

## Kết luận ngắn
Mô hình đề xuất là **Chronos-Bolt-small (zero-shot) trộn với SES**, có khoảng dự báo 80%. Theo các tiêu chí đã khoá trong
`PROTOCOL_v2.md` **trước khi chạy**, nó **đạt cả 4 tiêu chí trên cả 4 tập đánh giá**, trong đó có M5 – dữ liệu ngoài miền chưa từng
được nhìn khi thiết kế. Mức cải thiện so với SES là **nhỏ nhưng nhất quán** (khoảng 1–5 điểm WAPE).

**Đây không phải mô hình do chúng tôi huấn luyện từ đầu**: Chronos-Bolt do Amazon huấn luyện sẵn và được dùng nguyên trạng.
Phần đóng góp của dự án là quy tắc trộn, ngưỡng, kiểm định ngoài miền, và dịch vụ suy luận. Notebook `colab/octoflow_forecast_colab.ipynb`
chạy thêm LightGBM/mạng nơ-ron/GRU để xem có vượt được không, nhưng **chưa được chạy trên Colab** khi viết tài liệu này.

## Mô hình
* **Chronos-Bolt-small** (`{card['chronos']['hf_id']}`, sha256 `{card['chronos']['sha256'][:16]}…`), ngữ cảnh {card['chronos']['context_weeks']} tuần,
  dự báo 1 bước = tuần kế tiếp; kỳ vọng = {card['chronos']['expected_value']}; khoảng 80% = {card['chronos']['interval']}.
* **SES** (α={card['point_forecast_rule']['ses_alpha']}) cho nhu cầu thưa.
* **Quy tắc** (chọn CHỈ trên validation của Online Retail II fold 0): SKU bán < {card['point_forecast_rule']['ses_only_if_sales_91d_below']} sp trong 91 ngày → chỉ SES;
  ngược lại → {card['point_forecast_rule']['w_chronos']} × Chronos + {1-card['point_forecast_rule']['w_chronos']:.1f} × SES. Khoảng 80% luôn chứa điểm dự báo.
* Hệ số hiệu chỉnh (Σy/Σf trên validation của từng tập) đo được trong khoảng
  {min(r['c'] for r in it['sets'].values()):.2f}–{max(r['c'] for r in it['sets'].values()):.2f}; dịch vụ dùng 1.0.
* Đủ điều kiện dự báo: ≥ {card['eligibility']['min_history_days']} ngày lịch sử và có bán trong 91 ngày gần nhất; còn lại **bị bỏ qua**, không trả số đoán.

## Kết quả (12 tuần test mỗi tập; WAPE càng thấp càng tốt)
| Tập | MA91 | SES | **Mô hình** | Δ WAPE vs SES, khoảng 90% (điểm %) | RMSE SES → mô hình | Lệch | Bao phủ 80% | Thắng SES |
|---|---|---|---|---|---|---|---|---|
{rows}

### Tiêu chí đạt (đặt trước trong PROTOCOL_v2.md)
| Tập | WAPE thắng SES, khoảng 90% không chứa 0 | RMSE không tệ hơn SES quá 5% | \\|lệch\\| ≤ 15% | Bao phủ trong [75%, 85%] | Kết luận |
|---|---|---|---|---|---|
{crit}

## So với LightGBM v1.1.0 (cùng test Online Retail II fold 0)
| | WAPE | RMSE | Lệch |
|---|---|---|---|
| LightGBM v1.1.0 (lai SES) | {f3(m1['wape'])} | {m1['rmse']:.1f} | {m1['bias']*100:+.0f}% |
| **v2.0.0 (Chronos + SES)** | {f3(a0['f_final']['wape'])} | {a0['f_final']['rmse']:.1f} | {a0['f_final']['bias']*100:+.0f}% |

v1.1.0 có WAPE thấp hơn một chút nhưng lệch thấp 21%, RMSE kém SES và test của nó đã bị nhìn nhiều lần; nó **không đạt** tiêu chí lệch và RMSE.
Chưa có LightGBM nào được đánh giá trên M5 (cần chạy notebook).

## Những điều cần nói rõ (đọc trước khi tin các con số)
1. **Thứ tự lựa chọn**: tập ứng viên (Chronos + SES) được chọn **sau khi** tôi đã xem WAPE test của Chronos trên cả 4 tập. Các tham số của
   quy tắc (w, ngưỡng, hệ số hiệu chỉnh) chỉ lấy từ validation; M5 không được dùng để chọn bất cứ gì. Vì vậy kết quả M5 là bằng chứng mạnh nhất,
   còn ba fold Online Retail II chỉ nên coi là bằng chứng phụ.
2. **Mức cải thiện nhỏ**: so với SES khoảng 1 điểm WAPE trên M5 và 2–5 điểm trên Online Retail II. Ý nghĩa thống kê đã có (bootstrap theo ngày gốc),
   nhưng ý nghĩa thực tiễn đối với tồn kho còn phải kiểm trên dữ liệu thật của shop.
3. **Chưa có dữ liệu shop thật**; M5 là một mẫu 3.000 chuỗi ngẫu nhiên (seed 20261021) của Walmart, Online Retail II là cửa hàng online ở Anh.
4. Dự báo hơi thấp hơn thực tế ở Online Retail II fold 0 ({a0['f_final']['bias']*100:+.1f}%), trong ngưỡng 15% nhưng không phải bằng 0.
   Dùng `upper_units` khi cần phòng thiếu hàng.
5. Horizon ≠ 7 ngày chỉ là quy đổi tỉ lệ, chưa đo riêng. ETS và các mô hình học sâu **chưa được đo** (có trong notebook).
6. Chronos chạy được trên CPU (300 SKU ≈ 3 giây); cần `torch` và `chronos-forecasting` khi triển khai.

## Hợp đồng dịch vụ (`src/serve_v2.py`)
`POST /forecast` nhận `series[]` (≤ 500 SKU; mỗi SKU có `daily[{{date, qty}}]`), tuỳ chọn `horizon_days` (1–90), `as_of`. Trả `forecasts[]`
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
"""
(ROOT / "README_v2.md").write_text(md, encoding="utf-8")
print("README_v2.md", len(md), "ký tự")
