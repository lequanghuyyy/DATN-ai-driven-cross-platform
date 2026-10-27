"""Dịch vụ chấm điểm Sync Health Monitor cho Go gọi.

  SYNC_HEALTH_MODEL=artifacts/sync_health/iforest.joblib uvicorn sync_health.serve:app --port 8091

Go tính 10 đặc trưng cho từng cửa sổ 60 giây của MỘT kênh (từ sync_jobs) rồi gửi các cửa sổ liên tiếp tới /score. Dịch vụ chỉ ĐỌC các số
đó và trả điểm, cờ vượt ngưỡng, báo động (sau debounce 2 cửa sổ) và giải thích; không có quyền ghi gì và không tự thay đổi trạng thái đồng bộ.
Điểm là điểm xếp hạng, không phải xác suất. Artifact chỉ được nạp khi sha256 khớp manifest (xem Monitor.load).
"""
from __future__ import annotations

import os
import pathlib

from fastapi import FastAPI, HTTPException
from pydantic import BaseModel, Field

from .detectors import MODEL_VERSION, Monitor
from .schema import FEATURES, SCHEMA_VERSION, InvalidWindow

ROOT = pathlib.Path(__file__).resolve().parents[1]
MODEL_PATH = pathlib.Path(os.environ.get("SYNC_HEALTH_MODEL", ROOT / "artifacts" / "sync_health" / "iforest.joblib"))
MAX_WINDOWS = 240                                    # 4 giờ cửa sổ 60 giây trong một yêu cầu


class Window(BaseModel):
    fail_rate: float
    skip_rate: float
    retry_share: float
    # null (không phải NaN, vì JSON không có NaN) khi cửa sổ không có lần đẩy thành công nên không có độ trễ.
    lat_mean_ms: float | None = None
    lat_p95_ms: float | None = None
    mismatch_rate: float
    staleness_s: float
    queue_age_s: float
    fail_streak: float
    pending_depth: float


class ScoreRequest(BaseModel):
    channel: str = Field(default="", max_length=128)
    windows: list[Window] = Field(min_length=1, max_length=MAX_WINDOWS)


app = FastAPI(title="Octoflow sync health monitor", version="1.0.0")
state: dict = {}


@app.on_event("startup")
def load() -> None:
    state["monitor"] = Monitor.load(MODEL_PATH)


@app.get("/health")
def health() -> dict:
    m = state.get("monitor")
    return {"status": "ok" if m else "loading", "model": "octoflow-sync-health", "schema": SCHEMA_VERSION,
            "detector": getattr(m.detector, "name", None) if m else None, "threshold": m.threshold if m else None,
            "simulated_training_data": bool(m.info.get("simulated", True)) if m else None, "window_seconds": 60}


@app.post("/score")
def score(req: ScoreRequest) -> dict:
    monitor: Monitor = state["monitor"]
    rows = []
    for w in req.windows:
        row = w.model_dump()
        for name in ("lat_mean_ms", "lat_p95_ms"):
            if row[name] is None:
                row[name] = float("nan")
        rows.append(row)
    try:
        results = monitor.score_rows(rows)
    except InvalidWindow as e:
        raise HTTPException(status_code=422, detail=str(e)) from e
    return {"channel": req.channel, "model": "octoflow-sync-health", "version": MODEL_VERSION, "schema": SCHEMA_VERSION,
            "detector": getattr(monitor.detector, "name", ""), "threshold": monitor.threshold, "features": FEATURES,
            "simulated_training_data": bool(monitor.info.get("simulated", True)), "scores_are_probabilities": False, "results": results}
