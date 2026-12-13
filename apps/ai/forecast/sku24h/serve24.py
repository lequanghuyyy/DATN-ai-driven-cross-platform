"""POST /forecast/skus — dự báo tổng một SKU cho một kỳ 24 giờ.

Python chỉ dự báo. Go ghép kết quả theo `key`, kiểm tra quyền và ngân sách. Đầu vào mỗi item là các kỳ đã biết
ngay trước kỳ cần dự báo (cũ → mới), do Go dựng từ sổ bán đúng tập listing tại mốc chốt.
"""
from __future__ import annotations

import os
from pathlib import Path

import numpy as np
from fastapi import APIRouter
from pydantic import BaseModel, Field

from . import SCHEMA_VERSION
from .features import LONG, MIN_PERIODS, COLUMNS, mean7_baseline, row_features
from .model import PoissonModel, quantiles

router = APIRouter()
MODEL_PATH = Path(os.environ.get("SKU24H_MODEL", Path(__file__).resolve().parents[2] / "models" / "sku24h_hm.json"))
LOW_CONFIDENCE_BELOW = 28
MAX_ITEMS = 500
_state: dict = {"model": None, "loaded": False}


class Item(BaseModel):
    key: str = Field(min_length=1)
    history: list[float] = Field(default_factory=list, description="Số chiếc các kỳ đã biết liền trước kỳ cần dự báo, cũ → mới, tối đa 28")
    weekday: int = Field(ge=0, le=6, description="Thứ của kỳ cần dự báo, 0 = thứ hai")
    unknown_periods: int = Field(default=0, ge=0)
    censored_periods: int = Field(default=0, ge=0)


class Request(BaseModel):
    cutoff: str
    method: str = Field(default="auto", pattern="^(auto|mean7|poisson)$")
    items: list[Item]


def _model() -> PoissonModel | None:
    if not _state["loaded"]:
        _state["loaded"] = True
        try:
            _state["model"] = PoissonModel.load(MODEL_PATH)
        except Exception:
            _state["model"] = None
    return _state["model"]


def _dist(mu: float) -> dict:
    q = quantiles(np.array([mu]))
    return {"expected": float(mu), "p10": float(q[0.1][0]), "p50": float(q[0.5][0]), "p90": float(q[0.9][0]), "distribution": "poisson"}


def forecast_item(it: Item, method: str) -> dict:
    h = [float(x) for x in it.history][-LONG:]
    base = {"key": it.key, "periods_usable": len(h), "periods_unknown": it.unknown_periods, "periods_censored": it.censored_periods}
    if any(x < 0 or not np.isfinite(x) for x in h):
        return {**base, "status": "error", "error": "history_invalid"}
    if len(h) < MIN_PERIODS:
        # Không trả 0: thiếu dữ liệu khác với bán 0.
        return {**base, "status": "insufficient_history", "needed": MIN_PERIODS}
    out = {**base, "status": "ok", "schema_version": SCHEMA_VERSION, "low_confidence": len(h) < LOW_CONFIDENCE_BELOW}
    m7 = _dist(float(mean7_baseline(sum(h[-7:]))))
    m = _model()
    pois = None
    if m is not None:
        f = row_features(np.array(h), it.weekday)
        x = np.array([[f[c] for c in COLUMNS]])
        try:
            pois = _dist(float(m.predict(x)[0]))
        except ValueError:
            pois = None
    chosen, fallback = "mean7", None
    if method == "poisson":
        if pois is None:
            fallback = "poisson_unavailable"
        else:
            chosen = "poisson"
    # auto = Mean7: Poisson chưa được chứng minh tốt hơn trên shop (xem results/sku24h/report.json), chỉ chạy so sánh.
    out.update(method=chosen, **(pois if chosen == "poisson" else m7))
    if fallback:
        out["fallback_reason"] = fallback
    out["shadow"] = {"mean7": m7, "poisson": pois}
    out["model"] = {"id": "sku24h", "poisson_loaded": m is not None, "evidence": (m.meta.get("label") if m else None)}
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
