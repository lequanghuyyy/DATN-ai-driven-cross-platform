"""EX03: mô phỏng Dynamic Safety Buffer chống bán quá tồn trong độ trễ đồng bộ. Xem PROTOCOL_buffer.md (đây là MÔ PHỎNG, kể cả SỬA ĐỔI 1).

  python -m buffer.sim select --regime base --out ../../docs/ai/buffer/buffer_select_base.json                                   # seed 1-20, chọn tham số
  python -m buffer.sim test --regime base --lock ../../docs/ai/buffer/buffer_select_base.json --out ../../docs/ai/buffer/buffer_test_base.json  # seed 101-200, mở một lần
"""
from __future__ import annotations

import argparse
import bisect
import json
import math
import pathlib
from concurrent.futures import ProcessPoolExecutor

import numpy as np
from scipy.stats import nbinom

N_SKU, DAYS, MIN_DAY = 466, 14, 1440
T_END = DAYS * MIN_DAY
WEIGHTS = (3, 2)                            # hạn ngạch kênh A:B (QuotaPolicy, largest remainder)
POS = 2
DELTAS = (1, 5, 15, 60)
K_HAT, QTY2 = 4.0, 0.1                     # độ phân tán shop giả định, tỉ lệ đơn 2 sản phẩm
UNIT_PER_ORDER = 1 + QTY2
REGIMES = {"base": dict(pos=0.30, cover=(3, 21), p_out=0.03), "stress": dict(pos=0.50, cover=(1, 7), p_out=0.10)}
GEN_SELECT = dict(k=4.0, m_lo=8.0, m_hi=30.0, vol=1.0)
GEN_TEST = dict(k=2.0, m_lo=8.0, m_hi=60.0, vol=1.0)
_hour = np.array([0.25, 0.2, 0.15, 0.15, 0.2, 0.3, 0.5, 0.8, 1.0, 1.1, 1.1, 1.2, 1.3, 1.1, 1.0, 1.1, 1.2, 1.4, 1.7, 2.0, 2.2, 2.0, 1.4, 0.7])
DIURNAL = _hour / _hour.mean()


class World:
    def __init__(self, seed, gen):
        r = np.random.default_rng(seed)
        self.gen = gen
        rg = REGIMES[gen["regime"]]
        online = 1 - rg["pos"]
        self.shares = (0.6 * online, 0.4 * online, rg["pos"])             # kênh A, kênh B, POS
        self.pi_hat = rg["pos"]                                            # tỉ lệ POS shop biết (ước từ lịch sử đơn)
        self.mu = gen["vol"] * 0.3 * np.exp(1.3 * r.standard_normal(N_SKU))
        hist = r.poisson(self.mu[None, :] * r.gamma(gen["k"], 1 / gen["k"], (120, N_SKU)))
        lvl = hist[0].astype(float)
        for d in range(1, 120):
            lvl = 0.1 * hist[d] + 0.9 * lvl
        self.lam_hat = lvl                                              # SES của 120 ngày (đơn vị/ngày), như serve_shop.py dự phòng
        self.G = r.gamma(gen["k"], 1 / gen["k"], (DAYS, N_SKU))
        self.promos = []
        for _ in range(2):
            start = int(r.integers(2 * MIN_DAY, 12 * MIN_DAY))
            mask = r.random(N_SKU) < 0.2
            self.promos.append((start, start + 120, mask, r.uniform(gen["m_lo"], gen["m_hi"], N_SKU)))
        self.stock0 = np.maximum(2, np.round(r.uniform(*rg["cover"], N_SKU) * self.mu)).astype(int)
        self.outages = []
        for c in range(2):
            o = []
            for d in range(DAYS):
                if r.random() < rg["p_out"]:
                    s = d * MIN_DAY + int(r.integers(0, MIN_DAY))
                    o.append((s, s + int(r.integers(120, 481))))
            self.outages.append(o)
        t_l, i_l, c_l = [], [], []
        mins = np.arange(MIN_DAY)
        for day in range(DAYS):
            base = self.mu[None, :] * self.G[day][None, :] * DIURNAL[(mins // 60)][:, None] / MIN_DAY / UNIT_PER_ORDER     # đơn/phút
            promo = np.ones_like(base)
            for start, end, mask, M in self.promos:
                lo, hi = max(start - day * MIN_DAY, 0), min(end - day * MIN_DAY, MIN_DAY)
                if lo < hi:
                    promo[lo:hi, mask] *= M[mask]
            for c, sh in enumerate(self.shares):
                cnt = r.poisson(sh * base * (promo if c < POS else 1.0))
                tt, ii = np.nonzero(cnt)
                rep = cnt[tt, ii]
                t_l.append(np.repeat(tt + day * MIN_DAY, rep)); i_l.append(np.repeat(ii, rep)); c_l.append(np.full(rep.sum(), c))
        t, i, c = np.concatenate(t_l), np.concatenate(i_l), np.concatenate(c_l)
        q = 1 + (r.random(len(t)) < QTY2).astype(int)
        order = np.lexsort((r.random(len(t)), t))
        self.t, self.i, self.c, self.q = t[order], i[order], c[order], q[order]
        self.phase = {d: r.uniform(0, d, 2) for d in DELTAS}

    def pos_units_per_min(self, i, tp):
        day = min(tp // MIN_DAY, DAYS - 1)
        return self.shares[POS] * self.mu[i] * self.G[day, i] * DIURNAL[(tp % MIN_DAY) // 60] / MIN_DAY


def nb_q(p, mean_orders, k):
    if mean_orders <= 1e-12:
        return 0
    return int(nbinom.ppf(p, k, k / (k + mean_orders)))


def make_buffer(world, policy):
    kind, par, w, s = policy["kind"], policy.get("par"), policy.get("w", 1), policy.get("scale", 1.0)
    cache = {}

    def buf(i, tp, delta, oh):
        if kind == "P0" or oh <= 0:
            return 0
        if kind == "PF":
            b = int(par)
        elif kind == "PP":
            b = math.ceil(par * oh)
        else:
            win = max(w * delta, 1)
            hour = (tp % MIN_DAY) // 60
            key = (i, hour, delta) if kind != "PDO" else (i, tp)
            b = cache.get(key)
            if b is None:
                if kind == "PDO":
                    mean_units, kk = world.pos_units_per_min(i, tp) * win, world.gen["k"]
                else:
                    share = world.pi_hat if kind == "PD" else 1.0
                    mean_units, kk = world.lam_hat[i] * s * share * win / MIN_DAY * DIURNAL[hour], K_HAT
                b = cache[key] = math.ceil(nb_q(par, mean_units / UNIT_PER_ORDER, kk) * UNIT_PER_ORDER)
        return min(b, oh)
    return buf


def quota(ats, c):
    base = [ats * WEIGHTS[0] // 5, ats * WEIGHTS[1] // 5]
    left = ats - base[0] - base[1]
    if left > 0:
        rem = [ats * WEIGHTS[0] % 5, ats * WEIGHTS[1] % 5]
        base[0 if rem[0] >= rem[1] else 1] += left
    return base[c]


def run(world, delta, policy):
    buffer = make_buffer(world, policy)
    ph = world.phase[delta]
    out_starts = [[s for s, _ in o] for o in world.outages]
    onhand = world.stock0.copy()
    log_t = [[-1] for _ in range(N_SKU)]
    log_o = [[int(x)] for x in world.stock0]
    stored = np.full((2, N_SKU), -10 ** 9, dtype=np.int64)
    pub = np.zeros((2, N_SKU), dtype=np.int64)
    acc = np.zeros((2, N_SKU), dtype=np.int64)
    orders = over_o = lost_o = pos_lost = 0
    for t, i, c, q in zip(world.t.tolist(), world.i.tolist(), world.c.tolist(), world.q.tolist()):
        if c == POS:
            if onhand[i] >= q:
                onhand[i] -= q
                log_t[i].append(t); log_o[i].append(int(onhand[i]))
            else:
                pos_lost += 1
            continue
        orders += 1
        tp = int(ph[c] + math.floor((t - ph[c]) / delta) * delta)
        k = bisect.bisect_right(out_starts[c], tp) - 1
        if k >= 0 and tp < world.outages[c][k][1]:                                   # đồng bộ đang gián đoạn: giữ lần đồng bộ cuối trước gián đoạn
            tp = int(ph[c] + math.floor((world.outages[c][k][0] - 1 - ph[c]) / delta) * delta)
        tp = max(tp, 0)
        if stored[c, i] != tp:
            oh = log_o[i][bisect.bisect_right(log_t[i], tp) - 1]
            pub[c, i] = quota(max(0, oh - buffer(i, tp, delta, oh)), c)
            acc[c, i] = 0
            stored[c, i] = tp
        if q <= pub[c, i] - acc[c, i]:
            acc[c, i] += q
            if onhand[i] >= q:
                onhand[i] -= q
                log_t[i].append(t); log_o[i].append(int(onhand[i]))
            else:
                over_o += 1
        elif onhand[i] >= q:
            lost_o += 1
    return dict(orders=orders, over_orders=over_o, lost_orders=lost_o, pos_lost=pos_lost)


def grid():
    ps = {"P0": dict(kind="P0")}
    for b in (1, 2, 3, 5):
        ps[f"PF{b}"] = dict(kind="PF", par=b)
    for r in (0.05, 0.10, 0.20):
        ps[f"PP{r:.2f}"] = dict(kind="PP", par=r)
    for kind in ("PD", "PDT", "PDO"):
        for p in (0.90, 0.95, 0.99):
            for w in (1, 2, 4):
                ps[f"{kind}{p:.2f}w{w}"] = dict(kind=kind, par=p, w=w)
    return ps


def family(name):
    return "P0" if name == "P0" else "".join(ch for ch in name.split("w")[0] if ch.isalpha())


def cost(r, ratio=3.0):
    return 1000 * (ratio * r["over_orders"] + r["lost_orders"]) / max(r["orders"], 1)


def lock_from_selection(path):
    d = json.load(open(path, encoding="utf-8"))["results"]
    seeds = list(d)
    lock = {}
    for delta in map(str, DELTAS):
        best = {}
        for name in d[seeds[0]][delta]:
            m = float(np.mean([cost(d[s][delta][name]) for s in seeds]))
            f = family(name)
            if f not in best or m < best[f][1]:
                best[f] = (name, m)
        lock[delta] = {f: v[0] for f, v in best.items()}
    return lock


def one_seed(args):
    seed, gen, names, extra = args
    w = World(seed, gen)
    G = grid()
    res = {}
    for d in DELTAS:
        pol = {n: G[n] for n in names[str(d)]}
        for n, base in extra.get(str(d), {}).items():
            pol[n] = base
        res[str(d)] = {n: run(w, d, p) for n, p in pol.items()}
    return seed, res


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("mode", choices=["select", "test"])
    ap.add_argument("--out", required=True)
    ap.add_argument("--lock")
    ap.add_argument("--seeds", type=int, nargs=2)
    ap.add_argument("--workers", type=int, default=3)
    ap.add_argument("--vol", type=float, default=1.0)
    ap.add_argument("--regime", default="base", choices=list(REGIMES))
    a = ap.parse_args()
    G = grid()
    if a.mode == "select":
        seeds, gen, lock = range(1, 21), dict(GEN_SELECT), None
        names = {str(d): list(G) for d in DELTAS}
        extra = {}
    else:
        seeds, gen = range(101, 201), dict(GEN_TEST)
        lock = lock_from_selection(a.lock)
        names, extra = {}, {}
        for d, fam in lock.items():
            names[d] = sorted({"P0", *fam.values()})
            pd = G[fam["PD"]]
            extra[d] = {f"{fam['PD']}_s0.7": dict(pd, scale=0.7), f"{fam['PD']}_s1.3": dict(pd, scale=1.3)}
        print("tham số đã khoá:", json.dumps(lock))
    if a.seeds:
        seeds = range(a.seeds[0], a.seeds[1] + 1)
    gen["vol"], gen["regime"] = a.vol, a.regime
    res = {}
    with ProcessPoolExecutor(a.workers) as ex:
        for seed, r in ex.map(one_seed, [(s, gen, names, extra) for s in seeds]):
            res[seed] = r
            print("seed", seed, "ok", flush=True)
    pathlib.Path(a.out).write_text(json.dumps({"mode": a.mode, "gen": gen, "simulated": True, "lock": lock, "results": res}), encoding="utf-8")


if __name__ == "__main__":
    main()
