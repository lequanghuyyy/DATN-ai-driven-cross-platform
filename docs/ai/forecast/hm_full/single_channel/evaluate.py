"""Evaluate the frozen last H&M booster on the original total and each channel alone."""
import csv
import sys
from datetime import date, timedelta
from pathlib import Path

import numpy as np

HERE = Path(__file__).resolve().parent
STUDY = HERE.parent
sys.path.insert(0, str(STUDY / "final"))
from verify_export import CACHE, TARGET, LgbmModel, group, inputs, lgb, read, write
from experiment import digest
from forecast.sku24h.features import GBM_COLUMNS, LONG, MIN_PERIODS, gbm_features, mean7_baseline

SEED = 20261224
REPEATS = 10000


def load_panels():
    data = read(STUDY / "data.json")
    manifest = read(STUDY / "channel_allocation/channel_models.json")
    hashes = {"total": data["matrix_sha256"], "channel2": manifest["channel2_sha256"],
              "channel1": manifest["channel1_sha256"]}
    panels = {}
    for name, expected in hashes.items():
        path = CACHE / (("q" if name == "total" else name) + ".npy")
        if digest(path) != expected:
            raise ValueError(f"Unexpected matrix: {path}")
        panels[name] = np.load(path, mmap_mode="r")
    for start in range(0, data["articles"], 2048):
        sl = slice(start, start + 2048)
        np.testing.assert_array_equal(panels["channel1"][sl].astype(int) + panels["channel2"][sl],
                                      panels["total"][sl])
    return panels, hashes, date.fromisoformat(data["start"])


def predictions(model, q, first, locations, origin):
    # Reuse the export verification's 22 raw features. Verify a sample independently
    # against the serving implementation, including the weekday and mean7 smoothing.
    yhat = np.empty(len(locations))
    baseline = np.empty(len(locations))
    active = np.empty(len(locations), dtype=bool)
    for start in range(0, len(locations), 32768):
        sl = slice(start, start + 32768)
        x = inputs(q, first, locations[sl])
        j, t = np.divmod(locations[sl], q.shape[1])
        sales7 = sum(q[j, t - lag].astype(np.int64) for lag in range(1, 8))
        baseline[sl] = mean7_baseline(sales7)
        active[sl] = x[:, 4] > 0  # share_sold28
        for i in (0, len(x) // 2, len(x) - 1):
            hist = q[j[i], max(first[j[i]], t[i] - LONG):t[i]]
            row = gbm_features(hist, (origin + timedelta(days=int(t[i]))).weekday())
            np.testing.assert_allclose(x[i], [row[c] for c in GBM_COLUMNS], atol=1e-12, rtol=0)
            assert sales7[i] == hist[-7:].sum()
        yhat[sl] = model.predict(x)
    return yhat, baseline, active


def evaluate(name, model, q, origin, lo, hi):
    # Never use a sale in another channel to start a channel's observation window.
    first = np.empty(len(q), dtype=np.int64)
    for start in range(0, len(q), 2048):
        sl = slice(start, start + 2048)
        sold = q[sl] > 0
        first[sl] = np.where(sold.any(axis=1), sold.argmax(axis=1), q.shape[1])
    rows = []
    for a in range(lo, hi, 14):
        b = min(hi, a + 14)
        rev = np.full((len(q), b - a), -1, dtype=np.int32)
        loc, counts, units, _ = group(q, first, a, b, 21, rev)
        np.testing.assert_array_equal(rev >= 0, first[:, None] + MIN_PERIODS <= np.arange(a, b))
        pred, ref, active = predictions(model, q, first, loc, origin)
        for t in range(a, b):
            idx = rev[:, t - a]
            valid = idx >= 0
            y, ids = q[valid, t], idx[valid]
            for subset, mask in (("all", slice(None)), ("sold_in_previous_28d", active[ids])):
                truth, key = y[mask], ids[mask]
                row = dict(scope=name, subset=subset, day=(origin + timedelta(days=t)).isoformat(),
                           sku_days=len(key), units=int(truth.sum()))
                for label, estimate in (("lgb22", pred), ("mean7", ref)):
                    err = estimate[key] - truth
                    row[label + "_abs_error"] = float(np.abs(err).sum())
                    row[label + "_signed_error"] = float(err.sum())
                rows.append(row)
        batch = rows[-2 * (b - a)::2]
        assert sum(r["sku_days"] for r in batch) == counts.sum()
        assert sum(r["units"] for r in batch) == units.sum()
        print(name, batch[-1]["day"], flush=True)
    # Once eligible, a SKU stays eligible through the end of this fixed panel.
    coverage = dict(eligible_skus=int((first + MIN_PERIODS < hi).sum()),
                    all_test_units=int(q[:, lo:hi].sum()))
    return rows, coverage


def summarize(rows):
    def series(field):
        return np.array([r[field] for r in rows])

    n, units = int(series("sku_days").sum()), series("units")
    total = int(units.sum())
    scores = dict(sku_days=n, units=total)
    for label in ("lgb22", "mean7"):
        error = series(label + "_abs_error").sum()
        scores[label] = dict(mae=error / n, wape=error / total,
                             bias_per_sku_day=series(label + "_signed_error").sum() / n)
    # Resample the same circular calendar blocks for both methods. Recompute
    # the ratio on each draw rather than averaging per-day percentages.
    gain = series("mean7_abs_error") - series("lgb22_abs_error")
    scores["wape_reduction_pp"] = 100 * gain.sum() / total
    scores["days_lower_abs_error"] = int((gain > 0).sum())
    for block in (7, 14):
        assert len(rows) % block == 0
        starts = np.random.default_rng(SEED).integers(len(rows), size=(REPEATS, len(rows) // block))
        days = (starts[:, :, None] + np.arange(block)) % len(rows)
        delta = 100 * gain[days].sum(axis=(1, 2)) / units[days].sum(axis=(1, 2))
        scores[f"ci95_pp_block{block}"] = np.quantile(delta, [.025, .975]).tolist()
    return scores


def main():
    if not __debug__:
        raise RuntimeError("Run without -O to keep validation enabled.")
    model = LgbmModel.load(TARGET)
    parity = read(STUDY / "final/parity.json")
    assert model.sha256 == parity["exported"] and model.meta["test"] == parity["test"]
    panels, hashes, origin = load_panels()
    start, end = map(date.fromisoformat, parity["test"][:2])
    lo, hi = (start - origin).days, (end - origin).days + 1
    assert date.fromisoformat(model.meta["validation"][1]) < start and hi - lo == 56
    reference = read(STUDY / "model22_significance/forecast_periods.json")["jul_sep"]
    result = dict(model=model.meta["label"], model_sha256=model.sha256, lightgbm=lgb.__version__,
                  matrix_sha256=hashes, test=[str(start), str(end)], min_history=MIN_PERIODS,
                  max_history=LONG, bootstrap_seed=SEED, bootstrap_repeats=REPEATS, scopes={})
    daily = []
    for name, q in panels.items():
        rows, coverage = evaluate(name, model, q, origin, lo, hi)
        daily.extend(rows)
        scores = result["scopes"][name] = {"coverage": coverage}
        for subset in ("all", "sold_in_previous_28d"):
            s = summarize([r for r in rows if r["subset"] == subset])
            scores[subset] = s
            if name == "total":
                for label in ("lgb22", "mean7"):
                    target = reference[subset][label]
                    assert (s["sku_days"], s["units"]) == (target["article_days"], target["units"])
                    for metric in ("mae", "wape"):
                        np.testing.assert_allclose(s[label][metric], target[metric], rtol=0, atol=1e-10)
            print(name, subset, s, flush=True)
        coverage["units_without_history"] = coverage["all_test_units"] - scores["all"]["units"]
        assert scores["all"]["units"] >= scores["sold_in_previous_28d"]["units"]
        assert coverage["units_without_history"] >= 0
    with (HERE / "daily.csv").open("w", newline="", encoding="utf-8") as f:
        writer = csv.DictWriter(f, fieldnames=list(daily[0]), lineterminator="\n")
        writer.writeheader()
        writer.writerows(daily)
    write(HERE / "results.json", result)


if __name__ == "__main__":
    main()
