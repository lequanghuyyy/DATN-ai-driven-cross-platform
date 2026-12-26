"""Results of the replay with the shop counter (docs/ai/stock-mode/counter/PROTOCOL.md).

    python counter_report.py <directory written by stockeval -counter>   # writes the tables and the figure
    python counter_report.py --verify                                    # recomputes them from the committed counts
"""
from hashlib import sha256
from pathlib import Path
import csv
import gzip
import json
import sys

import numpy as np

ROOT = Path(__file__).resolve().parents[2]
DOC = ROOT / "docs/ai/stock-mode/counter"
ARMS = ["S0", "OLD", "FIX", "NEW", "S1"]
SETUPS = ["two_60_40", "one_listing", "two_50_50", "two_80_20"]
FIELDS = ["request", "delivered", "over", "counter_request", "counter_delivered", "split_days"]
KEPT = [0, 1, 2, 3, 4]  # split_days is not needed for any inference
R = [1, 3, 10, 30]
SEED, DRAWS = 20261224, 9999
DELAYS = ["30", "300", "3600", "30+outage"]
PRIMARY = ["NEW-OLD", "NEW-FIX", "NEW-S0", "NEW-S1"]
SKUS, DAYS, GROUPS, REQUESTS = 8505, 56, 4637, 320214 + 511523


def holm(p):
    order = np.argsort(p)
    out, worst = np.empty(len(p)), 0.
    for rank, i in enumerate(order):
        worst = max(worst, min(1., p[i] * (len(p) - rank)))
        out[i] = worst
    return out


def score(x, r):
    """x[..., arm, field] -> damage per 1,000 requests against always sharing."""
    return 1000 * (r * x[..., 2] + x[..., :1, 1] - x[..., 1]) / x[..., 0]


def write(name, rows):
    with (DOC / name).open("w", encoding="utf8", newline="") as f:
        w = csv.DictWriter(f, rows[0], lineterminator="\n")
        w.writeheader()
        w.writerows(rows)


def check(x):
    """Facts every replay must satisfy, whatever its result."""
    req, sent, over, creq, csent = (x[..., i] for i in range(5))
    assert (req == req[..., :1]).all() and (creq == creq[..., :1]).all(), "every arm faces the same requests"
    assert (sent + over <= req).all() and (csent <= creq).all() and (x >= 0).all()
    assert (over[..., ARMS.index("S1")] == 0).all(), "separate parts can never be sold twice"


def inference(cells):
    """cells[setup]: cluster x delay x arm x field. One draw of clusters serves every contrast. The rows of one delay
    were added after the pooled result was known (see the protocol) and describe where the difference comes from."""
    groups = {(s, "all"): cells[s].sum(1) for s in SETUPS}
    groups |= {(s, d): cells[s][:, i] for s in SETUPS[:2] for i, d in enumerate(DELAYS)}
    rng = np.random.default_rng(SEED)
    n = GROUPS
    boot = {s: np.empty((DRAWS, len(ARMS), len(KEPT))) for s in groups}
    for i in range(0, DRAWS, 64):
        draw = rng.integers(0, n, size=(min(64, DRAWS - i), n))
        w = np.stack([np.bincount(z, minlength=n) for z in draw]).astype(float)
        for s in groups:
            boot[s][i:i + len(draw)] = (w @ groups[s].reshape(n, -1).astype(float)).reshape(-1, len(ARMS), len(KEPT))
    rows = []
    for s in groups:
        for r in R if s[1] == "all" else [3]:
            block = []
            obs, samples = score(groups[s].sum(0), r), score(boot[s], r)
            for name in PRIMARY:
                u, v = (ARMS.index(a) for a in name.split("-"))
                d, b = obs[u] - obs[v], samples[:, u] - samples[:, v]
                lo, hi = np.quantile(b, [.025, .975])
                rel = 100 * (samples[:, u] / samples[:, v] - 1)
                p = (1 + np.count_nonzero(np.abs(b - d) >= abs(d))) / (DRAWS + 1)
                block.append(dict(setup=s[0], delay=s[1], r=r, comparison=name, clusters=n, delta=round(d, 6), lower=round(lo, 6), upper=round(hi, 6),
                                  change_pct=round(100 * (obs[u] / obs[v] - 1), 4),
                                  change_lower=round(np.quantile(rel, .025), 4), change_upper=round(np.quantile(rel, .975), 4),
                                  p=p, p_holm=""))
            if s == ("two_60_40", "all") and r == 3:
                for row, adj in zip(block, holm([z["p"] for z in block])):
                    row["p_holm"] = round(float(adj), 6)
            rows += block
    return rows


def main(source):
    meta = json.loads((source / "counter.json").read_text(encoding="utf8"))
    assert meta["Arms"] == ARMS and meta["Fields"] == FIELDS and meta["Groups"] == GROUPS
    cond = meta["Conditions"]
    groups, summary, strata = {}, [], []
    for s in SETUPS:
        a = np.fromfile(source / f"{s}.bin", "<i8").reshape(GROUPS, len(cond), len(ARMS), len(FIELDS))
        check(a)
        assert (a[:, :, 0, 0].sum(0) == REQUESTS).all() and (a[:, :, 0, 3].sum(0) == 320214).all()
        delays = ["30+outage" if c["Outage"] else str(c["Delay"]) for c in cond]
        groups[s] = np.stack([a[:, [i for i, x in enumerate(delays) if x == d]].sum(1) for d in DELAYS], 1)[..., KEPT]
        cells = a.sum(0)
        for by, key in [("all", lambda i: "all"), ("delay", lambda i: delays[i]),
                        ("stock", lambda i: ["low", "medium", "high"][cond[i]["Level"]]),
                        ("orders", lambda i: "burst" if cond[i]["Burst"] else "uniform")]:
            for value in dict.fromkeys(map(key, range(len(cond)))):
                ix = [i for i in range(len(cond)) if key(i) == value]
                t = cells[ix].sum(0)
                for j, arm in enumerate(ARMS):
                    x = dict(zip(FIELDS, t[j].tolist()))
                    online, online_sent = x["request"] - x["counter_request"], x["delivered"] - x["counter_delivered"]
                    row = dict(setup=s, by=by, value=value, arm=arm, cells=len(ix), **x,
                               over_per_1000=round(1000 * x["over"] / x["request"], 6),
                               lost_vs_shared_per_1000=round(1000 * (int(t[0, 1]) - x["delivered"]) / x["request"], 6),
                               counter_fill_pct=round(100 * x["counter_delivered"] / x["counter_request"], 4),
                               online_fill_pct=round(100 * online_sent / online, 4),
                               split_rate_pct=round(100 * x["split_days"] / (SKUS * DAYS * len(ix)), 4))
                    row.update({f"score_r{r}": round(float(score(t, r)[j]), 6) for r in R})
                    (summary if by == "all" else strata).append(row)
    write("summary.csv", summary)
    write("strata.csv", strata)
    # Anonymous counts per product group are enough to repeat the inference; H&M's data stay out of the repository.
    header = [f"{s}_{d}_{a}_{FIELDS[k]}" for s in SETUPS for d in DELAYS for a in ARMS for k in KEPT]
    with gzip.GzipFile(DOC / "paired_counts.csv.gz", "wb", mtime=0) as f:
        np.savetxt(f, np.hstack([groups[s].reshape(GROUPS, -1) for s in SETUPS]), delimiter=",", fmt="%d", header=",".join(header), comments="")
    write("paired.csv", inference(groups))
    checks = dict(skus=SKUS, groups=GROUPS, requests_per_cell=REQUESTS, cells=len(cond), bootstrap_draws=DRAWS, bootstrap_seed=SEED,
                  model_sha256=sha256((ROOT / "apps/ai/models/sku24h_lgbm_hm.txt").read_bytes()).hexdigest(),
                  paired_counts_sha256=sha256((DOC / "paired_counts.csv.gz").read_bytes()).hexdigest())
    (DOC / "checks.json").write_text(json.dumps(checks, indent=2) + "\n", encoding="utf8", newline="\n")
    show()


def show():
    for name in ("summary.csv", "paired.csv"):
        with (DOC / name).open(encoding="utf8") as f:
            for row in csv.DictReader(f):
                keep = {k: v for k, v in row.items() if k not in ("cells", "by", "value", "clusters", "request", "counter_request")}
                print(*keep.values(), sep="\t")


def verify():
    with gzip.open(DOC / "paired_counts.csv.gz", "rt") as f:
        next(f)
        x = np.loadtxt(f, delimiter=",", dtype=np.int64).reshape(GROUPS, len(SETUPS), len(DELAYS), len(ARMS), len(KEPT))
    groups = {s: x[:, i] for i, s in enumerate(SETUPS)}
    for g in groups.values():
        check(g)
    with (DOC / "paired.csv").open(encoding="utf8") as f:
        stored = list(csv.DictReader(f))
    for row, again in zip(stored, inference(groups), strict=True):
        assert all(row[k] == str(v) for k, v in again.items()), (row, again)
    print(f"paired.csv reproduced: {len(stored)} comparisons")


if __name__ == "__main__":
    verify() if sys.argv[1:] == ["--verify"] else main(Path(sys.argv[1]))
