"""Compare the exported v1 model to the last evaluated fold on every eligible SKU-day."""
import sys

from export import HERE, SOURCE, STUDY, TARGET, LgbmModel, np, read, reference, sha, write

sys.path[:0] = [str(STUDY / "feature_ablation"), str(STUDY / "lightgbm_walk")]
from experiment import panel, SOURCE as CACHE
from extended import group, raw
from numba import njit
import lightgbm as lgb


@njit
def inputs(q, first, locations):
    x = np.empty((len(locations), 22), dtype=np.float64)
    for i, code in enumerate(locations):
        j, t = divmod(code, q.shape[1])
        raw(q[j], t, first[j], x[i])
    return x


def verify():
    assert __debug__
    fold, fitted = reference()
    orig = lgb.Booster(model_file=str(SOURCE))
    model = LgbmModel.load(TARGET)
    assert sha(CACHE / "q.npy") == read(STUDY / "data.json")["matrix_sha256"]
    q, first = panel()
    expected = read(STUDY / "model22_significance/forecast_periods.json")["jul_sep"]["all"]["lgb22"]
    lo, hi = fold["test_indices"]
    days, units, n_groups, error, max_diff = 0, 0, 0, 0., 0.
    for a in range(lo, hi, 14):
        b = min(hi, a+14)
        rev = np.full((len(first), b-a), -1, np.int32)
        loc, w, sales, _ = group(q, first, a, b, 21, rev)
        assert w.sum() == (rev >= 0).sum() and sales.sum() == q[:, a:b][rev>=0].sum()
        mus = []
        for s in range(0, len(loc), 32768):
            x = inputs(q, first, loc[s:s+32768])
            assert np.isfinite(x).all()
            mu = model.predict(x)
            x[:, :6] = (x[:, :6]-fold["mean"])/fold["scale"]
            ref = orig.predict(x.astype(np.float32), num_threads=3)
            max_diff = max(max_diff, float(np.max(abs(mu-ref))))
            np.testing.assert_array_equal(mu, ref)
            np.testing.assert_allclose(model.dispersion("lgbm", mu), fitted["validation"]["alpha"],
                                       rtol=1e-14, atol=0.)
            mus.append(mu)
        mu = np.concatenate(mus)
        use = rev>=0
        error += float(np.abs(q[:, a:b][use]-mu[rev[use]]).sum())
        days += int(w.sum())
        units += int(sales.sum())
        n_groups += len(w)
        print(b, "rows", days, "max difference", max_diff, flush=True)
    assert days == expected["article_days"] == fold["test"][2] and units == expected["units"]
    np.testing.assert_allclose([error/days, error/units], [expected["mae"], expected["wape"]],
                               rtol=0, atol=1e-10)
    write(HERE/"parity.json", dict(source=sha(SOURCE), exported=sha(TARGET),
           metadata=sha(TARGET.with_suffix(".json")), matrix=sha(CACHE/"q.npy"),
           test=fold["test"], units=units, sku_days=days, groups_in_14d_batches=n_groups,
           max_abs_mu_difference=max_diff, mae=error/days, wape=error/units,
           alpha=fitted["validation"]["alpha"], lightgbm=lgb.__version__))


if __name__ == "__main__":
    verify()
