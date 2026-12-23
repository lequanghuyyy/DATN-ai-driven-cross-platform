"""Create nested H&M catalogues. No customer identifiers, no future-based eligibility."""

import argparse
import csv
import hashlib
import json
from pathlib import Path

import numpy as np


def build(cache, dest):
    start = np.datetime64("2019-07-01")
    with np.load(cache / "part0.npz") as a:
        ids = np.sort(a["article_id"])
    assert len(np.unique(ids)) == len(ids) == 105542
    counts = np.zeros((len(ids), 70, 2), dtype="i4")
    hashes = {}
    for i in range(8):
        path = cache / f"part{i}.npz"
        hashes[path.name] = hashlib.sha256(path.read_bytes()).hexdigest()
        if not i:
            continue
        with np.load(path) as z:
            t = (z["t_dat"] - start).astype(int) + 56
            use = (t >= 0) & (t < 70)
            key = z["article_id"][use]
            idx = np.searchsorted(ids, key)
            assert (ids[idx] == key).all()
            ch = z["sales_channel_id"][use].astype(int) - 1
            assert np.isin(ch, [0, 1]).all()
            np.add.at(counts, (idx, t[use], ch), 1)
    history = counts[:, :56].sum(1)
    eligible = np.flatnonzero((history > 0).all(1))
    assert len(eligible) >= 10000
    order = np.random.default_rng(74192).permutation(eligible)[:10000]
    dest.parent.mkdir(parents=True, exist_ok=True)
    with dest.open("w", newline="", encoding="ascii") as f:
        w = csv.writer(f, lineterminator="\n")
        w.writerow(
            ["article_id", "h1", "h2"]
            + [f"d{j}_c{c}" for j in range(14) for c in [1, 2]]
        )
        for ix in order:
            w.writerow([ids[ix], *history[ix], *counts[ix, 56:].ravel()])
    result = {
        "history_days": 56,
        "first": str(start),
        "last": str(start + 13),
        "seed": 74192,
        "eligible": len(eligible),
        "cache": hashes,
        "sha256": hashlib.sha256(dest.read_bytes()).hexdigest(),
        "cohorts": {
            n: {
                "demand": int(counts[order[:n], 56:].sum()),
                "active": int((counts[order[:n], 56:].sum((1, 2)) > 0).sum()),
            }
            for n in (100, 1000, 5000, 10000)
        },
    }
    dest.with_suffix(".json").write_text(json.dumps(result, indent=2))
    print(result["eligible"], result["cohorts"], result["sha256"])


if __name__ == "__main__":
    p = argparse.ArgumentParser()
    p.add_argument("cache", type=Path)
    p.add_argument("csv", type=Path)
    a = p.parse_args()
    build(a.cache, a.csv)
