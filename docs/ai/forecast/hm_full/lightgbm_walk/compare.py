"""Re-score all four methods on identical eligible article-days after all fits."""
from importlib.metadata import version
import platform

import lightgbm as lgb

from experiment import BASE, HERE, WORK, digest, folds, np, panel, read, write
from design import COLUMNS, features, njit, numbers, pack, unpack
from score import STOCKS, PANELS, forecast, parameters, scores
from fit import PARAMS, PATIENCE, ROUNDS

METHODS = ("mean7", "poisson", "nb2", "lightgbm")
METRICS = ("brier", "nll", "mae", "wape")


@njit(cache=True)
def cases(q, first, lo, hi):
    capacity = len(first)*(hi-lo)
    keys = np.empty(capacity, np.int64)
    labels = np.empty(capacity, np.int32)
    k = 0
    for j, f in enumerate(first):
        for t in range(max(lo, f+7), hi):
            keys[k] = pack(*features(q[j], t, f))
            labels[k] = q[j, t]
            k += 1
    return keys[:k], labels[:k]


@njit(cache=True)
def matrix(keys, center, scale):
    x = np.empty((len(keys), 12), np.float32)
    for i, key in enumerate(keys):
        ft = unpack(key)
        vals = numbers(*ft)
        for j in range(6):
            x[i, j] = (vals[j]-center[j])/scale[j]
            x[i, j+6] = ft[6] == j+1
    return x


@njit(cache=True)
def accumulate(keys, labels, means, coef, dispersions, sums, counts):
    buf = np.empty(29)
    for i, key in enumerate(keys):
        ft = unpack(key)
        y = labels[i]
        ref = forecast(ft, coef)
        panels = 1 + int(ft[1] > 0)
        for p in range(panels):
            counts[p, 0] += 1
            counts[p, 1] += y
        for m in range(4):
            mu = ref[m] if m < 3 else means[i]
            scores(y, mu, dispersions[m], buf)
            for p in range(panels):
                for k in range(3):
                    sums[p, m, k] += buf[k]


def summarize(sums, counts, ref):
    assert np.isfinite(sums).all()
    out = {}
    for p, name in enumerate(PANELS):
        n, units = map(int, counts[p])
        assert n == ref[name]["article_days"] and units == ref[name]["units"]
        stats = dict(article_days=n, units=units)
        for m, method in enumerate(METHODS):
            brier, nll, ae = sums[p, m]
            values = [brier/n, nll/n, ae/n, ae/units]
            if method != "lightgbm":
                expected = [ref[name][method][metric] for metric in METRICS]
                np.testing.assert_allclose(values, expected, atol=1e-10, rtol=0)
            stats[method] = dict(zip(METRICS, map(float, values)))
        out[name] = stats
    return out


def booster(fold):
    path = WORK / f"fold-{fold['fold']}.txt"
    info = read(path.with_suffix(".json"))
    assert info["fold"] == fold["fold"] and info["model_sha256"] == digest(path)
    model = lgb.Booster(model_file=str(path))
    assert model.feature_name() == COLUMNS and model.current_iteration() == info["best_iteration"]
    return model, info


def evaluate(q, first, fold):
    model, info = booster(fold)
    coef, nb_alpha = parameters(fold)
    dispersions = np.array([0., 0., nb_alpha, info["validation"]["alpha"]])
    counts = np.zeros((2, 2), np.int64)
    sums = np.zeros((2, 4, 3))
    center, scale = np.array(fold["mean"]), np.array(fold["scale"])
    for j in range(0, len(q), 8192):
        sl = slice(j, j+8192)
        keys, y = cases(q[sl], first[sl], *fold["test_indices"])
        if not len(keys):
            continue
        # Reuse predictions for equal inputs only. Score every original label.
        unique, idx = np.unique(keys, return_inverse=True)
        mu = model.predict(matrix(unique, center, scale), num_threads=4)
        assert np.isfinite(mu).all() and (mu > 0).all()
        accumulate(keys, y, mu[idx], coef, dispersions, sums, counts)
    assert counts[0, 0] == fold["test"][2]
    return sums, counts, info


def run():
    assert __debug__
    q, first = panel()
    archived = read(BASE / "results.json")
    assert tuple(archived["stocks"]) == STOCKS
    source = read(BASE / "source.json")
    data = read(BASE / "data.json")
    libraries = {k: version(k) for k in ("numpy", "scipy", "numba", "lightgbm")}
    result = dict(python=platform.python_version(), libraries=libraries,
                  dataset=source["dataset"], revision=source["revision"],
                  matrix_sha256=data["matrix_sha256"], rows=data["rows"], days=data["days"],
                  columns=COLUMNS, params=PARAMS, max_rounds=ROUNDS, patience=PATIENCE,
                  stocks=STOCKS, folds=[])
    total = np.zeros((2, 4, 3))
    observations = np.zeros((2, 2), np.int64)
    for fold in folds():
        ref = next(f for f in archived["folds"] if f["fold"] == fold["fold"])
        assert ref["test"] == fold["test"]
        sums, counts, info = evaluate(q, first, fold)
        stats = summarize(sums, counts, ref)
        total += sums
        observations += counts
        ranges = {k: fold[k] for k in ("train", "validation", "test")}
        result["folds"].append(dict(split=ranges, fit=info, **stats))
        print(fold["test"], stats["all"]["lightgbm"], flush=True)
    assert observations[0, 0] == 20859823
    result["pooled"] = summarize(total, observations, archived["pooled"])
    print(result["pooled"], flush=True)
    write(HERE / "comparison.json", result)


if __name__ == "__main__":
    run()
