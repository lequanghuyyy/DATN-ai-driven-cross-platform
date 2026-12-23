"""Independent dense replay with prefix sums and SciPy on validation and test."""
from datetime import date

from scipy.stats import nbinom, poisson

from experiment import HERE, folds, np, panel, read
from compare import METHODS, METRICS, PANELS, booster


def dense(q, first, lo, hi, fold):
    j, dt = np.where(np.arange(lo, hi)[None, :] >= first[:, None]+7)
    t = lo+dt
    n = np.minimum(t-first[j], 28)
    x = np.empty((len(j), 12), dtype=float)
    prefix = np.zeros((len(q), q.shape[1]+1), dtype=np.int32)
    np.cumsum(q, axis=1, dtype=np.int32, out=prefix[:, 1:])
    recent = prefix[j, t]-prefix[j, t-7]
    total = prefix[j, t]-prefix[j, t-n]
    np.cumsum(q > 0, axis=1, dtype=np.int32, out=prefix[:, 1:])
    x[:, 0] = np.log((recent+.5)/7)
    x[:, 1] = np.log((total+.5)/n)
    x[:, 2] = np.log1p(q[j, t-1].astype(float))
    x[:, 3] = np.log1p(q[j, t-7].astype(float))
    x[:, 4] = (prefix[j, t]-prefix[j, t-n])/n
    x[:, 5] = np.log(n)
    x[:, :6] = (x[:, :6]-fold["mean"])/fold["scale"]
    weekday = (date(2018, 9, 20).weekday()+t) % 7
    for d in range(1, 7):
        x[:, d+5] = weekday == d
    return x.astype(np.float32), q[j, t].astype(float), total > 0


def replay(q, first, fold, saved):
    model, info = booster(fold)
    assert info == saved["fit"]
    alpha = info["validation"]["alpha"]
    lo, hi = fold["test_indices"]
    totals = np.zeros((2, 5))
    validation = np.zeros(3)
    for a, b in [(lo-28, lo), (lo, hi)]:
        for start in range(0, len(q), 4096):
            sl = slice(start, start+4096)
            x, y, active = dense(q[sl], first[sl], a, b, fold)
            if not len(y):
                continue
            mu = model.predict(x, num_threads=4)
            dist = nbinom(1/alpha, 1/(1+alpha*mu)) if alpha else poisson(mu)
            nll = -dist.logpmf(y)
            if b == lo:
                validation += [len(y), -poisson.logpmf(y, mu).sum(), nll.sum()]
                continue
            brier = np.zeros(len(y))
            for s in (1, 2, 3, 5, 10, 12):
                brier += (dist.sf(s-1)-(y >= s))**2/6
            ae = np.abs(y-mu)
            for i, idx in enumerate((slice(None), active)):
                totals[i] += [len(y[idx]), y[idx].sum(), ae[idx].sum(), brier[idx].sum(), nll[idx].sum()]
    assert validation[0] == fold["validation"][2]
    errors = list(abs(validation[1:]/validation[0] - np.array([
        info["validation"]["poisson_nll"], info["validation"]["calibrated_nll"]])))
    for panel_name, (n, units, ae, bs, nll) in zip(PANELS, totals):
        ref = saved[panel_name]
        assert n == ref["article_days"] and units == ref["units"]
        for key, value in dict(mae=ae/n, wape=ae/units, brier=bs/n, nll=nll/n).items():
            errors.append(abs(ref["lightgbm"][key]-value))
    assert np.isfinite(errors).all() and max(errors) < 1e-10, errors
    print(fold["test"], "validation + test max error", max(errors), flush=True)


def run():
    assert __debug__
    report = read(HERE / "comparison.json")
    q, first = panel()
    for fold, saved in zip(folds(), report["folds"], strict=True):
        replay(q, first, fold, saved)
    for panel_name in PANELS:
        rows = [f[panel_name] for f in report["folds"]]
        pooled = report["pooled"][panel_name]
        for key in ("units", "article_days"):
            assert pooled[key] == sum(row[key] for row in rows)
        for method in METHODS:
            for metric in METRICS:
                key = "units" if metric == "wape" else "article_days"
                expected = sum(r[method][metric]*r[key] for r in rows)/pooled[key]
                np.testing.assert_allclose(pooled[method][metric], expected, atol=1e-12, rtol=0)
    print("Pooled metrics verified.")


if __name__ == "__main__":
    run()
