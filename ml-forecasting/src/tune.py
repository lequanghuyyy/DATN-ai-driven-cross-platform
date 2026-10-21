"""Tìm siêu tham số cấu trúc cây trên VALIDATION (random search, seed cố định). Không đụng test."""
from __future__ import annotations

import json
import pathlib
import random
import sys
import time

import lightgbm as lgb
import pandas as pd

sys.path.insert(0, str(pathlib.Path(__file__).parent))
from features import load_matrices  # noqa: E402
from train import FEATURES, RES, ROOT, metrics, split_origins  # noqa: E402

rng = random.Random(20261021)
dates, *_ = load_matrices(ROOT / "data/processed/panel.parquet")
train_o, val_o, test_o, refit_o = split_origins(len(dates))
table = pd.read_parquet(ROOT / "data/processed/table.parquet")
tr = table[table.t.isin(train_o)].reset_index(drop=True)
va = table[table.t.isin(val_o)].reset_index(drop=True)
dtr = lgb.Dataset(tr[FEATURES], tr.y, free_raw_data=False)
dva = lgb.Dataset(va[FEATURES], va.y, reference=dtr, free_raw_data=False)

base = dict(objective="tweedie", tweedie_variance_power=1.5, learning_rate=0.05, bagging_freq=1,
            verbose=-1, num_threads=8, seed=7)
trials, t0 = [], time.time()
for i in range(10):
    p = dict(num_leaves=rng.choice([15, 31, 63, 127, 255]), min_data_in_leaf=rng.choice([50, 100, 200, 500, 1000]),
             feature_fraction=rng.choice([0.5, 0.7, 0.9]), bagging_fraction=rng.choice([0.6, 0.8, 1.0]),
             lambda_l2=rng.choice([0.0, 5.0, 20.0, 50.0]), max_bin=rng.choice([63, 255]))
    b = lgb.train({**base, **p}, dtr, num_boost_round=3000, valid_sets=[dva], callbacks=[lgb.early_stopping(100, verbose=False)])
    m = metrics(va.y, b.predict(va[FEATURES], num_iteration=b.best_iteration))
    trials.append({"params": p, "iters": int(b.best_iteration), **m})
    print(i, p, int(b.best_iteration), round(m["wape"], 4), round(m["rmse"], 2), f"{time.time()-t0:.0f}s", flush=True)
best = min(trials, key=lambda r: r["wape"])
json.dump({"trials": trials, "best": best}, open(RES / "tuning.json", "w", encoding="utf-8"), indent=2)
print("BEST", best)
