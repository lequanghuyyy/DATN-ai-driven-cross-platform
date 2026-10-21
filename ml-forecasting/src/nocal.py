"""Bản không đặc trưng lịch (doy, month, days_to_xmas). Quy tắc đặt trước: nhận nếu WAPE validation
kém hơn bản có lịch không quá 0.005 (vì lý do chuyển miền, không dựa vào test)."""
from __future__ import annotations
import json, pathlib, sys
import lightgbm as lgb, numpy as np, pandas as pd
sys.path.insert(0, str(pathlib.Path(__file__).parent))
from baselines import attach
from features import load_matrices
from train import FEATURES, MOD, RES, ROOT, metrics, split_origins

CAL = {"doy", "month", "days_to_xmas"}
F2 = [f for f in FEATURES if f not in CAL]
val = json.load(open(RES / "validation.json", encoding="utf-8"))
tune = json.load(open(RES / "tuning.json", encoding="utf-8"))["best"]
seg = json.load(open(RES / "segments.json", encoding="utf-8"))
thr = seg["best_threshold"]
dates, skus, Q, P, O, first = load_matrices(ROOT / "data/processed/panel.parquet")
train_o, val_o, test_o, refit_o = split_origins(len(dates))
table = pd.read_parquet(ROOT / "data/processed/table.parquet")
tr = table[table.t.isin(train_o)].reset_index(drop=True)
rf = table[table.t.isin(refit_o)].reset_index(drop=True)
va = attach(table[table.t.isin(val_o)].reset_index(drop=True), Q, first, val["baseline_params"])
te = attach(table[table.t.isin(test_o)].reset_index(drop=True), Q, first, val["baseline_params"])
base = dict(objective="tweedie", tweedie_variance_power=1.5, learning_rate=0.05, bagging_freq=1, verbose=-1,
            num_threads=8, seed=7, **tune["params"])
dtr = lgb.Dataset(tr[F2], tr.y)
dva = lgb.Dataset(va[F2], va.y, reference=dtr)
b = lgb.train(base, dtr, num_boost_round=3000, valid_sets=[dva], callbacks=[lgb.early_stopping(100, verbose=False)])
va["f_nocal"] = b.predict(va[F2], num_iteration=b.best_iteration)
va_h = np.where(va.s91 < thr, va.f_ses, va.f_nocal)
m_nocal, m_cal = metrics(va.y, va.f_nocal), json.load(open(RES / "segments.json", encoding="utf-8"))["best_val"]
print("val nocal lgb", {k: round(v, 4) for k, v in m_nocal.items() if k != "n"}, "iters", b.best_iteration)
print("val nocal hybrid", {k: round(v, 4) for k, v in metrics(va.y, va_h).items() if k != "n"}, "| con lich hybrid", round(m_cal["wape"], 4))
accept = metrics(va.y, va_h)["wape"] <= m_cal["wape"] + 0.005
print("ACCEPT nocal:", accept)
# refit + test (chỉ báo cáo; quyết định đã đặt ở trên)
m = lgb.train(base, lgb.Dataset(rf[F2], rf.y), num_boost_round=int(b.best_iteration * 1.15))
te["f_nocal"] = m.predict(te[F2])
te["f_nocal_h"] = np.where(te.s91 < thr, te.f_ses, te.f_nocal)
te["f_cal_h"] = np.where(te.s91 < thr, te.f_ses, lgb.Booster(model_file=str(MOD / "demand_mean.txt")).predict(te[FEATURES]))
out = {"accept": bool(accept), "val_nocal_lgb": m_nocal, "val_nocal_hybrid": metrics(va.y, va_h), "val_cal_hybrid": m_cal,
       "test": {n: metrics(te.y, te[n]) for n in ("f_ses", "f_ma91", "f_cal_h", "f_nocal_h")}}
per = [{"origin": str(dates[t].date()), "ses": round(metrics(g.y, g.f_ses)["wape"], 3), "cal": round(metrics(g.y, g.f_cal_h)["wape"], 3),
        "nocal": round(metrics(g.y, g.f_nocal_h)["wape"], 3)} for t, g in te.groupby("t")]
out["per_origin"] = per
if accept:
    m.save_model(str(MOD / "demand_mean_nocal.txt"))
json.dump(out, open(RES / "nocal.json", "w", encoding="utf-8"), indent=2, ensure_ascii=False)
for k, v in out["test"].items(): print("TEST", k, {a: round(x, 3) for a, x in v.items() if a != "n"})
print("origins nocal<ses", sum(p["nocal"] < p["ses"] for p in per), "cal<ses", sum(p["cal"] < p["ses"] for p in per), "/", len(per))
for p in per[-4:]: print(p)
