"""Train independently on expanding windows. Never load any test targets here."""
import gc
import sys
import subprocess

from experiment import BASE, WORK, SOURCE, digest, folds, np, panel, read, verify, write

PARAMS = dict(objective="poisson", metric="poisson", learning_rate=0.1, num_leaves=31,
              max_delta_step=2.0, min_data_in_leaf=100, max_bin=255,
              bin_construct_sample_cnt=5000000, feature_fraction=1.0, bagging_fraction=1.0,
              bagging_freq=0, seed=42, deterministic=True, force_col_wise=True,
              num_threads=4, verbosity=-1)
ROUNDS, PATIENCE = 240, 25


def prepare(fold):
    from design import COLUMNS, aggregate
    assert COLUMNS == read(BASE / "models.json")["columns"]
    q, first = panel()
    lo = fold["test_indices"][0]
    counts = {}
    for key, start, end in (("train", 0, lo-28), ("validation", lo-28, lo)):
        x, v, hist = aggregate(q, first, start, end, key == "train")
        assert hist.sum() == fold[key][2] and (v[:, 1] > 0).all()
        assert len(x) <= PARAMS["bin_construct_sample_cnt"]
        # Check training moments against the archived fit before using its scaling.
        mat = np.lib.format.open_memmap(WORK / (key+".npy"), mode="w+", dtype="float32",
                                        shape=(len(x), len(COLUMNS)))
        for i in range(6):
            x[:, i] -= fold["mean"][i]
            x[:, i] /= fold["scale"][i]
            if key == "train":
                w = v[:, 1]
                # The archived BLAS dot and NumPy's weighted reduction differ in summation order.
                np.testing.assert_allclose(np.average(x[:, i], weights=w), 0., atol=1e-9)
                np.testing.assert_allclose(np.average(x[:, i]**2, weights=w), 1., atol=1e-9, rtol=0)
                del w
            mat[:, i] = x[:, i]
            mat[:, i+6] = v[:, 0] == i+1
        np.savez(WORK / (key+".npz"), count=v[:, 1], sales=v[:, 2], hist=hist)
        counts[key] = dict(rows=int(hist.sum()), groups=len(x), units=int(v[:, 2].sum()))
        print(key, counts[key], flush=True)
        del x, v, hist, mat
    write(WORK / "groups.json", counts)


def calibrate(mu, val):
    # The log-factorial and gamma terms need the actual label histogram.
    from scipy.optimize import minimize_scalar
    from scipy.special import gammaln
    w, y, hist = (val[name].astype(float) for name in ("count", "sales", "hist"))
    assert np.isfinite(mu).all() and (mu > 0).all()
    labels = np.arange(len(hist))
    constant = hist @ gammaln(labels+1) - y @ np.log(mu)
    poisson = (constant + w @ mu)/w.sum()

    def nll(log_alpha):
        alpha = np.exp(log_alpha)
        r = 1/alpha
        loss = constant - hist @ (gammaln(labels+r)-gammaln(r)) - y.sum()*log_alpha
        return (loss + (y+w*r) @ np.log1p(alpha*mu))/w.sum()

    result = minimize_scalar(nll, bounds=(-12., 5.), method="bounded", options={"xatol": 1e-7})
    assert result.success and np.isfinite(result.fun)
    alpha, best = (np.exp(result.x), result.fun) if result.fun < poisson else (0., poisson)
    return dict(alpha=float(alpha), poisson_nll=float(poisson), calibrated_nll=float(best))


def fit(fold):
    import lightgbm as lgb
    from scipy.special import gammaln
    columns = read(BASE / "models.json")["columns"]

    def dataset(key, ref=None):
        x = np.load(WORK / (key+".npy"), mmap_mode="r")
        with np.load(WORK / (key+".npz")) as v:
            w = v["count"]
            return lgb.Dataset(x, label=v["sales"]/w, weight=w, reference=ref,
                               feature_name=columns, params=PARAMS).construct()

    tr = dataset("train")
    va = dataset("validation", tr)
    history = {}
    model = lgb.train(PARAMS, tr, num_boost_round=ROUNDS, valid_sets=[va],
                      callbacks=[lgb.early_stopping(PATIENCE), lgb.log_evaluation(40),
                                 lgb.record_evaluation(history)])
    curves = history["valid_0"]["poisson"]
    assert model.best_iteration == int(np.argmin(curves))+1
    del tr, va
    gc.collect()
    target = WORK / f"fold-{fold['fold']}.txt"
    model.save_model(str(target))
    mu = model.predict(np.load(WORK / "validation.npy", mmap_mode="r"), num_threads=4)
    with np.load(WORK / "validation.npz") as val:
        calibration = calibrate(mu, val)
        h = val["hist"]
        np.testing.assert_allclose(min(curves) + h @ gammaln(np.arange(len(h))+1)/h.sum(),
                                   calibration["poisson_nll"], atol=1e-7, rtol=0)
    result = dict(fold=fold["fold"], groups=read(WORK / "groups.json"),
                  best_iteration=model.best_iteration, iterations_run=len(curves),
                  validation=calibration, model_sha256=digest(target))
    print(result, flush=True)
    write(target.with_suffix(".json"), result)


def run():
    assert __debug__, "Run without -O"
    WORK.mkdir(exist_ok=True, parents=True)
    verify()
    for i, fold in enumerate(folds()):
        print("Test period", fold["test"], flush=True)
        for stage in ("prepare", "fit"):
            subprocess.run([sys.executable, "-B", "-u", __file__, stage, str(i)], check=True)


if __name__ == "__main__":
    if len(sys.argv) == 1:
        run()
    else:
        {"prepare": prepare, "fit": fit}[sys.argv[1]](folds()[int(sys.argv[2])])
