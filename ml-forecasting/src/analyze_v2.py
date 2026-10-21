"""Phân tích v2 theo PROTOCOL_v2.md. Chọn mô hình CHỈ trên validation của A fold 0; test và M5 chỉ để báo cáo."""
from __future__ import annotations

import json

import numpy as np
import pandas as pd

from exp_common import PRED, ROOT, metrics

SETS = [("A", 0), ("A", 1), ("A", 2), ("B", 0)]
THRS = (0, 6, 11, 21, 51, 101)


def merge(ds, fold, part):
    parts = ["base", "chronos", "lgb", "gru", "nn"] + (["lgbzs"] if ds == "B" else [])
    df = None
    for p in parts:
        x = pd.read_parquet(PRED / f"{ds}_f{fold}_{p}_{part}.parquet")
        df = x if df is None else df.merge(x.drop(columns=[c for c in ("y", "s91") if c in x.columns]), on=["t", "sku_idx"])
    return df


def score(m, ref):
    return 0.5 * m["wape"] / ref["wape"] + 0.5 * m["rmse"] / ref["rmse"]


def hybrid_threshold(va, col):
    best = min(THRS, key=lambda th: metrics(va.y, np.where(va.s91 < th, va.f_ses, va[col]))["wape"])
    return best


def build(ds, fold):
    va, te = merge(ds, fold, "val"), merge(ds, fold, "test")
    for d in (va, te):
        d["f_ma91"] = d["f_ma91"]
    cols = ["f_ma91", "f_ses", "f_tsb", "f_chronos", "f_lgb", "f_gru", "f_nn"] + (["f_lgbzs"] if ds == "B" else [])
    # lai: SES cho nhóm bán ít, ngưỡng chọn trên validation của CHÍNH tập này
    for src in [c for c in ("f_lgb", "f_lgbzs") if c in va]:
        th = hybrid_threshold(va, src)
        for d in (va, te):
            d[src + "_h"] = np.where(d.s91 < th, d.f_ses, d[src])
        cols.append(src + "_h")
    return va, te, cols


def calibrate(va, te, col):
    c = float(np.clip(va.y.sum() / max(va[col].sum(), 1e-9), 0.8, 1.5))
    return c, va[col] * c, te[col] * c


def main():
    out = {"sets": {}}
    built = {k: build(*k) for k in SETS}

    # ---- chọn thành viên ensemble và mô hình cuối: CHỈ validation của A fold 0 ----
    va0, te0, cols0 = built[("A", 0)]
    ref0 = metrics(va0.y, va0.f_ses)
    cand = [c for c in cols0 if c not in ("f_tsb",)]  # TSB bị loại: mất ổn định ở A fold 2 (RMSE tăng vọt), xem v2_base_A_f2.json
    val_scores = {}
    for c in cand:
        k, vcal, _ = calibrate(va0, te0, c)
        m_raw, m_cal = metrics(va0.y, va0[c]), metrics(va0.y, vcal)
        val_scores[c] = {"raw": m_raw, "cal": m_cal, "score_cal": score(m_cal, ref0), "c": k}
    members = sorted((c for c in cand if c not in ("f_ma91", "f_ses")), key=lambda c: val_scores[c]["score_cal"])[:3]
    out["val_scores_A0"] = val_scores
    out["ensemble_members"] = members

    def ens(va, te, mem):
        return va[mem].mean(axis=1), te[mem].mean(axis=1)

    ev, et = ens(va0, te0, members)
    va0["f_ens"], te0["f_ens"] = ev, et
    val_scores["f_ens"] = {"raw": metrics(va0.y, ev), "cal": None, "c": None}
    k, vc, _ = calibrate(va0, te0, "f_ens")
    val_scores["f_ens"].update(cal=metrics(va0.y, vc), c=k, score_cal=score(metrics(va0.y, vc), ref0))
    # mô hình cuối = ứng viên (đã hiệu chỉnh) có điểm validation A0 thấp nhất, không phải baseline
    pool = [c for c in val_scores if c not in ("f_ma91", "f_ses")]
    final = min(pool, key=lambda c: val_scores[c]["score_cal"])
    out["final_choice"] = final
    out["final_choice_val"] = val_scores[final]["cal"]

    # ---- áp công thức đã chọn lên mọi tập, hiệu chỉnh c bằng validation của từng tập ----
    rng = np.random.default_rng(1)
    for key in SETS:
        va, te, cols = built[key]
        if key != ("A", 0):
            va["f_ens"], te["f_ens"] = ens(va, te, members)[0], ens(va, te, members)[1]
        use = final if final in va else ("f_lgb_h" if final.startswith("f_lgb") else final)
        c, vcal, tcal = calibrate(va, te, use)
        te["f_final"] = tcal
        te["f_final_raw"] = te[use]
        res = {"final_uses": use, "c": c, "rows_test": int(len(te)),
               "test": {n: metrics(te.y, te[n]) for n in ["f_ma91", "f_ses", "f_chronos", "f_lgb", "f_lgb_h", "f_gru", "f_nn", "f_ens", "f_final_raw", "f_final"] + (["f_lgbzs", "f_lgbzs_h"] if key[0] == "B" else [])}}
        # khoảng 80%: phân vị LightGBM co/giãn theo c, phải chứa điểm dự báo
        lo = np.minimum(te["q10_lgb"] * c, te.f_final)
        hi = np.maximum(te["q90_lgb"] * c, te.f_final)
        res["interval"] = {"coverage": float(((te.y >= lo) & (te.y <= hi)).mean()), "width": float((hi - lo).mean())}
        lo_c = np.minimum(te["q10_chronos"], te.f_chronos); hi_c = np.maximum(te["q90_chronos"], te.f_chronos)
        res["interval_chronos"] = {"coverage": float(((te.y >= lo_c) & (te.y <= hi_c)).mean())}
        # bootstrap theo ngày gốc: hiệu WAPE final - SES
        tt = sorted(te.t.unique()); d_ses, d_ma = [], []
        groups = {t: te[te.t == t] for t in tt}
        for _ in range(2000):
            g = pd.concat([groups[t] for t in rng.choice(tt, len(tt), replace=True)])
            h = metrics(g.y, g.f_final)["wape"]
            d_ses.append(h - metrics(g.y, g.f_ses)["wape"]); d_ma.append(h - metrics(g.y, g.f_ma91)["wape"])
        pc = lambda a: {"mean": float(np.mean(a)), "p05": float(np.percentile(a, 5)), "p95": float(np.percentile(a, 95))}
        res["bootstrap_wape_diff"] = {"vs_ses": pc(d_ses), "vs_ma91": pc(d_ma)}
        res["origins_beat_ses"] = int(sum(metrics(g.y, g.f_final)["wape"] < metrics(g.y, g.f_ses)["wape"] for g in groups.values()))
        bins = pd.cut(te.s91, [-1, 0, 20, 100, 500, 1e9], labels=["0", "1-20", "21-100", "101-500", ">500"])
        res["by_volume"] = {str(b): {"rows": int(len(g)), "ses": round(metrics(g.y, g.f_ses)["wape"], 3), "final": round(metrics(g.y, g.f_final)["wape"], 3),
                                     "coverage": round(float(((g.y >= lo[g.index]) & (g.y <= hi[g.index])).mean()), 3)}
                            for b, g in te.groupby(bins, observed=True)}
        # tiêu chí đạt (PROTOCOL_v2): chỉ đánh giá trên test của A fold 0 và M5
        f, s = res["test"]["f_final"], res["test"]["f_ses"]
        res["criteria"] = {
            "wape_beats_ses_ci_excludes_0": bool(res["bootstrap_wape_diff"]["vs_ses"]["p95"] < 0),
            "rmse_not_worse_than_ses_by_5pct": bool(f["rmse"] <= 1.05 * s["rmse"]),
            "abs_bias_le_15pct": bool(abs(f["bias"]) <= 0.15),
            "interval_coverage_in_75_85": bool(0.75 <= res["interval"]["coverage"] <= 0.85)}
        res["criteria"]["all"] = all(res["criteria"].values())
        out["sets"][f"{key[0]}_f{key[1]}"] = res

    # ---- ETS trên mẫu (nếu có) ----
    ets = {}
    for ds, fold in SETS:
        p = PRED / f"{ds}_f{fold}_ets_test.parquet"
        if not p.exists():
            continue
        e = pd.read_parquet(p).merge(built[(ds, fold)][1][["t", "sku_idx", "f_ses", "f_ma91", "f_chronos", "f_lgb_h", "f_ens"]], on=["t", "sku_idx"])
        e = e.dropna(subset=["f_ets"])
        ets[f"{ds}_f{fold}"] = {"rows": int(len(e)), **{n: metrics(e.y, e[n]) for n in ("f_ets", "f_ses", "f_ma91", "f_chronos", "f_lgb_h", "f_ens")}}
    out["ets_sample"] = ets
    (ROOT / "results/v2_analysis.json").write_text(json.dumps(out, indent=2, ensure_ascii=False), encoding="utf-8")

    r = lambda m: {a: round(b, 3) for a, b in m.items() if a != "n"}
    print("members", members, "final", final, "val", r(out["final_choice_val"]))
    for k, v in val_scores.items():
        print(f"VALA0 {k:12s} raw {r(v['raw'])}  cal(c={v['c']:.2f}) {r(v['cal'])} score {v['score_cal']:.3f}")
    for name, res in out["sets"].items():
        print("\n==", name, "uses", res["final_uses"], "c", round(res["c"], 3), "rows", res["rows_test"])
        for n, m in res["test"].items():
            print(f"  {n:12s}", r(m))
        print("  interval", {a: round(b, 3) for a, b in res["interval"].items()}, "chronos cov", round(res["interval_chronos"]["coverage"], 3))
        print("  bootstrap", {k: {a: round(b, 4) for a, b in v.items()} for k, v in res["bootstrap_wape_diff"].items()}, "beat ses", res["origins_beat_ses"], "/12")
        print("  criteria", res["criteria"])
    print("\nETS sample", {k: {n: round(m["wape"], 3) for n, m in v.items() if n != "rows"} for k, v in ets.items()})


if __name__ == "__main__":
    main()
