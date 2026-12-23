"""POST /forecast/skus — dự báo tổng một SKU cho một kỳ 24 giờ.

Python chỉ dự báo. Go ghép kết quả theo `key`, kiểm tra quyền và ngân sách. Đầu vào mỗi item là các kỳ đã biết
ngay trước kỳ cần dự báo (cũ → mới), do Go dựng từ sổ bán đúng tập listing tại mốc chốt.

`method`: auto | mean7 | poisson (khoảng theo Poisson, như cũ) | lgbm_nb (trung bình LightGBM, khoảng theo nhị thức âm NB2).
Độ phân tán của mean7_nb lấy từ tệp đi kèm của LightGBM khi nạp được, không thì từ `dispersion_hm.json`.
"""
from __future__ import annotations

import logging
import os
from threading import Lock
from pathlib import Path

import numpy as np
from fastapi import APIRouter
from pydantic import BaseModel, Field

from . import SCHEMA_VERSION
from .features import LONG, MIN_PERIODS, COLUMNS, GBM_COLUMNS, gbm_features, mean7_baseline, row_features
from .lgbm import DEFAULT_DISPERSION, LgbmModel, alpha_of, nb_quantiles
from .model import PoissonModel, quantiles

log = logging.getLogger(__name__)
router = APIRouter()
MODEL_PATH = Path(os.environ.get("SKU24H_MODEL", Path(__file__).resolve().parents[2] / "models" / "sku24h_hm.json"))
# Booster LightGBM; tệp đi kèm là cùng đường dẫn với đuôi .json (cài bằng `python -m forecast.sku24h.install_lgbm`).
LGBM_PATH = Path(os.environ.get("SKU24H_LGBM", Path(__file__).resolve().parents[2] / "models" / "sku24h_lgbm_hm.txt"))
LOW_CONFIDENCE_BELOW = 28
MAX_ITEMS = 500
_load_lock = Lock()
_state: dict = {"model": None, "loaded": False, "lgbm": None, "lgbm_tried": False}


class Item(BaseModel):
    key: str = Field(min_length=1)
    history: list[float] = Field(default_factory=list, description="Số chiếc các kỳ đã biết liền trước kỳ cần dự báo, cũ → mới, tối đa 28")
    weekday: int = Field(ge=0, le=6, description="Thứ của kỳ cần dự báo, 0 = thứ hai")
    unknown_periods: int = Field(default=0, ge=0)
    censored_periods: int = Field(default=0, ge=0)


class Request(BaseModel):
    cutoff: str
    method: str = Field(default="auto", pattern="^(auto|mean7|poisson|lgbm_nb)$")
    items: list[Item]


def _model() -> PoissonModel | None:
    with _load_lock:
        if _state["loaded"]:
            return _state["model"]
        _state["loaded"] = True
        try:
            _state["model"] = PoissonModel.load(MODEL_PATH)
        except Exception:
            _state["model"] = None
    return _state["model"]


def _lgbm() -> LgbmModel | None:
    with _load_lock:
        if _state["lgbm_tried"]:
            return _state["lgbm"]
        _state["lgbm_tried"] = True
        try:
            _state["lgbm"] = LgbmModel.load(LGBM_PATH)
        except Exception as error:  # thiếu tệp, sai cột, lệch sha256...: coi như không có mô hình, các phương pháp khác vẫn chạy
            _state["lgbm"] = None
            log.warning("không nạp được LightGBM 24 giờ (%s): %s: %s", LGBM_PATH.name, type(error).__name__, error)
    return _state["lgbm"]


def methods() -> list[str]:
    """Các `method` của /forecast/skus chạy được ở tiến trình này (cho /health)."""
    return ["mean7"] + (["poisson"] if _model() is not None else []) + (["lgbm_nb"] if _lgbm() is not None else [])


def _dist(mu: float, alpha: float = 0.0) -> dict:
    """alpha = 0: Poisson (như cũ). alpha > 0: nhị thức âm NB2, phương sai mu + alpha*mu^2."""
    q = nb_quantiles(np.array([mu]), alpha) if alpha > 0 else quantiles(np.array([mu]))
    return {"expected": float(mu), "p10": float(q[0.1][0]), "p50": float(q[0.5][0]), "p90": float(q[0.9][0]),
            "distribution": "nb2" if alpha > 0 else "poisson", "dispersion": float(alpha)}


def forecast_item(it: Item, method: str) -> dict:
    h = [float(x) for x in it.history][-LONG:]
    base = {"key": it.key, "periods_usable": len(h), "periods_unknown": it.unknown_periods, "periods_censored": it.censored_periods}
    if any(x < 0 or not x.is_integer() for x in h):
        return {**base, "status": "error", "error": "history_invalid"}
    if len(h) < MIN_PERIODS:
        # Không trả 0: thiếu dữ liệu khác với bán 0.
        return {**base, "status": "insufficient_history", "needed": MIN_PERIODS}
    out = {**base, "status": "ok", "schema_version": SCHEMA_VERSION, "low_confidence": len(h) < LOW_CONFIDENCE_BELOW}
    mu7 = float(mean7_baseline(sum(h[-7:])))
    m7 = _dist(mu7)
    m = _model()
    pois = None
    if m is not None:
        f = row_features(np.array(h), it.weekday)
        x = np.array([[f[c] for c in COLUMNS]])
        try:
            pois = _dist(float(m.predict(x)[0]))
        except ValueError:
            pois = None
    lg = _lgbm()
    gbm = None
    if lg is not None:
        try:
            g = gbm_features(np.array(h), it.weekday)
            mu = float(lg.predict(np.array([[g[c] for c in GBM_COLUMNS]]))[0])
            gbm = _dist(mu, float(lg.dispersion("lgbm", mu)))
            if mu <= 0 or not all(np.isfinite(gbm[k]) for k in ("expected", "p10", "p50", "p90", "dispersion")):
                gbm = None
        except Exception:  # LightGBM hỏng không được biến SKU thành lỗi: chỉ mất lựa chọn lgbm_nb
            gbm = None
    m7_nb = _dist(mu7, float(alpha_of((lg.disp if lg is not None else DEFAULT_DISPERSION)["mean7"], mu7)))
    chosen, fallback = "mean7", None
    if method == "poisson":
        if pois is None:
            fallback = "poisson_unavailable"
        else:
            chosen = "poisson"
    elif method in ("auto", "lgbm_nb"):
        if gbm is None:
            fallback = "lgbm_unavailable"
        else:
            chosen = "lgbm_nb"
    version, digest = "mean7_smoothed.v1", None
    if chosen == "lgbm_nb":
        version, digest = lg.meta.get("label") or "sku24h.lgbm.v1", lg.sha256
    elif chosen == "poisson":
        version, digest = m.meta.get("label") or "sku24h.poisson.v1", m.sha256
    if digest:
        out["model_sha256"] = digest
    out.update(requested_method=method, model_version=version, method=chosen, **{"mean7": m7, "poisson": pois, "lgbm_nb": gbm}[chosen])
    if fallback:
        out["fallback_reason"] = fallback
    out["shadow"] = {"mean7": m7, "poisson": pois, "mean7_nb": m7_nb, "lgbm_nb": gbm}
    out["model"] = {"id": "sku24h", "poisson_loaded": m is not None, "lgbm_loaded": lg is not None, "evidence": version}
    return out


@router.post("/forecast/skus")
def forecast_skus(req: Request) -> dict:
    if len(req.items) > MAX_ITEMS:
        return {"error": "too_many_items", "max": MAX_ITEMS, "results": []}
    seen, results = set(), []
    for it in req.items:
        if it.key in seen:
            results.append({"key": it.key, "status": "error", "error": "duplicate_key"})
            continue
        seen.add(it.key)
        try:
            results.append(forecast_item(it, req.method))
        except Exception as e:  # lỗi một SKU không làm mất kết quả của SKU khác
            results.append({"key": it.key, "status": "error", "error": type(e).__name__})
    return {"cutoff": req.cutoff, "schema_version": SCHEMA_VERSION, "results": results}
