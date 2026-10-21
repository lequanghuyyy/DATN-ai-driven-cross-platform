"""Bước cuối: refit trên train+validation, đo trên test (mở một lần), xuất mô hình và báo cáo.

Chỉ chạy sau khi train.py đã chọn cấu hình trên validation. Không chỉnh gì dựa trên test.
"""
from __future__ import annotations

import hashlib
import json
import pathlib
import sys
import time

import lightgbm as lgb
import numpy as np
import pandas as pd

sys.path.insert(0, str(pathlib.Path(__file__).parent))
from baselines import attach  # noqa: E402
from features import HORIZON, load_matrices  # noqa: E402
from train import FEATURES, MOD, RES, ROOT, metrics, scale_of, split_origins  # noqa: E402

BASE = dict(learning_rate=0.05, num_leaves=63, min_data_in_leaf=200, feature_fraction=0.8,
            bagging_fraction=0.8, bagging_freq=1, lambda_l2=5.0, verbose=-1, num_threads=8, seed=7)
CONFIGS = {
    "tweedie_1.1": dict(objective="tweedie", tweedie_variance_power=1.1),
    "tweedie_1.3": dict(objective="tweedie", tweedie_variance_power=1.3),
    "tweedie_1.5": dict(objective="tweedie", tweedie_variance_power=1.5),
    "poisson": dict(objective="poisson"),
    "l2": dict(objective="l2"),
    "l1": dict(objective="l1"),
    "tweedie_1.1_scaled": dict(objective="tweedie", tweedie_variance_power=1.1, scaled=True),
    "tweedie_1.3_scaled": dict(objective="tweedie", tweedie_variance_power=1.3, scaled=True),
    "poisson_scaled": dict(objective="poisson", scaled=True),
}


def pinball(y, f, q):
    d = np.asarray(y) - np.asarray(f)
    return float(np.mean(np.maximum(q * d, (q - 1) * d)))


class Fitted:
    """Một booster cùng cách chuẩn hoá nhãn, để dự báo quay về đơn vị sản phẩm."""

    def __init__(self, booster, scaled):
        self.booster, self.scaled = booster, scaled

    def predict(self, df):
        p = self.booster.predict(df[FEATURES])
        return p * scale_of(df).to_numpy() if self.scaled else p


def fit(df, params, rounds, scaled):
    y = df.y / scale_of(df) if scaled else df.y
    w = scale_of(df) if scaled else None
    return Fitted(lgb.train(params, lgb.Dataset(df[FEATURES], y, weight=w), num_boost_round=rounds), scaled)


def fit_early(tr, va, params, scaled):
    ytr = tr.y / scale_of(tr) if scaled else tr.y
    yva = va.y / scale_of(va) if scaled else va.y
    dtr = lgb.Dataset(tr[FEATURES], ytr, weight=scale_of(tr) if scaled else None)
    dva = lgb.Dataset(va[FEATURES], yva, weight=scale_of(va) if scaled else None, reference=dtr)
    return lgb.train(params, dtr, num_boost_round=3000, valid_sets=[dva],
                     callbacks=[lgb.early_stopping(100, verbose=False)])


def main():
    t0 = time.time()
    val = json.load(open(RES / "validation.json", encoding="utf-8"))
    dates, skus, Q, P, O, first = load_matrices(ROOT / "data/processed/panel.parquet")
    train_o, val_o, test_o, refit_o = split_origins(len(dates))
    table = pd.read_parquet(ROOT / "data/processed/table.parquet")
    tr = table[table.t.isin(train_o)].reset_index(drop=True)
    rf = table[table.t.isin(refit_o)].reset_index(drop=True)
    va = table[table.t.isin(val_o)].reset_index(drop=True)
    te = table[table.t.isin(test_o)].reset_index(drop=True)
    te = attach(te, Q, first, val["baseline_params"])

    # cấu hình cho giá trị kỳ vọng: WAPE validation thấp nhất, loại l1 (l1 là trung vị, lệch có hệ thống)
    mean_cfgs = {k: v for k, v in val["val_lgb"].items() if k != "l1"}
    best_name = min(mean_cfgs, key=lambda k: mean_cfgs[k]["wape"])
    print("chọn cấu hình kỳ vọng:", best_name, mean_cfgs[best_name]["wape"], flush=True)
    cfg = dict(CONFIGS[best_name])
    scaled = cfg.pop("scaled", False)
    rounds = int(val["best_iter"][best_name] * 1.15)  # thêm dữ liệu validation -> thêm một chút vòng
    mean_params = {**BASE, **cfg}
    tuning_path = RES / "tuning.json"
    if tuning_path.exists():
        tuned = json.load(open(tuning_path, encoding="utf-8"))["best"]
        # chỉ dùng tham số đã tinh chỉnh nếu thắng cấu hình mặc định ngay trên VALIDATION
        if best_name == "tweedie_1.5" and tuned["wape"] < mean_cfgs[best_name]["wape"]:
            mean_params = {**BASE, **cfg, **tuned["params"]}
            rounds = int(tuned["iters"] * 1.15)
            print("dùng tham số đã tinh chỉnh:", tuned["params"], "val wape", round(tuned["wape"], 4), flush=True)
    mean_model = fit(rf, mean_params, rounds, scaled)
    med_model = fit(rf, {**BASE, "objective": "l1"}, int(val["best_iter"]["l1"] * 1.15), False)

    quantiles = {}
    for q in (0.1, 0.9):
        params = {**BASE, "objective": "quantile", "alpha": q}
        b = fit_early(tr, va, params, False)
        quantiles[q] = fit(rf, params, int(b.best_iteration * 1.15), False)
        print("quantile", q, b.best_iteration, f"{time.time()-t0:.0f}s", flush=True)

    te["f_lgb_mean"] = mean_model.predict(te)
    te["f_lgb_median"] = med_model.predict(te)
    lo = quantiles[0.1].predict(te)
    hi = quantiles[0.9].predict(te)
    lo, hi = np.minimum(lo, te.f_lgb_mean), np.maximum(hi, te.f_lgb_mean)  # khoảng phải chứa kỳ vọng
    lo = np.maximum(lo, 0)

    names = ["f_naive_w1", "f_ma28", "f_ma91", "f_ses", "f_tsb", "f_lgb_mean", "f_lgb_median"]
    result = {"test_window": {"first_origin": str(dates[test_o[0]].date()), "last_target_end": str(dates[test_o[-1] + HORIZON].date()),
                              "origins": len(test_o), "rows": int(len(te)), "skus": int(te.sku_idx.nunique())},
              "model": best_name, "rounds": rounds, "metrics": {n: metrics(te.y, te[n]) for n in names}}
    sub = te[te.f_yoy.notna()]
    result["yoy_subset"] = {"rows": int(len(sub)),
                            "f_yoy": metrics(sub.y, sub.f_yoy), "f_lgb_mean": metrics(sub.y, sub.f_lgb_mean),
                            "f_ma28": metrics(sub.y, sub.f_ma28), "f_ma91": metrics(sub.y, sub.f_ma91)}
    result["interval"] = {"nominal": 0.8, "coverage": float(((te.y >= lo) & (te.y <= hi)).mean()),
                          "mean_width": float((hi - lo).mean()),
                          "pinball_q10": pinball(te.y, lo, 0.1), "pinball_q90": pinball(te.y, hi, 0.9)}
    seg = {}
    bins = pd.cut(te.s91, [-1, 0, 20, 100, 500, 1e9], labels=["0", "1-20", "21-100", "101-500", ">500"])
    for b, g in te.groupby(bins, observed=True):
        seg[str(b)] = {"rows": int(len(g)), "ma91": metrics(g.y, g.f_ma91), "lgb": metrics(g.y, g.f_lgb_mean)}
    result["by_volume_91d"] = seg
    per_origin = []
    for t, g in te.groupby("t"):
        per_origin.append({"origin": str(dates[t].date()), "wape_ma91": metrics(g.y, g.f_ma91)["wape"],
                           "wape_ses": metrics(g.y, g.f_ses)["wape"], "wape_lgb": metrics(g.y, g.f_lgb_mean)["wape"]})
    result["per_origin"] = per_origin
    imp = pd.Series(mean_model.booster.feature_importance("gain"), index=FEATURES).sort_values(ascending=False)
    result["top_features_gain"] = {k: float(v) for k, v in (imp / imp.sum()).head(12).items()}

    files = {"mean": mean_model, "median": med_model, "q10": quantiles[0.1], "q90": quantiles[0.9]}
    for name, m in files.items():
        m.booster.save_model(str(MOD / f"demand_{name}.txt"))
    card = {
        "model_id": "octoflow-demand-lgbm", "version": "1.0.0", "config": best_name, "scaled_target": scaled,
        "task": f"Dự báo tổng số lượng bán {HORIZON} ngày tới theo SKU (kỳ vọng + khoảng 80%)",
        "trained_on": json.loads((ROOT / "data/processed/manifest.json").read_text(encoding="utf-8")),
        "features": FEATURES, "horizon_days": HORIZON,
        "split": {"train_origins": [int(train_o[0]), int(train_o[-1])], "val_origins": [int(val_o[0]), int(val_o[-1])],
                  "test_origins": [int(test_o[0]), int(test_o[-1])]},
        "files": {n: hashlib.sha256((MOD / f"demand_{n}.txt").read_bytes()).hexdigest() for n in files},
        "test_metrics": result["metrics"][("f_lgb_mean")],
    }
    (MOD / "model_card.json").write_text(json.dumps(card, indent=2, ensure_ascii=False), encoding="utf-8")
    json.dump(result, open(RES / "test.json", "w", encoding="utf-8"), indent=2, ensure_ascii=False)
    print(json.dumps({k: result[k] for k in ("model", "metrics", "interval", "yoy_subset")}, indent=1))


if __name__ == "__main__":
    main()
