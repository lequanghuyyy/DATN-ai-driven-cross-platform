"""Run both stock-transfer scenarios, compare every original counter and export."""
import csv
import time
from extend import (HERE, BASE, SOURCE, CACHE, np, checked_model, model_path, panel,
                    read, verify_inputs, vintages, write, fit)
from daily import batch, NAMES, SEGMENTS, FIELDS, MAX_STOCK
from simulate import build_lookup, SEED, SCENARIOS
from design import COLUMNS
import lightgbm as lgb
from scipy.special import betaincinv
from scipy.stats import nbinom, poisson

PERIODS = {**{s: slice(i, i+1) for i, s in enumerate(SEGMENTS)},
           "all": slice(None), "eligible": slice(1, None), "last224": slice(2, None)}


def prepare_trees(models, limits):
    trees, records = [], []
    stocks = np.arange(1, MAX_STOCK+1, dtype=float)
    for f in models:
        record = checked_model(f)
        alpha = record["validation"]["alpha"]
        model = lgb.Booster(model_file=str(model_path(f)))
        assert model.feature_name() == COLUMNS and model.current_iteration() == record["best_iteration"]
        boundary = limits[0].copy()
        for i, p in enumerate((0.01, 0.10)):
            if alpha > 0:
                r = 1/alpha
                z = betaincinv(stocks, r, p)
                boundary[i, 1:] = r*z/(1-z)
                back = nbinom.sf(stocks-1, r, 1-z)
            else:
                back = poisson.sf(stocks-1, boundary[i, 1:])
            np.testing.assert_allclose(back, p, atol=1e-10, rtol=0)
        assert np.all(np.diff(boundary, axis=1) > 0)
        trees.append((model, np.array(f["mean"]), np.array(f["scale"]), boundary))
        records.append(dict(train=f["train"], validation=f["validation"], test=f["test"],
                            reused=f["fold"] < 4, fit=record))
    return trees, records


def summarize(total, name):
    original = read(BASE / "simulation/replay.json")
    summary = {}
    for window, sl in PERIODS.items():
        rows = {}
        s = total[sl].sum(axis=0)
        for k, method in enumerate(NAMES):
            row = dict(zip(FIELDS, map(int, s[k]), strict=True))
            row["gap_to_pooled_fulfilled"] = int(s[3, 1]-s[k, 1])
            assert row["requested"] == sum(row[key] for key in FIELDS[1:5]) == s[0, 0]
            assert row["article_days"] == s[0, 10]
            assert 0 <= row["private_days"] <= row["in_stock_days"] <= row["article_days"]
            if method != "lightgbm":
                ref, key = name, method
                if method == "private_after_warmup":
                    ref, key = ("matched" if name == "base" else "matched_move_last"), "private"
                expected = original[ref]["periods"][window][key]
                for field, value in row.items():
                    assert value == expected[field], (name, window, method, field, value, expected[field])
            rows[method] = row
        assert rows["private"]["oversold"] == rows["shared"]["blocked_with_stock"] == 0
        summary[window] = rows
    for key in NAMES[:3]:
        assert summary["cold"][key] == summary["cold"]["lightgbm"]
    for label, n in (("all", 31788324), ("eligible", 27778995), ("last224", 8976149)):
        assert summary[label]["lightgbm"]["requested"] == n
    assert summary["last224"]["lightgbm"]["article_days"] == 20859823
    return summary


def replay(name, params, limits, trees):
    lag, cover, keep, seed = SCENARIOS[name]
    assert (lag, cover, seed) == (300, 3, SEED)
    q, first = panel()
    c = np.load(SOURCE/"channel1.npy", mmap_mode="r")
    start = time.monotonic()
    total = np.zeros((len(SEGMENTS), len(NAMES), len(FIELDS)), np.int64)
    for j in range(0, len(q), 6144):
        sl = slice(j, j+6144)
        total += batch(q[sl], c[sl], first[sl], seed+j, keep, params, limits, trees)
        print(name, min(j+6144, len(q)), "articles", round(time.monotonic()-start, 1), "s", flush=True)
    np.save(CACHE / (name+".npy"), total)
    summary = summarize(total, name)
    print(name, summary["all"]["lightgbm"], flush=True)
    return dict(lag_seconds=lag, cover_days=cover, seed=seed, keep=keep, periods=summary)


def run():
    assert __debug__
    verify_inputs()
    models = vintages()
    params, limits = build_lookup(models)
    trees, records = prepare_trees(models, limits)
    checks = read(BASE / "simulation/earlier_models.json")
    result = dict(matrix_sha256=checks["matrix_sha256"], channel1_sha256=checks["channel1_sha256"],
                  lightgbm=lgb.__version__, params=fit.PARAMS, vintages=records, scenarios={})
    for name in ("move_last", "base"):
        result["scenarios"][name] = replay(name, params, limits, trees)
    write(HERE/"results.json", result)
    with (HERE/"comparison.csv").open("w", newline="", encoding="utf-8-sig") as file:
        writer = csv.writer(file)
        writer.writerow(["scenario", "window", "method", *FIELDS, "gap_to_pooled_fulfilled"])
        for name, scenario in result["scenarios"].items():
            for period, rows in scenario["periods"].items():
                for method, row in rows.items():
                    writer.writerow([name, period, method, *row.values()])


if __name__ == "__main__":
    run()
