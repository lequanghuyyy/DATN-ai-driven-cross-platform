"""Hồi quy Poisson (liên kết log, hệ số dùng chung giữa các SKU) cho tổng số chiếc của một kỳ 24 giờ."""
from __future__ import annotations

import hashlib
import json
from dataclasses import dataclass
from pathlib import Path

import numpy as np
from scipy.stats import poisson
from sklearn.linear_model import PoissonRegressor

from . import SCHEMA_VERSION
from .features import COLUMNS, NUMERIC

ALPHAS = (0.0001, 0.001, 0.01, 0.1, 1.0)
MU_FLOOR = 1e-12  # cùng quy tắc sàn số học khi chấm điểm log


@dataclass
class PoissonModel:
    alpha: float
    mean: list[float]       # chuẩn hóa chỉ fit trên train, chỉ cho cột số
    scale: list[float]
    coef: list[float]
    intercept: float
    meta: dict
    sha256: str = ""

    def _x(self, X: np.ndarray) -> np.ndarray:
        X = np.array(X, dtype=float, copy=True)
        k = len(NUMERIC)
        X[:, :k] = (X[:, :k] - np.array(self.mean)) / np.array(self.scale)
        return X

    def predict(self, X: np.ndarray) -> np.ndarray:
        mu = np.exp(self._x(X) @ np.array(self.coef) + self.intercept)
        if not np.isfinite(mu).all() or (mu < 0).any():
            raise ValueError("dự báo không hợp lệ (NaN, vô hạn hoặc âm)")
        return mu

    def to_json(self) -> dict:
        return {"schema_version": SCHEMA_VERSION, "family": "poisson_log_link", "columns": COLUMNS, "alpha": self.alpha,
                "mean": self.mean, "scale": self.scale, "coef": self.coef, "intercept": self.intercept, "meta": self.meta}

    def save(self, path: Path) -> None:
        Path(path).write_text(json.dumps(self.to_json(), indent=1, ensure_ascii=False), encoding="utf-8")

    @staticmethod
    def load(path: Path) -> "PoissonModel":
        raw = Path(path).read_bytes()
        d = json.loads(raw)
        if d.get("schema_version") != SCHEMA_VERSION or d.get("columns") != COLUMNS:
            raise ValueError("artifact sai schema")
        return PoissonModel(d["alpha"], d["mean"], d["scale"], d["coef"], d["intercept"], d.get("meta", {}), hashlib.sha256(raw).hexdigest())


def neg_log_score(y: np.ndarray, mu: np.ndarray) -> np.ndarray:
    return -poisson.logpmf(y, np.maximum(mu, MU_FLOOR))


def fit(X: np.ndarray, y: np.ndarray, alpha: float, meta: dict | None = None) -> PoissonModel:
    k = len(NUMERIC)
    mean = X[:, :k].mean(axis=0)
    scale = X[:, :k].std(axis=0)
    scale[scale == 0] = 1.0
    Z = np.array(X, dtype=float, copy=True)
    Z[:, :k] = (Z[:, :k] - mean) / scale
    reg = PoissonRegressor(alpha=alpha, max_iter=2000, tol=1e-8).fit(Z, y)
    if reg.n_iter_ >= 2000:
        raise RuntimeError(f"alpha={alpha}: không hội tụ")
    return PoissonModel(alpha, mean.tolist(), scale.tolist(), reg.coef_.tolist(), float(reg.intercept_), meta or {})


def select_alpha(Xtr, ytr, Xva, yva) -> tuple[PoissonModel, list[dict]]:
    """Chọn hệ số điều chuẩn theo điểm log âm trung bình thấp nhất trên validation; hòa thì lấy hệ số nhỏ hơn."""
    rows, best = [], None
    for a in ALPHAS:
        try:
            m = fit(Xtr, ytr, a)
            s = float(neg_log_score(yva, m.predict(Xva)).mean())
            rows.append({"alpha": a, "val_nll": s, "converged": True})
        except (RuntimeError, ValueError) as e:
            rows.append({"alpha": a, "val_nll": None, "converged": False, "error": str(e)})
            continue
        if best is None or s < best[0] - 1e-12:
            best = (s, m)
    if best is None:
        raise RuntimeError("không ứng viên nào hợp lệ")
    return best[1], rows


def quantiles(mu: np.ndarray, qs=(0.1, 0.5, 0.9)) -> dict[float, np.ndarray]:
    mu = np.maximum(mu, MU_FLOOR)
    return {q: poisson.ppf(q, mu) for q in qs}
