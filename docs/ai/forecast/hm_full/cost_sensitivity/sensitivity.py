"""Exact lower envelopes for r >= 0. No model fitting or replay in this script."""
import csv
from fractions import Fraction as F
from itertools import combinations
import json
from pathlib import Path

HERE = Path(__file__).resolve().parent
PREVIOUS = HERE.parent / "stock_mode_go" / "results.json"
METHODS = ("mean7", "poisson", "nb2", "lightgbm", "shared", "private")
GROUPS = {"four": METHODS[:4], "six": METHODS}
RATIOS = (0, 1, 2, 3, 4, 5, 6, 10, 20, 30, 50, 100)
WINDOWS = ("all", "eligible", "last224", "feb_apr", "apr_jun", "jun_jul", "jul_sep")
LOSSES = {"net": "gap_to_shared", "blocked": "blocked_with_stock"}


def read(path):
    return json.loads(path.read_text(encoding="utf-8"))


def ranking(lines, r):
    scores = {m: b+r*a for m, (a, b) in lines.items()}
    ranks = {m: 1+sum(y < x for y in scores.values()) for m, x in scores.items()}
    return scores, ranks


def winners(lines, r):
    _, ranks = ranking(lines, r)
    return [m for m, rank in ranks.items() if rank == 1]


def envelope(lines):
    # Intersect (a_i - a_j) r <= b_j - b_i over every competitor.
    # Both ends are inclusive, including singleton ties. None means unbounded.
    best, dominated, never = {}, {}, []
    for m, (a, b) in lines.items():
        lo, hi = F(0), None
        possible = True
        for other, (c, d) in lines.items():
            if c <= a and d <= b and (c, d) != (a, b):
                dominated.setdefault(m, []).append(other)
            if a == c:
                if b > d:
                    possible = False
            elif a < c:
                lo = max(lo, F(d-b, a-c))
            else:
                cap = F(d-b, a-c)
                hi = cap if hi is None else min(cap, hi)
        if possible and (hi is None or lo <= hi):
            best[m] = [str(lo), str(hi) if hi is not None else None]
        else:
            never.append(m)
    return dict(optimal_closed=best, dominated_by=dominated, never_best=never)


def intersections(lines):
    for left, right in combinations(lines, 2):
        a, b = lines[left]
        c, d = lines[right]
        if a == c:
            if b == d:
                yield left, right, "identical"
        else:
            r = F(d-b, a-c)
            if r >= 0:
                yield left, right, r


def analyze(lines):
    groups = {g: {m: lines[m] for m in names} for g, names in GROUPS.items()}
    solution = {g: envelope(v) for g, v in groups.items()}
    crossings = []
    for left, right, r in intersections(lines):
        assert r != "identical", "These data should contain no coincident pairs"
        winners4, winners6 = (winners(groups[g], r) for g in ("four", "six"))
        crossings.append(dict(left=left, right=right, ratio_exact=str(r), ratio=float(r),
                              optimum_four=left in winners4 and right in winners4,
                              optimum_six=left in winners6 and right in winners6))
    crossings.sort(key=lambda x: F(x["ratio_exact"]))
    return solution, crossings


def validate(doc):
    sc = doc["scenarios"]["cost"]
    assert doc["delay_seconds"] == 300 and not doc["auto_transfer"]
    assert len(doc["models"]) == 12 and sc["all"]["shared"]["requested"] == 31788324
    assert sc["eligible"]["shared"]["requested"] == 27778995
    assert sc["last224"]["shared"]["requested"] == 8976149
    for window, rows in sc.items():
        for m in METHODS:
            x = rows[m]
            n = x["requested"]
            assert n == rows["shared"]["requested"] == sum(x[i] for i in (
                "oversold", "blocked_with_stock", "fulfilled", "rejected_empty"))
            assert x["gap_to_shared"] == rows["shared"]["fulfilled"]-x["fulfilled"]
            assert x["loss_net"] == x["oversold"]*3+x["gap_to_shared"]
            assert abs(x["loss_blocked_per_1000"]-(3*x["oversold"]+x["blocked_with_stock"])*1000/n) < 1e-10
            for field in ("requested", "oversold", "fulfilled", "gap_to_shared", "blocked_with_stock"):
                for label, parts in (("all", ("cold", "eligible")), ("eligible", ("early", "last224")),
                                     ("last224", WINDOWS[3:])):
                    if window == label:
                        assert x[field] == sum(sc[p][m][field] for p in parts)
    return sc


def write_csv(filename, rows):
    with (HERE/filename).open("w", newline="", encoding="utf-8-sig") as stream:
        writer = csv.DictWriter(stream, fieldnames=list(rows[0]))
        writer.writeheader()
        writer.writerows(rows)


def generate():
    assert __debug__
    ref = read(PREVIOUS)
    assert ref["coefficient"] == 20
    docs = {20: ref}
    if (HERE/"k3.json").exists():
        other = read(HERE/"k3.json")
        assert other["coefficient"] == 3
        for key in ref.keys()-{"coefficient", "scenarios"}:
            assert ref[key] == other[key]
        docs[3] = other
    grid, crossings, results, changes = [], [], {}, []
    for k, doc in docs.items():
        tables = validate(doc)
        for window in WINDOWS:
            rows = tables[window]
            for loss, field in LOSSES.items():
                lines = {m: (rows[m]["oversold"], rows[m][field]) for m in METHODS}
                key = dict(k=k, window=window, loss=loss)
                solution, pairs = analyze(lines)
                results.setdefault(str(k), {}).setdefault(window, {})[loss] = solution
                crossings.extend([{**key, **pair} for pair in pairs])
                n = rows["shared"]["requested"]
                for r in RATIOS:
                    scores, rank = ranking(lines, r)
                    _, rank4 = ranking({m: lines[m] for m in METHODS[:4]}, r)
                    for m in sorted(METHODS, key=rank.get):
                        grid.append(dict(**key, r=r, method=m, requested=n, oversold=lines[m][0],
                                         loss_units=lines[m][1], total=scores[m], per_1000=scores[m]*1000/n,
                                         rank_four=rank4.get(m), rank_six=rank[m]))
                if k == 3:
                    for m in METHODS:
                        old, new = ref["scenarios"]["cost"][window][m], rows[m]
                        a = new["oversold"]-old["oversold"]
                        b = new[field]-old[field]
                        if m in METHODS[4:]:
                            assert old == new
                        t = F(-b,a) if a else None
                        changes.append(dict(window=window, loss=loss, method=m, delta_oversold=a,
                                            delta_loss_units=b, delta_at_3=3*a+b, delta_at_20=20*a+b,
                                            tie_exact=str(t) if t is not None and t >= 0 else
                                            ("all" if a == b == 0 else "none")))
    write_csv("scores.csv", grid)
    write_csv("crossings.csv", crossings)
    if changes:
        write_csv("k3_minus_k20.csv", changes)
    (HERE/"intervals.json").write_text(json.dumps(results, indent=2)+"\n", encoding="utf-8")
    print(len(grid), "scores,",len(crossings),"pair crossings,",len(changes),"paired changes")


if __name__ == "__main__":
    generate()
