"""Mô hình cuối = quy tắc cố định chọn trên validation: SES nếu bán 91 ngày < 101 sp, ngược lại LightGBM.
Đo trên test (đã khoá, không chỉnh thêm) và ghi bảng kết quả."""
from __future__ import annotations
import json, pathlib, sys
import lightgbm as lgb, numpy as np, pandas as pd
sys.path.insert(0, str(pathlib.Path(__file__).parent))
from baselines import attach
from features import load_matrices
from train import FEATURES, MOD, RES, ROOT, metrics, split_origins

THR = json.load(open(RES / "segments.json", encoding="utf-8"))["best_threshold"]
val = json.load(open(RES / "validation.json", encoding="utf-8"))
dates, skus, Q, P, O, first = load_matrices(ROOT / "data/processed/panel.parquet")
train_o, val_o, test_o, refit_o = split_origins(len(dates))
table = pd.read_parquet(ROOT / "data/processed/table.parquet")
te = attach(table[table.t.isin(test_o)].reset_index(drop=True), Q, first, val["baseline_params"])
X = te[FEATURES]
te["f_lgb"] = lgb.Booster(model_file=str(MOD / "demand_mean.txt")).predict(X)
lo = np.minimum(np.maximum(lgb.Booster(model_file=str(MOD / "demand_q10.txt")).predict(X), 0), te.f_lgb)
hi = np.maximum(lgb.Booster(model_file=str(MOD / "demand_q90.txt")).predict(X), te.f_lgb)
te["f_hybrid"] = np.where(te.s91 < THR, te.f_ses, te.f_lgb)
# khoảng cho nhóm dùng SES: giữ phân vị của LightGBM nhưng phải chứa điểm dự báo
lo = np.minimum(lo, te.f_hybrid)
hi = np.maximum(hi, te.f_hybrid)

res = {"threshold_s91": THR, "metrics": {n: metrics(te.y, te[n]) for n in ("f_ma91", "f_ses", "f_lgb", "f_hybrid")}}
res["interval"] = {"coverage": float(((te.y >= lo) & (te.y <= hi)).mean()), "mean_width": float((hi - lo).mean())}
bins = pd.cut(te.s91, [-1, 0, 20, 100, 500, 1e9], labels=["0", "1-20", "21-100", "101-500", ">500"])
res["by_volume"] = {}
for b, g in te.groupby(bins, observed=True):
    idx = g.index
    res["by_volume"][str(b)] = {"rows": int(len(g)), "coverage": round(float(((g.y >= lo[idx]) & (g.y <= hi[idx])).mean()), 3),
                                **{n: round(metrics(g.y, g[n])["wape"], 3) for n in ("f_ma91", "f_ses", "f_lgb", "f_hybrid")}}
per = [{"origin": str(dates[t].date()), **{n: round(metrics(g.y, g[n])["wape"], 3) for n in ("f_ses", "f_lgb", "f_hybrid")}}
       for t, g in te.groupby("t")]
res["per_origin"] = per
res["origins_hybrid_beats_ses"] = int(sum(p["f_hybrid"] < p["f_ses"] for p in per))
res["origins_hybrid_beats_ma91"] = None
m91 = {t: metrics(g.y, g.f_ma91)["wape"] for t, g in te.groupby("t")}
res["origins_hybrid_beats_ma91"] = int(sum(p["f_hybrid"] < m91[t] for p, t in zip(per, sorted(m91))))
# khoảng tin cậy bootstrap theo ngày gốc cho hiệu WAPE hybrid - ses (độ ngẫu nhiên khi chỉ có 12 tuần)
rng = np.random.default_rng(1)
tt = sorted(te.t.unique())
diffs = []
for _ in range(2000):
    pick = rng.choice(tt, len(tt), replace=True)
    g = pd.concat([te[te.t == t] for t in pick])
    diffs.append(metrics(g.y, g.f_hybrid)["wape"] - metrics(g.y, g.f_ses)["wape"])
res["bootstrap_wape_diff_hybrid_minus_ses"] = {"mean": float(np.mean(diffs)), "p05": float(np.percentile(diffs, 5)), "p95": float(np.percentile(diffs, 95))}
json.dump(res, open(RES / "hybrid.json", "w", encoding="utf-8"), indent=2, ensure_ascii=False)
for k, v in res["metrics"].items(): print(k, {a: round(b, 3) for a, b in v.items() if a != "n"})
print("interval", res["interval"]); print(res["by_volume"])
print("beats ses", res["origins_hybrid_beats_ses"], "beats ma91", res["origins_hybrid_beats_ma91"], "of", len(per))
print("bootstrap", res["bootstrap_wape_diff_hybrid_minus_ses"])
