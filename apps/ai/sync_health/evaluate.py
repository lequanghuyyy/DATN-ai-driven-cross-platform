"""Đánh giá Sync Health Monitor theo docs/ai/sync-health-monitor/PROTOCOL.md.

  python -m sync_health.evaluate --out ../../docs/ai/sync-health-monitor/results.json --save-model artifacts/sync_health/iforest.joblib
  python -m sync_health.evaluate --opm 3 --out ... (độ nhạy shop nhỏ; không lưu model)
Chạy từ thư mục apps/ai. Tập kiểm seed 101-160 chỉ được dùng ở đây, sau khi siêu tham số đã khoá trong detectors.py.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import pathlib
import time
from concurrent.futures import ProcessPoolExecutor

import numpy as np
from sklearn.metrics import average_precision_score, roc_auc_score

from .detectors import ForestDetector, LOFDetector, Monitor, RuleDetector, debounce, time_per_window
from .schema import FEATURES
from .simulate import FAULT_KINDS, simulate_day

TRAIN, CALIB, TEST = range(1, 21), range(21, 31), range(101, 161)
GRACE = 1                      # cửa sổ thêm sau khi lỗi kết thúc vẫn tính là phát hiện đúng
PCT = 99.9


def _sim(args):
    seed, opm, clean = args
    return simulate_day(seed, orders_per_min=opm, clean=clean)


def runs(seeds, opm, clean=False, workers=3):
    with ProcessPoolExecutor(workers) as ex:
        return list(ex.map(_sim, [(s, opm, clean) for s in seeds]))


def is_subtle(ev):
    return ev["kind"] in ("drift", "partial", "storm") or (ev["kind"] == "latency" and ev["severity"] < 6)


def episodes(mask):
    """Số đợt báo (chuỗi cửa sổ báo liên tiếp tính một)."""
    m = np.asarray(mask, bool)
    return int((m & ~np.r_[False, m[:-1]]).sum())


def eval_run(run, alarm):
    n = len(alarm)
    fault_zone = np.zeros(n, bool)
    hn_zone = np.zeros(n, bool)
    out = {"events": []}
    for ev in run["events"]:
        a, b = ev["w_start"], min(ev["w_end"] + GRACE, n - 1)
        if ev["kind"] in FAULT_KINDS:
            fault_zone[a:b + 1] = True
            hit = np.flatnonzero(alarm[a:b + 1])
            out["events"].append({"kind": ev["kind"], "subtle": is_subtle(ev), "detected": bool(hit.size), "delay": int(hit[0]) if hit.size else None})
        else:
            hn_zone[a:b + 1] = True
    hn = [e for e in run["events"] if e["kind"] in ("surge", "deploy")]
    out["hn"] = [{"kind": e["kind"], "alarmed": bool(alarm[e["w_start"]:min(e["w_end"] + GRACE, n - 1) + 1].any() and not fault_zone[e["w_start"]:min(e["w_end"] + GRACE, n - 1) + 1].any())} for e in hn]
    out["false_alarm_episodes"] = episodes(alarm & ~fault_zone & ~hn_zone)
    return out


def summarize(per_run):
    evs = [e for r in per_run for e in r["events"]]
    kinds = {}
    for k in FAULT_KINDS:
        sel = [e for e in evs if e["kind"] == k]
        kinds[k] = {"n": len(sel), "recall": float(np.mean([e["detected"] for e in sel])) if sel else None}
    sub = [e for e in evs if e["subtle"]]
    delays = [e["delay"] for e in evs if e["detected"]]
    hn = [h for r in per_run for h in r["hn"]]
    return {"events": len(evs), "recall_all": float(np.mean([e["detected"] for e in evs])), "recall_subtle": float(np.mean([e["detected"] for e in sub])) if sub else None,
            "n_subtle": len(sub), "by_kind": kinds, "median_delay_windows": float(np.median(delays)) if delays else None,
            "false_alarms_per_day": float(np.mean([r["false_alarm_episodes"] for r in per_run])),
            "hard_negative_false_alarm": {k: {"n": sum(1 for h in hn if h["kind"] == k), "rate": float(np.mean([h["alarmed"] for h in hn if h["kind"] == k])) if any(h["kind"] == k for h in hn) else None} for k in ("surge", "deploy")}}


def boot_diff(a_runs, b_runs, rng, n=5000):
    """Hiệu tỉ lệ phát hiện lỗi tinh tế (a - b), lấy mẫu lại theo ngày chạy."""
    da = np.array([[sum(e["detected"] for e in r["events"] if e["subtle"]), sum(1 for e in r["events"] if e["subtle"])] for r in a_runs], float)
    db = np.array([[sum(e["detected"] for e in r["events"] if e["subtle"]), sum(1 for e in r["events"] if e["subtle"])] for r in b_runs], float)
    vals = []
    for _ in range(n):
        idx = rng.integers(0, len(da), len(da))
        vals.append(da[idx, 0].sum() / max(da[idx, 1].sum(), 1) - db[idx, 0].sum() / max(db[idx, 1].sum(), 1))
    return [float(np.percentile(vals, 5)), float(np.percentile(vals, 95))]


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--out", required=True)
    ap.add_argument("--opm", type=float, default=12.0)
    ap.add_argument("--save-model")
    ap.add_argument("--workers", type=int, default=3)
    ap.add_argument("--debug", action="store_true", help="chạy nhỏ với seed 901+ để soát lỗi mã; KHÔNG dùng tập kiểm")
    ap.add_argument("--validate", action="store_true", help="huấn luyện/hiệu chuẩn đầy đủ nhưng đánh giá trên tập xác thực seed 901-940 (không phải tập kiểm)")
    a = ap.parse_args()
    t0 = time.time()
    global TRAIN, CALIB, TEST
    if a.debug:
        TRAIN, CALIB, TEST = range(1, 5), range(21, 23), range(901, 904)
    elif a.validate:
        TEST = range(901, 941)
    train, calib, test = runs(TRAIN, a.opm, workers=a.workers), runs(CALIB, a.opm, clean=True, workers=a.workers), runs(TEST, a.opm, workers=a.workers)
    Xtr, Xcal = np.vstack([r["X"] for r in train]), np.vstack([r["X"] for r in calib])
    dets = {"rules": RuleDetector().fit(Xtr), "iforest": ForestDetector().fit(Xtr), "lof": LOFDetector().fit(Xtr)}
    res = {"simulated": True, "orders_per_min": a.opm, "train_seeds": [TRAIN[0], TRAIN[-1]], "calib_seeds": [CALIB[0], CALIB[-1]], "test_seeds": [TEST[0], TEST[-1]],
           "windows": {"train": int(len(Xtr)), "calib": int(len(Xcal)), "test": int(sum(len(r["X"]) for r in test))}, "detectors": {}}
    per_det, alarms_by = {}, {}
    mons = {}
    for name, d in dets.items():
        thr = 1.0 if name == "rules" else Monitor.calibrate(d, Xcal, PCT)
        mons[name] = Monitor(d, thr)
        alarms_by[name] = [mons[name].alarms(r["X"]) for r in test]
    alarms_by["hybrid"] = [x | y for x, y in zip(alarms_by["iforest"], alarms_by["rules"])]      # báo khi IF hoặc luật tay báo
    L = np.concatenate([r["labels"] for r in test])
    pos, neg = np.isin(L, FAULT_KINDS), L == "normal"
    sel = pos | neg
    for name in alarms_by:
        per_run = [eval_run(r, al) for r, al in zip(test, alarms_by[name])]
        per_det[name] = per_run
        entry = {"threshold": float(mons[name].threshold) if name in mons else None, **summarize(per_run), "name": name}
        if name in dets:
            entry["ms_per_window"] = time_per_window(dets[name], test[0]["X"])
        else:
            entry["ms_per_window"] = res["detectors"]["iforest"]["ms_per_window"] + res["detectors"]["rules"]["ms_per_window"]
        if name in dets and name != "rules":
            S = np.concatenate([dets[name].score(r["X"]) for r in test])
            entry["auroc"] = float(roc_auc_score(pos[sel], S[sel]))
            entry["auprc"] = float(average_precision_score(pos[sel], S[sel]))
        al = np.concatenate(alarms_by[name])
        entry["window_confusion"] = {"tp": int(np.sum(al & pos)), "fp": int(np.sum(al & neg)), "fn": int(np.sum(~al & pos)), "tn": int(np.sum(~al & neg))}
        res["detectors"][name] = entry
    rng = np.random.default_rng(7)
    res["subtle_diff_iforest_minus_rules_ci90"] = boot_diff(per_det["iforest"], per_det["rules"], rng)
    res["subtle_diff_lof_minus_rules_ci90"] = boot_diff(per_det["lof"], per_det["rules"], rng)
    f = res["detectors"]["iforest"]
    res["criteria"] = {
        "c1_recall_ge_90_and_false_alarms_le_2": bool(f["recall_all"] >= 0.9 and f["false_alarms_per_day"] <= 2.0),
        "c2_subtle_better_than_rules_ci_excludes_0": bool(res["subtle_diff_iforest_minus_rules_ci90"][0] > 0),
        "c3_surge_false_alarm_le_5pct": bool((f["hard_negative_false_alarm"]["surge"]["rate"] or 0) <= 0.05),
        "c4_median_delay_le_3_windows": bool(f["median_delay_windows"] is not None and f["median_delay_windows"] <= 3)}
    res["criteria"]["all"] = all(res["criteria"].values())
    res["seconds"] = round(time.time() - t0, 1)
    pathlib.Path(a.out).parent.mkdir(parents=True, exist_ok=True)
    pathlib.Path(a.out).write_text(json.dumps(res, indent=2, ensure_ascii=False), encoding="utf-8")
    if a.save_model:
        info = {"simulated": True, "orders_per_min": a.opm, "train_seeds": [TRAIN[0], TRAIN[-1]], "calibration": f"phân vị {PCT} trên {len(Xcal)} cửa sổ bình thường",
                "train_windows": int(len(Xtr)), "train_sha256": hashlib.sha256(np.ascontiguousarray(np.nan_to_num(Xtr)).tobytes()).hexdigest(), "features": FEATURES,
                "limits": "huấn luyện trên log mô phỏng; điểm là điểm xếp hạng, không phải xác suất"}
        print(json.dumps(Monitor(dets["iforest"], res["detectors"]["iforest"]["threshold"], info=info).save(a.save_model), ensure_ascii=False)[:300])
    print(json.dumps({k: v for k, v in res.items() if k != "detectors"}, indent=1, ensure_ascii=False))
    for n, e in res["detectors"].items():
        print(n, {k: (round(v, 3) if isinstance(v, float) else v) for k, v in e.items() if k in ("recall_all", "recall_subtle", "false_alarms_per_day", "median_delay_windows", "auroc", "auprc", "ms_per_window", "threshold")})
        print("   theo loại:", {k: v["recall"] for k, v in e["by_kind"].items()}, "| âm tính khó:", e["hard_negative_false_alarm"])


if __name__ == "__main__":
    main()
