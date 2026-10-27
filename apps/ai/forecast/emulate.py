"""Phép đo v5: thu nhỏ M5 (dữ liệu thật) về cỡ một shop nhỏ rồi chạy đúng quy trình shop_train.py. Xem PROTOCOL_v5.md.
  python emulate_shop.py --panel B --seeds 1 2 3 4 5                                   # gỡ lỗi
  python emulate_shop.py --panel D --seeds 101..130 --out ../results/v5_emulation.json   # báo cáo
"""
import argparse
import json
import pathlib
import tempfile

import numpy as np
import pandas as pd

from .train import run
from .prior import PANEL_FILES

ROOT = pathlib.Path(__file__).resolve().parents[1]
WINDOW, N_SKU, MIN_UNITS = 330, 40, 50


def one_draw(panel_name, seed, source="m5"):
    z = np.load(ROOT / "data" / PANEL_FILES[source][panel_name])
    rng = np.random.default_rng(seed)
    Q, P, dates = z["Q"][-WINDOW:], z["P"][-WINDOW:], pd.DatetimeIndex(z["dates"])[-WINDOW:]
    store, ids, cat = z["store"].astype(str), z["ids"].astype(str), z["cat"].astype(str)
    st = rng.choice(sorted(set(store)))
    cand = np.flatnonzero((store == st) & (Q.sum(axis=0) >= MIN_UNITS))
    pick = np.sort(rng.choice(cand, min(N_SKU, len(cand)), replace=False))
    rows = []
    for j in pick:
        for i in np.flatnonzero(Q[:, j] > 0):
            rows.append((dates[i].date().isoformat(), ids[j], float(Q[i, j]), 1, float(P[i, j]) if np.isfinite(P[i, j]) else np.nan, 0))
    sales = pd.DataFrame(rows, columns=["date", "sku", "qty", "orders", "unit_price", "returned_qty"])
    var = pd.DataFrame({"sku": ids[pick], "product_id": ids[pick], "category": cat[pick], "color": "X", "size": "1", "price": 0})
    return sales, var, st


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--source", default="m5", choices=["m5", "hm"])
    ap.add_argument("--panel", default="B")
    ap.add_argument("--seeds", nargs="+", required=True)
    ap.add_argument("--out")
    ap.add_argument("--prior")
    a = ap.parse_args()
    seeds = []
    for s in a.seeds:
        seeds += list(range(int(s.split("..")[0]), int(s.split("..")[1]) + 1)) if ".." in s else [int(s)]
    res = []
    for seed in seeds:
        sales, var, st = one_draw(a.panel, seed, a.source)
        tmp = pathlib.Path(tempfile.mkdtemp())
        sales.to_csv(tmp / "sales_daily.csv", index=False)
        var.to_csv(tmp / "variants.csv", index=False)
        run(tmp / "sales_daily.csv", tmp / "variants.csv", tmp / "m", quiet=True, prior_path=a.prior)
        r = json.loads((tmp / "m/report.json").read_text(encoding="utf-8"))
        m = json.loads((tmp / "m/manifest.json").read_text(encoding="utf-8"))
        t = r["test"]
        res.append({"seed": seed, "store": st, "skus": m["skus"], "final": m["final"], "members": m["members"], "gate_passed": r["gate"]["passed"],
                    "wape_final": t["final"]["wape"], "wape_ses": t["ses"]["wape"], "wape_ma91": t["ma91"]["wape"], "bias_final": t["final"]["bias"],
                    "coverage": r["interval"]["coverage"], "val_best_score": r["gate"]["best_score"], "delta_vs_ses": r["bootstrap"]["vs_ses"]["mean"],
                    "stock_vs_ses_q95": r["inventory"]["final_q95_policy"]["stock_vs_ses"], "fill_q95": r["inventory"]["final_q95_policy"]["fill_rate"]})
        x = res[-1]
        print(f"seed {seed:3d} {st} chọn {x['final']:5s} WAPE {x['wape_final']:.3f} SES {x['wape_ses']:.3f} MA91 {x['wape_ma91']:.3f} bias {x['bias_final']:+.2f} cov {x['coverage']:.2f}", flush=True)
    df = pd.DataFrame(res)
    ratio = df.wape_final / df.wape_ses
    rng = np.random.default_rng(1)
    diff = (df.wape_final - df.wape_ses).to_numpy()
    boots = [rng.choice(diff, len(diff)).mean() for _ in range(5000)]
    summ = {"draws": len(df), "median_ratio_vs_ses": float(ratio.median()), "mean_delta": float(diff.mean()),
            "delta_ci90": [float(np.percentile(boots, 5)), float(np.percentile(boots, 95))], "share_worse_than_ses_by_3pct": float((ratio > 1.03).mean()),
            "share_gate_kept_ses": float((df.final == "ses").mean()), "median_abs_bias": float(df.bias_final.abs().median()), "median_coverage": float(df.coverage.median()),
            "final_counts": df.final.value_counts().to_dict(), "median_ratio_vs_ma91": float((df.wape_final / df.wape_ma91).median()),
            "median_q95_stock_vs_ses": float(df.stock_vs_ses_q95.median()), "median_q95_fill": float(df.fill_q95.median())}
    c = {"c1_median_ratio_lt_1_and_ci_excludes_0": bool(summ["median_ratio_vs_ses"] < 1 and summ["delta_ci90"][1] < 0),
         "c2_worse_than_ses_by_3pct_in_le_20pct": bool(summ["share_worse_than_ses_by_3pct"] <= 0.20),
         "c3_bias_and_coverage": bool(summ["median_abs_bias"] <= 0.15 and 0.70 <= summ["median_coverage"] <= 0.90)}
    c["all"] = all(c.values())
    print("\nTÓM TẮT", json.dumps(summ, indent=1, ensure_ascii=False), "\nTIÊU CHÍ", c)
    if a.out:
        pathlib.Path(a.out).write_text(json.dumps({"summary": summ, "criteria": c, "draws": res}, indent=2, ensure_ascii=False), encoding="utf-8")


if __name__ == "__main__":
    main()
