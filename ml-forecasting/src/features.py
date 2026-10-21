"""Dựng đặc trưng dự báo cho mọi (ngày gốc, SKU) từ ma trận doanh số theo ngày.

Mọi đặc trưng chỉ dùng dữ liệu có ngày <= ngày gốc t (không rò rỉ tương lai).
Hàm này dùng chung cho huấn luyện, đánh giá và dịch vụ suy luận, để đặc trưng lúc chạy
thật giống hệt lúc huấn luyện.
"""
from __future__ import annotations

import numpy as np
import pandas as pd

HORIZON = 7
MIN_HISTORY_DAYS = 56
ACTIVE_WINDOW = 91


def load_matrices(panel_path):
    """Trả về (dates, skus, Q, P, O): ma trận [ngày x SKU] số lượng, giá, số đơn."""
    panel = pd.read_parquet(panel_path)
    dates = pd.DatetimeIndex(sorted(panel["date"].unique()))
    skus = np.array(sorted(panel["StockCode"].unique()))
    d_idx = dates.get_indexer(panel["date"])
    s_idx = pd.Index(skus).get_indexer(panel["StockCode"])
    shape = (len(dates), len(skus))
    Q = np.zeros(shape, dtype=np.float32)
    O = np.zeros(shape, dtype=np.float32)
    P = np.full(shape, np.nan, dtype=np.float32)
    Q[d_idx, s_idx] = panel["qty"].to_numpy(np.float32)
    O[d_idx, s_idx] = panel["orders"].to_numpy(np.float32)
    P[d_idx, s_idx] = panel["price"].to_numpy(np.float32)
    first = np.full(len(skus), len(dates), dtype=np.int64)
    np.minimum.at(first, s_idx, d_idx)
    return dates, skus, Q, P, O, first


class Cum:
    """Tổng tích luỹ để lấy tổng cửa sổ trong O(1)."""

    def __init__(self, Q, O):
        z = np.zeros((1, Q.shape[1]), dtype=np.float64)
        self.q = np.vstack([z, np.cumsum(Q, axis=0, dtype=np.float64)])
        self.o = np.vstack([z, np.cumsum(O, axis=0, dtype=np.float64)])
        self.a = np.vstack([z, np.cumsum((Q > 0).astype(np.float64), axis=0)])
        self.q2 = np.vstack([z, np.cumsum(Q.astype(np.float64) ** 2, axis=0)])

    def win(self, arr, t, k):
        """Tổng các ngày (t-k, t]."""
        lo = max(t + 1 - k, 0)
        return arr[t + 1] - arr[lo]


def last_sale_age(Q):
    """Số ngày kể từ lần bán gần nhất tại mỗi ngày (inf nếu chưa bán)."""
    D, S = Q.shape
    age = np.full((D, S), np.inf, dtype=np.float32)
    cur = np.full(S, np.inf, dtype=np.float32)
    for d in range(D):
        cur = cur + 1
        cur[Q[d] > 0] = 0
        age[d] = cur
    return age


def origin_features(t, dates, Q, P, cum, age, first, shop_totals=None, ref_prices=None):
    """Đặc trưng cho một ngày gốc t, mọi SKU. Trả DataFrame (mỗi hàng một SKU).

    Lúc huấn luyện hai tham số cuối để None (tính từ chính ma trận = cả cửa hàng). Lúc suy luận
    chỉ có một phần SKU nên Go gửi thêm `shop_totals` (tổng số lượng cả shop theo ngày, cùng độ
    dài `dates`) và `ref_prices` (giá các SKU đang bán trong cả danh mục) để đặc trưng không lệch.
    """
    S = Q.shape[1]
    hist = (t - first + 1).astype(np.float32)
    f = {"hist_days": hist}
    for k in (7, 14, 28, 56, 91):
        f[f"s{k}"] = cum.win(cum.q, t, k)
    for w in range(1, 9):  # tổng từng tuần: tuần gần nhất w1 ... tuần thứ 8
        hi = t - 7 * (w - 1)
        lo_total = cum.q[max(hi + 1, 0)] - cum.q[max(hi + 1 - 7, 0)] if hi >= 0 else np.zeros(S)
        f[f"w{w}"] = lo_total
    for k in (14, 28, 91):
        f[f"act{k}"] = cum.win(cum.a, t, k)
    f["ord28"] = cum.win(cum.o, t, 28)
    f["age"] = age[t]
    f["avg_pos"] = np.where(f["act91"] > 0, f["s91"] / np.maximum(f["act91"], 1), 0.0)
    f["ratio7_28"] = f["s7"] / np.maximum(f["s28"], 1.0)
    f["ratio28_91"] = f["s28"] / np.maximum(f["s91"], 1.0)
    for w in range(9, 14):  # thêm các tuần cũ hơn để thấy mùa vụ chậm
        hi = t - 7 * (w - 1)
        f[f"w{w}"] = cum.q[max(hi + 1, 0)] - cum.q[max(hi + 1 - 7, 0)] if hi >= 0 else np.zeros(S)
    f["s182"] = cum.win(cum.q, t, 182)
    f["s364"] = cum.win(cum.q, t, 364)
    lo91 = max(t - 90, 0)
    f["max91"] = Q[lo91:t + 1].max(axis=0)
    f["max28"] = Q[max(t - 27, 0):t + 1].max(axis=0)
    f["conc91"] = f["max91"] / np.maximum(f["s91"], 1.0)
    act = np.maximum(f["act91"], 1.0)
    mean_pos = f["s91"] / act
    var_pos = np.maximum(cum.win(cum.q2, t, 91) / act - mean_pos ** 2, 0.0)
    f["cv2_pos"] = np.where(f["act91"] > 0, var_pos / np.maximum(mean_pos ** 2, 1e-9), np.nan)
    f["adi"] = np.minimum(np.minimum(hist, 91.0), 91.0) / act
    f["trend28"] = (f["s28"] - (f["s56"] - f["s28"])) / np.maximum(f["s56"] - f["s28"], 1.0)
    price = P[t].copy()
    f["price"] = price
    f["log_price"] = np.log1p(np.nan_to_num(price, nan=0.0))
    # cùng kỳ năm trước (364 ngày = đúng 52 tuần, giữ nguyên thứ trong tuần)
    ty = t - 364
    if ty >= 1:
        yoy_next = cum.q[ty + 1 + HORIZON] - cum.q[ty + 1]
        yoy_trail = cum.win(cum.q, ty, 28)
        valid = first <= ty - 28
        f["yoy_next"] = np.where(valid, yoy_next, np.nan)
        f["yoy_trail28"] = np.where(valid, yoy_trail, np.nan)
        f["yoy_growth"] = np.where(valid, f["s28"] / np.maximum(yoy_trail, 1.0), np.nan)
    else:
        for name in ("yoy_next", "yoy_trail28", "yoy_growth"):
            f[name] = np.full(S, np.nan)
    d = dates[t]
    f["doy"] = np.full(S, d.dayofyear, dtype=np.float32)
    f["month"] = np.full(S, d.month, dtype=np.float32)
    f["dow"] = np.full(S, d.dayofweek, dtype=np.float32)
    xmas = pd.Timestamp(year=d.year, month=12, day=25)
    if d > xmas:
        xmas = pd.Timestamp(year=d.year + 1, month=12, day=25)
    f["days_to_xmas"] = np.full(S, (xmas - d).days, dtype=np.float32)
    # Chỉ số mùa vụ của cả cửa hàng (tỷ lệ, không phụ thuộc đơn vị): tuần/28 ngày gần nhất so với mức 91 ngày
    if shop_totals is not None:
        tot = np.asarray(shop_totals, dtype=np.float64)
        m7, m28, m91 = (float(tot[max(t + 1 - k, 0):t + 1].sum()) for k in (7, 28, 91))
    else:
        m7, m28, m91 = (float(cum.win(cum.q, t, k).sum()) for k in (7, 28, 91))
    f["shop_idx7"] = np.full(S, m7 / max(m91 / 13.0, 1.0), dtype=np.float64)
    f["shop_idx28"] = np.full(S, m28 / max(m91 / 3.25, 1.0), dtype=np.float64)
    # Giá tương đối: thứ hạng phần trăm của giá trong các SKU đang bán (không phụ thuộc tiền tệ)
    live = (f["act91"] > 0) & np.isfinite(price) & (price > 0)
    pct = np.full(S, np.nan)
    if ref_prices is not None:
        ref = np.sort(np.asarray(ref_prices, dtype=np.float64))
        ref = ref[np.isfinite(ref) & (ref > 0)]
        pct[live] = (np.searchsorted(ref, price[live], side="right") / max(len(ref), 1)) if len(ref) else np.nan
        med = float(np.median(ref)) if len(ref) else 1.0
    else:
        if live.sum() > 1:
            pct[live] = pd.Series(price[live]).rank(pct=True).to_numpy()
        med = float(np.median(price[live])) if live.any() else 1.0
    f["price_pct"] = pct
    f["price_rel"] = np.where(live, price / max(med, 1e-6), np.nan)
    f["market_s7"] = np.full(S, m7, dtype=np.float64)
    f["market_s28"] = np.full(S, m28, dtype=np.float64)
    df = pd.DataFrame(f)
    df["sku_idx"] = np.arange(S)
    df["t"] = t
    return df


def eligible_mask(df):
    """Điều kiện chung cho mọi mô hình: đủ lịch sử và có bán trong 91 ngày gần nhất."""
    return (df["hist_days"] >= MIN_HISTORY_DAYS) & (df["act91"] >= 1)


def build_table(dates, Q, P, O, first, origins, horizon=HORIZON, with_target=True):
    cum = Cum(Q, O)
    age = last_sale_age(Q)
    frames = []
    for t in origins:
        df = origin_features(t, dates, Q, P, cum, age, first)
        if with_target:
            df["y"] = cum.q[t + 1 + horizon] - cum.q[t + 1]
        frames.append(df[eligible_mask(df)])
    return pd.concat(frames, ignore_index=True)
