"""Matched daily block bootstrap, simultaneous over r >= 0 and two selection rules."""
import csv
import hashlib
import json
from datetime import date, timedelta
from fractions import Fraction as F
from itertools import product
from pathlib import Path
import numpy as np

HERE = Path(__file__).resolve().parent
DATA = HERE.parent / "model22_k_search"
KS = (1, 2, 3, 5, 10, 15, 20, 30, 50)
GRID = tuple(map(F, (0, .25, .5, .75, 1, 1.5, 2, 2.5, 3, 4, 5, 6, 10, 15, 20, 30, 50, 100)))
B = 49999


def inputs():
    checks = json.loads((DATA / "checks.json").read_text())["sha256"]

    def read(name):
        path = DATA / name
        assert hashlib.sha256(path.read_bytes()).hexdigest() == checks[name]
        return path.read_text(encoding="utf-8-sig")

    cfg = json.loads(read("locked.json"))
    assert cfg["individual"]["mean7"] == 30 and cfg["individual"]["lgb22"] == 5
    start = date(2018, 9, 20)
    cold = list(csv.DictReader(read("daily_cold.csv").splitlines()))
    assert len(cold) == 734 and all(
        r["date"] == str(start + timedelta(days=t)) and int(r["gap_to_shared"]) == 0
        for t, r in enumerate(cold))
    x = {(m, k): np.zeros((734, 4), np.int64)
         for m in ("mean7", "lgb22") for k in KS}
    fields = ("oversold", "gap_to_shared", "requested", "fulfilled")
    for row in csv.DictReader(read("daily_eligible.csv").splitlines()):
        m = row["method"]
        if m not in ("lgb22", "mean7"):
            continue
        t = (date.fromisoformat(row["date"]) - start).days
        a = x[m, int(row["k"])]
        assert 62 <= t < 734 and a[t, 2] == 0
        a[t] = [int(row[c]) for c in fields]
    for a in x.values():
        assert np.array_equal(a[:, 2], x["mean7", 1][:, 2])
        assert np.array_equal(a[:, 1] + a[:, 3], x["mean7", 1][:, 1] + x["mean7", 1][:, 3])
        assert (a[62:, 2] > 0).all()
        assert a[62:510, 2].sum() == 18802846 and a[510:, 2].sum() == 8976149
        assert a[:, 2].sum() + sum(int(r["requested"]) for r in cold) == 31788324
    # The same daily cold-start contributions cancel from all paired differences.
    return {key: a[:, :2] for key, a in x.items()}


def partition(x):
    values = {key: tuple(map(int, a[62:510].sum(axis=0))) for key, a in x.items()}

    def choice(m, r):
        def key(k):
            a, b = values[m, k]
            return (a*r + b, k != 3, k)
        return min(KS, key=key)

    def pick(r):
        return (choice("mean7", r), choice("lgb22", r))

    assert pick(F(3)) == (30, 5)
    regions = [("A", 30, 5, F(0), None, True, False)]
    for left, right in product(KS, KS):
        # Intersect the half-lines where each chosen k attains the minimum.
        lower, upper = F(0), None
        valid = True
        for m, k in (("mean7", left), ("lgb22", right)):
            a, b = values[m, k]
            for alt in KS:
                c, d = values[m, alt]
                if a > c:
                    q = F(d-b, a-c)
                    upper = q if upper is None else min(q, upper)
                elif a < c:
                    lower = max(lower, F(d-b, a-c))
                elif b > d:
                    valid = False
        if not valid or (upper is not None and lower > upper):
            continue
        pair = (left, right)
        mid = (lower+upper)/2 if upper is not None else lower+1
        if pick(mid) != pair:
            continue
        regions.append(("B", left, right, lower, upper, pick(lower) == pair,
                        upper is not None and pick(upper) == pair))
    regions[1:] = sorted(regions[1:], key=lambda v: v[3])
    assert regions[1][3] == 0 and regions[1][5] and regions[-1][4] is None
    for prev, nxt in zip(regions[1:], regions[2:]):
        assert prev[4] == nxt[3] and (prev[6] != nxt[5])
    return regions


def bootstrap(day, L):
    n, q = day.shape
    whole, tail = divmod(n, L)
    rng = np.random.default_rng([19830921, n, L])
    starts = rng.integers(n, size=(B, whole + int(tail > 0)))
    sums = np.zeros((B, q), np.int64)
    cov = np.zeros((q, q))
    for size, idx in ((L, starts[:, :whole]), (tail, starts[:, whole:])):
        if size == 0:
            continue
        blocks = sum(np.roll(day, -i, axis=0) for i in range(size))
        cov += idx.shape[1] * np.cov(blocks, rowvar=False, ddof=0)
        for j in range(0, B, 1024):
            sums[j:j+1024] += blocks[idx[j:j+1024]].sum(axis=1)
    for j in (0, 1234, B-1):
        ii = ((starts[j, :, None] + np.arange(L)) % n).ravel()[:n]
        np.testing.assert_array_equal(sums[j], day[ii].sum(0))
    return sums - day.sum(0), cov


def peak(errors, abc, lower, upper):
    # |x*r+y| / sqrt(a*r^2+2*b*r+c) over an interval and its limit points.
    a, b, c = abc
    assert a > 0 and a*c > b*b
    x, y = errors.T.astype(float)
    def z(r):
        if r is None:
            return abs(x)/np.sqrt(a)
        r = np.asarray(r, dtype=float)
        return abs(x*r+y)/np.sqrt(a*r*r+2*b*r+c)
    best = np.maximum(z(lower), z(upper))
    den = a*y-b*x
    root = np.divide(c*x-b*y, den, out=np.full_like(den, -1.), where=den != 0)
    valid = (root > float(lower))
    if upper is not None:
        valid &= root < float(upper)
    best = np.maximum(best, np.where(valid, z(root), 0))
    for v in np.linspace(0, 1, 17):
        r = float(lower) + v*((float(upper) if upper is not None else 1000) - float(lower))
        assert np.all(z(r) <= best+1e-9)
    return best


def boundaries(obs, abc, cutoff, lower, upper):
    a, b, c = abc
    x, y = obs
    roots = np.roots([x*x - cutoff**2*a, 2*(x*y - cutoff**2*b), y*y - cutoff**2*c])
    return sorted(float(v.real) for v in roots if np.isreal(v) and
                  v.real > float(lower) and (upper is None or v.real < float(upper)))


def scan(window, L, regions, day, pieces, grid):
    err, cov = bootstrap(day, L)
    obs = day.sum(axis=0)
    curves = []
    maxima = np.zeros(B)
    for j, (rule, km, kl, lo, hi, incl_lo, incl_hi) in enumerate(regions):
        pos = 2*j
        a, b = cov[pos, pos:pos+2]
        c = cov[pos+1, pos+1]
        abc = (a, b, c)
        e = err[:, pos:pos+2]
        maxima = np.maximum(maxima, peak(e, abc, lo, hi))
        curves.append((obs[pos:pos+2], abc, e))
    cutoff = float(np.quantile(maxima, .95))
    prev = len(grid)
    for region, ((x, y), abc, e) in zip(regions, curves):
        rule, km, kl, lo, hi, incl_lo, incl_hi = region
        a, b, c = abc
        roots = boundaries((x, y), abc, cutoff, lo, hi)
        bounds = [float(lo)] + roots + [None if hi is None else float(hi)]
        wins = []
        for l, h in zip(bounds, bounds[1:]):
            r = l+1 if h is None else (l+h)/2
            z = (x*r+y)/np.sqrt(a*r*r+2*b*r+c)
            wins.append("LGB" if z < -cutoff else "Mean7" if z > cutoff else "-")
        pieces.append(dict(window=window, block=L, rule=rule, k_mean7=km, k_lgb=kl,
                           lower=str(lo), lower_closed=incl_lo, upper=str(hi or "inf") if hi != 0 else "0",
                           upper_closed=incl_hi, slope=x, intercept=y, var_over=a, cov=b, var_gap=c,
                           critical=cutoff, roots="|".join(map(str, roots)), stronger="|".join(wins)))
        if set(wins) != {"-"}:
            print(window,L,rule,km,kl,lo,hi,'roots',roots,wins)
        for r in GRID:
            if r < lo or (r == lo and not incl_lo) or (hi is not None and (r > hi or (r==hi and not incl_hi))):
                continue
            f = float(r)
            delta = x*f+y
            sd = np.sqrt(a*f*f+2*b*f+c)
            errors = e[:,0]*f + e[:,1]
            p = (1 + (np.abs(errors)>=abs(delta)).sum())/(B+1)
            grid.append(dict(window=window,block=L,rule=rule,r=f,k_mean7=km,k_lgb=kl,delta=delta,
                             p_raw=p,low_band=delta-cutoff*sd,high_band=delta+cutoff*sd))
    rows = grid[prev:]
    assert len(rows)==2*len(GRID)
    for item in rows:
        item["p_holm"] = min(1.,max((len(rows)-i)*p for i,p in enumerate(
            sorted(t["p_raw"] for t in rows)) if p <= item["p_raw"]))
    print(window,L,'Holm for LGB',[(r['rule'],r['r']) for r in rows if r['delta']<0 and r['p_holm']<=.05])


def run():
    data = inputs()
    regions = partition(data)
    daily = np.column_stack([data["lgb22", kl]-data["mean7", km] for _,km,kl,*_ in regions])
    pieces, grid = [], []
    for label, day in (("last224", daily[510:]), ("all", daily)):
        for L in (14, 7, 28):
            scan(label, L, regions, day, pieces, grid)
    for name, rows in (("bands.csv",pieces),("grid_check.csv",grid)):
        with (HERE / name).open("w", newline="", encoding="utf-8-sig") as f:
            writer = csv.DictWriter(f,fieldnames=list(rows[0]))
            writer.writeheader()
            writer.writerows(rows)


if __name__ == "__main__":
    run()
