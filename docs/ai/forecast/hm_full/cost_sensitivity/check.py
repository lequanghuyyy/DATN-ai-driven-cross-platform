"""Check CSVs and exact optimum intervals by an independent sweep of every crossing."""
import csv
from fractions import Fraction
from itertools import combinations
from sensitivity import HERE, PREVIOUS, GROUPS, METHODS, WINDOWS, LOSSES, RATIOS, read


def rows(file):
    with (HERE/file).open(encoding="utf-8-sig", newline="") as stream:
        return list(csv.DictReader(stream))


def check():
    assert __debug__
    docs = {20: read(PREVIOUS), 3: read(HERE/"k3.json")}
    curves = read(HERE/"intervals.json")
    grid = rows("scores.csv")
    pairs = rows("crossings.csv")
    diff = rows("k3_minus_k20.csv")
    ix = {(int(x["k"]), x["window"], x["loss"], int(x["r"]), x["method"]): x for x in grid}
    assert len(ix) == len(grid) == len(docs)*len(WINDOWS)*2*len(RATIOS)*6
    tests = 0
    for k, doc in docs.items():
        for w in WINDOWS:
            data = doc["scenarios"]["cost"][w]
            assert data["shared"]["requested"] == data["private"]["requested"]
            for loss, field in LOSSES.items():
                def value(m, r):
                    return data[m]["oversold"]*r + data[m][field]

                for r in RATIOS:
                    for m in METHODS:
                        v = value(m, r)
                        rec = ix[k, w, loss, r, m]
                        assert int(rec["total"]) == v
                        assert abs(float(rec["per_1000"])-v*1000/data[m]["requested"]) < 1e-10
                        if r == 3:
                            assert abs(float(rec["per_1000"])-data[m]["loss_"+loss+"_per_1000"]) < 1e-10
                        for group,names in GROUPS.items():
                            scores = sorted(value(item, r) for item in names)
                            if m in names:
                                assert int(rec["rank_"+group]) == 1+scores.index(v)
                found = [x for x in pairs if (int(x["k"]), x["window"], x["loss"]) == (k, w, loss)]
                cuts = {Fraction(0)}
                for a,b in combinations(METHODS,2):
                    slope = data[b]["oversold"]-data[a]["oversold"]
                    intercept = data[b][field]-data[a][field]
                    matches = [x for x in found if (x["left"],x["right"]) == (a,b)]
                    assert len(matches) == int(slope != 0 and slope*intercept <= 0)
                    for row in matches:
                        r = Fraction(row["ratio_exact"])
                        assert r >= 0 and value(a,r) == value(b,r)
                        cuts.add(r)
                        for group,names in GROUPS.items():
                            best = a in names and b in names and value(a,r) == min(value(m,r) for m in names)
                            assert str(best) == row["optimum_"+group]
                points = sorted(cuts)
                probes = points+[(a+b)/2 for a,b in zip(points,points[1:])]+[points[-1]+1]
                for group,names in GROUPS.items():
                    report = curves[str(k)][w][loss][group]
                    intervals = report["optimal_closed"]
                    assert set(report["never_best"]) == set(names)-intervals.keys()
                    for r in probes:
                        minimum = min(value(m,r) for m in names)
                        best = {m for m in names if value(m,r) == minimum}
                        predicted = {m for m,(a,b) in intervals.items()
                                     if Fraction(a) <= r and (b is None or r <= Fraction(b))}
                        assert best == predicted, (k,w,loss,r,best,predicted)
                        tests += 1
    assert len(diff) == 2*len(WINDOWS)*6
    for row in diff:
        w,loss,m = row["window"],row["loss"],row["method"]
        for r in (3,20):
            assert int(row["delta_at_"+str(r)]) == (int(ix[3,w,loss,r,m]["total"])-
                                                     int(ix[20,w,loss,r,m]["total"]))
        if row["tie_exact"] not in ("all","none"):
            assert int(row["delta_oversold"])*Fraction(row["tie_exact"])+int(row["delta_loss_units"]) == 0
    print(len(grid),"scores,",len(pairs),"intersections,",tests,"optimality probes and",len(diff),"changes OK")


if __name__ == "__main__":
    check()
