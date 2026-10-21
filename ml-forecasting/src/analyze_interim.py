"""Phân tích tạm thời, KHÔNG huấn luyện gì: chỉ dùng dự báo đã có (MA91, SES, Chronos-Bolt zero-shot).

Chọn trên validation của A fold 0: trọng số trộn Chronos/SES (w), ngưỡng chuyển sang SES cho SKU bán ít (thr).
Hệ số hiệu chỉnh c tính trên validation của từng tập. Test (A fold 0..2) và M5 chỉ để báo cáo.
Áp dụng đúng tiêu chí đạt trong PROTOCOL_v2.md.

Cần nói rõ: tập ứng viên (Chronos + SES) được chọn SAU khi tôi đã xem WAPE test của Chronos trên 4 tập;
tham số w, thr, c thì chỉ lấy từ validation. M5 không được dùng để chọn gì.
"""
from __future__ import annotations

import json

import numpy as np
import pandas as pd

from exp_common import PRED, ROOT, metrics

SETS = [("A", 0), ("A", 1), ("A", 2), ("B", 0)]
WS = (0.0, 0.25, 0.5, 0.75, 1.0)
THRS = (0, 6, 11, 21, 51, 101)


def load(ds, fold, part):
    b = pd.read_parquet(PRED / f"{ds}_f{fold}_base_{part}.parquet")
    c = pd.read_parquet(PRED / f"{ds}_f{fold}_chronos_{part}.parquet")
    return b.merge(c[["t", "sku_idx", "f_chronos", "q10_chronos", "q90_chronos"]], on=["t", "sku_idx"])


def blend(d, w, thr):
    f = w * d.f_chronos + (1 - w) * d.f_ses
    return np.where(d.s91 < thr, d.f_ses, f)


def score(m, ref):
    return 0.5 * m["wape"] / ref["wape"] + 0.5 * m["rmse"] / ref["rmse"]


def main():
    va0 = load("A", 0, "val")
    ref = metrics(va0.y, va0.f_ses)
    grid = []
    for w in WS:
        for thr in THRS:
            f = blend(va0, w, thr)
            c = float(np.clip(va0.y.sum() / max(f.sum(), 1e-9), 0.8, 1.5))
            m = metrics(va0.y, f * c)
            grid.append({"w": w, "thr": thr, "c": c, "score": score(m, ref), **{k: m[k] for k in ("wape", "rmse", "bias")}})
    best = min(grid, key=lambda g: g["score"])
    w, thr = best["w"], best["thr"]
    out = {"chosen_on": "validation A fold 0", "w_chronos": w, "thr_s91": thr, "val_best": best, "grid": grid, "sets": {}}
    rng = np.random.default_rng(1)
    for ds, fold in SETS:
        va, te = load(ds, fold, "val"), load(ds, fold, "test")
        fv, ft = blend(va, w, thr), blend(te, w, thr)
        c = float(np.clip(va.y.sum() / max(fv.sum(), 1e-9), 0.8, 1.5))
        te["f_final"] = ft * c
        # khoảng 80%: phân vị Chronos co theo c, phải chứa điểm dự báo
        lo, hi = np.minimum(te.q10_chronos * c, te.f_final), np.maximum(te.q90_chronos * c, te.f_final)
        res = {"c": c, "rows": int(len(te)),
               "test": {n: metrics(te.y, te[n]) for n in ("f_ma91", "f_ses", "f_chronos", "f_final")},
               "interval": {"coverage": float(((te.y >= lo) & (te.y <= hi)).mean()), "width": float((hi - lo).mean())}}
        tt = sorted(te.t.unique())
        groups = {t: te[te.t == t] for t in tt}
        d_ses, d_ma = [], []
        for _ in range(2000):
            g = pd.concat([groups[t] for t in rng.choice(tt, len(tt), replace=True)])
            h = metrics(g.y, g.f_final)["wape"]
            d_ses.append(h - metrics(g.y, g.f_ses)["wape"])
            d_ma.append(h - metrics(g.y, g.f_ma91)["wape"])
        pc = lambda a: {"mean": float(np.mean(a)), "p05": float(np.percentile(a, 5)), "p95": float(np.percentile(a, 95))}
        res["bootstrap_wape_diff"] = {"vs_ses": pc(d_ses), "vs_ma91": pc(d_ma)}
        res["origins_beat_ses"] = int(sum(metrics(g.y, g.f_final)["wape"] < metrics(g.y, g.f_ses)["wape"] for g in groups.values()))
        bins = pd.cut(te.s91, [-1, 0, 20, 100, 500, 1e9], labels=["0", "1-20", "21-100", "101-500", ">500"])
        res["by_volume"] = {str(b): {"rows": int(len(g)), "ses": round(metrics(g.y, g.f_ses)["wape"], 3), "final": round(metrics(g.y, g.f_final)["wape"], 3),
                                     "coverage": round(float(((g.y >= lo[g.index]) & (g.y <= hi[g.index])).mean()), 3)}
                            for b, g in te.groupby(bins, observed=True)}
        f_, s_ = res["test"]["f_final"], res["test"]["f_ses"]
        res["criteria"] = {"wape_beats_ses_ci_excludes_0": bool(res["bootstrap_wape_diff"]["vs_ses"]["p95"] < 0),
                           "rmse_not_worse_than_ses_by_5pct": bool(f_["rmse"] <= 1.05 * s_["rmse"]),
                           "abs_bias_le_15pct": bool(abs(f_["bias"]) <= 0.15),
                           "interval_coverage_in_75_85": bool(0.75 <= res["interval"]["coverage"] <= 0.85)}
        res["criteria"]["all"] = all(res["criteria"].values())
        out["sets"][f"{ds}_f{fold}"] = res
    (ROOT / "results/interim_chronos_ses.json").write_text(json.dumps(out, indent=2, ensure_ascii=False), encoding="utf-8")

    r = lambda m: {a: round(b, 3) for a, b in m.items() if a != "n"}
    print(f"Chọn trên validation A0: w_chronos={w}, thr_s91={thr}; val {r(best)}")
    for name, res in out["sets"].items():
        print(f"\n== {name}  c={res['c']:.3f}  rows={res['rows']}")
        for n, m in res["test"].items():
            print(f"   {n:10s}", r(m))
        print("   interval", {a: round(b, 3) for a, b in res["interval"].items()}, "| beat SES", res["origins_beat_ses"], "/12")
        print("   Δ WAPE vs SES", {a: round(b, 4) for a, b in res["bootstrap_wape_diff"]["vs_ses"].items()},
              "| vs MA91", {a: round(b, 4) for a, b in res["bootstrap_wape_diff"]["vs_ma91"].items()})
        print("   theo mức bán", {k: (v["ses"], v["final"], v["coverage"]) for k, v in res["by_volume"].items()})
        print("   criteria", res["criteria"])


if __name__ == "__main__":
    main()
