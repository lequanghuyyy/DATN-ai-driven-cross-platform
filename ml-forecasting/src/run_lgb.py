"""LightGBM (đặc trưng v1.1.0, không lịch) cho mọi dataset/fold + kiểm tra zero-shot A -> B.

Quy trình mỗi fold: huấn luyện trên train + early stopping trên validation -> dự báo validation;
refit trên train+validation với số vòng đã chọn -> dự báo test. Hai phân vị 0.1/0.9 làm tương tự.
Tham số cây là tham số đã tinh chỉnh trên validation của A fold 0 (results/tuning.json); không tinh chỉnh lại theo từng dataset.
"""
from __future__ import annotations

import json
import os

import lightgbm as lgb
import numpy as np

from exp_common import JOBS, PRED, ROOT, load, save_pred, split, table_for
from train import FEATURES

F = [f for f in FEATURES if f not in {"doy", "month", "days_to_xmas"}]
TUNED = json.loads((ROOT / "results/tuning.json").read_text(encoding="utf-8"))["best"]["params"]
BASE = dict(learning_rate=0.05, bagging_freq=1, verbose=-1, num_threads=int(os.environ.get('LGB_THREADS', os.cpu_count() or 2)), seed=7, **TUNED)


def fit_pair(tr, va, rf, objective, alpha=None):
    params = {**BASE, "objective": objective}
    if objective == "tweedie":
        params["tweedie_variance_power"] = 1.5
    if alpha is not None:
        params["alpha"] = alpha
    dtr = lgb.Dataset(tr[F], tr.y)
    dva = lgb.Dataset(va[F], va.y, reference=dtr)
    b = lgb.train(params, dtr, num_boost_round=3000, valid_sets=[dva], callbacks=[lgb.early_stopping(100, verbose=False)])
    m = lgb.train(params, lgb.Dataset(rf[F], rf.y), num_boost_round=max(int(b.best_iteration * 1.15), 20))
    return b, m


ZS_DIR = ROOT / "models_v2"


def main():
    ZS_DIR.mkdir(exist_ok=True)
    zs = {}
    zs_names = ("lgb", "q10_lgb", "q90_lgb")
    zs_paths = {n: ZS_DIR / f"A0_{n}.txt" for n in zs_names}
    if all(p.exists() for p in zs_paths.values()):
        zs = {n: lgb.Booster(model_file=str(p)) for n, p in zs_paths.items()}
    for ds, fold, stride in JOBS:
        done = (PRED / f"{ds}_f{fold}_lgb_test.parquet").exists() and (ds != "B" or (PRED / "B_f0_lgbzs_test.parquet").exists())
        if done and not (ds == "A" and fold == 0 and not zs):
            print(ds, fold, "đã có kết quả, bỏ qua", flush=True)
            continue
        data = load(ds)
        sp = split(data.D, fold, stride)
        tab = table_for(data, sp["train"] + sp["val"] + sp["test"] + sp["refit"], f"f{fold}")
        tr, va = tab[tab.t.isin(sp["train"])], tab[tab.t.isin(sp["val"])].reset_index(drop=True)
        rf, te = tab[tab.t.isin(sp["refit"])], tab[tab.t.isin(sp["test"])].reset_index(drop=True)
        out_va, out_te = va.copy(), te.copy()
        for name, obj, alpha in (("lgb", "tweedie", None), ("q10_lgb", "quantile", 0.1), ("q90_lgb", "quantile", 0.9)):
            b, m = fit_pair(tr, va, rf, obj, alpha)
            out_va["f_" + name if name == "lgb" else name] = b.predict(va[F], num_iteration=b.best_iteration)
            out_te["f_" + name if name == "lgb" else name] = m.predict(te[F])
            print(ds, fold, name, "best_iter", b.best_iteration, flush=True)
            if ds == "A" and fold == 0:
                zs[name] = m
                m.save_model(str(zs_paths[name]))
        cols = ["f_lgb", "q10_lgb", "q90_lgb"]
        save_pred("lgb_val", ds, fold, out_va, cols)
        save_pred("lgb_test", ds, fold, out_te, cols)
        if ds == "B":  # zero-shot: mô hình huấn luyện CHỈ trên A (fold 0, refit) áp lên M5
            for part, df, o in (("val", va, out_va), ("test", te, out_te)):
                o["f_lgbzs"], o["q10_lgbzs"], o["q90_lgbzs"] = (zs["lgb"].predict(df[F]), zs["q10_lgb"].predict(df[F]), zs["q90_lgb"].predict(df[F]))
                save_pred(f"lgbzs_{part}", ds, fold, o, ["f_lgbzs", "q10_lgbzs", "q90_lgbzs"])


if __name__ == "__main__":
    main()
