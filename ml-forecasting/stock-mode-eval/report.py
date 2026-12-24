"""Audit clustered ledgers and score fixed actions without replaying the policies."""
import csv
import gzip
import hashlib
import json
import sys
from pathlib import Path

import numpy as np

from freeze import ROOT, OUT, DOC, config, digest, freeze
sys.path.insert(0, str(ROOT/"docs/ai/forecast/hm_full/model22_significance"))
from inference import holm

CFG = config(False)
ARMS = CFG["Arms"]
GRID = CFG["Conditions"]
FIELDS = CFG["fields"]
RUN = OUT / "full"
R = [CFG["primary_r"], *CFG["sensitivity"]]


def write(name, rows):
    with (DOC / name).open("w", newline="", encoding="utf8") as f:
        out = csv.DictWriter(f, fieldnames=rows[0], lineterminator="\n")
        out.writeheader()
        out.writerows(rows)


def read_cluster(path, audit=False):
    shape = (len(GRID), len(ARMS), len(FIELDS))
    with gzip.open(path, "rb") as f:
        rows = np.frombuffer(f.read(8 * int(np.prod(shape))), dtype="<i8").reshape(shape)
        if audit:
            # Independent decode of the variable-length daily counters.
            b = np.frombuffer(f.read(), dtype=np.uint8)
            stop = np.flatnonzero(b < 128)
            widths = np.diff(stop, prepend=-1)
            assert widths.max() <= 9
            values = b[stop].astype(np.int64)
            for i in range(1, widths.max()):
                mask = widths > i
                values[mask] = values[mask]*128 + (b[stop[mask]-i] & 127)
            days = values.reshape(len(GRID), CFG["Days"], *shape[1:])
            assert np.array_equal(days.sum(1), rows)
            assert np.array_equal(days[..., 1:5].sum(-1), days[..., 0])
            stock = days[..., 16] - days[..., 1]
            assert np.array_equal(stock.cumsum(1), days[..., 17])
            assert (days[..., 16] == days[..., :1, 16]).all()
    return rows


def collect():
    freeze("full")
    panel = json.loads((OUT/"panel.json").read_text())
    assert len(panel) == CFG["Groups"] == len(list(RUN.glob("*.gz")))
    ids = [x["Group"] for x in panel]
    assert len(set(ids)) == len(ids)
    totals = np.zeros((len(GRID), len(ARMS), len(FIELDS)), dtype=np.int64)
    by_group = np.zeros((len(panel), len(ARMS), 3), dtype=np.int64)
    sha = hashlib.sha256()
    count = audited = 0
    for i, group in enumerate(panel):
        p = RUN / f"{ids[i]}.gz"
        h = digest(p)
        assert h == Path(str(p)+".sha256").read_text()
        sha.update(f"{ids[i]} {h}\n".encode())
        # Every SKU-day was checked during simulation. Re-read one complete
        # cluster every 100 files in addition to verifying every aggregate.
        sample = i % 100 == 0
        audited += int(sample)
        a = read_cluster(p, sample)
        n = sum(sum(sum(y) for y in x["Y"][-56:]) for x in group["Items"])
        assert (a >= 0).all() and (a[..., 0] == n).all()
        assert (a[..., 1:5].sum(-1) == n).all()
        assert (a[..., 16] == a[:, :1, 16]).all()
        assert (a[:, [1, 2], 2] == 0).all()
        for j in (6, 8):
            idx = [c["Delay"] == 300 for c in GRID]
            assert np.array_equal(a[idx, j], a[idx, j+1])
        totals += a
        by_group[i] = a[..., :3].sum(0)
        count += len(group["Items"])
    assert (totals[..., 0] == 831737).all() and count == 8505
    np.savez_compressed(RUN/"paired_input.npz", groups=ids, counts=by_group)
    checks = dict(clusters=len(ids), skus=count, sample_redecoded=audited, conditions=len(GRID),
                  requests_per_cell=int(totals[0, 0, 0]), sku_days_per_arm=count*56*len(GRID),
                  ledger_sha256=sha.hexdigest(), total_rows=len(ids)*len(GRID)*56*len(ARMS),
                  controls_300_sku_days=count*56*sum(c["Delay"] == 300 for c in GRID),
                  paired_missing=0, inventory_errors=0, control_errors=0, request_errors=0,
                  python_reference_forecasts=2048, ai02_event_cases=1200, pilot_clusters=128)
    return totals, by_group, checks


def describe(totals):
    rows, strata = [], []
    for i, c in enumerate(GRID):
        for j, name in enumerate(ARMS):
            row = dict(seed=c["Seed"], level=["low", "medium", "high"][c["Level"]],
                       orders="burst" if c["Burst"] else "uniform",
                       delay="30+outage" if c["Outage"] else str(c["Delay"]), arm=name)
            row.update(zip(FIELDS, totals[i, j]))
            row["score_r3"] = round(1000*(3*row["over"]+totals[i, 0, 1]-row["delivered"])/row["request"], 8)
            rows.append(row)
    write("summary.csv", rows)
    for delay in ["all", "30", "300", "3600", "30+outage"]:
        ix = [i for i in range(len(GRID)) if delay == "all" or rows[i*len(ARMS)]["delay"] == delay]
        total = totals[ix].sum(0)
        for j, name in enumerate(ARMS):
            a = dict(zip(FIELDS, total[j]))
            row = dict(delay=delay, arm=name, cells=len(ix), **a)
            for r in R:
                row[f"score_r{r}"] = round(1000*(r*a["over"]+total[0, 1]-a["delivered"])/a["request"], 8)
            row.update(writes_per_request=round(a["writes"]/a["request"], 7),
                       split_rate=round(a["split_days"]/(8505*56*len(ix)), 7),
                       zero_hold_rate=round(a["zero_reserve"]/a["stocked"], 7) if name.startswith("R") else "",
                       wait_seconds=round(a["wait_ms"]/1000/a["moves"], 4) if a["moves"] else "")
            strata.append(row)
    write("strata.csv", strata)


def inference(a, checks, *, verify_only=False):
    boot = CFG["bootstrap"]
    rng = np.random.default_rng(boot["seed"])
    n, b = len(a), boot["draws"]
    # All cells have exactly the same requests in each cluster. Summing
    # within cluster before sampling gives the equal-cell mean of ratios.
    base = a.sum(0)
    raw = np.empty((b, len(ARMS), 3), dtype=float)
    for i in range(0, b, 64):
        draw = rng.integers(0, n, size=(min(64, b-i), n))
        w = np.stack([np.bincount(z, minlength=n) for z in draw])
        raw[i:i+len(draw)] = (w.astype(float) @ a.reshape(n, -1).astype(float)).reshape(-1, len(ARMS), 3)
    valid = raw[:, 0, 0] > 0
    raw = raw[valid]
    checks.update(bootstrap_draws=b, empty_draws=int((~valid).sum()))
    results = []
    for r in R:
        for family in ("primary", "transfer", "descriptive"):
            block = []
            for name in CFG[family]:
                def contrast(x):
                    loss = (r*x[..., 2] + x[..., :1, 1] - x[..., 1])*1000 / x[..., 0]
                    def diff(s):
                        u, v = s.split("-")
                        return loss[..., ARMS.index(u)] - loss[..., ARMS.index(v)]
                    return diff("G1-G0")-diff("M1-M0") if name == "interaction" else diff(name)
                obs, samples = contrast(base), contrast(raw)
                lo, hi = np.quantile(samples, [.025, .975])
                p = (1 + np.count_nonzero(np.abs(samples-obs) >= abs(obs))) / (len(samples)+1)
                row = dict(r=r, k=5, family=family, comparison=name, clusters=n, delta=round(obs, 8),
                           lower=round(lo, 8), upper=round(hi, 8), p=p, p_holm="")
                block.append(row)
            if family != "descriptive" and r == 3:
                for row, adj in zip(block, holm([z["p"] for z in block])):
                    row["p_holm"] = round(float(adj), 8)
            results.extend(block)
    if verify_only:
        with (DOC/"paired.csv").open(encoding="utf8") as f:
            existing = list(csv.DictReader(f))
        assert len(existing) == len(results)
        for row, computed in zip(existing, results):
            for k, v in computed.items():
                if isinstance(v, str):
                    assert row[k] == v
                else:
                    assert abs(float(row[k])-v) < 1e-8
        return
    write("paired.csv", results)


if __name__ == "__main__":
    if sys.argv[1:] == ["--paired-only"]:
        with gzip.open(DOC/"paired_counts.csv.gz", "rt") as f:
            header = next(f).strip().split(",")
            assert header == ["requests"] + [f"{name}_{k}" for name in ARMS for k in ("delivered", "over")]
            stored = np.loadtxt(f, delimiter=",", dtype=np.int64)
        assert stored.shape == (CFG["Groups"], 1+2*len(ARMS))
        a = np.zeros((len(stored), len(ARMS), 3), np.int64)
        a[..., 0] = stored[:, :1]
        a[..., 1:] = stored[:, 1:].reshape(len(stored), len(ARMS), 2)
        assert a[:, 0, 0].sum() == 831737*len(GRID)
        inference(a, {}, verify_only=True)
        print("Reproduced paired.csv without H&M, Go or LightGBM.")
        sys.exit()
    totals, groups, checks = collect()
    # Anonymous cluster counts suffice for the pooled inference. Keep all
    # daily logs and group IDs out of the repository.
    header = ["requests"] + [f"{name}_{k}" for name in ARMS for k in ("delivered", "over")]
    rows = np.column_stack([groups[:, 0, 0], groups[..., 1:].reshape(len(groups), -1)])
    with gzip.GzipFile(DOC/"paired_counts.csv.gz", "wb", mtime=0) as out:
        np.savetxt(out, rows, delimiter=",", fmt="%d", header=",".join(header), comments="")
    checks["paired_counts_sha256"] = digest(DOC/"paired_counts.csv.gz")
    describe(totals)
    inference(groups, checks)
    print(checks)
    (DOC/"checks.json").write_text(json.dumps(checks, indent=2)+"\n", encoding="utf8")
