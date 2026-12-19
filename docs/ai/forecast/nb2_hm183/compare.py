"""Reproduce the AI-01 comparison using the pinned research code in local Git."""
import hashlib
import json
import subprocess
import sys
from dataclasses import asdict
from importlib.metadata import version
from pathlib import Path
from tempfile import TemporaryDirectory

import numpy as np
from scipy.stats import poisson
from threadpoolctl import threadpool_limits

from negative_binomial import NB2, check_gradient, fit

OUT = Path(__file__).resolve().parent
ROOT = OUT.parents[3]
LOCAL = ROOT / "apps/ai/results/ai01_hm183_nb2"
REF = "f863c06fd635435f56ab44bfe6c152964a35ea1b"
SALES_HASH = "bb87bef017dda9cd0b61e038bf5c557b224a984fccecc5651c59fa9f110818cc"
STOCKS = np.array([1, 2, 3, 5, 10, 12])
VAL, TEST = 28, 56


def load_source(tmp):
    # Only the snapshot's forecast utilities. No need to change branches or start a service.
    package = Path(tmp) / "sku24h"
    package.mkdir()
    for name in ("__init__", "data", "features", "model", "metrics", "run_hm"):
        spec = f"{REF}:apps/ai/forecast/sku24h/{name}.py"
        code = subprocess.check_output(["git", "show", spec], cwd=ROOT)
        (package / f"{name}.py").write_bytes(code)
    sys.path.insert(0, tmp)


def write_json(path, obj):
    path.write_text(json.dumps(obj, indent=2, allow_nan=False) + "\n", encoding="utf-8")


def select_models(tr, va):
    from sku24h.features import NUMERIC
    from sku24h.model import ALPHAS, select_alpha
    from sku24h.run_hm import matrices

    x, y = matrices(tr)
    vx, vy = matrices(va)
    pois, table = select_alpha(x, y, vx, vy)
    candidates = []
    for penalty in ALPHAS:
        model, checks = fit(x, y, len(NUMERIC), penalty, pois)
        nll = float(-model.distribution(vx).logpmf(vy).mean())
        if not np.isfinite(nll):
            raise ValueError("Invalid validation score")
        candidates.append((model, dict(l2=penalty, dispersion=model.dispersion,
                                       val_nll=nll, **checks)))
    nb = min(candidates, key=lambda item: (item[1]["val_nll"], item[0].l2))[0]
    return pois, nb, {"poisson": table, "nb2": [c[1] for c in candidates]}


def evaluate(te, panel, pois, nb):
    from sku24h.features import mean7_baseline
    from sku24h.run_hm import matrices

    x, y = matrices(te)
    pred = te[["y"]].rename(columns={"y": "observed_units"}).copy()
    pred["sku"] = panel.skus[te.j.to_numpy()]
    pred["date"] = panel.dates[te.t.to_numpy()].strftime("%Y-%m-%d")
    pred["product"] = panel.product[te.j.to_numpy()]
    models = {"mean7": mean7_baseline(te.sum7.to_numpy()),
              "poisson": pois.predict(x), "nb2": nb.predict(x)}
    for name, mu in models.items():
        law = nb.distribution(x) if name == "nb2" else poisson(mu)
        np.testing.assert_allclose(law.mean(), mu, rtol=1e-10, atol=1e-11)
        prob = law.sf(STOCKS[:, None] - 1).T
        if not np.isfinite(prob).all() or np.any(np.diff(prob, axis=1) > 1e-12):
            raise ValueError("Invalid survival probabilities")
        pred[f"{name}_mu"] = mu
        pred[f"{name}_mae"] = np.abs(y - mu)
        pred[f"{name}_nll"] = -law.logpmf(y)
        pred[f"{name}_brier"] = np.mean((prob - (y[:, None] >= STOCKS)) ** 2, axis=1)
        for j, s in enumerate(STOCKS):
            pred[f"{name}_p_ge_{s}"] = prob[:, j]
    # Secondary checks only. The original Mean7 baseline and main scores stay fixed.
    pred["plain7_mu"] = te.sum7.to_numpy() / 7.0
    return pred


def sensitivity(pred):
    """Check the impact of Mean7 smoothing and the NB2 distribution separately."""
    from sku24h.metrics import cluster_bootstrap_diff

    y = pred.observed_units.to_numpy()
    out = {}
    for column in ("plain7_mu", "nb2_mu"):
        mu = pred[column].to_numpy()
        probs = poisson.sf(STOCKS - 1, mu[:, None])
        impossible = int(((mu == 0) & (y > 0)).sum())
        errors = {"mae": np.abs(y - mu),
                  "brier": np.mean((probs - (y[:, None] >= STOCKS)) ** 2, axis=1)}
        if not impossible:
            errors["nll"] = -poisson.logpmf(y, mu)
        out[column + "_poisson"] = {
            "nll": None, "positive_sales_with_zero_mean": impossible,
            **{metric: float(vals.mean()) for metric, vals in errors.items()},
            "wape": float(errors["mae"].sum() / y.sum()) if y.sum() else None,
            "nb2_minus_diagnostic": {
                metric: cluster_bootstrap_diff(pred[f"nb2_{metric}"].to_numpy() - vals,
                                               pred["product"].to_numpy())
                for metric, vals in errors.items() if metric != "mae" or column == "plain7_mu"
            },
        }
    return out


def summarize(pred, details=False):
    from sku24h.metrics import cluster_bootstrap_diff

    y = pred.observed_units.to_numpy()
    out = {"sku_days": len(y), "skus": int(pred.sku.nunique()),
           "observed_units": int(y.sum()), "zero_fraction": float(np.mean(y == 0))}
    for name in ("mean7", "poisson", "nb2"):
        stats = {key: float(pred[f"{name}_{key}"].mean()) for key in ("nll", "brier", "mae")}
        stats["wape"] = stats["mae"] / float(y.mean()) if y.sum() else None
        stats["bias"] = float(pred[f"{name}_mu"].mean() - y.mean())
        if details:
            stats["by_hypothetical_stock"] = {}
            for s in STOCKS:
                p = pred[f"{name}_p_ge_{s}"].to_numpy()
                hit = y >= s
                stats["by_hypothetical_stock"][str(s)] = {
                    "hit_count": int(hit.sum()), "expected_hits": float(p.sum()),
                    "brier": float(np.mean((p - hit)**2)),
                    "split": int((p > .10).sum()), "split_hits": int(((p > .10) & hit).sum()),
                    "reopen": int((p < .01).sum()), "reopen_hits": int(((p < .01) & hit).sum())}
        out[name] = stats
    for other in ("mean7", "poisson"):
        out[f"nb2_minus_{other}"] = {
            m: cluster_bootstrap_diff((pred[f"nb2_{m}"] - pred[f"{other}_{m}"]).to_numpy(),
                                      pred["product"].to_numpy())
            for m in ("nll", "brier", "mae")
        }
    out["sensitivity"] = sensitivity(pred)
    return out


def run():
    import pandas as pd
    from sku24h.data import load_hm
    from sku24h.features import COLUMNS, MIN_PERIODS, build_rows
    from sku24h.run_hm import matrices

    check_gradient()
    hm = ROOT / "octoflow_hm_products/octoflow_hm_products"
    panel = load_hm(hm)
    if panel.data_sha256 != SALES_HASH or len(panel.skus) != 183:
        raise ValueError("Expected the local H&M 183 data snapshot")
    result = {
        "evidence": "exploratory H&M sales, no simulated oversells",
        "ref": REF, "sales_sha256": SALES_HASH,
        "variants_sha256": hashlib.sha256((hm / "du_lieu_ban_hang/variants.csv").read_bytes()).hexdigest(),
        "python": sys.version.split()[0],
        "packages": {key: version(key) for key in ("numpy", "pandas", "scipy", "scikit-learn", "threadpoolctl")},
        "stocks": STOCKS.tolist(), "folds": [],
    }
    # Each row uses only the history strictly before that origin. Split targets by date.
    all_rows = build_rows(panel.Q, panel.first, panel.dates, list(range(MIN_PERIODS, panel.n_days)))
    def date_at(t):
        return str(panel.dates[t].date())
    predictions = []
    for fold in range(4):
        end = panel.n_days - fold * TEST
        start = end - TEST
        split = start - VAL
        tr = all_rows[all_rows.t < split]
        va = all_rows[(all_rows.t >= split) & (all_rows.t < start)]
        te = all_rows[(all_rows.t >= start) & (all_rows.t < end)]
        if not tr.t.max() < va.t.min() <= va.t.max() < te.t.min():
            raise ValueError("Overlapping targets")
        print("Fitting", fold, date_at(start), date_at(end - 1), len(tr), len(va), len(te), flush=True)
        pois, nb, validation = select_models(tr, va)
        pred = evaluate(te, panel, pois, nb)
        pred["fold"] = fold
        predictions.append(pred)
        entry = {
            "fold": fold, "train": [date_at(tr.t.min()), date_at(split - 1), len(tr)],
            "validation": [date_at(split), date_at(start - 1), len(va)],
            "test": [date_at(start), date_at(end - 1), len(te)], "search": validation,
            "poisson_l2": pois.alpha, "nb2_l2": nb.l2, "dispersion": nb.dispersion,
            "metrics": summarize(pred, details=(fold == 0)),
        }
        result["folds"].append(entry)
        if fold == 0:
            previous = OUT.parent / "ket_qua_ai01_hm183.json"
            if previous.is_file():
                prev = json.loads(previous.read_text(encoding="utf-8"))
                for method in ("poisson", "mean7"):
                    for metric in ("brier", "nll", "mae", "wape"):
                        np.testing.assert_allclose(entry["metrics"][method][metric],
                                                   prev[method][metric], rtol=0, atol=1e-8)
            artifact = {"family": "NB2", "link": "log", "variance": "mu + dispersion * mu**2",
                        "columns": COLUMNS, "feature_ref": REF, "evidence": "exploratory_hm183",
                        "train": entry["train"], "validation": entry["validation"],
                        "sales_sha256": SALES_HASH, "params": asdict(nb)}
            # Check the JSON round-trip on all main test observations.
            restored = NB2(**json.loads(json.dumps(artifact))["params"])
            np.testing.assert_array_equal(restored.predict(matrices(te)[0]), pred.nb2_mu.to_numpy())
        print("dispersion", nb.dispersion, "test scores", flush=True)
        for name in ("mean7", "poisson", "nb2"):
            print(name, {k: round(v, 7) for k, v in entry["metrics"][name].items()
                         if isinstance(v, float)}, flush=True)
    combined = pd.concat(predictions, ignore_index=True)
    if combined.duplicated(["date", "sku"]).any():
        raise ValueError("Repeated test observation")
    result["pooled_four_folds"] = summarize(combined)
    LOCAL.mkdir(parents=True, exist_ok=True)
    combined.to_csv(LOCAL / "predictions.csv", index=False, lineterminator="\n")
    write_json(OUT / "model_nb2.json", artifact)
    write_json(OUT / "results.json", result)


if __name__ == "__main__":
    with TemporaryDirectory() as tmp, threadpool_limits(limits=1):
        load_source(tmp)
        run()
