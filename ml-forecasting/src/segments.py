"""Trên VALIDATION: LightGBM có thua SES ở nhóm SKU bán ít không? Nếu có, chọn ngưỡng ở đây."""
from __future__ import annotations
import json, pathlib, sys
import lightgbm as lgb, numpy as np, pandas as pd
sys.path.insert(0, str(pathlib.Path(__file__).parent))
from baselines import attach
from features import load_matrices
from train import FEATURES, RES, ROOT, metrics, split_origins

val = json.load(open(RES / "validation.json", encoding="utf-8"))
tune = json.load(open(RES / "tuning.json", encoding="utf-8"))["best"]
dates, skus, Q, P, O, first = load_matrices(ROOT / "data/processed/panel.parquet")
train_o, val_o, test_o, refit_o = split_origins(len(dates))
table = pd.read_parquet(ROOT / "data/processed/table.parquet")
tr = table[table.t.isin(train_o)].reset_index(drop=True)
va = attach(table[table.t.isin(val_o)].reset_index(drop=True), Q, first, val["baseline_params"])
params = dict(objective="tweedie", tweedie_variance_power=1.5, learning_rate=0.05, bagging_freq=1, verbose=-1,
              num_threads=8, seed=7, **tune["params"])
va["f_lgb"] = lgb.train(params, lgb.Dataset(tr[FEATURES], tr.y), num_boost_round=tune["iters"]).predict(va[FEATURES])
out = {}
bins = pd.cut(va.s91, [-1, 0, 5, 10, 20, 50, 100, 500, 1e9], labels=["0", "1-5", "6-10", "11-20", "21-50", "51-100", "101-500", ">500"])
for b, g in va.groupby(bins, observed=True):
    out[str(b)] = {"rows": len(g), "ses": round(metrics(g.y, g.f_ses)["wape"], 3), "ma91": round(metrics(g.y, g.f_ma91)["wape"], 3),
                   "lgb": round(metrics(g.y, g.f_lgb)["wape"], 3), "bias_lgb": round(metrics(g.y, g.f_lgb)["bias"], 3)}
    print(b, out[str(b)])
# quy tắc: dưới ngưỡng thr dùng SES, từ ngưỡng trở lên dùng LightGBM; ngưỡng chọn trên validation
best = None
for thr in (0, 6, 11, 21, 51, 101):
    f = np.where(va.s91 < thr, va.f_ses, va.f_lgb)
    m = metrics(va.y, f)
    print("thr", thr, round(m["wape"], 4), round(m["rmse"], 2))
    if best is None or m["wape"] < best[1]["wape"]:
        best = (thr, m)
print("BEST thr", best[0], best[1])
json.dump({"by_volume_val": out, "best_threshold": best[0], "best_val": best[1]}, open(RES / "segments.json", "w", encoding="utf-8"), indent=2)
