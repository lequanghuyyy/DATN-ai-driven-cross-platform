"""Bộ phát hiện bất thường cho Sync Health Monitor: luật tay (baseline), Isolation Forest, Local Outlier Factor.

Điểm bất thường là điểm xếp hạng, KHÔNG phải xác suất. Ngưỡng được hiệu chuẩn bằng phân vị điểm trên các cửa sổ bình thường (ngân sách báo sai).
Monitor chỉ cảnh báo; không có đường nào ghi vào tồn kho.
"""
from __future__ import annotations

import hashlib
import json
import pathlib
import time

import joblib
import numpy as np
from sklearn.ensemble import IsolationForest
from sklearn.neighbors import LocalOutlierFactor

from .schema import FEATURES, LOG_FEATURES, SCHEMA_VERSION, validate

MODEL_VERSION = "sync-health/1.0.0"
IDX = {f: i for i, f in enumerate(FEATURES)}
LOG_IDX = [IDX[f] for f in LOG_FEATURES]
# Ngưỡng luật tay đặt trước từ kinh nghiệm vận hành, không nhìn lỗi tiêm (PROTOCOL.md).
RULES = {"fail_rate": 0.5, "staleness_s": 60.0, "lat_p95_ms": 3000.0, "queue_age_s": 60.0, "mismatch_rate": 0.2}


class Preprocessor:
    """Điền NaN của lat_* bằng trung vị, log1p cho đặc trưng nặng đuôi, chuẩn hoá bằng trung vị/IQR (chỉ học trên tập huấn luyện)."""

    def fit(self, X: np.ndarray) -> "Preprocessor":
        self.fill = np.nanmedian(X, axis=0)
        Z = self._transform(X)
        q = np.percentile(Z, [1, 25, 50, 75, 99], axis=0)
        self.center = q[2]
        # sàn theo độ lệch chuẩn: đặc trưng gần hằng số ở trạng thái bình thường (vd. mismatch_rate) không được chia cho thang ~0
        self.scale = np.maximum.reduce([q[3] - q[1], 0.1 * (q[4] - q[0]), 0.5 * Z.std(axis=0), np.full(Z.shape[1], 1e-3)])
        return self

    def _transform(self, X: np.ndarray) -> np.ndarray:
        Z = np.where(np.isnan(X), self.fill, X)
        Z[:, LOG_IDX] = np.log1p(Z[:, LOG_IDX])
        return Z

    def transform(self, X: np.ndarray) -> np.ndarray:
        return (self._transform(X) - self.center) / self.scale


class RuleDetector:
    name = "rules"

    def fit(self, X):
        return self

    def score(self, X: np.ndarray) -> np.ndarray:
        r = [np.nan_to_num(X[:, IDX[f]], nan=0.0) / thr for f, thr in RULES.items()]
        return np.max(r, axis=0)

    threshold = 1.0                  # cố định, không hiệu chuẩn


class ForestDetector:
    """Isolation Forest. trim > 0: huấn luyện, bỏ `trim` phần cửa sổ bất thường nhất rồi huấn luyện lại (log thật không nhãn có lẫn lỗi)."""
    name = "iforest"

    def __init__(self, seed=0, n_estimators=300, max_samples=1024, trim=0.05):
        self.pre = Preprocessor()
        self.model = IsolationForest(n_estimators=n_estimators, max_samples=max_samples, random_state=seed, n_jobs=1)
        self.trim = trim
        self.keep_mask = None

    def fit(self, X):
        Z = self.pre.fit(X).transform(X)
        self.model.fit(Z)
        if self.trim > 0:
            s = -self.model.score_samples(Z)
            self.keep_mask = s <= np.percentile(s, 100 * (1 - self.trim))
            self.model.fit(Z[self.keep_mask])
        return self

    def score(self, X):
        return -self.model.score_samples(self.pre.transform(X))


class LOFDetector:
    name = "lof"

    def __init__(self, seed=0, max_train=20000, trim=0.05):
        self.pre = Preprocessor()
        self.model = LocalOutlierFactor(n_neighbors=35, novelty=True, n_jobs=1)
        self.seed, self.max_train, self.trim = seed, max_train, trim

    def fit(self, X):
        Z = self.pre.fit(X).transform(X)
        if self.trim > 0:                       # cụm cửa sổ lỗi lẫn trong dữ liệu trông "bình thường" với LOF: tỉa bằng điểm Isolation Forest
            f = IsolationForest(n_estimators=200, max_samples=256, random_state=self.seed, n_jobs=1).fit(Z)
            s = -f.score_samples(Z)
            Z = Z[s <= np.percentile(s, 100 * (1 - self.trim))]
        rng = np.random.default_rng(self.seed)
        if len(Z) > self.max_train:
            Z = Z[rng.choice(len(Z), self.max_train, replace=False)]
        # nhiều cửa sổ trùng nhau (toàn số 0) làm mật độ cục bộ của LOF suy biến; thêm nhiễu rất nhỏ chỉ ở dữ liệu huấn luyện
        self.model.fit(Z + rng.normal(0, 0.02, Z.shape))
        return self

    def score(self, X):
        return -self.model.score_samples(self.pre.transform(X))


def debounce(flags: np.ndarray, n: int = 2) -> np.ndarray:
    """Báo khi n cửa sổ liên tiếp cùng vượt ngưỡng (cờ đặt ở cửa sổ thứ n)."""
    out = np.zeros_like(flags, bool)
    run = 0
    for i, f in enumerate(flags):
        run = run + 1 if f else 0
        out[i] = run >= n
    return out


class Monitor:
    """Bộ phát hiện đã huấn luyện + ngưỡng + cách giải thích; nạp lại được từ artifact."""

    def __init__(self, detector, threshold: float, debounce_n: int = 2, info: dict | None = None):
        self.detector, self.threshold, self.debounce_n, self.info = detector, float(threshold), debounce_n, info or {}

    @staticmethod
    def calibrate(detector, X_normal: np.ndarray, percentile: float = 99.9) -> float:
        return float(np.percentile(detector.score(X_normal), percentile))

    def score_matrix(self, X: np.ndarray) -> np.ndarray:
        return self.detector.score(X)

    def alarms(self, X: np.ndarray) -> np.ndarray:
        return debounce(self.score_matrix(X) >= self.threshold, self.debounce_n)

    def score_rows(self, rows: list[dict]) -> list[dict]:
        """Chấm các cửa sổ liên tiếp của MỘT kênh (đã kiểm tra đầu vào). Mỗi kết quả: score, vượt ngưỡng, báo (sau debounce), giải thích."""
        clean = [validate(r) for r in rows]
        X = np.array([[c[f] for f in FEATURES] for c in clean], float)
        s = self.score_matrix(X)
        flags = s >= self.threshold
        alarm = debounce(flags, self.debounce_n)
        return [{"score": float(s[i]), "threshold": self.threshold, "over_threshold": bool(flags[i]), "alarm": bool(alarm[i]),
                 "explanation": self.explain(X[i]) if flags[i] else []} for i in range(len(X))]

    def explain(self, x: np.ndarray, top: int = 3) -> list[dict]:
        """Đặc trưng lệch nhiều nhất so với trạng thái bình thường đã học (z bền vững); không phải SHAP."""
        pre = getattr(self.detector, "pre", None)
        if pre is None:                                     # luật tay: nêu luật vượt ngưỡng
            return [{"feature": f, "value": float(x[IDX[f]]), "rule_threshold": thr} for f, thr in RULES.items()
                    if np.nan_to_num(x[IDX[f]]) >= thr][:top]
        z = pre.transform(x[None, :])[0]
        order = np.argsort(-np.abs(z))[:top]
        return [{"feature": FEATURES[i], "value": None if np.isnan(x[i]) else float(x[i]), "robust_z": float(z[i])} for i in order]

    def save(self, path) -> dict:
        path = pathlib.Path(path)
        path.parent.mkdir(parents=True, exist_ok=True)
        joblib.dump({"detector": self.detector, "threshold": self.threshold, "debounce_n": self.debounce_n, "info": self.info,
                     "features": FEATURES, "schema": SCHEMA_VERSION, "version": MODEL_VERSION}, path)
        meta = {"model_id": "octoflow-sync-health", "version": MODEL_VERSION, "schema": SCHEMA_VERSION, "detector": self.detector.name,
                "threshold": self.threshold, "debounce_n": self.debounce_n, "features": FEATURES, "sha256": hashlib.sha256(path.read_bytes()).hexdigest(),
                "info": self.info, "scores_are_probabilities": False}
        path.with_suffix(".json").write_text(json.dumps(meta, indent=2, ensure_ascii=False), encoding="utf-8")
        return meta

    @classmethod
    def load(cls, path) -> "Monitor":
        # joblib là pickle: chỉ nạp artifact do chính pipeline này ghi ra. Bắt buộc có file .json đi kèm và khớp sha256 TRƯỚC khi giải tuần tự
        # hoá, để một file bị thay thế hoặc sửa trên đĩa không bị thực thi. Không bao giờ nạp artifact từ người dùng hoặc từ mạng.
        path = pathlib.Path(path)
        meta = json.loads(path.with_suffix(".json").read_text(encoding="utf-8"))
        if hashlib.sha256(path.read_bytes()).hexdigest() != meta.get("sha256"):
            raise ValueError("sha256 của artifact không khớp manifest; từ chối nạp")
        d = joblib.load(path)
        if d["features"] != FEATURES or d["schema"] != SCHEMA_VERSION:
            raise ValueError("artifact không khớp lược đồ đặc trưng hiện tại")
        return cls(d["detector"], d["threshold"], d["debounce_n"], d["info"])


def time_per_window(detector, X: np.ndarray, repeat: int = 3) -> float:
    """Mili-giây trung bình để chấm một cửa sổ (chấm theo lô, như dịch vụ chạy mỗi phút)."""
    best = []
    for _ in range(repeat):
        t0 = time.perf_counter()
        detector.score(X)
        best.append((time.perf_counter() - t0) / len(X) * 1000)
    return float(min(best))
