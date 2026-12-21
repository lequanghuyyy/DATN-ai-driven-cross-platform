"""Reconcile the two replays and export metrics without duplicating observations."""
import csv
from backend import HERE, WORK, REV
from replay import NAMES, FIELDS, SEED
from extend import BASE, read, write, np
from run import PERIODS


def metrics(parts):
    rows = {}
    for k, name in enumerate(NAMES):
        r = dict(zip(FIELDS, map(int, parts[k]), strict=True))
        n = r["requested"]
        assert n == sum(r[x] for x in FIELDS[1:5]) == parts[4,0]
        assert r["private_days"] <= r["in_stock_days"] <= r["article_days"] == parts[4,9]
        if k < 4:
            assert sum(r[x] for x in FIELDS[10:]) == r["article_days"]
        r["switches"] = r["to_shared"]+r["to_private"]
        r["gap_to_shared"] = int(parts[4,1]-parts[k,1])
        r["loss_net"] = 3*r["oversold"]+r["gap_to_shared"]
        r["loss_net_per_1000"] = 1000*r["loss_net"]/n
        r["loss_blocked_per_1000"] = 1000*(3*r["oversold"]+r["blocked_with_stock"])/n
        rows[name] = r
    assert rows["shared"]["blocked_with_stock"] == rows["private"]["oversold"] == 0
    assert rows["private"]["private_days"] == rows["private"]["in_stock_days"]
    assert rows["shared"]["switches"] == rows["private"]["switches"] == 0
    return rows


def verify():
    archive = read(BASE/"simulation_four/results.json")
    # Only the always-shared reference is invariant to transfer settings.
    shared = archive["scenarios"]["move_last"]["periods"]
    result = dict(backend=REV, golden_cases=369, service_parity_cases=2048,
                  matrix_sha256=archive["matrix_sha256"], channel1_sha256=archive["channel1_sha256"],
                  models=[dict(fold=r["fit"]["fold"], sha256=r["fit"]["model_sha256"],
                               test=r["test"], alpha=r["fit"]["validation"]["alpha"])
                          for r in archive["vintages"]],
                  seed=SEED, delay_seconds=300, push_p95_seconds=0, coefficient=20,
                  peak_factor=2, hysteresis=.001, auto_transfer=False, initial_stock=4,
                  cover_days=3, reorder_every=2, scenarios={})
    for scenario in ("cost","threshold"):
        raw = np.load(WORK/(scenario+".npy"))
        assert raw.shape == (6,6,len(FIELDS)) and (raw >= 0).all()
        tables = {label:metrics(raw[sl].sum(axis=0)) for label,sl in PERIODS.items()}
        for label, rows in tables.items():
            ref = shared[label]["shared"]
            for field in FIELDS[:10]:
                assert rows["shared"][field] == ref[field], (scenario,label,field)
            for m in NAMES[:4]:
                r = rows[m]
                if label == "cold":
                    assert r["no_forecast"] == r["article_days"]
                    assert all(r[f] == ref[f] for f in FIELDS[:10])
                if label in ("eligible","last224"):
                    assert r["no_forecast"] == 0
                if label == "all":
                    assert 0 <= r["to_private"]-r["to_shared"] <= 104547
                    assert r["gap_to_shared"] >= 0
        for key, n in (("all",31788324),("eligible",27778995),("last224",8976149)):
            assert tables[key]["shared"]["requested"] == n
        assert tables["last224"]["shared"]["article_days"] == 20859823
        result["scenarios"][scenario] = tables
    for label in PERIODS:
        for m in ("shared","private"):
            assert result["scenarios"]["cost"][label][m] == result["scenarios"]["threshold"][label][m]
    return result


def run():
    assert __debug__
    report = verify()
    data = []
    for rule, tables in report["scenarios"].items():
        for window, rows in tables.items():
            for m, row in rows.items():
                data.append(dict(rule=rule, window=window, method=m, **row))
    file = HERE/"comparison.csv"
    with file.open("w",encoding="utf-8-sig",newline="") as stream:
        writer = csv.DictWriter(stream,fieldnames=list(data[0]))
        writer.writeheader()
        writer.writerows(data)
    write(HERE/"results.json",report)
    assert read(HERE/"results.json") == report
    with file.open(encoding="utf-8-sig",newline="") as stream:
        assert list(csv.DictReader(stream)) == [{k:str(v) for k,v in row.items()} for row in data]
    print("Reconciled",len(data),"rows. Shared reference and both controls matched.")


if __name__ == "__main__":
    run()
