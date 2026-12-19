"""Chỉ số AI-01 (TASK T03) và khoảng tin cậy theo cụm."""
from __future__ import annotations

import numpy as np

from .model import neg_log_score, quantiles


def summarize(y: np.ndarray, mu: np.ndarray) -> dict:
    q = quantiles(mu)
    n = len(y)
    err = mu - y
    return {
        "n": int(n),
        "nll": float(neg_log_score(y, mu).mean()),
        "mae": float(np.abs(err).mean()),
        "wape": float(np.abs(err).sum() / y.sum()) if y.sum() > 0 else None,
        "bias": float(err.mean()),
        "mean_y": float(y.mean()),
        "coverage_p10_p90": float(((y >= q[0.1]) & (y <= q[0.9])).mean()),
        "share_y_lt_p90": float((y < q[0.9]).mean()),
        "share_y_le_p90": float((y <= q[0.9]).mean()),
        "mean_width_p90_p10": float((q[0.9] - q[0.1]).mean()),
    }


def cluster_bootstrap_diff(diff: np.ndarray, cluster: np.ndarray, draws: int = 2000, seed: int = 20261213) -> dict:
    """Khoảng 95% của trung bình `diff` (ML − Mean7) khi lấy lại mẫu theo cụm (sản phẩm)."""
    ids, inv = np.unique(cluster, return_inverse=True)
    sums = np.bincount(inv, weights=diff, minlength=len(ids))
    cnts = np.bincount(inv, minlength=len(ids)).astype(float)
    rng = np.random.default_rng(seed)
    pick = rng.integers(0, len(ids), size=(draws, len(ids)))
    est = sums[pick].sum(axis=1) / cnts[pick].sum(axis=1)
    lo, hi = np.percentile(est, [2.5, 97.5])
    return {"mean": float(diff.mean()), "ci95": [float(lo), float(hi)], "clusters": int(len(ids)), "draws": draws, "seed": seed}
