"""Chạy thí nghiệm AI-01 trên H&M: tạo mẫu → chọn điều chuẩn trên validation → chấm test → so với Mean7.

    python -m forecast.sku24h.run_hm --hm-root <octoflow_hm_products> --out results/sku24h --model models/sku24h_hm.json

Nhãn H&M là danh mục chọn theo tương lai (T02.1 mục 4) nên mọi kết quả ở đây gắn `exploratory`.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import platform
import sys
from pathlib import Path

import numpy as np
import pandas as pd
import scipy
import sklearn

from . import SCHEMA_VERSION
from .data import Panel, load_hm
from .features import COLUMNS, MIN_PERIODS, build_rows, mean7_baseline
from .metrics import cluster_bootstrap_diff, summarize
from .model import ALPHAS, fit, neg_log_score, select_alpha

TEST_DAYS, VAL_DAYS = 56, 28
NEW_SKU_CUTOFF = "2019-08-01"
SEED = 20261213


def split(panel: Panel) -> dict:
    last = panel.n_days - 1
    test = list(range(last - TEST_DAYS + 1, last + 1))
    val = list(range(test[0] - VAL_DAYS, test[0]))
    train = list(range(MIN_PERIODS, val[0]))
    return {"train": train, "val": val, "test": test}


def matrices(rows: pd.DataFrame):
    return rows[COLUMNS].to_numpy(float), rows["y"].to_numpy(float)


def score_pair(rows: pd.DataFrame, mu_ml: np.ndarray, product: np.ndarray) -> dict:
    y = rows["y"].to_numpy(float)
    mu_b = mean7_baseline(rows["sum7"].to_numpy())
    ml, base = summarize(y, mu_ml), summarize(y, mu_b)
    diff = neg_log_score(y, mu_ml) - neg_log_score(y, mu_b)
    return {"poisson": ml, "mean7": base, "nll_diff_ml_minus_mean7": cluster_bootstrap_diff(diff, product[rows["j"].to_numpy()])}


def stratified(rows: pd.DataFrame, mu_ml: np.ndarray, panel: Panel, train_rows: pd.DataFrame) -> dict:
    """Theo sức bán (ba nhóm theo trung bình ngày ở train, xác định trước kỳ chấm) và theo nhóm hàng."""
    j_tr = train_rows["j"].to_numpy()
    avg = pd.Series(train_rows["y"].to_numpy()).groupby(j_tr).mean()
    q1, q2 = avg.quantile([1 / 3, 2 / 3])
    tier = rows["j"].map(lambda j: "thap" if avg.get(j, 0) <= q1 else ("vua" if avg.get(j, 0) <= q2 else "cao")).to_numpy()
    out = {"tier_cut": [float(q1), float(q2)]}
    for name, key in (("theo_suc_ban", tier), ("theo_nhom_hang", panel.category[rows["j"].to_numpy()])):
        part = {}
        for g in sorted(set(key)):
            m = key == g
            y = rows["y"].to_numpy()[m]
            nll_ml = neg_log_score(y, mu_ml[m]).mean()
            nll_b = neg_log_score(y, mean7_baseline(rows["sum7"].to_numpy()[m])).mean()
            part[str(g)] = {"n": int(m.sum()), "nll_poisson": float(nll_ml), "nll_mean7": float(nll_b), "diff": float(nll_ml - nll_b)}
        out[name] = part
    return out


def new_sku_study(panel: Panel) -> dict:
    """SKU mới: huấn luyện chỉ trên SKU ra mắt trước mốc và nhãn trước mốc, chấm 28 ngày đầu đủ điều kiện của SKU ra mắt sau mốc."""
    cut = int(panel.dates.get_indexer([pd.Timestamp(NEW_SKU_CUTOFF)])[0])
    cohort = np.flatnonzero(panel.first >= cut)
    old = np.flatnonzero(panel.first < cut)
    Qold = panel.Q[:, old]
    fo = panel.first[old]
    val_o = list(range(cut - VAL_DAYS, cut))
    tr = build_rows(Qold, fo, panel.dates, list(range(MIN_PERIODS, val_o[0])))
    va = build_rows(Qold, fo, panel.dates, val_o)
    model, _ = select_alpha(*matrices(tr), *matrices(va))
    rows = build_rows(panel.Q[:, cohort], panel.first[cohort], panel.dates, list(range(cut, panel.n_days)))
    if rows.empty:
        return {"cohort_skus": int(len(cohort)), "note": "không có dòng đủ điều kiện"}
    rows["j"] = cohort[rows["j"].to_numpy()]
    X, y = matrices(rows)
    mu = model.predict(X)
    out = {"cutoff": NEW_SKU_CUTOFF, "cohort_skus": int(len(cohort)), "train_skus": int(len(old)), "alpha": model.alpha, "buckets": {}}
    for name, lo, hi in (("7-13 ngay", 7, 13), ("14-27 ngay", 14, 27), ("28+ ngay", 28, 10_000)):
        m = ((rows["hist"] >= lo) & (rows["hist"] <= hi)).to_numpy()
        if m.sum() < 30:
            out["buckets"][name] = {"n": int(m.sum()), "note": "quá ít mẫu"}
            continue
        sub = rows[m]
        res = score_pair(sub, mu[m], panel.product)
        out["buckets"][name] = {"n": int(m.sum()), **{k: res[k] for k in res}}
    return out


def main(argv=None) -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--hm-root", required=True, type=Path)
    ap.add_argument("--out", required=True, type=Path)
    ap.add_argument("--model", required=True, type=Path)
    a = ap.parse_args(argv)
    a.out.mkdir(parents=True, exist_ok=True)

    panel = load_hm(a.hm_root)
    sp = split(panel)
    # Khóa giao thức TRƯỚC khi dựng/chấm bất kỳ dòng test nào.
    protocol = {
        "schema_version": SCHEMA_VERSION, "label": "exploratory", "source": "hm", "data_sha256": panel.data_sha256,
        "skus": int(len(panel.skus)), "dates": [str(panel.dates[0].date()), str(panel.dates[-1].date())],
        "split": {k: [str(panel.dates[v[0]].date()), str(panel.dates[v[-1]].date()), len(v)] for k, v in sp.items()},
        "primary_metric": "mean negative Poisson log score (lower is better)", "baseline": "Mean7 = (sum7+0.5)/7",
        "min_periods": MIN_PERIODS, "alphas": list(ALPHAS), "alpha_rule": "lowest val NLL, tie -> smaller alpha",
        "conclusion_rule": "ML improves only if the upper 95% cluster-bootstrap bound of (NLL_poisson - NLL_mean7) < 0",
        "bootstrap": {"draws": 2000, "seed": SEED, "cluster": "product_id"}, "new_sku_cutoff": NEW_SKU_CUTOFF,
    }
    (a.out / "protocol.json").write_text(json.dumps(protocol, indent=1, ensure_ascii=False), encoding="utf-8")
    protocol_hash = hashlib.sha256(json.dumps(protocol, sort_keys=True).encode()).hexdigest()

    tr = build_rows(panel.Q, panel.first, panel.dates, sp["train"])
    va = build_rows(panel.Q, panel.first, panel.dates, sp["val"])
    model, alpha_table = select_alpha(*matrices(tr), *matrices(va))
    n_skipped = {k: int(len(v) * len(panel.skus) - len(r)) for k, v, r in (("train", sp["train"], tr), ("val", sp["val"], va))}
    te = build_rows(panel.Q, panel.first, panel.dates, sp["test"])
    n_skipped["test"] = int(len(sp["test"]) * len(panel.skus) - len(te))
    X, y = matrices(te)
    mu = model.predict(X)

    report = {
        "protocol_sha256": protocol_hash, "label": "exploratory", "alpha_table": alpha_table, "alpha": model.alpha,
        "rows": {"train": len(tr), "val": len(va), "test": len(te)}, "skipped_not_eligible": n_skipped,
        "test": score_pair(te, mu, panel.product), "stratified": stratified(te, mu, panel, tr),
        "new_sku": new_sku_study(panel),
        "coef": dict(zip(COLUMNS, [round(c, 4) for c in model.coef])), "intercept": model.intercept,
        "env": {"python": sys.version.split()[0], "numpy": np.__version__, "scipy": scipy.__version__, "sklearn": sklearn.__version__,
                "pandas": pd.__version__, "platform": platform.platform()},
    }
    d = report["test"]["nll_diff_ml_minus_mean7"]
    report["verdict"] = ("poisson_better" if d["ci95"][1] < 0 else "mean7_better" if d["ci95"][0] > 0 else "not_distinguishable")
    (a.out / "report.json").write_text(json.dumps(report, indent=1, ensure_ascii=False), encoding="utf-8")

    pred = te[["t", "j", "y", "hist"]].copy()
    pred["date"] = panel.dates[pred["t"].to_numpy()].strftime("%Y-%m-%d")
    pred["sku"] = panel.skus[pred["j"].to_numpy()]
    pred["mu_poisson"] = mu
    pred["mu_mean7"] = mean7_baseline(te["sum7"].to_numpy())
    pred[["date", "sku", "y", "hist", "mu_poisson", "mu_mean7"]].to_csv(a.out / "test_predictions.csv", index=False)

    model.meta = {"source": "hm", "label": "exploratory", "data_sha256": panel.data_sha256, "protocol_sha256": protocol_hash,
                  "train_origins": protocol["split"]["train"], "seed": SEED}
    a.model.parent.mkdir(parents=True, exist_ok=True)
    model.save(a.model)
    print(json.dumps({k: report[k] for k in ("alpha", "rows", "skipped_not_eligible", "verdict")}, indent=1))
    print(json.dumps(report["test"], indent=1))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
