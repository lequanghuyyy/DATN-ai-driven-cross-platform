"""Huấn luyện và đánh giá mô hình dự báo nhu cầu 7 ngày theo SKU.

Chia theo thời gian (rolling origin, mỗi tuần một ngày gốc):
  test       : 12 ngày gốc cuối (mở đúng một lần ở cuối)
  validation : 12 ngày gốc liền trước (chọn siêu tham số, early stopping)
  train      : mọi ngày gốc trước đó mà nhãn đã biết trước validation
"""
from __future__ import annotations

import json
import pathlib
import sys
import time

import lightgbm as lgb
import numpy as np
import pandas as pd

sys.path.insert(0, str(pathlib.Path(__file__).parent))
from baselines import attach  # noqa: E402
from features import HORIZON, build_table, load_matrices  # noqa: E402  (FEATURES_ALL định nghĩa bên dưới)

ROOT = pathlib.Path(__file__).resolve().parents[1]
RES = ROOT / "results"
MOD = ROOT / "models"
RES.mkdir(exist_ok=True)
MOD.mkdir(exist_ok=True)

FEATURES = [
    "hist_days", "s7", "s14", "s28", "s56", "s91",
    "w1", "w2", "w3", "w4", "w5", "w6", "w7", "w8",
    "act14", "act28", "act91", "ord28", "age", "avg_pos", "ratio7_28", "ratio28_91",
    "w9", "w10", "w11", "w12", "w13", "s182", "s364",
    "max91", "max28", "conc91", "cv2_pos", "adi", "trend28",
    "yoy_next", "yoy_trail28", "yoy_growth",
    "doy", "month", "dow", "days_to_xmas",
    "shop_idx7", "shop_idx28", "price_pct", "price_rel",
]
# Bản đầy đủ chỉ dùng để đo xem bỏ giá và tổng thị trường mất bao nhiêu độ chính xác.
# Không đưa vào triển khai: giá tính bằng GBP trong dữ liệu huấn luyện, app dùng VND, và tổng
# thị trường phụ thuộc số SKU gửi lên lúc suy luận -> lệch giữa huấn luyện và chạy thật.
FEATURES_ALL = FEATURES + ["price", "log_price", "market_s7", "market_s28"]


def metrics(y, f):
    y = np.asarray(y, dtype=np.float64)
    f = np.asarray(f, dtype=np.float64)
    e = f - y
    return {
        "n": int(len(y)),
        "wape": float(np.abs(e).sum() / max(y.sum(), 1e-9)),
        "mae": float(np.abs(e).mean()),
        "rmse": float(np.sqrt((e ** 2).mean())),
        "bias": float(e.sum() / max(y.sum(), 1e-9)),
    }


def scale_of(df):
    """Quy mô nhu cầu gần đây của SKU: trung bình hai ước lượng tuần từ 28 và 91 ngày, tối thiểu 1."""
    return np.maximum((df["s28"] / 4.0 + df["s91"] / 13.0) / 2.0, 1.0)


def split_origins(D):
    last = D - 1 - HORIZON
    test = [last - 7 * k for k in range(12)][::-1]
    val = [test[0] - 7 * (k + 1) for k in range(12)][::-1]
    train_cut = val[0] - HORIZON  # nhãn của ngày gốc train phải kết thúc trước validation
    train = list(range(91, train_cut + 1))
    refit_cut = test[0] - HORIZON
    refit = list(range(91, refit_cut + 1))
    return train, val, test, refit


def main():
    t0 = time.time()
    dates, skus, Q, P, O, first = load_matrices(ROOT / "data/processed/panel.parquet")
    train_o, val_o, test_o, refit_o = split_origins(len(dates))
    print("origins train", train_o[0], train_o[-1], "val", val_o[0], val_o[-1], "test", test_o[0], test_o[-1])
    print("dates val", dates[val_o[0]].date(), "test", dates[test_o[0]].date(), "->", dates[test_o[-1] + HORIZON].date())

    all_o = sorted(set(train_o + val_o + test_o + refit_o))
    cache = ROOT / "data/processed/table.parquet"
    if cache.exists():
        table = pd.read_parquet(cache)
    else:
        table = build_table(dates, Q, P, O, first, all_o)
        table.to_parquet(cache)
    print("table", table.shape, f"{time.time()-t0:.0f}s")

    tr = table[table.t.isin(train_o)].reset_index(drop=True)
    va = table[table.t.isin(val_o)].reset_index(drop=True)
    te = table[table.t.isin(test_o)].reset_index(drop=True)
    rf = table[table.t.isin(refit_o)].reset_index(drop=True)
    print("rows train/val/test/refit", len(tr), len(va), len(te), len(rf))

    # ---- 1. chọn tham số baseline trên validation ----
    best = {}
    cand_ses = [0.02, 0.05, 0.1, 0.2]
    scores = {}
    for a in cand_ses:
        v = attach(va.copy(), Q, first, {"ses_alpha": a, "tsb_alpha": 0.1, "tsb_beta": 0.05})
        scores[("ses", a)] = metrics(v.y, v.f_ses)["wape"]
    a_best = min(cand_ses, key=lambda a: scores[("ses", a)])
    best["ses_alpha"] = a_best
    best_tsb, best_s = None, 9e9
    for al in (0.05, 0.1, 0.2):
        for be in (0.02, 0.05, 0.1):
            v = attach(va.copy(), Q, first, {"ses_alpha": a_best, "tsb_alpha": al, "tsb_beta": be})
            s = metrics(v.y, v.f_tsb)["wape"]
            if s < best_s:
                best_s, best_tsb = s, (al, be)
    best["tsb_alpha"], best["tsb_beta"] = best_tsb
    print("baseline params", best)

    for name in ("va", "te"):
        pass
    va = attach(va, Q, first, best)
    te = attach(te, Q, first, best)

    # ---- 2. LightGBM: chọn hàm mất mát / tham số trên validation ----
    base = dict(learning_rate=0.05, num_leaves=63, min_data_in_leaf=200, feature_fraction=0.8,
                bagging_fraction=0.8, bagging_freq=1, lambda_l2=5.0, verbose=-1, num_threads=8, seed=7)
    configs = {
        "tweedie_1.1": dict(objective="tweedie", tweedie_variance_power=1.1),
        "tweedie_1.3": dict(objective="tweedie", tweedie_variance_power=1.3),
        "tweedie_1.5": dict(objective="tweedie", tweedie_variance_power=1.5),
        "poisson": dict(objective="poisson"),
        "l1": dict(objective="l1"),
        "l2": dict(objective="l2"),
        # huấn luyện trên y / quy_mô với trọng số = quy_mô: các SKU bán nhiều và ít cùng học một quy luật
        "tweedie_1.1_scaled": dict(objective="tweedie", tweedie_variance_power=1.1, scaled=True),
        "tweedie_1.3_scaled": dict(objective="tweedie", tweedie_variance_power=1.3, scaled=True),
        "poisson_scaled": dict(objective="poisson", scaled=True),
    }
    val_scores, iters = {}, {}
    for name, cfg in configs.items():
        cfg = dict(cfg)
        scaled = cfg.pop("scaled", False)
        params = {**base, **cfg}
        if scaled:
            dtr = lgb.Dataset(tr[FEATURES], tr.y / scale_of(tr), weight=scale_of(tr))
            dva = lgb.Dataset(va[FEATURES], va.y / scale_of(va), weight=scale_of(va), reference=dtr)
        else:
            dtr = lgb.Dataset(tr[FEATURES], tr.y)
            dva = lgb.Dataset(va[FEATURES], va.y, reference=dtr)
        booster = lgb.train(params, dtr, num_boost_round=3000, valid_sets=[dva],
                            callbacks=[lgb.early_stopping(100, verbose=False)])
        pred = booster.predict(va[FEATURES], num_iteration=booster.best_iteration)
        if scaled:
            pred = pred * scale_of(va).to_numpy()
        val_scores[name] = metrics(va.y, pred)
        iters[name] = int(booster.best_iteration)
        print(name, iters[name], val_scores[name], f"{time.time()-t0:.0f}s", flush=True)

    # ---- 2b. ablation: thêm giá + tổng thị trường có đáng không? ----
    best_name = min((k for k in val_scores if k != "l1"), key=lambda k: val_scores[k]["wape"])
    cfg_best = dict(configs[best_name])
    scaled_best = cfg_best.pop("scaled", False)
    params = {**base, **cfg_best}
    ytr = tr.y / scale_of(tr) if scaled_best else tr.y
    yva = va.y / scale_of(va) if scaled_best else va.y
    wtr = scale_of(tr) if scaled_best else None
    wva = scale_of(va) if scaled_best else None
    dtr_all = lgb.Dataset(tr[FEATURES_ALL], ytr, weight=wtr)
    dva_all = lgb.Dataset(va[FEATURES_ALL], yva, weight=wva, reference=dtr_all)
    b_all = lgb.train(params, dtr_all, num_boost_round=3000, valid_sets=[dva_all],
                      callbacks=[lgb.early_stopping(100, verbose=False)])
    p_all = b_all.predict(va[FEATURES_ALL], num_iteration=b_all.best_iteration)
    if scaled_best:
        p_all = p_all * scale_of(va).to_numpy()
    ablation = {"config": best_name, "portable": val_scores[best_name],
                "with_price_and_market": metrics(va.y, p_all)}
    print("ablation", ablation, flush=True)

    # ---- 3. so với baseline trên validation ----
    val_base = {k: metrics(va.y, va[k]) for k in ("f_naive_w1", "f_ma28", "f_ma91", "f_ses", "f_tsb")}
    print("val baselines", {k: round(v["wape"], 4) for k, v in val_base.items()})
    json.dump({"baseline_params": best, "val_baselines": val_base, "val_lgb": val_scores, "best_iter": iters,
               "ablation": ablation},
              open(RES / "validation.json", "w", encoding="utf-8"), indent=2)


if __name__ == "__main__":
    main()
