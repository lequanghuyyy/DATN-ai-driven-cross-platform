"""Dịch vụ dự báo của shop (v5): đọc artifact do shop_train.py ghi, trả dự báo 7 ngày theo hợp đồng /forecast mà Go gọi.

  SHOP_MODEL_DIR=../shop_model uvicorn serve_shop:app --port 8090

Nguyên tắc (khớp plan): dịch vụ chỉ ĐỌC lịch sử bán, không ghi tồn kho; Go kiểm đầu ra rồi mới áp policy.
SKU chưa đủ bằng chứng KHÔNG nhận số đoán: >= 56 ngày lịch sử và có bán trong 91 ngày → mô hình đã chọn;
14–55 ngày hoặc không bán 91 ngày → SES dự phòng với khoảng rộng mặc định (method = "ses_fallback"); dưới 14 ngày → bỏ qua.
Go nên gửi TẤT CẢ biến thể đang bán (đặc trưng "tổng cả shop" và "anh em cùng sản phẩm" tính từ các chuỗi được gửi).
"""
from __future__ import annotations

import json
import logging
import os
import pathlib
from datetime import date
from typing import Literal

import numpy as np
import pandas as pd
from fastapi import FastAPI, HTTPException

from .sku24h.serve24 import methods as sku24h_methods, router as sku24h_router
from pydantic import BaseModel, Field, model_validator

from .baselines import ses_levels
from .features import MIN_HISTORY_DAYS, Cum
from .core import H, interval, make_table
from .model import ROOT, Deployed, load_chronos
from .panel import Panel

FALLBACK_RQ = {"0.1": -1.0, "0.9": 1.8, "0.95": 2.4}
# Giới hạn kích thước yêu cầu: panel dựng từ yêu cầu có (số ngày x số SKU) ô; không có giới hạn thì một ngày rất xa (vd. năm 1900) hoặc as_of rất xa
# buộc dịch vụ cấp hàng chục triệu ô và làm cạn bộ nhớ.
MAX_SPAN_DAYS = 1100          # từ ngày sớm nhất tới as_of (~3 năm)
MAX_ROWS = 300_000            # tổng số dòng daily trong một yêu cầu
MAX_FUTURE_DAYS = 31          # as_of không được vượt quá ngày bán cuối cùng quá một tháng
MIN_DATE = date(2000, 1, 1)
MODEL_DIR = pathlib.Path(os.environ.get("SHOP_MODEL_DIR", ROOT / "artifacts" / "forecast" / "default"))
# Trọng số LSTM nhỏ cho lựa chọn `lstm` của người bán (tuỳ chọn). Cạnh file phải có <tên>.json ghi sha256; sai sha thì không nạp.
LSTM_PATH = os.environ.get("SHOP_LSTM_PATH") or None
log = logging.getLogger("forecast.serve")


class Day(BaseModel):
    date: date
    qty: float = Field(ge=0)
    orders: float | None = Field(default=None, ge=0)
    price: float | None = Field(default=None, gt=0)


class Series(BaseModel):
    sku: str
    daily: list[Day] = Field(max_length=MAX_SPAN_DAYS * 3)
    product_id: str | None = None   # để tính tỉ trọng giữa các biến thể cùng sản phẩm
    category: str | None = None
    size: str | None = None
    first_sale_date: date | None = None


METHODS = ("auto", "ses", "naive", "lstm")


class ForecastRequest(BaseModel):
    horizon_days: int = Field(default=H, ge=1, le=90)
    as_of: date | None = None
    # auto  = mô hình mà cổng của shop đã chọn (SES nếu mô hình học không thắng trên validation).
    # ses   = SES đã chỉnh α, ép dùng cho mọi SKU đủ 14 ngày.
    # naive = lặp lại tổng 7 ngày gần nhất.
    # lstm  = LSTM nhỏ (cần SHOP_LSTM_PATH); SKU không đủ điều kiện của LSTM dùng SES dự phòng và ghi đúng tên đó.
    # Người bán chọn phương pháp ở giao diện; Go chuyển lựa chọn này xuống đây và ghi vào audit.
    method: Literal["auto", "ses", "naive", "lstm"] = "auto"
    series: list[Series] = Field(max_length=1000)

    @model_validator(mode="after")
    def _bounded(self):
        rows = sum(len(s.daily) for s in self.series)
        if rows > MAX_ROWS:
            raise ValueError(f"tổng số dòng daily {rows} vượt giới hạn {MAX_ROWS}")
        days = [d.date for s in self.series for d in s.daily]
        if not days:
            return self
        lo, hi = min(days), max(days)
        if lo < MIN_DATE:
            raise ValueError("ngày bán quá xa trong quá khứ")
        as_of = self.as_of or hi
        if as_of < lo:
            raise ValueError("as_of sớm hơn mọi ngày bán")
        if (as_of - hi).days > MAX_FUTURE_DAYS:
            raise ValueError("as_of quá xa ngày bán cuối cùng")
        if (as_of - lo).days + 1 > MAX_SPAN_DAYS:
            raise ValueError(f"khoảng thời gian từ ngày bán sớm nhất tới as_of vượt {MAX_SPAN_DAYS} ngày; chỉ gửi lịch sử gần đây")
        for s in self.series:
            if s.first_sale_date is not None and not (lo <= s.first_sale_date <= as_of):
                raise ValueError("first_sale_date nằm ngoài khoảng thời gian của yêu cầu")
        return self


app = FastAPI(title="Octoflow shop demand forecast", version="5.0.0")
app.include_router(sku24h_router)  # dự báo tổng SKU cho kỳ 24 giờ (AI-01); /forecast tuần giữ nguyên
state: dict = {}


@app.on_event("startup")
def load() -> None:
    state["art"] = Deployed.load(MODEL_DIR)
    if state["art"].m.get("uses_chronos"):
        state["art"].chronos = load_chronos()
    state["lstm"], state["lstm_error"] = None, None
    if LSTM_PATH:
        try:
            from .model import load_lstm
            weights = pathlib.Path(LSTM_PATH)
            side = json.loads(weights.with_suffix(".json").read_text(encoding="utf-8"))
            if not side.get("sha256"):
                raise ValueError("manifest của trọng số LSTM không ghi sha256")
            state["lstm"] = load_lstm(weights, side["sha256"])
        except Exception as error:  # không làm sập dịch vụ: lựa chọn lstm báo không dùng được, các phương pháp khác vẫn chạy
            state["lstm_error"] = f"{type(error).__name__}: {error}"
            log.warning("không nạp được LSTM: %s", state["lstm_error"])


@app.get("/health")
def health() -> dict:
    m = state["art"].m if "art" in state else {}
    return {"status": "ok" if "art" in state else "loading", "model": m.get("model_id"), "version": m.get("version"), "final": m.get("final"),
            "fallback_only": m.get("fallback_only"), "simulated_training_data": m.get("simulated_data"), "horizon_days": H,
            "interval_level": m.get("interval_level", 0.8), "trained_on": m.get("history_range"),
            # Các giá trị `method` mà /forecast nhận được ở dịch vụ này; Go dùng để biết lựa chọn nào có thể chạy.
            "methods": ["auto", "ses", "naive"] + (["lstm"] if state.get("lstm") is not None else []), "lstm_error": state.get("lstm_error"),
            # Các `method` mà /forecast/skus (kỳ 24 giờ) chạy được: mean7 luôn có, poisson và lgbm_nb khi artifact nạp được.
            "sku24h_methods": sku24h_methods()}


def panel_from_request(req: ForecastRequest) -> Panel:
    ends = [s.daily[-1].date for s in req.series if s.daily]
    starts = [s.daily[0].date for s in req.series if s.daily]
    as_of = pd.Timestamp(req.as_of or max(ends))
    dates = pd.date_range(pd.Timestamp(min(starts)), as_of, freq="D")
    n, S = len(dates), len(req.series)
    Q, O = np.zeros((n, S), np.float32), np.zeros((n, S), np.float32)
    P = np.full((n, S), np.nan, np.float32)
    first = np.full(S, n, np.int64)
    for j, s in enumerate(req.series):
        for d in s.daily:
            i = dates.get_indexer([pd.Timestamp(d.date)])[0]
            if i < 0:
                continue
            Q[i, j] += d.qty
            O[i, j] += d.orders if d.orders is not None else (1.0 if d.qty > 0 else 0.0)
            if d.price is not None:
                P[i, j] = d.price
        P[:, j] = pd.Series(P[:, j]).ffill().to_numpy()
        sold = np.flatnonzero(Q[:, j] > 0)
        if s.first_sale_date is not None:
            first[j] = max(dates.get_indexer([pd.Timestamp(s.first_sale_date)], method="bfill")[0], 0)
        elif len(sold):
            first[j] = sold[0]
    attrs = pd.DataFrame({"sku": [s.sku for s in req.series], "product_id": [s.product_id or s.sku for s in req.series],
                          "category": [s.category or "" for s in req.series], "size": [s.size for s in req.series]})
    return Panel(dates, np.array([s.sku for s in req.series]), Q, P, O, first, attrs, "", "request")


@app.post("/forecast")
def forecast(req: ForecastRequest) -> dict:
    art: Deployed = state["art"]
    m = art.m
    if not req.series or all(not s.daily for s in req.series):
        return {"forecasts": [], "omitted": [], "model": m["model_id"], "version": m["version"]}
    p = panel_from_request(req)
    t = len(p.dates) - 1
    cum = Cum(p.Q, p.O)
    hist = t - p.first + 1
    act91 = cum.win(cum.a, t, 91)
    ses_a = m["ses_alpha"]
    ses_now = ses_levels(p.Q, p.first, ses_a)[t] * H
    ok = (hist >= m.get("min_history_days_per_sku", MIN_HISTORY_DAYS)) & (act91 >= 1)
    pred = {}
    use_lstm = req.method == "lstm"
    if use_lstm and state.get("lstm") is None:
        # Không thay bằng phương pháp khác: người bán đã chọn LSTM, một con số SES gắn nhãn LSTM sẽ là nói dối.
        raise HTTPException(status_code=409, detail="lstm_not_loaded")
    forced = req.method in ("ses", "naive")
    if forced:
        ok = np.zeros_like(ok)  # người dùng ép SES/naive: bỏ qua mô hình học
    if ok.any() and (use_lstm or not m.get("fallback_only")):
        tab = make_table(p, [t], m["cat_levels"], with_target=False)
        if use_lstm:
            # LSTM thô (không nhân hệ số hiệu chỉnh c của mô hình cuối); khoảng dùng phần dư của SES, ghi rõ trong rationale.
            mem = Deployed(m, lstm=state["lstm"]).members(p, tab)
            f = np.maximum(mem["lstm"], 0.0)
            lo, hi, q95 = interval(f, m["resid_quantiles"])
            out = pd.DataFrame({"sku_idx": tab.sku_idx.to_numpy(), "expected": f, "lower": np.minimum(lo, f), "upper": np.maximum(hi, f), "q95": np.maximum(q95, f)})
        else:
            out = art.predict(p, tab)
        pred = {int(j): (a, b, c, q) for j, a, b, c, q in zip(out.sku_idx, out.expected, out.lower, out.upper, out.q95)}
    scale = req.horizon_days / H  # mô hình học tuần kế tiếp; horizon khác 7 chỉ là quy đổi tỉ lệ
    fc, omitted = [], []
    for j, s in enumerate(req.series):
        if j in pred:
            e, lo, hi, q95 = pred[j]
            method = "lstm" if use_lstm else (m["final"] if m["final"] != "ens" else "ensemble")
        elif hist[j] >= 14 and p.first[j] < len(p.dates):
            if req.method == "naive":
                e = float(p.Q[-H:, j].sum())
            else:
                e = float(ses_now[j])
            lo, hi, q95 = (float(x[0]) for x in interval(np.array([e]), FALLBACK_RQ))
            lo, hi, q95 = min(lo, e), max(hi, e), max(q95, e)
            # Khi người dùng chủ động chọn thì ghi đúng tên đã chọn; ses_fallback chỉ dành cho SKU thiếu lịch sử ở chế độ auto.
            method = req.method if forced else "ses_fallback"
        else:
            omitted.append({"sku": s.sku, "reason": "insufficient_history"})
            continue
        fc.append({"sku": s.sku, "horizon_days": req.horizon_days, "method": method, "expected_units": float(e * scale),
                   "lower_units": float(lo * scale), "upper_units": float(hi * scale), "q95_units": float(q95 * scale), "interval_level": m.get("interval_level", 0.8),
                   "rationale": f"Bán {p.Q[-28:, j].sum():.0f} sp trong 28 ngày ({int((p.Q[-28:, j] > 0).sum())} ngày có đơn); mô hình {m['model_id']} {m['version']} ({method})."
                                                       + (" Khoảng dự báo lấy từ phần dư của SES, chưa hiệu chỉnh riêng cho LSTM." if method == "lstm" else "")})
    return {"forecasts": fc, "omitted": omitted, "model": m["model_id"], "version": m["version"], "horizon_native_days": H,
            "scaled_to_horizon": req.horizon_days != H, "simulated_training_data": m.get("simulated_data", False)}
