"""Playground: giao diện web cục bộ để tương tác và thử các mô hình AI của dự án.

  cd apps/ai
  python -m playground            # mở http://127.0.0.1:8765

Chạy trên máy bạn, chỉ lắng nghe 127.0.0.1, không ghi vào cơ sở dữ liệu của ứng dụng và không gọi dịch vụ ngoài. Mọi con số do chính mã của dự án tính
(forecast.serve, buffer.policy, sync_health, reservation_lock); trang này chỉ gọi và vẽ lại.
"""
from __future__ import annotations

import io
import json
import math
import os
import pathlib
import secrets
import subprocess
import sys
import threading
from contextlib import asynccontextmanager

import numpy as np
import pandas as pd
from fastapi import FastAPI, HTTPException
from fastapi.responses import HTMLResponse, JSONResponse
from starlette.middleware.trustedhost import TrustedHostMiddleware
from pydantic import BaseModel, Field

ROOT = pathlib.Path(__file__).resolve().parents[1]            # apps/ai
STATIC = pathlib.Path(__file__).parent / "static"
SHOP_MODEL = pathlib.Path(os.environ.get("SHOP_MODEL_DIR", ROOT / "artifacts" / "forecast" / "shop-hm"))
SALES_CANDIDATES = [pathlib.Path(p) for p in (os.environ.get("PLAYGROUND_SALES", ""), str(ROOT / "data" / "shop_hm" / "sales_daily.csv"),
                                              str(ROOT.parents[1] / "ml-forecasting" / "data" / "shop_hm" / "sales_daily.csv"), str(ROOT.parents[2] / "ml-forecasting" / "data" / "shop_hm" / "sales_daily.csv")) if p]
# Chống DNS rebinding và gọi chéo trang: chỉ nhận Host là máy này, và mọi POST (có thể chạy pytest) phải mang token ngẫu nhiên mỗi lần khởi động,
# được nhúng vào trang chủ. Trình duyệt không cho trang khác tự gắn header tuỳ chọn mà không qua kiểm tra CORS (server không bật CORS).
TOKEN = secrets.token_urlsafe(24)
ALLOWED_HOSTS = ["127.0.0.1", "localhost"]
MAX_CSV_CHARS = 20_000_000
MAX_CSV_ROWS = 300_000
MAX_SKUS = 1000
MAX_DAYS = 1100
TEST_SUITES = {
    "buffer": ["tests/test_buffer_policy.py"],
    "sync_health": ["tests/test_sync_health.py", "tests/test_sync_health_serve.py"],
    "reservation_lock": ["tests/test_reservation_lock.py"],
    "forecast": ["tests/test_forecast.py", "tests/test_ex02.py", "tests/test_lstm_gate.py"],
    "all": [],
}


def clean(x):
    """JSON không có NaN/Inf: thay bằng None; ép kiểu numpy về kiểu Python."""
    if isinstance(x, dict):
        return {str(k): clean(v) for k, v in x.items()}
    if isinstance(x, (list, tuple)):
        return [clean(v) for v in x]
    if isinstance(x, np.ndarray):
        return clean(x.tolist())
    if isinstance(x, (np.floating, float)):
        v = float(x)
        return v if math.isfinite(v) else None
    if isinstance(x, (np.integer,)):
        return int(x)
    if isinstance(x, (np.bool_,)):
        return bool(x)
    return x


# ----------------------------------------------------------------------------------------------- dữ liệu dự báo
class Dataset:
    def __init__(self, source: str, dates: pd.DatetimeIndex, skus: list[str], Q: np.ndarray, note: str = ""):
        self.source, self.dates, self.skus, self.Q, self.note = source, dates, skus, Q.astype(np.float32), note


DATASETS: dict[str, Dataset] = {}
_ds_lock = threading.Lock()


def _store(ds: Dataset) -> str:
    with _ds_lock:
        if len(DATASETS) >= 8:
            DATASETS.pop(next(iter(DATASETS)))
        key = f"d{len(DATASETS)}_{abs(hash((ds.source, ds.Q.shape, float(ds.Q.sum())))) % 10**8}"
        DATASETS[key] = ds
        return key


def _series(rng, days, level, trend, weekly, half_life, start, spike=None):
    """Chuỗi bán theo ngày: mức nền, xu hướng %/30 ngày, dao động tuần, suy giảm theo vòng đời, ngày bắt đầu bán, một đợt đột biến."""
    d = np.arange(days)
    rate = np.maximum(level * (1 + trend / 100.0 * d / 30.0), 0.0)
    if half_life and half_life > 0:
        rate = rate * 0.5 ** (np.maximum(d - start, 0) / half_life)
    rate = rate * np.maximum(1 + weekly / 100.0 * np.sin(2 * np.pi * (d % 7) / 7.0), 0.0)
    rate[d < start] = 0.0
    if spike:
        a, n, mult = spike
        rate[max(a, 0):max(a, 0) + max(n, 0)] *= mult
    return rng.poisson(rate).astype(np.float32)


class SyntheticParams(BaseModel):
    seed: int = Field(default=1, ge=0, le=10**6)
    days: int = Field(default=400, ge=120, le=MAX_DAYS)
    scale: float = Field(default=1.0, gt=0, le=20)
    custom: bool = True
    c_level: float = Field(default=3.0, ge=0, le=200)
    c_trend: float = Field(default=0.0, ge=-90, le=300)
    c_weekly: float = Field(default=30.0, ge=0, le=100)
    c_half_life: float = Field(default=0.0, ge=0, le=720)
    c_start: int = Field(default=0, ge=0, le=MAX_DAYS)
    c_spike_on: bool = False
    c_spike_day: int = Field(default=300, ge=0, le=MAX_DAYS)
    c_spike_len: int = Field(default=10, ge=1, le=60)
    c_spike_mult: float = Field(default=5.0, ge=1, le=50)


def make_synthetic(p: SyntheticParams) -> Dataset:
    rng = np.random.default_rng(p.seed)
    D, s = p.days, p.scale
    presets = {
        "ON-DINH": dict(level=3 * s, trend=0, weekly=10, half_life=0, start=0),
        "TANG": dict(level=2 * s, trend=60, weekly=15, half_life=0, start=0),
        "GIAM-VONG-DOI": dict(level=9 * s, trend=0, weekly=10, half_life=60, start=0),
        "THEO-TUAN": dict(level=4 * s, trend=0, weekly=70, half_life=0, start=0),
        "BAN-CHAM": dict(level=0.3 * s, trend=0, weekly=0, half_life=0, start=0),
        "MOI-RA-MAT": dict(level=5 * s, trend=0, weekly=10, half_life=0, start=D - 70),
        "DOT-BIEN": dict(level=2 * s, trend=0, weekly=10, half_life=0, start=0, spike=(D - 60, 10, 6.0)),
    }
    cols, names = [], []
    for name, kw in presets.items():
        cols.append(_series(rng, D, **kw)); names.append(name)
    if p.custom:
        spike = (p.c_spike_day, p.c_spike_len, p.c_spike_mult) if p.c_spike_on else None
        cols.append(_series(rng, D, p.c_level, p.c_trend, p.c_weekly, p.c_half_life, min(p.c_start, D - 30), spike)); names.append("TUY-CHINH")
    end = pd.Timestamp("2026-10-25")
    dates = pd.date_range(end - pd.Timedelta(days=D - 1), end, freq="D")
    return Dataset("synthetic", dates, names, np.column_stack(cols), "Dữ liệu mô phỏng do bạn đặt tham số; có đúng một quy luật cho mỗi SKU nên so được từng phương pháp.")


def parse_sales_csv(text: str, source: str) -> Dataset:
    if len(text) > MAX_CSV_CHARS:
        raise HTTPException(413, "File quá lớn (giới hạn 20 triệu ký tự).")
    try:
        df = pd.read_csv(io.StringIO(text), usecols=lambda c: c.strip().lower() in ("date", "sku", "qty"))
    except Exception as e:
        raise HTTPException(422, f"Không đọc được CSV: {e}") from e
    df.columns = [c.strip().lower() for c in df.columns]
    if not {"date", "sku", "qty"} <= set(df.columns):
        raise HTTPException(422, "CSV cần các cột: date, sku, qty.")
    if len(df) > MAX_CSV_ROWS:
        raise HTTPException(422, f"Quá {MAX_CSV_ROWS:,} dòng; chỉ gửi lịch sử gần đây.")
    df["date"] = pd.to_datetime(df["date"], errors="coerce")
    df["qty"] = pd.to_numeric(df["qty"], errors="coerce")
    if df["date"].isna().any() or df["qty"].isna().any() or (df["qty"] < 0).any():
        raise HTTPException(422, "date/qty không hợp lệ (date đọc được, qty là số không âm).")
    df["sku"] = df["sku"].astype(str)
    g = df.groupby(["date", "sku"], as_index=False).qty.sum()
    skus = sorted(g.sku.unique())
    if len(skus) > MAX_SKUS:
        raise HTTPException(422, f"Quá {MAX_SKUS} SKU.")
    dates = pd.date_range(g.date.min(), g.date.max(), freq="D")
    if len(dates) > MAX_DAYS:
        raise HTTPException(422, f"Khoảng thời gian {len(dates)} ngày vượt giới hạn {MAX_DAYS}; cắt bớt lịch sử cũ.")
    Q = np.zeros((len(dates), len(skus)), np.float32)
    Q[dates.get_indexer(g.date), pd.Index(skus).get_indexer(g.sku)] = g.qty.to_numpy(np.float32)
    return Dataset(source, dates, skus, Q)


def dataset_summary(key: str, ds: Dataset) -> dict:
    tot = ds.Q.sum(axis=0)
    act = (ds.Q > 0).sum(axis=0)
    order = np.argsort(-tot)
    return {"id": key, "source": ds.source, "note": ds.note, "first": str(ds.dates[0].date()), "last": str(ds.dates[-1].date()), "n_days": len(ds.dates),
            "skus": [{"sku": ds.skus[j], "units": float(tot[j]), "active_days": int(act[j])} for j in order[:400]], "n_skus": len(ds.skus)}


# ----------------------------------------------------------------------------------------------- dịch vụ dự báo + mô hình
_lstm_cache: dict = {}


def lstm_models() -> dict:
    """Nạp LSTM đã huấn luyện (kiểm sha256 trước khi đọc trọng số). Thiếu torch hoặc thiếu file thì bỏ qua."""
    if "m" in _lstm_cache:
        return _lstm_cache["m"]
    out = {}
    try:
        from forecast.model import load_lstm
        for name in ("m5", "hm"):
            pt = ROOT / "artifacts" / "forecast" / "lstm" / f"lstm_{name}.pt"
            js = pt.with_suffix(".json")
            if pt.exists() and js.exists():
                out[f"lstm_{name}"] = load_lstm(pt, json.loads(js.read_text(encoding="utf-8"))["sha256"])
    except Exception as e:  # torch chưa cài, hoặc trọng số bị sửa
        out["_error"] = str(e)
    _lstm_cache["m"] = out
    return out


def _req_from(ds: Dataset, t: int, horizon: int):
    from forecast.serve import Day, ForecastRequest, Series
    series = []
    for j, sku in enumerate(ds.skus):
        idx = np.flatnonzero(ds.Q[: t + 1, j] > 0)
        if len(idx):
            series.append(Series(sku=sku, daily=[Day(date=ds.dates[i].date(), qty=float(ds.Q[i, j])) for i in idx]))
    return ForecastRequest(horizon_days=horizon, as_of=ds.dates[t].date(), series=series)


class RunForecast(BaseModel):
    id: str
    sku: str
    cutoff: int = Field(ge=0)
    horizon: int = Field(default=7, ge=1, le=28)


def run_forecast(r: RunForecast) -> dict:
    from forecast import serve
    from forecast.baselines import ses_levels
    from forecast.ex02 import arima_one, lstm_predict, lstm_windows, weekly_history
    ds = DATASETS.get(r.id)
    if ds is None:
        raise HTTPException(404, "Không tìm thấy bộ dữ liệu; hãy tạo lại.")
    if r.sku not in ds.skus:
        raise HTTPException(404, "SKU không có trong bộ dữ liệu.")
    t = min(r.cutoff, len(ds.dates) - 1)
    jfull = ds.skus.index(r.sku)
    if (ds.Q[: t + 1, jfull] > 0).sum() == 0:
        raise HTTPException(422, "SKU chưa bán ngày nào trước ngày cắt; không có gì để dự báo (dịch vụ cũng sẽ bỏ qua SKU này).")
    try:
        req = _req_from(ds, t, r.horizon)
    except ValueError as e:
        raise HTTPException(422, f"Dịch vụ dự báo từ chối yêu cầu: {e}") from e
    served = serve.forecast(req)
    mine = next((f for f in served["forecasts"] if f["sku"] == r.sku), None)
    omitted = next((o for o in served["omitted"] if o["sku"] == r.sku), None)
    p = serve.panel_from_request(req)
    j = int(np.flatnonzero(p.skus == r.sku)[0])
    tt = len(p.dates) - 1
    scale = r.horizon / 7.0
    art = serve.state["art"].m
    methods = {}
    methods["Naive (7 ngày gần nhất)"] = float(p.Q[max(tt - 6, 0): tt + 1, j].sum()) * scale
    methods["SES α=0,1 (mặc định)"] = float(ses_levels(p.Q, p.first, 0.1)[tt, j]) * 7 * scale
    a = float(art.get("ses_alpha", 0.1))
    methods[f"SES α={str(round(a, 3)).replace(chr(46), chr(44))} (đã chỉnh cho shop)"] = float(ses_levels(p.Q, p.first, a)[tt, j]) * 7 * scale
    methods["Trung bình 91 ngày"] = float(p.Q[max(tt - 90, 0): tt + 1, j].sum()) / 13.0 * scale
    hist, act = weekly_history(p.Q, p.first, tt, 26)
    start = int(np.argmax(act[:, j] > 0)) if act[:, j].any() else 26
    ses7 = float(ses_levels(p.Q, p.first, 0.1)[tt, j]) * 7
    methods["ARIMA (chuỗi tuần)"] = arima_one(hist[start:, j], ses7) * scale
    for name, model in lstm_models().items():
        if name.startswith("_"):
            continue
        X, S, _, idx = lstm_windows(p.Q, p.first, [tt], with_target=False)
        pos = np.flatnonzero(idx[:, 1] == j)
        label = "LSTM nhỏ (huấn luyện trên " + ("H&M" if name.endswith("hm") else "M5") + ")"
        methods[label] = float(lstm_predict(model, X, S)[pos[0]]) * scale if len(pos) else None
    actual_daily = ds.Q[t + 1: t + 1 + 28, jfull].tolist()
    actual_sum = float(ds.Q[t + 1: t + 1 + r.horizon, jfull].sum()) if t + r.horizon < len(ds.dates) else None
    rows = [{"method": k, "value": v, "abs_error": (abs(v - actual_sum) if (actual_sum is not None and v is not None) else None)} for k, v in methods.items()]
    lo = max(0, t - 119)
    return clean({
        "sku": r.sku, "cutoff_date": str(ds.dates[t].date()), "horizon": r.horizon,
        "history": {"dates": [str(d.date()) for d in ds.dates[lo: t + 1]], "qty": ds.Q[lo: t + 1, jfull].tolist()},
        "future": {"dates": [str(d.date()) for d in ds.dates[t + 1: t + 29]], "qty": actual_daily},
        "actual_sum": actual_sum, "served": mine, "omitted": omitted, "methods": rows,
        "model": {"id": served.get("model"), "version": served.get("version"), "final": art.get("final"), "gate": art.get("gate"), "simulated_training_data": served.get("simulated_training_data")},
        "series_sent": len(req.series),
    })


# ----------------------------------------------------------------------------------------------- buffer
class BufferReq(BaseModel):
    on_hand: int = Field(ge=0, le=10**6)
    reserved: int = Field(ge=0, le=10**6)
    expected_units: float = Field(ge=0, le=10**6)
    horizon_days: float = Field(default=7, gt=0, le=90)
    sync_delay_s: float = Field(gt=0, le=10**6)
    penalty_ratio: float = Field(ge=0, le=1000)
    forecast_age_h: float = Field(default=0, ge=0, le=10**4)
    method: str = "ses"
    p: float = Field(default=0.9, gt=0, lt=1)
    out_of_channel_share: float = Field(default=0.3, ge=0, le=1)
    dispersion_k: float = Field(default=4.0, gt=0, le=1000)
    min_sync_delay_s: float = Field(default=3600, ge=0, le=10**6)
    min_penalty_ratio: float = Field(default=25, ge=0, le=1000)


def run_buffer(r: BufferReq) -> dict:
    from buffer.policy import Config, Forecast, propose
    cfg = Config(p=r.p, out_of_channel_share=r.out_of_channel_share, dispersion_k=r.dispersion_k, min_sync_delay_s=r.min_sync_delay_s, min_penalty_ratio=r.min_penalty_ratio)
    fc = Forecast(r.expected_units, r.horizon_days, r.method, r.forecast_age_h * 3600.0)

    def one(delay, penalty):
        out = propose(r.on_hand, r.reserved, fc, sync_delay_s=delay, now_s=0.0, penalty_ratio=penalty, cfg=cfg)
        return {"buffer": out.buffer_units, "cap": out.cap_units, "source": out.source, "reason": out.reason, "mean_units": out.mean_units}
    main = one(r.sync_delay_s, r.penalty_ratio)
    sweep = [{"sync_delay_s": d, **one(float(d), r.penalty_ratio)} for d in (300, 900, 1800, 3600, 7200, 14400, 28800, 86400)]
    sweep_penalty = [{"penalty_ratio": q, **one(r.sync_delay_s, float(q))} for q in (1, 3, 10, 25, 50, 100)]
    return clean({"result": main, "by_sync_delay": sweep, "by_penalty": sweep_penalty,
                  "available_to_sell": r.on_hand - r.reserved,
                  "note": "Chính sách mặc định tắt (buffer 0): mô phỏng EX03 cho thấy bán vượt tồn hiếm nên buffer chỉ có lợi khi đồng bộ chậm và phạt rất cao."})


# ----------------------------------------------------------------------------------------------- sync health monitor
_mon: dict = {}
_mon_lock = threading.Lock()


def get_monitor():
    with _mon_lock:
        if "m" in _mon:
            return _mon["m"], _mon["source"]
        from sync_health import ForestDetector, Monitor
        from sync_health.simulate import simulate_day
        path = ROOT / "artifacts" / "sync_health" / "iforest.joblib"
        try:
            m, src = Monitor.load(path), "artifact đã huấn luyện (iforest.joblib, kiểm sha256)"
        except Exception:
            train = np.vstack([simulate_day(s)["X"] for s in (1, 2, 3)])
            clean_x = simulate_day(21, clean=True)["X"]
            det = ForestDetector(n_estimators=150, max_samples=512).fit(train)
            m, src = Monitor(det, Monitor.calibrate(det, clean_x), info={"simulated": True}), "huấn luyện nhanh lúc khởi động (không tìm thấy iforest.joblib hợp lệ)"
        _mon["m"], _mon["source"] = m, src
        return m, src


class MonitorPreset(BaseModel):
    scenario: str = "normal"
    length: int = Field(default=20, ge=6, le=120)
    fault_len: int = Field(default=6, ge=1, le=60)
    seed: int = Field(default=0, ge=0, le=1000)


FAULTS = ("normal", "outage", "latency", "storm", "drift", "partial")


def preset_windows(r: MonitorPreset) -> list[dict]:
    from sync_health.schema import FEATURES
    from sync_health.simulate import simulate_day
    if r.scenario not in FAULTS:
        raise HTTPException(422, f"scenario phải là một trong {FAULTS}")
    X = simulate_day(21 + r.seed, clean=True)["X"]
    rng = np.random.default_rng(r.seed)
    start = int(rng.integers(0, max(len(X) - r.length, 1)))
    rows = [dict(zip(FEATURES, map(float, X[start + i]))) for i in range(r.length)]
    n_f = min(r.fault_len, r.length)
    for k in range(n_f):
        w = rows[r.length - n_f + k]
        s = k + 1
        if r.scenario == "outage":
            w.update(fail_rate=1.0, skip_rate=0.0, retry_share=0.9, lat_mean_ms=float("nan"), lat_p95_ms=float("nan"), staleness_s=min(60.0 * s + w["staleness_s"], 3600.0),
                     queue_age_s=min(60.0 * s, 3600.0), fail_streak=5.0 * s, pending_depth=w["pending_depth"] + 20.0 * s)
        elif r.scenario == "latency":
            w.update(lat_mean_ms=w["lat_mean_ms"] * 8, lat_p95_ms=w["lat_p95_ms"] * 10)
        elif r.scenario == "storm":
            w.update(retry_share=0.8, fail_rate=0.4, pending_depth=w["pending_depth"] + 15.0 * s, queue_age_s=min(30.0 * s, 3600.0))
        elif r.scenario == "drift":
            w.update(mismatch_rate=0.35)
        elif r.scenario == "partial":
            w.update(fail_rate=0.35, skip_rate=0.3, mismatch_rate=0.15)
    return rows


class MonitorScore(BaseModel):
    windows: list[dict] = Field(min_length=1, max_length=240)


def score_windows(r: MonitorScore) -> dict:
    from sync_health.schema import FEATURES, InvalidWindow
    m, src = get_monitor()
    rows = []
    for w in r.windows:
        row = {f: w.get(f) for f in FEATURES}
        for k in ("lat_mean_ms", "lat_p95_ms"):
            if row[k] is None:
                row[k] = float("nan")
        rows.append(row)
    try:
        res = m.score_rows(rows)
    except InvalidWindow as e:
        raise HTTPException(422, str(e)) from e
    return clean({"results": res, "threshold": m.threshold, "detector": getattr(m.detector, "name", ""), "source": src, "features": FEATURES, "debounce": m.debounce_n,
                  "note": "Điểm là điểm xếp hạng, không phải xác suất. Mô hình học từ log mô phỏng."})


# ----------------------------------------------------------------------------------------------- reservation lock
class LockReq(BaseModel):
    seed: int = Field(default=101, ge=0, le=10**6)
    kind: str = "livestream"
    peak_mult: float = Field(default=1.0, ge=0.2, le=20)
    scale: float = Field(default=1.0, ge=0.2, le=5)
    sync_s: int = Field(default=15, ge=5, le=600)
    stock_factor: float = Field(default=1.0, ge=0.3, le=3)


def run_lock(r: LockReq) -> dict:
    if r.kind not in ("livestream", "ramp"):
        raise HTTPException(422, "kind phải là livestream hoặc ramp")
    from reservation_lock.detectors import PoissonDetector, RuleDetector, alarm_flags, windows
    from reservation_lock.evaluate import eval_stream
    from reservation_lock.policy_sim import run_policy
    from reservation_lock.stream import simulate_stream
    s = simulate_stream(r.seed, scale=r.scale, forced=r.kind, peak_mult=r.peak_mult)
    ev = s["events"][0]
    hero = int(ev["variants"][0])
    X, meta = windows(s)
    dets = {"poisson": (PoissonDetector(), PoissonDetector.threshold), "rule": (RuleDetector(), RuleDetector.threshold)}
    out_det, alarms = {}, {}
    for name, (d, thr) in dets.items():
        sc = d.score(X, meta, s)
        fl = alarm_flags(sc, meta, thr)
        res = eval_stream(s, meta, fl)
        alarms[name] = meta[fl & (meta[:, 0] == hero), 2].tolist()
        hit = res["events"][0]
        out_det[name] = {"threshold": thr, "detected": bool(hit.get("detected")), "delay_s": hit.get("delay"), "first_alarm_s": (alarms[name][0] if alarms[name] else None),
                         "false_alarm_episodes": res["false_alarm_episodes"], "scores_hero": None}
        m = meta[:, 0] == hero
        out_det[name]["scores_hero"] = {"t": meta[m, 2].tolist(), "score": sc[m].tolist()}
    m = s["v"] == hero
    th = s["t"][m]
    bins = np.bincount((th // 60).astype(int), minlength=180)[:180]
    n_h = int(m.sum())
    rng = np.random.default_rng(r.seed + 7)
    stock = max(5, int(round(r.stock_factor * n_h * 1.1)))
    phases = [int(rng.integers(0, 15)), int(rng.integers(0, 15))]
    base = float(s["lam_hat"][hero])
    pol = {}
    for name, kind, opens in (("Không lock (cố định)", "fixed", []), ("Lock lý tưởng (biết trước)", "oracle", []), ("Lock theo kiểm Poisson", "lock", alarms["poisson"])):
        pol[name] = run_policy(th, s["ch"][m], base, stock, kind, opens, ev["start"], ev["end"], phases, r.sync_s)
    return clean({"event": ev, "hero_variant": hero, "orders_in_burst_variant": n_h, "stock": stock, "orders_per_min": bins.tolist(), "detectors": out_det, "policy": pol,
                  "total_orders_shop": int(len(s["t"])),
                  "note": "Luồng đơn mô phỏng. Tồn đầu kỳ tính theo số đơn thực của biến thể có sóng nên tồn có thể đủ hoặc thiếu tuỳ hệ số."})


# ----------------------------------------------------------------------------------------------- chạy test
_test_lock = threading.Lock()


class TestReq(BaseModel):
    suite: str


def run_tests(r: TestReq) -> dict:
    if r.suite not in TEST_SUITES:
        raise HTTPException(422, f"suite phải là một trong {list(TEST_SUITES)}")
    if not _test_lock.acquire(blocking=False):
        raise HTTPException(409, "Đang chạy một bộ test khác.")
    try:
        cmd = [sys.executable, "-X", "utf8", "-m", "pytest", "-q", "--no-header", "-p", "no:cacheprovider", *TEST_SUITES[r.suite]]
        try:
            p = subprocess.run(cmd, cwd=str(ROOT), capture_output=True, text=True, timeout=420, env={**os.environ, "PYTHONUTF8": "1"})
        except subprocess.TimeoutExpired:
            return {"suite": r.suite, "returncode": None, "output": "Quá thời gian chờ 7 phút.", "passed": False}
        text = (p.stdout + p.stderr).strip()
        return {"suite": r.suite, "returncode": p.returncode, "passed": p.returncode == 0, "output": text[-6000:]}
    finally:
        _test_lock.release()


# ----------------------------------------------------------------------------------------------- ứng dụng
@asynccontextmanager
async def lifespan(app: FastAPI):
    from forecast import serve
    from forecast.model import Deployed
    try:
        serve.state["art"] = Deployed.load(SHOP_MODEL)
        app.state.model_error = None
    except Exception as e:
        app.state.model_error = str(e)
    yield


app = FastAPI(title="Octoflow AI playground", version="1.0.0", lifespan=lifespan)
app.add_middleware(TrustedHostMiddleware, allowed_hosts=ALLOWED_HOSTS)


@app.middleware("http")
async def require_token_for_writes(request, call_next):
    if request.method not in ("GET", "HEAD", "OPTIONS"):
        origin = request.headers.get("origin")
        if origin is not None and origin.split("://", 1)[-1].split(":")[0] not in ALLOWED_HOSTS:
            return JSONResponse(status_code=403, content={"detail": "Origin không được phép."})
        if not secrets.compare_digest(request.headers.get("x-playground-token", ""), TOKEN):
            return JSONResponse(status_code=403, content={"detail": "Thiếu hoặc sai token phiên; hãy tải lại trang."})
    return await call_next(request)


@app.get("/")
def index():
    html = (STATIC / "index.html").read_text(encoding="utf-8").replace("__SESSION_TOKEN__", TOKEN)
    return HTMLResponse(html, headers={"Cache-Control": "no-store"})


@app.get("/favicon.ico", include_in_schema=False)
def favicon():
    from fastapi import Response
    return Response(status_code=204)


@app.get("/api/status")
def status() -> dict:
    from forecast import serve
    art = serve.state.get("art")
    lstm = lstm_models()
    sales = next((str(p) for p in SALES_CANDIDATES if p.exists()), None)
    try:
        import torch  # noqa: F401
        torch_ok = True
    except Exception:
        torch_ok = False
    return clean({
        "forecast_model": ({"dir": str(SHOP_MODEL), "version": art.m.get("version"), "final": art.m.get("final"), "ses_alpha": art.m.get("ses_alpha"),
                            "fallback_only": art.m.get("fallback_only")} if art else None),
        "forecast_model_error": getattr(app.state, "model_error", None),
        "lstm": [k for k in lstm if not k.startswith("_")], "lstm_error": lstm.get("_error"), "torch": torch_ok,
        "monitor_artifact": (ROOT / "artifacts" / "sync_health" / "iforest.joblib").exists(),
        "shop_sales_file": sales, "test_suites": list(TEST_SUITES),
    })


@app.post("/api/forecast/dataset")
def forecast_dataset(body: dict) -> dict:
    kind = body.get("source")
    if kind == "synthetic":
        ds = make_synthetic(SyntheticParams(**(body.get("params") or {})))
    elif kind == "csv":
        ds = parse_sales_csv(str(body.get("text", "")), "csv")
    elif kind == "file":
        path = next((p for p in SALES_CANDIDATES if p.exists()), None)
        if path is None:
            raise HTTPException(404, "Không tìm thấy sales_daily.csv của shop H&M. Đặt biến PLAYGROUND_SALES=<đường dẫn> hoặc dùng tab Tải CSV.")
        ds = parse_sales_csv(path.read_text(encoding="utf-8"), "file")
        ds.note = f"Doanh số thật của shop H&M ({path.name}), ngày gốc 2018-2020."
    else:
        raise HTTPException(422, "source phải là synthetic, csv hoặc file")
    key = _store(ds)
    return clean(dataset_summary(key, ds))


@app.post("/api/forecast/run")
def forecast_run(r: RunForecast) -> dict:
    return run_forecast(r)


@app.post("/api/buffer")
def buffer(r: BufferReq) -> dict:
    return run_buffer(r)


@app.post("/api/monitor/preset")
def monitor_preset(r: MonitorPreset) -> dict:
    return clean({"windows": preset_windows(r)})


@app.post("/api/monitor/score")
def monitor_score(r: MonitorScore) -> dict:
    return score_windows(r)


@app.post("/api/lock")
def lock(r: LockReq) -> dict:
    return run_lock(r)


@app.post("/api/tests")
def tests(r: TestReq) -> dict:
    return run_tests(r)


@app.exception_handler(ValueError)
def value_error(_, exc: ValueError):
    return JSONResponse(status_code=422, content={"detail": str(exc)})
