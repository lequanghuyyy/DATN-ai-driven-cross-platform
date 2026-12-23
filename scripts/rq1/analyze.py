"""Recompute counts from per-episode evidence, then bootstrap paired cluster totals."""

import csv
import hashlib
import json
import sys
from pathlib import Path

import numpy as np

P = ["fixed", "round", "mixed"]


def interval(d, n):
    rng = np.random.default_rng(7419)
    keep = n > 0
    d, n = d[keep], n[keep]
    sims = []
    for _ in range(80):
        i = rng.integers(0, len(n), size=(50, len(n)))
        sims.extend(100 * d[i].sum(1) / n[i].sum(1))
    return np.quantile(sims, [0.025, 0.975]).round(3).tolist()


def analyze(folder, cohort):
    read = lambda name: csv.DictReader((folder / name).open(encoding="ascii"))
    meta = json.loads((folder / "run.json").read_text())
    assert hashlib.sha256(cohort.read_bytes()).hexdigest() == meta["input_sha256"]
    with cohort.open() as f:
        raw = list(csv.reader(f))[1:]
    ix = {s[0]: i for i, s in enumerate(raw)}
    requests = np.array([r[3:] for r in raw], dtype=int).reshape(10000, 14, 2).sum(2)
    stats = {}
    details = {}
    hists = {}
    sku = {}
    for c in meta["scenarios"]:
        key = c["Name"]
        stats[key] = np.zeros((6, 14, 4), int)
        details[key] = np.zeros((6, 14, 3, 2), int)
        hists[key] = np.zeros((3, 31), int)
        sku[key] = np.zeros((c["SKUs"], 4), int)
    for row in read("events.csv"):
        name = row["case"]
        seed = int(row["seed"]) - 201
        day = int(row["day"])
        j = ix[row["sku"]]
        vec = [1, int(row["fixed"]) > 0, int(row["round"]) > 0, int(row["mixed"]) > 0]
        stats[name][seed, day] += vec
        sku[name][j] += vec
        for p, key in enumerate(P):
            dt = int(row[key])
            assert 0 <= dt <= (30 if name in ["lag_only", "EX06"] else 5)
            hists[name][p, dt] += 1
            if dt:
                details[name][seed, day, p, 0] += int(dt <= 5)
                details[name][seed, day, p, 1] += dt
    daily = list(read("daily.csv"))
    assert len(daily) == 8 * 6 * 14 * 3
    result = {}
    csvrows = []
    for c in meta["scenarios"]:
        name = c["Name"]
        n = c["SKUs"]
        lag = c["Lag"]
        ch = c["Channels"]
        k = min(100, c["Limit"] // ch)
        st = stats[name]
        if name in ["EX06", "cap_only", "lag_only"]:
            assert (st[:, :, 0] == stats["EX05"][:, :, 0]).all()
        ci = {}
        for a, b in [(2, 1), (3, 2)]:
            delta = st[:, :, a] - st[:, :, b]
            cc = sku[name]
            ci[P[a - 1] + "-" + P[b - 1]] = {
                "pp": round(float(100 * delta.sum() / st[:, :, 0].sum()), 3),
                "day": interval(delta.sum(0), st[:, :, 0].sum(0)),
                "sku": interval(cc[:, a] - cc[:, b], cc[:, 0]),
            }
        out = {"intervals": ci}
        for p, key in enumerate(P):
            sub = [r for r in daily if r["case"] == name and r["policy"] == key]
            assert len({(r["seed"], r["day"]) for r in sub}) == 84
            for r in sub:
                i, d = int(r["seed"]) - 201, int(r["day"])
                assert int(r["requested"]) == requests[:n, d].sum()
                assert int(r["accepted"]) <= int(r["requested"])
                assert int(r["reads"]) == (720 + lag - 1) * k * ch
                assert [
                    int(r[u]) for u in ["episodes", "found", "by5", "sum_minutes"]
                ] == [st[i, d, 0], st[i, d, p + 1], *details[name][i, d, p]]
            episodes = int(st[:, :, 0].sum())
            hits = int(st[:, :, p + 1].sum())
            ht = hists[name][p]
            row = {
                "case": name,
                "policy": key,
                "sku": n,
                "channels": ch,
                "cap": c["Limit"],
                "lag": lag,
                "requests": int(requests[:n].sum()),
                "served": sum(int(r["accepted"]) for r in sub) / 6,
                "episodes": episodes / 6,
                "hits": hits / 6,
                "missed": (episodes - hits) / 6,
                "recall": 100 * hits / episodes,
                "by5": 100 * int(ht[1:6].sum()) / episodes,
                "first_hour_pct": 100 * int(sub[0]["sku_hour1"]) / n,
                "scan_min": int(sub[0]["first_full_tick"]) or None,
                "reads_per_day": int(sub[0]["reads"]),
                "p50": int(np.searchsorted(ht[1:].cumsum(), 0.5 * hits) + 1)
                if hits
                else None,
                "p95": int(np.searchsorted(ht[1:].cumsum(), 0.95 * hits) + 1)
                if hits
                else None,
                "mean_detect_min": sum(int(r["sum_minutes"]) for r in sub) / hits
                if hits
                else None,
                "min_recall": min(100 * st[:, :, p + 1].sum(1) / st[:, :, 0].sum(1)),
                "max_recall": max(100 * st[:, :, p + 1].sum(1) / st[:, :, 0].sum(1)),
            }
            out[key] = {
                k: round(float(v), 4) if isinstance(v, float) else v
                for k, v in row.items()
            }
            csvrows.append(out[key])
        result[name] = out
        print(
            name,
            *[round(out[p]["recall"], 2) for p in P],
            round(out["round"]["by5"], 2),
            out["round"]["episodes"],
            out["round"]["scan_min"],
            ci["mixed-round"],
            flush=True,
        )
    (folder / "summary.json").write_text(json.dumps(result, indent=2, allow_nan=False))
    with (folder / "summary.csv").open("w", encoding="utf-8-sig", newline="") as f:
        w = csv.DictWriter(f, fieldnames=csvrows[0].keys())
        w.writeheader()
        w.writerows(csvrows)


if __name__ == "__main__":
    analyze(Path(sys.argv[1]), Path(sys.argv[2]))
