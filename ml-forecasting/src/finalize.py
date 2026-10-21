"""Đóng gói v1.1.0: mô hình kỳ vọng không đặc trưng lịch + hai phân vị cùng bộ đặc trưng.
Đo khoảng 80% và so với SES trên test, ghi results/final_model.json."""
from __future__ import annotations
import hashlib, json, pathlib, shutil, sys
import lightgbm as lgb, numpy as np, pandas as pd
sys.path.insert(0, str(pathlib.Path(__file__).parent))
from baselines import attach
from features import load_matrices
from final import BASE, fit, fit_early
from train import FEATURES, MOD, RES, ROOT, metrics, split_origins

F2 = [f for f in FEATURES if f not in {"doy", "month", "days_to_xmas"}]
val = json.load(open(RES / "validation.json", encoding="utf-8"))
thr = json.load(open(RES / "segments.json", encoding="utf-8"))["best_threshold"]
dates, skus, Q, P, O, first = load_matrices(ROOT / "data/processed/panel.parquet")
train_o, val_o, test_o, refit_o = split_origins(len(dates))
table = pd.read_parquet(ROOT / "data/processed/table.parquet")
tr = table[table.t.isin(train_o)].reset_index(drop=True)
rf = table[table.t.isin(refit_o)].reset_index(drop=True)
va = table[table.t.isin(val_o)].reset_index(drop=True)
te = attach(table[table.t.isin(test_o)].reset_index(drop=True), Q, first, val["baseline_params"])

import final  # dùng lại hàm fit với danh sách đặc trưng mới
final.FEATURES[:] = F2
mean = lgb.Booster(model_file=str(MOD / "demand_mean_nocal.txt"))
q = {}
for a in (0.1, 0.9):
    params = {**BASE, "objective": "quantile", "alpha": a}
    b = fit_early(tr, va, params, False)
    q[a] = fit(rf, params, int(b.best_iteration * 1.15), False).booster
    print("quantile", a, b.best_iteration, flush=True)

te["f_lgb"] = mean.predict(te[F2])
te["f_h"] = np.where(te.s91 < thr, te.f_ses, te.f_lgb)
lo = np.minimum(np.maximum(q[0.1].predict(te[F2]), 0), te.f_h)
hi = np.maximum(q[0.9].predict(te[F2]), te.f_h)
res = {"version": "1.1.0", "threshold_s91": thr,
       "metrics": {n: metrics(te.y, te[n]) for n in ("f_ma91", "f_ses", "f_lgb", "f_h")},
       "interval": {"coverage": float(((te.y >= lo) & (te.y <= hi)).mean()), "mean_width": float((hi - lo).mean())}}
bins = pd.cut(te.s91, [-1, 0, 20, 100, 500, 1e9], labels=["0", "1-20", "21-100", "101-500", ">500"])
res["by_volume"] = {}
for b_, g in te.groupby(bins, observed=True):
    i = g.index
    res["by_volume"][str(b_)] = {"rows": int(len(g)), "coverage": round(float(((g.y >= lo[i]) & (g.y <= hi[i])).mean()), 3),
                                 **{n: round(metrics(g.y, g[n])["wape"], 3) for n in ("f_ma91", "f_ses", "f_lgb", "f_h")}}
per = [{"origin": str(dates[t].date()), "ses": round(metrics(g.y, g.f_ses)["wape"], 3), "ma91": round(metrics(g.y, g.f_ma91)["wape"], 3),
        "hybrid": round(metrics(g.y, g.f_h)["wape"], 3)} for t, g in te.groupby("t")]
res["per_origin"] = per
res["origins_beats_ses"] = int(sum(p["hybrid"] < p["ses"] for p in per))
res["origins_beats_ma91"] = int(sum(p["hybrid"] < p["ma91"] for p in per))
rng = np.random.default_rng(1); tt = sorted(te.t.unique()); d_ses = []; d_ma = []
for _ in range(2000):
    g = pd.concat([te[te.t == t] for t in rng.choice(tt, len(tt), replace=True)])
    h = metrics(g.y, g.f_h)["wape"]
    d_ses.append(h - metrics(g.y, g.f_ses)["wape"]); d_ma.append(h - metrics(g.y, g.f_ma91)["wape"])
pc = lambda a: {"mean": float(np.mean(a)), "p05": float(np.percentile(a, 5)), "p95": float(np.percentile(a, 95))}
res["bootstrap_wape_diff"] = {"vs_ses": pc(d_ses), "vs_ma91": pc(d_ma)}

# lưu trữ v1.0 (có lịch) rồi ghi v1.1
old = MOD / "v1.0_calendar"; old.mkdir(exist_ok=True)
for n in ("demand_mean.txt", "demand_median.txt", "demand_q10.txt", "demand_q90.txt", "model_card.json"):
    if (MOD / n).exists(): shutil.copy2(MOD / n, old / n)
shutil.copy2(MOD / "demand_mean_nocal.txt", MOD / "demand_mean.txt")
q[0.1].save_model(str(MOD / "demand_q10.txt")); q[0.9].save_model(str(MOD / "demand_q90.txt"))
(MOD / "demand_mean_nocal.txt").unlink(); (MOD / "demand_median.txt").unlink(missing_ok=True)
card = json.loads((MOD / "model_card.json").read_text(encoding="utf-8"))
card.update({"version": "1.1.0", "features": F2, "scaled_target": False,
             "files": {n: hashlib.sha256((MOD / f"demand_{n}.txt").read_bytes()).hexdigest() for n in ("mean", "q10", "q90")},
             "test_metrics_hybrid": res["metrics"]["f_h"], "test_metrics_ses": res["metrics"]["f_ses"], "test_metrics_ma91": res["metrics"]["f_ma91"],
             "interval": {"level": 0.8, "method": "lightgbm quantile 0.1 / 0.9", "test_coverage": res["interval"]["coverage"]},
             "changes_vs_1.0": "bỏ doy, month, days_to_xmas (chuyển miền); chọn trên validation theo quy tắc đặt trước",
             "limitations": ["Huấn luyện trên Online Retail II (UK 2009-2011, GBP), không phải dữ liệu của shop này.",
                             "Dự báo thấp hơn thực tế (lệch âm) trong mùa cao điểm; không dùng riêng làm mức tồn tối thiểu, hãy dùng upper_units.",
                             "SKU dưới 101 sp/91 ngày dùng SES; SKU mới (<56 ngày) bị bỏ qua, không dự báo.",
                             "Chỉ 12 tuần test; chênh lệch nhỏ giữa các mô hình chưa đủ bằng chứng thống kê."]})
card.pop("test_metrics", None)
(MOD / "model_card.json").write_text(json.dumps(card, indent=2, ensure_ascii=False), encoding="utf-8")
json.dump(res, open(RES / "final_model.json", "w", encoding="utf-8"), indent=2, ensure_ascii=False)
r = lambda m: {a: round(b, 3) for a, b in m.items() if a != "n"}
for k, v in res["metrics"].items(): print(k, r(v))
print("interval", res["interval"]); print(res["by_volume"])
print("beats ses", res["origins_beats_ses"], "beats ma91", res["origins_beats_ma91"], "/12"); print(res["bootstrap_wape_diff"])
