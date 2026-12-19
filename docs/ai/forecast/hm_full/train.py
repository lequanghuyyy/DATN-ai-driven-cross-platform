"""Fit both global count regressions with the full likelihood, including all zeros."""
import json
import platform
import time
from datetime import date, timedelta

from design import CACHE, OUT, COLUMNS, aggregate, loss_parts, np
import numba
import scipy
from scipy.special import gammaln, digamma
from scipy.optimize import minimize
from threadpoolctl import threadpool_limits

BASE = date(2018, 9, 20)
PENALTIES = (0.0001, 0.001, 0.01, 0.1, 1.0)


def day(i):
    return str(BASE + timedelta(days=int(i)))


def standardize(train, val):
    x, v, _ = train
    w = v[:,1].astype(float)
    w /= w.sum()
    mean, std = [], []
    for i in range(6):
        m = float(x[:,i] @ w)
        x[:,i] -= m
        sd = float(np.sqrt((x[:,i]**2) @ w)) or 1.
        x[:,i] /= sd
        val[0][:,i] -= m
        val[0][:,i] /= sd
        mean.append(m)
        std.append(sd)
    return mean, std


def objective(theta, data, penalty):
    x, v, hist = data
    nb = len(theta) == 14
    z = loss_parts(theta, x, v, nb)
    ys = np.arange(len(hist))
    # The only remaining terms are functions of y alone or of y and dispersion.
    z[14] += gammaln(ys+1) @ hist
    if nb:
        r = np.exp(-theta[13])
        z[14] -= (gammaln(ys+r)-gammaln(r)) @ hist
        z[13] += r * ((digamma(ys+r)-digamma(r)) @ hist)
    z /= hist.sum()
    z[:12] += penalty * theta[:12]
    z[14] += 0.5 * penalty * (theta[:12] @ theta[:12])
    return z[14], z[:len(theta)]


def solve(train, val, initial, family):
    best, best_val, path = None, np.inf, []
    nb = family == "nb2"
    bounds = [(None, None)]*13 + ([(-12., 5.)] if nb else [])
    for penalty in PENALTIES:
        res = minimize(objective, initial, args=(train, penalty), jac=True, method="L-BFGS-B",
                       bounds=bounds, options={"ftol": 1e-13, "gtol": 1e-8, "maxiter": 1000})
        gradient = float(np.max(np.abs(res.jac)))
        if not res.success or not np.isfinite(res.fun) or gradient > 1e-5:
            raise ValueError((family, penalty, res.message, res.fun, gradient))
        score = float(objective(res.x, val, 0.0)[0])
        assert np.isfinite(score)
        path.append(dict(l2=penalty, iterations=int(res.nit), max_abs_grad=gradient, val_nll=score))
        if score < best_val - 1e-12:
            best_val = score
            best = dict(l2=penalty, coef=res.x[:12].tolist(), intercept=float(res.x[12]),
                        dispersion=float(np.exp(res.x[13])) if nb else 0.)
        initial = res.x
    print(family, "l2", best["l2"], "alpha", best["dispersion"], "val", best_val, flush=True)
    return dict(**best, search=path)


def fit_fold(q, first, fold):
    start = time.time()
    hi = q.shape[1]-56*fold
    lo = hi-56
    mid = lo-28
    tr = aggregate(q, first, 0, mid, True)
    va = aggregate(q, first, mid, lo, False)
    mean, scale = standardize(tr, va)
    print("fold", fold, "train rows", tr[2].sum(), "unique X", len(tr[0]),
          "validation", va[2].sum(), "time", round(time.time()-start, 1), flush=True)
    initial = np.r_[np.zeros(12), np.log(tr[1][:,2].sum()/tr[2].sum())]
    pois = solve(tr, va, initial, "poisson")
    nb = solve(tr, va, np.r_[pois["coef"], pois["intercept"], np.log(.5)], "nb2")
    print("Finished training", fold, round(time.time()-start,1), "seconds", flush=True)
    return dict(fold=fold, train=[day(7), day(mid-1), int(tr[2].sum())],
                validation=[day(mid), day(lo-1), int(va[2].sum())],
                test=[day(lo), day(hi-1), int(np.maximum(0, hi-np.maximum(lo,first+7)).sum())],
                test_indices=[lo, hi], training_articles=int((first+7 < mid).sum()),
                validation_articles=int((first+7 < lo).sum()), test_articles=int((first+7 < hi).sum()),
                mean=mean, scale=scale, poisson=pois, nb2=nb)


def run():
    q = np.load(CACHE / "q.npy", mmap_mode="r")
    first = np.load(CACHE / "meta.npz")["first"]
    result = dict(python=platform.python_version(), scipy=scipy.__version__, numpy=np.__version__,
                  numba=numba.__version__, columns=COLUMNS, link="log", numeric_columns_scaled=6,
                  matrix_sha256=json.loads((OUT/"data.json").read_text())["matrix_sha256"], folds=[])
    for fold in range(4):
        result["folds"].append(fit_fold(q, first, fold))
        (OUT / "models.json").write_text(json.dumps(result, indent=2, allow_nan=False)+"\n")


if __name__ == "__main__":
    with threadpool_limits(limits=1, user_api="blas"):
        run()
