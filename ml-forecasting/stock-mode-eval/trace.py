"""Summarize a local, disposable two-channel experiment. No store identifiers."""
import csv
from datetime import datetime

import numpy as np

from report import DOC, OUT, write
from freeze import digest


def main():
    source = OUT/"trace.csv"
    with source.open() as f:
        rows = list(csv.DictReader(f))
    assert len(rows) == 400 and len({r["version"] for r in rows}) == 400
    for i, r in enumerate(rows):
        stamps = [datetime.fromisoformat(r[f"t_{s}"]) for s in ("source", "commit", "push", "verified")]
        assert int(r["trace"]) == i and stamps == sorted(stamps)
        assert int(r["attempts"]) == 1 + (r["load"] == "fault")
        assert int(r["quantity"]) == (int(rows[i-1]["quantity"]) if i else 1000) - int(r["batch"])
        assert abs(int(r["elapsed_us"])-sum(int(r[k+"_us"]) for k in ["commit", "push", "read"])) <= 3
    results = []
    for d in ("A-B", "B-A"):
        for kind in ("all", "normal", "burst", "fault"):
            items = [r for r in rows if r["direction"] == d and (kind == "all" or kind == r["load"])]
            assert len(items) == {"all": 200, "normal": 160, "fault": 20, "burst": 20}[kind]
            record = dict(environment="local_postgres_simulator", direction=d, load=kind, traces=len(items),
                          attempts=sum(int(r["attempts"]) for r in items),
                          injected=sum(r["load"] == "fault" for r in items),
                          unverified=0, wrong_version=0, timeout=0)
            for column in ("elapsed", "commit", "push", "read"):
                x = np.array([int(r[column+"_us"]) for r in items])/1000
                for q in (50, 95, 99):
                    record[f"{column}_p{q}_ms"] = round(np.percentile(x, q), 3)
            results.append(record)
    write("latency_probe.csv", results)
    # Chronological split, not calendar days. Estimate the next batch's P95
    # from the first half. Use commit->verified as a proxy for dispatch lag.
    errors = []
    train, test = rows[:200], rows[200:]
    def quantile(data, key):
        return np.percentile([key(r)/1e6 for r in data], 95)
    total = lambda r: int(r["elapsed_us"])
    post = lambda r: total(r) - int(r["commit_us"])
    slowest = max(quantile([r for r in train if r["direction"] == d], post) for d in ("A-B", "B-A"))
    for d in ("A-B", "B-A"):
        before = [r for r in train if r["direction"] == d]
        after = [r for r in test if r["direction"] == d]
        actual = quantile(after, total)
        for method, est in (("fixed", 300.), ("service_proxy", 300.+slowest),
                            ("pair", quantile(before, total)), ("oracle", actual)):
            errors.append(dict(direction=d, method=method, n_train=len(before), n_test=len(after),
                               estimate_p95_s=round(est, 6), observed_p95_s=round(actual, 6),
                               absolute_error_s=round(abs(est-actual), 6), missing=0))
    write("latency_replay.csv", errors)
    print("trace sha256", digest(source))


if __name__ == "__main__":
    main()
