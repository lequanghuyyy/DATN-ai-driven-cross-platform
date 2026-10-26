"""Đánh giá Reservation Lock theo docs/ai/reservation-lock/PROTOCOL.md.

  python -m reservation_lock.evaluate --out ../../docs/ai/reservation-lock/results.json
  python -m reservation_lock.evaluate --validate --out <tmp>        # tập xác thực seed 901-940 (không phải tập kiểm)
  python -m reservation_lock.evaluate --scale 0.3 --out <tmp>       # độ nhạy khối lượng
"""
from __future__ import annotations

import argparse
import json
import pathlib
import time
from concurrent.futures import ProcessPoolExecutor

import numpy as np

from .detectors import ForestDetector, PoissonDetector, RuleDetector, alarm_flags, windows
from .policy_sim import run_policy
from .stream import simulate_stream

GRACE = 60.0
POS_KINDS = ("livestream", "ramp")


def _stream(args):
    seed, scale, clean, forced = args
    return simulate_stream(seed, scale=scale, clean=clean, forced=forced)


def episodes(v, b):
    if len(v) == 0:
        return 0
    o = np.lexsort((b, v))
    v, b = v[o], b[o]
    new = np.ones(len(v), bool)
    new[1:] = ~((v[1:] == v[:-1]) & (b[1:] == b[:-1] + 1))
    return int(new.sum())


def eval_stream(stream, meta, flags):
    idx = np.flatnonzero(flags)
    av, ab, at = meta[idx, 0].astype(int), meta[idx, 1].astype(int), meta[idx, 2]
    zone = np.zeros(len(idx), bool)
    res = []
    for ev in stream["events"]:
        k, s, e, vs = ev["kind"], ev["start"], ev["end"], ev["variants"]
        if k in POS_KINDS:
            m = np.isin(av, vs) & (at >= s) & (at <= e + GRACE)
            res.append({"kind": k, "detected": bool(m.any()), "delay": float(at[m].min() - s) if m.any() else None})
        elif k == "sale":
            m = (at >= s) & (at <= e + GRACE)
            res.append({"kind": k, "alarmed": bool(m.any())})
        else:
            m = np.isin(av, vs) & (at >= s) & (at <= s + 120)
            res.append({"kind": k, "alarmed": bool(m.any())})
        zone |= m
    fa = episodes(av[~zone], ab[~zone])
    return {"events": res, "false_alarm_episodes": fa}


def summarize(per, hours=3.0):
    ev = [e for r in per for e in r["events"]]
    out = {"false_alarms_per_hour": float(np.mean([r["false_alarm_episodes"] for r in per]) / hours)}
    for k in POS_KINDS:
        sel = [e for e in ev if e["kind"] == k]
        d = [e["delay"] for e in sel if e["detected"]]
        out[k] = {"n": len(sel), "recall": float(np.mean([e["detected"] for e in sel])) if sel else None, "median_delay_s": float(np.median(d)) if d else None}
    for k in ("sale", "blip"):
        sel = [e for e in ev if e["kind"] == k]
        out[k] = {"n": len(sel), "alarm_rate": float(np.mean([e["alarmed"] for e in sel])) if sel else None}
    return out


def _policy_run(job):
    out = {"fixed": run_policy(job["t"], job["ch"], job["base"], job["stock"], "fixed", [], job["start"], job["end"], job["phases"], job["sync"]),
           "oracle": run_policy(job["t"], job["ch"], job["base"], job["stock"], "oracle", [], job["start"], job["end"], job["phases"], job["sync"])}
    for name in ("iforest", "poisson"):
        out["lock_" + name] = run_policy(job["t"], job["ch"], job["base"], job["stock"], "lock", job["alarms"][name], job["start"], job["end"], job["phases"], job["sync"])
    return out


def boot(d, rng, n=5000):
    d = np.asarray(d, float)
    m = [rng.choice(d, len(d)).mean() for _ in range(n)]
    return [float(np.percentile(m, 5)), float(np.percentile(m, 95))]


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--out", required=True)
    ap.add_argument("--scale", type=float, default=1.0)
    ap.add_argument("--validate", action="store_true")
    ap.add_argument("--workers", type=int, default=3)
    ap.add_argument("--no-policy", action="store_true")
    ap.add_argument("--sync", type=int, default=15, help="chu kỳ đồng bộ hạn ngạch (giây); chỉ để quét độ nhạy")
    ap.add_argument("--peak-mult", type=float, default=1.0, help="nhân đỉnh tốc độ sóng trong mô phỏng chính sách; chỉ để quét độ nhạy")
    ap.add_argument("--policy-only", action="store_true")
    a = ap.parse_args()
    t0 = time.time()
    train, calib = range(1, 21), range(21, 31)
    test, pol_seeds = (range(901, 941), range(901, 931)) if a.validate else (range(101, 161), range(101, 401))
    with ProcessPoolExecutor(a.workers) as ex:
        tr = list(ex.map(_stream, [(s, a.scale, False, None) for s in train]))
        ca = list(ex.map(_stream, [(s, a.scale, True, None) for s in calib]))
        te = list(ex.map(_stream, [(s, a.scale, False, None) for s in test]))
    Xtr = np.vstack([windows(s)[0] for s in tr])
    det_if = ForestDetector().fit(Xtr)
    cal_scores = np.concatenate([det_if.score(*windows(s)[:1]) for s in ca])
    thr_if = float(np.percentile(cal_scores, 99.99))
    dets = {"poisson": (PoissonDetector(), PoissonDetector.threshold), "rule": (RuleDetector(), RuleDetector.threshold), "iforest": (det_if, thr_if)}
    res = {"simulated": True, "scale": a.scale, "train_windows": int(len(Xtr)), "if_threshold": thr_if, "test_seeds": [test[0], test[-1]], "detection": {}}
    for name, (d, thr) in dets.items():
        per = []
        for s in te:
            X, meta = windows(s)
            sc = d.score(X, meta, s)
            per.append(eval_stream(s, meta, alarm_flags(sc, meta, thr)))
        res["detection"][name] = {"threshold": float(thr), **summarize(per)}
    f, p = res["detection"]["iforest"], res["detection"]["poisson"]
    if not a.no_policy:
        jobs = []
        for seed in pol_seeds:
            s = simulate_stream(seed, scale=a.scale, forced="livestream", peak_mult=a.peak_mult)
            ev = s["events"][0]
            hero = ev["variants"][0]
            X, meta = windows(s)
            alarms = {}
            for name in ("iforest", "poisson"):
                d, thr = dets[name]
                fl = alarm_flags(d.score(X, meta, s), meta, thr)
                alarms[name] = meta[fl & (meta[:, 0] == hero), 2].tolist()
            m = s["v"] == hero
            rng = np.random.default_rng(seed + 7)
            n_h = int(m.sum())
            jobs.append({"t": s["t"][m], "ch": s["ch"][m], "base": float(s["lam_hat"][hero]), "stock": max(5, int(round(rng.uniform(0.6, 1.4) * n_h * 1.1))),
                         "start": ev["start"], "end": ev["end"], "phases": [int(rng.integers(0, 15)), int(rng.integers(0, 15))], "alarms": alarms, "sync": a.sync})
        with ProcessPoolExecutor(a.workers) as ex:
            outs = list(ex.map(_policy_run, jobs, chunksize=5))
        names = ["fixed", "oracle", "lock_iforest", "lock_poisson"]
        agg = {n: {k: float(np.mean([o[n][k] for o in outs])) for k in outs[0][n]} for n in names}
        tot_over = {n: int(sum(o[n]["oversell"] for o in outs)) for n in names}
        rng = np.random.default_rng(3)
        gain = lambda n: [o[n]["sold"] - o["fixed"]["sold"] for o in outs]
        res["policy"] = {"scenarios": len(outs), "mean": agg, "oversell_total_orders": tot_over,
                         "gain_vs_fixed_ci90": {n: boot(gain(n), rng) for n in names[1:]},
                         "gain_fraction_iforest_of_oracle": float(np.mean(gain("lock_iforest")) / np.mean(gain("oracle"))) if np.mean(gain("oracle")) > 0 else None, "sync_s": a.sync, "peak_mult": a.peak_mult}
        pf = res["policy"]
    res["criteria"] = {
        "c1_livestream_recall_ge_90_delay_le_120_fa_le_1": bool((f["livestream"]["recall"] or 0) >= 0.9 and (f["livestream"]["median_delay_s"] or 1e9) <= 120 and f["false_alarms_per_hour"] <= 1.0),
        "c2_ramp_within_5pts_of_poisson": bool((f["ramp"]["recall"] or 0) >= (p["ramp"]["recall"] or 0) - 0.05),
        "c3_sale_and_blip_alarm_le_5pct": bool((f["sale"]["alarm_rate"] or 0) <= 0.05 and (f["blip"]["alarm_rate"] or 0) <= 0.05)}
    if not a.no_policy:
        res["criteria"]["c4_lock_gain_ci_excludes_0_and_no_extra_oversell"] = bool(pf["gain_vs_fixed_ci90"]["lock_iforest"][0] > 0 and pf["oversell_total_orders"]["lock_iforest"] <= pf["oversell_total_orders"]["fixed"])
        res["criteria"]["c5_if_gets_ge_50pct_of_oracle_gain"] = bool((pf["gain_fraction_iforest_of_oracle"] or 0) >= 0.5)
    res["criteria"]["all"] = all(res["criteria"].values())
    res["seconds"] = round(time.time() - t0, 1)
    pathlib.Path(a.out).parent.mkdir(parents=True, exist_ok=True)
    pathlib.Path(a.out).write_text(json.dumps(res, indent=2, ensure_ascii=False), encoding="utf-8")
    print(json.dumps(res, indent=1, ensure_ascii=False))


if __name__ == "__main__":
    main()
