"""Mô phỏng khép kín AI-02 trên H&M (TASK T06, mục 7: demo H&M, KHÔNG phải bảng kiểm chứng M5).

Tổng bán mỗi SKU/ngày lấy từ H&M, được chia cho bốn kênh giả lập bằng Multinomial (tỷ lệ sinh được giữ kín với thuật
toán). Mỗi nhánh tự cập nhật quota và lịch sử *đã phục vụ* của mình; nhu cầu sinh độc lập với quyết định nên mọi nhánh
nhận cùng một chuỗi. Duyệt tức thì, mỗi SKU một quyết định mỗi ngày, tối đa 2 chiếc, nguồn giữ lại ít nhất 1.

Nhánh: A không chuyển · D luật RW (chỉ chuyển khi >= 2 chiếc) · F Mean7 × RW tối ưu · G Poisson × RW tối ưu
(F0/G0: cùng F/G nhưng ngưỡng 0, để đo ảnh hưởng của ngưỡng).
"""
from __future__ import annotations

import argparse
import json
import os
from concurrent.futures import ProcessPoolExecutor
from pathlib import Path

import numpy as np

from .allocate import Channel, Limits, decide, sales_shares
from .data import load_hm
from .features import COLUMNS, mean7_baseline, row_features
from .metrics import cluster_bootstrap_diff  # noqa: F401  (giữ cùng cách lấy mẫu lại theo cụm)
from .model import PoissonModel

IDS = ["L1", "L2", "L3", "L4"]
SCENARIOS = {"even": ([.25] * 4, None), "skew": ([.5, .1, .3, .1], None), "shift": ([.5, .1, .3, .1], [.1, .5, .1, .3])}
Q0S = (4, 8, 16)
GRID = (0.0, 0.05, 0.10, 0.25, 0.50)
WARM, EVAL = 28, 56
MAX_UNITS, MIN_KEEP = 2, 1
STRATS = ("A", "D", "F", "G", "F0", "G0")
_G: dict = {}


def apportion(total: int, w: list[float]) -> list[int]:
    """Chia nguyên theo phần dư lớn nhất, tối thiểu 1 cho mỗi kênh nếu đủ; hòa theo thứ tự kênh."""
    k = len(w)
    base = [1] * k if total >= k else [0] * k
    rest = total - sum(base)
    raw = [rest * x for x in w]
    out = [b + int(r) for b, r in zip(base, raw)]
    left = total - sum(out)
    order = sorted(range(k), key=lambda i: (-(raw[i] - int(raw[i])), i))
    for i in order[:left]:
        out[i] += 1
    return out


def rule_pair(q: list[int], hist: np.ndarray) -> tuple[int, int, int] | None:
    """Nhánh D: chuyển về mục tiêu RW, chọn cặp làm giảm nhiều nhất Σ|q−t|, n >= 2."""
    chans = [Channel(IDS[i], q[i], list(hist[i])) for i in range(4)]
    w, used, why = sales_shares(chans)
    if w is None:
        return None
    t = apportion(sum(q), [w[i] for i in IDS])
    best = None
    for a in range(4):
        for b in range(4):
            if a == b or q[a] <= t[a] or q[b] >= t[b]:
                continue
            n = min(q[a] - t[a], t[b] - q[b], MAX_UNITS, q[a] - MIN_KEEP)
            if n < 2:
                continue
            gain = 2 * n  # mỗi chiếc chuyển đúng hướng giảm 2 đơn vị Σ|q−t|
            key = (-gain, n, a, b)
            if best is None or key < best[0]:
                best = (key, a, b, n)
    return None if best is None else (best[1], best[2], best[3])


def run_one(args) -> dict:
    j, seed, scen, q0, theta, window, strategies = args
    Q, dates, model = _G["Q"], _G["dates"], _G["model"]
    total = Q[:, j]
    start = window  # chỉ số ngày đầu của đoạn đánh giá
    shares0, shares1 = SCENARIOS[scen]
    rng = np.random.default_rng([seed, j, list(SCENARIOS).index(scen), q0])
    n_days = WARM + EVAL if window == _G["test0"] else WARM + 28
    ev = EVAL if window == _G["test0"] else 28
    tot = np.nan_to_num(total[start - WARM:start - WARM + WARM + ev]).astype(int)
    dem = np.zeros((len(tot), 4), dtype=int)
    for t, x in enumerate(tot):
        sh = shares1 if (shares1 is not None and t >= WARM + ev // 2) else shares0
        dem[t] = rng.multinomial(int(x), sh)
    mean28 = max(tot[:WARM].sum() / WARM, 0.0)
    refill = max(1, int(np.floor(2 * mean28 + 0.5)))
    res = {}
    for s in strategies:
        th = 0.0 if s in ("F0", "G0") else theta
        q = apportion(q0, [.25] * 4)
        hist = dem[:WARM].T.astype(float)  # khởi động: giả định ghi nhận đủ
        served = demand = reviews = transfers = local_short = 0
        for e in range(ev):
            if e >= 2 and (e - 2) % 2 == 0:
                add = apportion(refill, [.25] * 4)
                q = [q[i] + add[i] for i in range(4)]
            qs = sum(q)
            move = None
            if s == "D":
                move = rule_pair(q, hist[:, -28:])
            elif s in ("F", "G", "F0", "G0") and qs > 0:
                h = hist[:, -28:].sum(axis=0)
                if s.startswith("F"):
                    mu = float(mean7_baseline(h[-7:].sum()))
                else:
                    f = row_features(h, dates[start + e].weekday())
                    mu = float(model.predict(np.array([[f[c] for c in COLUMNS]]))[0])
                d = decide(mu, [Channel(IDS[i], q[i], list(hist[i, -28:])) for i in range(4)], qs, Limits(MAX_UNITS, MIN_KEEP, th))
                if d.action == "transfer":
                    move = (IDS.index(d.source), IDS.index(d.dest), d.units)
            if move:
                a, b, n = move
                q[a] -= n
                q[b] += n
                reviews += 1
                transfers += 1
            d_i = dem[WARM + e]
            sv = np.minimum(d_i, q)
            unmet = d_i - sv
            left = np.array(q) - sv
            local_short += int(min(unmet.sum(), left.sum()))
            served += int(sv.sum())
            demand += int(d_i.sum())
            q = [int(x) for x in left]
            hist = np.concatenate([hist, sv.reshape(4, 1)], axis=1)
        res[s] = (served, demand, reviews, local_short)
    return {"j": j, "seed": seed, "scen": scen, "q0": q0, "res": res}


def _init(path_root, model_path):
    p = load_hm(Path(path_root))
    _G.update(Q=p.Q, dates=p.dates, model=PoissonModel.load(Path(model_path)), test0=p.n_days - EVAL, product=p.product)


def run_jobs(jobs, root, model_path, workers):
    with ProcessPoolExecutor(max_workers=workers, initializer=_init, initargs=(root, model_path)) as ex:
        return list(ex.map(run_one, jobs, chunksize=64))


def aggregate(rows, product, strategies):
    """Cộng theo sản phẩm (cụm) trước, để lấy lại mẫu theo cụm."""
    agg: dict = {}
    for r in rows:
        for s, (sv, dm, rv, ls) in r["res"].items():
            a = agg.setdefault((s, r["q0"], r["scen"]), {}).setdefault(product[r["j"]], np.zeros(5))
            a += (sv, dm, rv, ls, 56 if r["res"] else 0)
    return agg


def stat(cells, s_a, s_b, draws=2000, seed=20261213):
    """Δ = 100×(fill_b − fill_a); R = lượt cần xem / 100 SKU-ngày; 0,70·R_a − R_b."""
    prods = sorted(cells[s_a])
    A = np.array([cells[s_a][p] for p in prods])
    B = np.array([cells[s_b][p] for p in prods])
    rng = np.random.default_rng(seed)

    def f(ix):
        a, b = A[ix].sum(0), B[ix].sum(0)
        fa, fb = a[0] / a[1], b[0] / b[1]
        ra, rb = 100 * a[2] / a[4], 100 * b[2] / b[4]
        return 100 * (fb - fa), ra, rb, 0.70 * ra - rb
    est = np.array([f(rng.integers(0, len(prods), len(prods))) for _ in range(draws)])
    point = f(np.arange(len(prods)))
    lo, hi = np.percentile(est, [2.5, 97.5], axis=0)
    names = ("delta_fill_pp", "reviews_per_100_a", "reviews_per_100_b", "0.7Ra_minus_Rb")
    return {n: {"point": float(point[i]), "ci95": [float(lo[i]), float(hi[i])]} for i, n in enumerate(names)}


def pool_cells(agg, strategies, q0s=Q0S, scens=tuple(SCENARIOS)):
    out = {}
    for s in strategies:
        d: dict = {}
        for q0 in q0s:
            for sc in scens:
                for p, v in agg.get((s, q0, sc), {}).items():
                    d.setdefault(p, np.zeros(5))
                    d[p] = d[p] + v
        out[s] = d
    return out


def main(argv=None) -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--hm-root", required=True)
    ap.add_argument("--model", required=True)
    ap.add_argument("--out", required=True, type=Path)
    ap.add_argument("--val-seeds", type=int, default=2)
    ap.add_argument("--test-seeds", type=int, default=4)
    ap.add_argument("--workers", type=int, default=max(1, (os.cpu_count() or 2) - 1))
    a = ap.parse_args(argv)
    _init(a.hm_root, a.model)
    Q, product, n_days = _G["Q"], _G["product"], _G["Q"].shape[0]
    test0, val0 = n_days - EVAL, n_days - EVAL - 28 - 28  # validation: 28 ngày ngay trước đoạn khởi động của test, có 28 ngày khởi động
    first = load_hm(Path(a.hm_root)).first
    eligible = [j for j in range(Q.shape[1]) if first[j] <= val0 - WARM]  # SKU đã có mặt từ đầu đoạn khởi động validation
    # 1) Chọn ngưỡng cho F trên validation, khóa trước khi chạy test.
    base = run_jobs([(j, sd, sc, q0, 0.0, val0, ("A", "D")) for j in eligible for sd in range(100, 100 + a.val_seeds) for sc in SCENARIOS for q0 in Q0S], a.hm_root, a.model, a.workers)
    d_cells = pool_cells(aggregate(base, product, ("A", "D")), ("D",))
    fill_d = sum(v[0] for v in d_cells["D"].values()) / sum(v[1] for v in d_cells["D"].values())
    table = []
    for th in GRID:
        rows = run_jobs([(j, sd, sc, q0, th, val0, ("F",)) for j in eligible for sd in range(100, 100 + a.val_seeds) for sc in SCENARIOS for q0 in Q0S], a.hm_root, a.model, a.workers)
        c = pool_cells(aggregate(rows, product, ("F",)), ("F",))["F"]
        sv, dm, rv, ls, sd_days = np.sum([v for v in c.values()], axis=0)
        table.append({"threshold": th, "fill": float(sv / dm), "fill_minus_D_pp": float(100 * (sv / dm - fill_d)), "reviews_per_100": float(100 * rv / sd_days)})
    ok = [t for t in table if t["fill_minus_D_pp"] >= -0.5 and t["reviews_per_100"] > 0]
    chosen = min(ok, key=lambda t: (t["reviews_per_100"], -t["fill"], t["threshold"]))["threshold"] if ok else None
    theta = chosen if chosen is not None else 0.0
    # 2) Test, với ngưỡng đã khóa.
    tj = [(j, sd, sc, q0, theta, test0, STRATS) for j in eligible for sd in range(200, 200 + a.test_seeds) for sc in SCENARIOS for q0 in Q0S]
    rows = run_jobs(tj, a.hm_root, a.model, a.workers)
    agg = aggregate(rows, product, STRATS)
    out = {"label": "simulation_hm_demo_not_m5", "threshold_grid": table, "threshold_chosen": chosen, "threshold_used": theta,
           "skus": len(eligible), "test_seeds": a.test_seeds, "val_seeds": a.val_seeds, "scenarios": list(SCENARIOS), "q0": list(Q0S),
           "per_strategy": {}, "comparisons": {}, "by_q0": {}, "by_scenario": {}}
    pooled = pool_cells(agg, STRATS)
    for s in STRATS:
        sv, dm, rv, ls, sdd = np.sum([v for v in pooled[s].values()], axis=0)
        out["per_strategy"][s] = {"fill": float(sv / dm), "reviews_per_100_sku_days": float(100 * rv / sdd), "local_shortage_units": float(ls), "served": float(sv), "demand": float(dm)}
    for a_, b_ in (("D", "F"), ("F", "G"), ("D", "G"), ("A", "D"), ("A", "F"), ("F0", "F"), ("G0", "G")):
        out["comparisons"][f"{a_}->{b_}"] = stat(pooled, a_, b_)
    for q0 in Q0S:
        pc = pool_cells(agg, ("D", "F"), q0s=(q0,))
        out["by_q0"][str(q0)] = stat(pc, "D", "F")
    for sc in SCENARIOS:
        pc = pool_cells(agg, ("D", "F"), scens=(sc,))
        out["by_scenario"][sc] = stat(pc, "D", "F")
    c = out["comparisons"]["D->F"]
    lb_delta, lb_effort = c["delta_fill_pp"]["ci95"][0], c["0.7Ra_minus_Rb"]["ci95"][0]
    out["verdict_F_vs_D"] = ("pass" if lb_delta >= -0.5 and lb_effort >= 0 else
                             "not_pass" if (c["delta_fill_pp"]["ci95"][1] < -0.5 or c["0.7Ra_minus_Rb"]["ci95"][1] < 0) else "insufficient_evidence")
    a.out.mkdir(parents=True, exist_ok=True)
    (a.out / "simulation_hm.json").write_text(json.dumps(out, indent=1, ensure_ascii=False), encoding="utf-8")
    print(json.dumps({k: out[k] for k in ("threshold_grid", "threshold_chosen", "per_strategy", "verdict_F_vs_D")}, indent=1))
    print(json.dumps(out["comparisons"], indent=1))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
