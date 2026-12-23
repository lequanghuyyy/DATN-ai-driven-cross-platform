"""LightGBM (mục tiêu Poisson) cho trung bình của một kỳ 24 giờ + độ phân tán nhị thức âm NB2 (nghiên cứu ai01).

Artifact gồm hai tệp: booster dạng text của LightGBM và tệp JSON đi kèm (cùng đường dẫn, đuôi .json) ghi cột, sha256
của booster và tham số độ phân tán. Nạp theo kiểu đóng: thiếu tệp đi kèm, cột khác hoặc sha256 lệch thì coi như không
có mô hình. Độ phân tán mặc định của Mean7/Poisson nằm trong `dispersion_hm.json` (có trong git) để `mean7_nb` chạy
được cả khi máy không có thư mục models/.
"""
from __future__ import annotations

import hashlib
import json
from dataclasses import dataclass
from pathlib import Path

import numpy as np
from scipy.stats import nbinom

from .features import GBM_COLUMNS
from .model import MU_FLOOR

LGBM_VERSION = "sku24h.lgbm.v1"
DISPERSION_VERSION = "sku24h.dispersion.v1"
DISPERSION_MODELS = ("lgbm", "mean7", "poisson")
DEFAULT_DISPERSION_PATH = Path(__file__).with_name("dispersion_hm.json")


def _pair(v) -> list[float]:
    a, b = (float(x) for x in v)
    if not (np.isfinite(a) and np.isfinite(b)):
        raise ValueError("tham số độ phân tán không hợp lệ")
    return [a, b]


def alpha_of(par, mu):
    """Độ phân tán NB2 theo trung bình: alpha(mu) = exp(clip(a + b*log(mu), -12, 4)); phương sai = mu + alpha*mu^2."""
    return np.exp(np.clip(par[0] + par[1] * np.log(np.maximum(mu, MU_FLOOR)), -12, 4))


def nb_quantiles(mu: np.ndarray, alpha, qs=(0.1, 0.5, 0.9)) -> dict[float, np.ndarray]:
    """Phân vị NB2 với r = 1/alpha, p = r/(r + mu). `mu` là mảng một chiều; alpha là số hoặc mảng cùng cỡ."""
    mu = np.maximum(mu, MU_FLOOR)
    r = 1.0 / np.asarray(alpha, dtype=float)
    return dict(zip(qs, nbinom.ppf(np.array(qs)[:, None], r, r / (r + mu))))  # một lần gọi scipy cho mọi phân vị


def load_default_dispersion(path: Path = DEFAULT_DISPERSION_PATH) -> dict[str, list[float]]:
    d = json.loads(Path(path).read_text(encoding="utf-8"))
    if d.get("schema_version") != DISPERSION_VERSION:
        raise ValueError("tệp độ phân tán sai schema")
    return {k: _pair(d["dispersion"][k]) for k in ("mean7", "poisson")}


# Tệp nằm cùng mã nguồn; hỏng thì dịch vụ không khởi động (như thiếu một module) thay vì lặng lẽ bỏ mean7_nb.
DEFAULT_DISPERSION = load_default_dispersion()


@dataclass
class LgbmModel:
    booster: object
    disp: dict[str, list[float]]   # {"lgbm" | "mean7" | "poisson": [a, b]}
    meta: dict
    sha256: str

    def predict(self, X: np.ndarray) -> np.ndarray:
        X = np.asarray(X, dtype=np.float32)  # mô hình train trên float32: ép kiểu trước để cây so điểm cắt trên đúng giá trị lúc train
        if X.ndim != 2 or X.shape[1] != len(GBM_COLUMNS):
            raise ValueError("sai số cột")
        mu = np.asarray(self.booster.predict(X), dtype=float)
        if not np.isfinite(mu).all() or (mu < 0).any():
            raise ValueError("dự báo không hợp lệ (NaN, vô hạn hoặc âm)")
        return mu

    def dispersion(self, model: str, mu):
        return alpha_of(self.disp[model], mu)

    @staticmethod
    def load(path: Path) -> "LgbmModel":
        path = Path(path)
        side = json.loads(path.with_suffix(".json").read_text(encoding="utf-8"))
        if side.get("schema_version") != LGBM_VERSION or side.get("columns") != GBM_COLUMNS:
            raise ValueError("tệp đi kèm sai schema hoặc sai cột")
        raw = path.read_bytes()
        if hashlib.sha256(raw).hexdigest() != side.get("sha256"):
            raise ValueError("sha256 của booster không khớp tệp đi kèm")
        import lightgbm as lgb  # nạp muộn: thiếu thư viện chỉ làm mất lựa chọn lgbm_nb
        booster = lgb.Booster(model_str=raw.decode("utf-8"))  # dựng từ đúng các byte vừa kiểm sha256
        if booster.feature_name() != GBM_COLUMNS:
            raise ValueError("booster sai cột")
        return LgbmModel(booster, {k: _pair(side["dispersion"][k]) for k in DISPERSION_MODELS}, side.get("meta", {}), side["sha256"])


def sidecar(raw: bytes, dispersion: dict, meta: dict | None = None) -> dict:
    """Nội dung tệp đi kèm cho booster có nội dung `raw`."""
    return {"schema_version": LGBM_VERSION, "family": "lgbm_poisson_nb2", "columns": GBM_COLUMNS, "sha256": hashlib.sha256(raw).hexdigest(),
            "dispersion": {k: _pair(dispersion[k]) for k in DISPERSION_MODELS}, "meta": meta or {}}
