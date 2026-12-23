"""NB2, log link and one dispersion parameter. Penalize slopes only."""
from dataclasses import dataclass

import numpy as np
from scipy.optimize import minimize
from scipy.special import digamma, gammaln
from scipy.stats import nbinom


@dataclass
class NB2:
    mean: list[float]
    scale: list[float]
    coef: list[float]
    intercept: float
    dispersion: float
    l2: float

    def predict(self, x):
        z = (x - np.asarray(self.mean)) / np.asarray(self.scale)
        return np.exp(z @ np.asarray(self.coef) + self.intercept)

    def distribution(self, x):
        mu = self.predict(x)
        return nbinom(1 / self.dispersion, 1 / (1 + self.dispersion * mu))


def objective(params, x, y, l2):
    """Mean negative log likelihood with analytic gradient in (beta, b, log alpha)."""
    beta, intercept, log_alpha = params[:-2], params[-2], params[-1]
    r = np.exp(-log_alpha)
    eta = x @ beta + intercept
    log_denom = np.logaddexp(0, eta + log_alpha)
    # NB2 variance = mu + alpha * mu**2, r = 1 / alpha.
    loglik = (gammaln(y + r) - gammaln(r) - gammaln(1 + y)
              + y * (eta + log_alpha) - (y + r) * log_denom)
    loss = -loglik.mean() + 0.5 * l2 * (beta @ beta)
    d_eta = np.exp(eta - log_denom) - y * np.exp(-log_denom)
    d_log_alpha = r * (digamma(y + r) - digamma(r) - log_denom) + d_eta
    gradient = np.r_[x.T @ d_eta / len(y) + l2 * beta, d_eta.mean(), d_log_alpha.mean()]
    return loss, gradient


def fit(x, y, n_numeric, l2, warm):
    """Use training data only. Match the numeric scaling of the Poisson reference."""
    avg, scale = np.zeros(x.shape[1]), np.ones(x.shape[1])
    avg[:n_numeric] = x[:, :n_numeric].mean(axis=0)
    scale[:n_numeric] = x[:, :n_numeric].std(axis=0)
    scale[scale == 0] = 1
    z = np.ascontiguousarray((x - avg) / scale)
    # Two initializations to check stability, both chosen without test results.
    starts = [np.r_[warm.coef, warm.intercept, np.log(0.1)],
              np.r_[np.zeros(x.shape[1]), np.log(y.mean()), 0.0]]
    runs = []
    for start in starts:
        opt = minimize(objective, start, args=(z, y, l2), method="L-BFGS-B", jac=True,
                       bounds=[(None, None)] * (len(start) - 1) + [(-12.0, 5.0)],
                       options={"maxiter": 1000, "ftol": 1e-13, "gtol": 1e-8})
        if not opt.success or not np.isfinite(opt.fun) or np.max(np.abs(opt.jac)) > 1e-5:
            raise RuntimeError(f"NB2 did not converge: {opt.message} {opt.jac}")
        runs.append(opt)
    best = min(runs, key=lambda o: o.fun)
    pars = best.x
    model = NB2(avg.tolist(), scale.tolist(), pars[:-2].tolist(), float(pars[-2]),
                float(np.exp(pars[-1])), float(l2))
    # Check our training criterion against a separate likelihood implementation.
    alt = -model.distribution(x).logpmf(y).mean() + 0.5 * l2 * (pars[:-2] @ pars[:-2])
    np.testing.assert_allclose(best.fun, alt, atol=1e-9, rtol=0)
    checks = {"iterations": [int(o.nit) for o in runs],
              "start_loss_gap": float(abs(runs[0].fun - runs[1].fun)),
              "max_abs_gradient": float(np.max(np.abs(best.jac)))}
    return model, checks


def check_gradient():
    rng = np.random.default_rng(20261213)
    x = rng.normal(size=(12, 3))
    y = np.array([0, 1, 0, 0, 3, 2, 13, 4, 2, 7, 1, 31], dtype=float)
    for dispersion in (.05, .5, 2.0):
        p = np.r_[.2, -.3, .9, .6, np.log(dispersion)]
        def reference(v):
            k = np.exp(-v[-1])
            mu = np.exp(x @ v[:-2] + v[-2])
            return -nbinom.logpmf(y, k, k / (k + mu)).mean() + .05 * (v[:-2] @ v[:-2])
        eps = 1e-5
        numerical = [(reference(p + h) - reference(p - h)) / (2 * eps)
                     for h in eps * np.eye(len(p))]
        val, grad = objective(p, x, y, .1)
        np.testing.assert_allclose(val, reference(p), atol=1e-10, rtol=0)
        np.testing.assert_allclose(grad, numerical, atol=1e-7, rtol=0)


if __name__ == "__main__":
    check_gradient()
    print("NB2 objective and gradient checks passed.")
