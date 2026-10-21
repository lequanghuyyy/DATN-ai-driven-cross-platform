"""Dịch vụ suy luận dự báo nhu cầu (FastAPI). Go gọi dịch vụ này qua hợp đồng /forecast.

Nguyên tắc giống phần Go: SKU không đủ bằng chứng thì BỎ QUA (không trả số đoán), mô hình
chỉ đọc lịch sử bán, không bao giờ ghi vào tồn kho.

Hợp đồng đặc trưng: mô hình được huấn luyện với "chỉ số mùa vụ cả cửa hàng" và "thứ hạng giá
trong danh mục". Hai thứ này không suy ra được từ một phần SKU, nên Go phải gửi kèm
`shop_daily_totals` và `catalog_prices`. Thiếu thì các đặc trưng đó là NaN (mô hình vẫn chạy
nhưng kém chính xác hơn; phản hồi ghi rõ `degraded_features`).
"""
from __future__ import annotations

import hashlib
import json
import pathlib
import sys
from datetime import date

import lightgbm as lgb
import numpy as np
import pandas as pd
from fastapi import FastAPI
from pydantic import BaseModel, Field

sys.path.insert(0, str(pathlib.Path(__file__).parent))
from baselines import ses_levels  # noqa: E402
from features import HORIZON, MIN_HISTORY_DAYS, Cum, last_sale_age, origin_features  # noqa: E402
from train import scale_of  # noqa: E402

ROOT = pathlib.Path(__file__).resolve().parents[1]
MODEL_DIR = ROOT / "models"
INTERVAL_LEVEL = 0.8


class Day(BaseModel):
    date: date
    qty: float = Field(ge=0)
    orders: float | None = Field(default=None, ge=0)  # số đơn trong ngày; thiếu thì coi mỗi ngày có bán = 1 đơn
    price: float | None = Field(default=None, gt=0)


class Series(BaseModel):
    sku: str
    daily: list[Day]
    first_sale_date: date | None = None


class DayTotal(BaseModel):
    date: date
    qty: float = Field(ge=0)


class ForecastRequest(BaseModel):
    horizon_days: int = Field(default=HORIZON, ge=1, le=90)
    as_of: date | None = None
    series: list[Series] = Field(max_length=500)
    shop_daily_totals: list[DayTotal] | None = None
    catalog_prices: list[float] | None = None


app = FastAPI(title="Octoflow demand forecast", version="1.0.0")
models: dict[str, lgb.Booster] = {}
meta: dict = {}


@app.on_event("startup")
def load() -> None:
    for name in ("mean", "q10", "q90"):
        models[name] = lgb.Booster(model_file=str(MODEL_DIR / f"demand_{name}.txt"))
    meta.update(json.loads((MODEL_DIR / "model_card.json").read_text(encoding="utf-8")))
    # tệp mô hình phải khớp thẻ mô hình: sai băm = đang chạy mô hình không có hồ sơ
    for name, digest in meta["files"].items():
        if name in ("mean", "q10", "q90"):
            actual = hashlib.sha256((MODEL_DIR / f"demand_{name}.txt").read_bytes()).hexdigest()
            if actual != digest:
                raise RuntimeError(f"demand_{name}.txt does not match model_card.json")


@app.get("/health")
def health() -> dict:
    return {"status": "ok" if len(models) == 3 else "loading", "model": meta.get("model_id"),
            "version": meta.get("version"), "config": meta.get("config"),
            "horizon_days": HORIZON, "interval_level": INTERVAL_LEVEL}


def _build(req: ForecastRequest):
    ends = [s.daily[-1].date for s in req.series if s.daily]
    starts = [s.daily[0].date for s in req.series if s.daily]
    as_of = pd.Timestamp(req.as_of or max(ends))
    dates = pd.date_range(pd.Timestamp(min(starts)), as_of, freq="D")
    n, S = len(dates), len(req.series)
    Q = np.zeros((n, S), dtype=np.float32)
    O = np.zeros((n, S), dtype=np.float32)
    P = np.full((n, S), np.nan, dtype=np.float32)
    first = np.full(S, n, dtype=np.int64)
    for j, s in enumerate(req.series):
        for d in s.daily:
            idx = dates.get_indexer([pd.Timestamp(d.date)])[0]
            if idx < 0:
                continue
            Q[idx, j] += d.qty
            O[idx, j] += d.orders if d.orders is not None else (1.0 if d.qty > 0 else 0.0)
            if d.price is not None:
                P[idx, j] = d.price
        pj = pd.Series(P[:, j]).ffill().to_numpy()
        P[:, j] = pj
        sold = np.flatnonzero(Q[:, j] > 0)
        if s.first_sale_date is not None:
            first[j] = max(dates.get_indexer([pd.Timestamp(s.first_sale_date)], method="bfill")[0], 0)
        elif len(sold):
            first[j] = sold[0]
    shop = None
    if req.shop_daily_totals:
        tot = pd.Series({pd.Timestamp(d.date): d.qty for d in req.shop_daily_totals})
        shop = tot.reindex(dates).fillna(0.0).to_numpy()
    return dates, Q, O, P, first, shop


@app.post("/forecast")
def forecast(req: ForecastRequest) -> dict:
    if not req.series:
        return {"forecasts": [], "omitted": [], "model": meta.get("model_id")}
    dates, Q, O, P, first, shop = _build(req)
    cum = Cum(Q, O)
    age = last_sale_age(Q)
    t = len(dates) - 1
    df = origin_features(t, dates, Q, P, cum, age, first, shop_totals=shop,
                         ref_prices=req.catalog_prices)
    degraded = []
    if shop is None:
        degraded.append("shop_idx7/shop_idx28 tính từ phần SKU gửi lên, không phải cả shop")
    if not req.catalog_prices:
        degraded.append("price_pct/price_rel tính trong phần SKU gửi lên, không phải cả danh mục")
    ok = ((df["hist_days"] >= MIN_HISTORY_DAYS) & (df["act91"] >= 1)).to_numpy()
    scaled = bool(meta.get("scaled_target"))
    out, omitted = [], []
    scale_h = req.horizon_days / HORIZON  # mô hình học 7 ngày; ngoài 7 ngày chỉ là quy đổi tỉ lệ
    if ok.any():
        X = df.loc[ok, meta["features"]]  # đúng danh sách đặc trưng ghi trong thẻ mô hình
        mult = scale_of(df.loc[ok]).to_numpy() if scaled else 1.0
        mean = np.maximum(models["mean"].predict(X) * mult, 0)
        # quy tắc lai đã chọn trên validation: SKU bán ít (< ngưỡng trong 91 ngày) dùng SES
        rule = meta["point_forecast_rule"]
        ses = ses_levels(Q, first, rule["ses_alpha"])[t][ok] * HORIZON
        low = df.loc[ok, "s91"].to_numpy() < rule["if_sales_91d_below"]
        mean = np.where(low, ses, mean)
        # hai phân vị được huấn luyện trực tiếp trên đơn vị sản phẩm (không chuẩn hoá)
        lo = np.maximum(models["q10"].predict(X), 0)
        hi = np.maximum(models["q90"].predict(X), 0)
        lo, hi = np.minimum(lo, mean), np.maximum(hi, mean)
    pos = {int(j): k for k, j in enumerate(np.flatnonzero(ok))}
    for j, s in enumerate(req.series):
        if j not in pos:
            omitted.append({"sku": s.sku, "reason": "insufficient_history"})
            continue
        k = pos[j]
        row = df.iloc[j]
        out.append({
            "sku": s.sku, "horizon_days": req.horizon_days,
            "method": "ses" if low[k] else "lightgbm",
            "expected_units": float(mean[k] * scale_h), "lower_units": float(lo[k] * scale_h),
            "upper_units": float(hi[k] * scale_h), "interval_level": INTERVAL_LEVEL,
            "rationale": f"Bán {row['s28']:.0f} sp trong 28 ngày, {row['act28']:.0f} ngày có đơn; "
                         f"mô hình {meta.get('model_id')} {meta.get('version')}.",
        })
    return {"forecasts": out, "omitted": omitted, "model": meta.get("model_id"), "version": meta.get("version"),
            "horizon_native_days": HORIZON, "scaled_to_horizon": req.horizon_days != HORIZON,
            "degraded_features": degraded}
