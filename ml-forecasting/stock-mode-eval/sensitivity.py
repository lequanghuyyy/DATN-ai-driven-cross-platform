"""Exploratory strata and biased-delay estimates, separate from the six hypotheses."""
import csv
import json
import numpy as np
from report import GRID, ARMS, CFG, DOC, OUT, RUN, digest, read_cluster, write


def main():
    source = OUT/"delay-v1.bin"
    n = CFG["Groups"]
    shape = (n, len(GRID), 2, 8)
    assert source.stat().st_size == np.prod(shape)*8
    new = np.memmap(source, "<i8", mode="r", shape=shape)
    panel = json.loads((OUT/"panel.json").read_text())
    idx = np.array([3 if c["Outage"] else [30, 300, 3600].index(c["Delay"]) for c in GRID])
    names = ARMS + ["G_half", "G_double"]
    counters = np.empty((n, 4, len(names), 3), np.int64)
    for i, group in enumerate(panel):
        file = RUN/f'{group["Group"]}.gz'
        assert digest(file) == file.with_suffix(".gz.sha256").read_text()
        old = read_cluster(file)
        a = new[i]
        assert (a[..., 0] == old[:, :1, 0]).all()
        assert (a[..., 5] == old[:, :1, 16]).all()
        assert (a[..., 1:5].sum(-1) == a[..., 0]).all()
        combined = np.concatenate([old[..., :3], a[..., :3]], 1)
        for j in range(4):
            counters[i, j] = combined[idx == j].sum(0)
    results = []
    for j, delay in enumerate(["30", "300", "3600", "30+outage", "all"]):
        data = counters.sum(1) if j == 4 else counters[:, j]
        for name in ["G0", "G_half", "G1", "G_double", "M1", "S2", "GT", "MT", "R2", "R3"]:
            total = data.sum(0)
            den, sold, over = total[names.index(name)]
            score = 1000*(3*over + total[0, 1] - sold)/den
            results.append(dict(delay=delay, arm=name, request=den, delivered=sold, over=over, score_r3=round(score, 8)))
    write("delay_error.csv", results)

    # Confidence intervals by delay are exploratory, not tests of the main family.
    contrasts = ["G1-G0", "G1-M1", "G1-S2", "GT-S2", "GT-MT", "G1-R3", "G1-V", "G_half-G1", "G_double-G1"]
    x = 3*counters[..., 2] - counters[..., 1]
    diff = np.stack([x[:, :, names.index(u)]-x[:, :, names.index(v)]
                     for u, v in [p.split("-") for p in contrasts]], -1)
    v = np.column_stack([counters[:, 0, 0, 0], diff.reshape(n, -1)]).astype(float)
    assert (counters[:, :, 0, 0] == v[:, :1]).all()
    rng = np.random.default_rng(CFG["bootstrap"]["seed"])
    draws = []
    for i in range(0, CFG["bootstrap"]["draws"], 64):
        ids = rng.integers(n, size=(min(64, CFG["bootstrap"]["draws"]-i), n))
        weights = np.stack([np.bincount(s, minlength=n) for s in ids])
        draws.extend(weights @ v)
    def effects(rows):
        return (rows[..., 1:]*1000 / rows[..., :1]).reshape(-1, 4, len(contrasts))
    b = effects(np.stack(draws))
    center = effects(v.sum(0))[0]
    rows = []
    for j, delay in enumerate(["30", "300", "3600", "30+outage", "all"]):
        for k, comp in enumerate(contrasts):
            dist = b[:, :, k].mean(1) if j == 4 else b[:, j, k]
            delta = center[:, k].mean() if j == 4 else center[j, k]
            lo, hi = np.quantile(dist, [.025, .975])
            rows.append(dict(delay=delay, comparison=comp, delta=round(delta, 8),
                             lower=round(lo, 8), upper=round(hi, 8)))
    with (DOC/"paired.csv").open() as f:
        original = {row["comparison"]: row for row in csv.DictReader(f) if row["r"] == "3"}
    for row in rows:
        if row["delay"] == "all" and row["comparison"] in original:
            assert all(row[k] == float(original[row["comparison"]][k]) for k in ["delta", "lower", "upper"])
    write("delay_paired.csv", rows)
    print("Matched deliveries, requests, receipts and pooled confidence intervals.", digest(source))


if __name__ == "__main__":
    main()
