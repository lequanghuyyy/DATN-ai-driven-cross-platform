"""Phát hiện sóng đơn theo từng biến thể: kiểm Poisson (baseline thống kê), luật cứng, Isolation Forest.

Điểm bất thường là điểm xếp hạng, không phải xác suất. Cảnh báo cần 2 bước 10 giây liên tiếp (cùng biến thể) vượt ngưỡng.
"""
from __future__ import annotations

import numpy as np
from scipy.stats import poisson
from sklearn.ensemble import IsolationForest

BIN = 10
EPS = 1e-4
FEATURES = ["lc30", "lc120", "lc600", "lr120", "lr600", "share", "accel"]


def windows(stream: dict):
    """Đặc trưng tại các bước 10 giây mà biến thể có hoạt động trong 10 phút gần nhất. Trả về (X, meta) với meta = mảng cấu trúc (variant, bin, t_end, c60, c120)."""
    t, v = stream["t"], stream["v"]
    lam = stream["lam_hat"]
    n_bins = int(np.ceil(10800 / BIN))
    rows, metas = [], []
    for var in np.unique(v):
        ts = t[v == var]
        bins = np.unique(((ts[:, None] // BIN).astype(int) + np.arange(0, 61)[None, :]).ravel())
        bins = bins[bins < n_bins]
        te = (bins + 1) * BIN
        cnt = lambda w: np.searchsorted(ts, te, "right") - np.searchsorted(ts, te - w, "right")
        c30, c60, c120, c600 = cnt(30), cnt(60), cnt(120), cnt(600)
        tot120 = np.searchsorted(t, te, "right") - np.searchsorted(t, te - 120, "right")
        lr120 = np.log((c120 / 120.0 + EPS) / (lam[var] + EPS))
        lr600 = np.log((c600 / 600.0 + EPS) / (lam[var] + EPS))
        accel = (c30 / 30.0 - (c600 - c30) / 570.0) * 60.0
        rows.append(np.column_stack([np.log1p(c30), np.log1p(c120), np.log1p(c600), lr120, lr600, c120 / np.maximum(tot120, 1), accel]))
        metas.append(np.column_stack([np.full(len(bins), var), bins, te, c60, c120]))
    if not rows:
        return np.empty((0, len(FEATURES))), np.empty((0, 5))
    return np.vstack(rows), np.vstack(metas)


class PoissonDetector:
    """Báo khi số đơn 2 phút gần nhất là rất hiếm so với tốc độ nền dự kiến: điểm = -log10 P(Poisson(λ̂·120 + 0,5) >= c120)."""
    name = "poisson"
    threshold = 6.0

    def fit(self, X, meta, stream=None):
        return self

    def score(self, X, meta, stream):
        lam = stream["lam_hat"][meta[:, 0].astype(int)]
        c120 = meta[:, 4]
        return -poisson.logsf(c120 - 1, lam * 120 + 0.5) / np.log(10)


class RuleDetector:
    """Luật cứng không dùng dự báo: >= 5 đơn của một biến thể trong 60 giây."""
    name = "rule"
    threshold = 1.0

    def fit(self, X, meta, stream=None):
        return self

    def score(self, X, meta, stream):
        return meta[:, 3] / 5.0


class ForestDetector:
    name = "iforest"

    def __init__(self, seed=0, trim=0.05):
        self.model = IsolationForest(n_estimators=300, max_samples=1024, random_state=seed, n_jobs=1)
        self.trim = trim

    def _z(self, X):
        return (X - self.center) / self.scale

    def fit(self, X, meta=None, stream=None):
        q = np.percentile(X, [1, 25, 50, 75, 99], axis=0)
        self.center = q[2]
        self.scale = np.maximum.reduce([q[3] - q[1], 0.1 * (q[4] - q[0]), 0.5 * X.std(axis=0), np.full(X.shape[1], 1e-3)])
        Z = self._z(X)
        self.model.fit(Z)
        if self.trim > 0:
            s = -self.model.score_samples(Z)
            self.model.fit(Z[s <= np.percentile(s, 100 * (1 - self.trim))])
        return self

    def score(self, X, meta=None, stream=None):
        return -self.model.score_samples(self._z(X))


def alarm_flags(score: np.ndarray, meta: np.ndarray, threshold: float, n: int = 2) -> np.ndarray:
    """Cờ báo: n bước liên tiếp (cùng biến thể, bin liền kề) cùng vượt ngưỡng; cờ đặt ở bước thứ n."""
    over = score >= threshold
    out = np.zeros(len(score), bool)
    order = np.lexsort((meta[:, 1], meta[:, 0]))
    run, pv, pb = 0, -1, -10
    for i in order:
        v, b = meta[i, 0], meta[i, 1]
        run = run + 1 if (over[i] and v == pv and b == pb + 1) else (1 if over[i] else 0)
        out[i] = run >= n
        pv, pb = v, b
    return out
