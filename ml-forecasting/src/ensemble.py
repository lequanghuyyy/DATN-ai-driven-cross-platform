"""Kết hợp LightGBM với SES. Trọng số chọn trên VALIDATION, rồi mới áp lên test (đã mở ở final.py)."""
from __future__ import annotations

import json
import pathlib
import sys

import lightgbm as lgb
import numpy as np
import pandas as pd

sys.path.insert(0, str(pathlib.Path(__file__).parent))
from baselines import attach  # noqa: E402
from features import load_matrices  # noqa: E402
from train import FEATURES, MOD, RES, ROOT, metrics, split_origins  # noqa: E402

val = json.load(open(RES / "validation.json", encoding="utf-8"))
tune = json.load(open(RES / "tuning.json", encoding="utf-8"))["best"]
dates, skus, Q, P, O, first = load_matrices(ROOT / "data/processed/panel.parquet")
train_o, val_o, test_o, refit_o = split_origins(len(dates))
table = pd.read_parquet(ROOT / "data/processed/table.parquet")
tr = table[table.t.isin(train_o)].reset_index(drop=True)
va = attach(table[table.t.isin(val_o)].reset_index(drop=True), Q, first, val["baseline_params"])
te = attach(table[table.t.isin(test_o)].reset_index(drop=True), Q, first, val["baseline_params"])

params = dict(objective="tweedie", tweedie_variance_power=1.5, learning_rate=0.05, bagging_freq=1, verbose=-1,
              num_threads=8, seed=7, **tune["params"])
m_tr = lgb.train(params, lgb.Dataset(tr[FEATURES], tr.y), num_boost_round=tune["iters"])
va["f_lgb"] = m_tr.predict(va[FEATURES])
te["f_lgb"] = lgb.Booster(model_file=str(MOD / "demand_mean.txt")).predict(te[FEATURES])

weights = [round(w, 2) for w in np.arange(0, 1.01, 0.1)]
ref = metrics(va.y, va.f_ses)
rows = []
for w in weights:
    m = metrics(va.y, w * va.f_lgb + (1 - w) * va.f_ses)
    # tiêu chí chọn: trung bình tỉ lệ cải thiện WAPE và RMSE so với SES (không thiên về trung vị)
    score = 0.5 * (m["wape"] / ref["wape"]) + 0.5 * (m["rmse"] / ref["rmse"])
    rows.append({"w_lgb": w, "val": m, "score": score})
best = min(rows, key=lambda r: r["score"])
print("chọn w_lgb =", best["w_lgb"], "score", round(best["score"], 4))
for r in rows:
    print(r["w_lgb"], round(r["val"]["wape"], 4), round(r["val"]["rmse"], 2), round(r["score"], 4))

w = best["w_lgb"]
te["f_blend"] = w * te.f_lgb + (1 - w) * te.f_ses
out = {"w_lgb": w, "val_curve": rows, "test": {n: metrics(te.y, te[n]) for n in ("f_ses", "f_lgb", "f_blend", "f_ma91")}}
seg = {}
bins = pd.cut(te.s91, [-1, 0, 20, 100, 500, 1e9], labels=["0", "1-20", "21-100", "101-500", ">500"])
for b, g in te.groupby(bins, observed=True):
    seg[str(b)] = {"rows": int(len(g)), **{n: round(metrics(g.y, g[n])["wape"], 3) for n in ("f_ses", "f_lgb", "f_blend")}}
out["test_by_volume"] = seg
per = [{"origin": str(dates[t].date()), **{n: round(metrics(g.y, g[n])["wape"], 3) for n in ("f_ses", "f_lgb", "f_blend")}}
       for t, g in te.groupby("t")]
out["test_per_origin"] = per
json.dump(out, open(RES / "ensemble.json", "w", encoding="utf-8"), indent=2, ensure_ascii=False)
print("TEST", {k: {a: round(b, 3) for a, b in v.items() if a != "n"} for k, v in out["test"].items()})
print("by volume", seg)
print("origins blend<ses:", sum(p["f_blend"] < p["f_ses"] for p in per), "/", len(per))
