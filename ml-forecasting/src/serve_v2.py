"""Dịch vụ suy luận v2: Chronos-Bolt-small (zero-shot) trộn với SES. Cùng hợp đồng /forecast với serve.py (v1.1.0).

Quy tắc đã chọn trên validation của A fold 0 và kiểm theo PROTOCOL_v2 (results/interim_chronos_ses.json):
  * SKU bán < 11 sp trong 91 ngày -> chỉ dùng SES.
  * ngược lại: 0.5 x Chronos + 0.5 x SES.
  * khoảng 80% = phân vị 0.1 / 0.9 của Chronos, luôn chứa điểm dự báo.
Hệ số hiệu chỉnh trên validation của các tập đo được nằm trong 0.93-1.01, nên dịch vụ dùng 1.0 (không hiệu chỉnh)
cho cửa hàng mới; khi có đủ lịch sử của shop, nên đo lại hệ số này.
Dịch vụ chỉ đọc lịch sử bán, không ghi vào tồn kho. SKU không đủ bằng chứng bị bỏ qua, không trả số đoán.
"""
from __future__ import annotations

import hashlib
import json
import pathlib
import sys

import numpy as np
import torch
from chronos import BaseChronosPipeline
from fastapi import FastAPI

sys.path.insert(0, str(pathlib.Path(__file__).parent))
from baselines import ses_levels  # noqa: E402
from features import HORIZON, MIN_HISTORY_DAYS, Cum  # noqa: E402
from run_chronos import LEVELS, contexts  # noqa: E402
from serve import ForecastRequest, _build  # noqa: E402  (dùng lại lược đồ và cách dựng ma trận)

ROOT = pathlib.Path(__file__).resolve().parents[1]
CARD = json.loads((ROOT / "models/model_card_v2.json").read_text(encoding="utf-8"))
RULE = CARD["point_forecast_rule"]
LOCAL = ROOT / "models_ext/chronos-bolt-small"

app = FastAPI(title="Octoflow demand forecast v2", version=CARD["version"])
pipe: dict = {}


@app.on_event("startup")
def load() -> None:
    weights = LOCAL / "model.safetensors"
    if weights.exists():
        digest = hashlib.sha256(weights.read_bytes()).hexdigest()
        if digest != CARD["chronos"]["sha256"]:
            raise RuntimeError("chronos weights do not match model_card_v2.json")
    src = str(LOCAL) if LOCAL.exists() else CARD["chronos"]["hf_id"]
    pipe["m"] = BaseChronosPipeline.from_pretrained(src, device_map="cuda" if torch.cuda.is_available() else "cpu", torch_dtype=torch.float32)


@app.get("/health")
def health() -> dict:
    return {"status": "ok" if "m" in pipe else "loading", "model": CARD["model_id"], "version": CARD["version"],
            "horizon_days": HORIZON, "interval_level": 0.8}


@app.post("/forecast")
def forecast(req: ForecastRequest) -> dict:
    if not req.series:
        return {"forecasts": [], "omitted": [], "model": CARD["model_id"]}
    dates, Q, O, P, first, shop = _build(req)
    cum = Cum(Q, O)
    t = len(dates) - 1
    S = Q.shape[1]
    hist = t - first + 1
    s91 = cum.win(cum.q, t, 91)
    act91 = cum.win(cum.a, t, 91)
    ok = np.flatnonzero((hist >= MIN_HISTORY_DAYS) & (act91 >= 1))
    scale_h = req.horizon_days / HORIZON  # mô hình học tuần kế tiếp; horizon khác 7 chỉ là quy đổi tỉ lệ
    out, omitted = [], []
    if len(ok):
        ctx = contexts(cum, first, t, ok)
        qs, _ = pipe["m"].predict_quantiles([torch.tensor(r) for r in ctx], prediction_length=1, quantile_levels=LEVELS)
        qs = np.maximum(qs[:, 0, :].numpy(), 0)
        chronos, q10, q90 = qs.mean(axis=1), qs[:, 0], qs[:, -1]
        ses = ses_levels(Q, first, RULE["ses_alpha"])[t][ok] * HORIZON
        low = s91[ok] < RULE["ses_only_if_sales_91d_below"]
        point = np.where(low, ses, RULE["w_chronos"] * chronos + (1 - RULE["w_chronos"]) * ses)
        lo, hi = np.minimum(q10, point), np.maximum(q90, point)
    pos = {int(j): k for k, j in enumerate(ok)}
    for j, s in enumerate(req.series):
        if j not in pos:
            omitted.append({"sku": s.sku, "reason": "insufficient_history"})
            continue
        k = pos[j]
        out.append({
            "sku": s.sku, "horizon_days": req.horizon_days, "method": "ses" if low[k] else "chronos+ses",
            "expected_units": float(point[k] * scale_h), "lower_units": float(lo[k] * scale_h),
            "upper_units": float(hi[k] * scale_h), "interval_level": 0.8,
            "rationale": f"Bán {Q[-28:, j].sum():.0f} sp trong 28 ngày, {int((Q[-28:, j] > 0).sum())} ngày có đơn; "
                         f"mô hình {CARD['model_id']} {CARD['version']}.",
        })
    return {"forecasts": out, "omitted": omitted, "model": CARD["model_id"], "version": CARD["version"],
            "horizon_native_days": HORIZON, "scaled_to_horizon": req.horizon_days != HORIZON}
