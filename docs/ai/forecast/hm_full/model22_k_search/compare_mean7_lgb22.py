"""Exploratory contrast after k selection. No model fitting or reselection."""
import csv
import hashlib
import json
from datetime import date, timedelta
from pathlib import Path

import numpy as np


def compare(root):
    hashes = json.loads((root / "checks.json").read_text(encoding="utf8"))["sha256"]
    for name in ("daily_eligible.csv", "locked.json"):
        assert hashlib.sha256((root / name).read_bytes()).hexdigest() == hashes[name]
    cfg = json.loads((root / "locked.json").read_text(encoding="utf8"))
    assert cfg["ratio"] == 3
    days = [date(2020, 2, 12) + timedelta(days=i) for i in range(224)]
    cols = ("requested", "oversold", "gap_to_shared", "fulfilled", "blocked_with_stock", "score")
    lookup = {}
    with (root / "daily_eligible.csv").open(encoding="utf-8-sig") as f:
        for row in csv.DictReader(f):
            day = date.fromisoformat(row["date"])
            if day < days[0]:
                continue
            key = (row["method"], int(row["k"]), day)
            assert key not in lookup and day <= days[-1]
            lookup[key] = [int(row[col]) for col in cols]

    def ledger(method, k):
        x = np.array([lookup[method, k, day] for day in days], dtype=np.int64)
        assert x[:, 0].sum() == 8976149
        assert np.array_equal(3 * x[:, 1] + x[:, 2], x[:, 5])
        return x

    diffs = []
    for label, setup in (("selected", cfg["individual"]),
                         ("same_k", dict.fromkeys(("lgb22", "mean7"), cfg["common"]))):
        left, right = [ledger(m, setup[m]) for m in ("lgb22", "mean7")]
        assert np.array_equal(left[:, 0], right[:, 0])
        assert np.array_equal(left[:, 2] + left[:, 3], right[:, 2] + right[:, 3])
        print(label, "LightGBM", left.sum(0), "Mean7", right.sum(0))
        diffs.append(left[:, 5] - right[:, 5])
    diffs = np.stack(diffs, axis=1)
    n = len(diffs)
    obs = diffs.sum(axis=0)
    for length in (14, 7, 28):
        assert n % length == 0
        rng = np.random.default_rng([19830921, n, length])
        starts = rng.integers(n, size=(49999, n // length))
        blocks = sum(np.roll(diffs, -j, axis=0) for j in range(length))
        sample = blocks[starts].sum(axis=1)
        p = (1 + (np.abs(sample - obs) >= np.abs(obs)).sum(0)) / (1 + len(sample))
        # Holm adjustment for just these two additional comparisons.
        adj = np.minimum(1, np.maximum(2 * p.min(), p))
        ci = np.quantile(sample, [0.025, 0.975], axis=0)
        for j, label in enumerate(("selected", "same_k")):
            print(length, label, "delta", obs[j], "CI", ci[:, j], "p", p[j], "Holm", adj[j])


if __name__ == "__main__":
    compare(Path(__file__).resolve().parent)
