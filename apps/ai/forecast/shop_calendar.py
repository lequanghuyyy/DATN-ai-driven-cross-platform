"""Lịch Việt Nam biết trước cho dự báo bán hàng (ngày sale thương mại điện tử, lễ, Tết, ngày tặng quà).

Chỉ dùng ngày dương lịch cố định + ngày mùng 1 Tết (bảng cứng, kiểm tra được). Không đoán ngày âm lịch khác.
Mọi đặc trưng cho ngày gốc t chỉ nhìn lịch của t+1..t+7 (biết trước) và t-6..t (đã qua).
"""
from __future__ import annotations

import numpy as np
import pandas as pd

CAL_VERSION = "vn-cal/1"
# Mùng 1 Tết Nguyên Đán (dương lịch). Nguồn: lịch âm-dương công bố; bảng này là phần duy nhất dùng âm lịch.
TET_DAY1 = {2022: "2022-02-01", 2023: "2023-01-22", 2024: "2024-02-10", 2025: "2025-01-29", 2026: "2026-02-17",
            2027: "2027-02-06", 2028: "2028-01-26", 2029: "2029-02-13", 2030: "2030-02-03"}
MEGA = {(9, 9), (10, 10), (11, 11), (12, 12)}
HOLIDAY = {(1, 1), (4, 30), (5, 1), (9, 2)}
GIFT = {(2, 14), (3, 8), (6, 1), (10, 20), (11, 20), (12, 24), (12, 25)}
FLAG_COLS = ["dd", "mega", "bf", "hol", "gift", "tet_pre", "tet_off"]


def _black_friday(year):
    d = pd.Timestamp(year=year, month=11, day=1)
    fridays = [d + pd.Timedelta(days=i) for i in range(30) if (d + pd.Timedelta(days=i)).dayofweek == 4 and (d + pd.Timedelta(days=i)).month == 11]
    return fridays[3]


def day_flags(dates: pd.DatetimeIndex) -> pd.DataFrame:
    """Cờ 0/1 từng ngày: dd = ngày đôi (m.m), mega = 9.9/10.10/11.11/12.12, bf = Black Friday, hol = lễ,
    gift = ngày tặng quà, tet_pre = 21 ngày trước mùng 1 Tết (mua sắm dồn), tet_off = mùng 1..mùng 7 (nghỉ Tết)."""
    dates = pd.DatetimeIndex(dates)
    md = list(zip(dates.month, dates.day))
    out = pd.DataFrame(index=dates)
    out["dd"] = [float(m == d) for m, d in md]
    out["mega"] = [float((m, d) in MEGA) for m, d in md]
    bfs = {_black_friday(y) for y in range(dates.year.min(), dates.year.max() + 1)}
    out["bf"] = [float(t.normalize() in bfs) for t in dates]
    out["hol"] = [float((m, d) in HOLIDAY) for m, d in md]
    out["gift"] = [float((m, d) in GIFT) for m, d in md]
    tet = pd.DatetimeIndex([pd.Timestamp(v) for v in TET_DAY1.values()])
    pre, off = np.zeros(len(dates)), np.zeros(len(dates))
    for t1 in tet:
        delta = (dates - t1).days
        pre += ((delta >= -21) & (delta <= -1))
        off += ((delta >= 0) & (delta <= 6))
    out["tet_pre"], out["tet_off"] = np.clip(pre, 0, 1), np.clip(off, 0, 1)
    return out


NEXT_COLS = [f"c_{c}_next7" for c in FLAG_COLS]
PREV_COLS = ["c_mega_prev7", "c_dd_prev7", "c_tet_off_prev7"]
CAL_COLS = NEXT_COLS + PREV_COLS


def window_table(dates: pd.DatetimeIndex, origins) -> pd.DataFrame:
    """Đặc trưng lịch cho từng ngày gốc (chỉ số vị trí trong `dates`). `dates` có thể ngắn hơn t+7: lịch được tính tiếp theo từng ngày."""
    dates = pd.DatetimeIndex(dates)
    last = int(max(origins)) if len(list(origins)) else 0
    ext = pd.date_range(dates[0], dates[min(last, len(dates) - 1)] + pd.Timedelta(days=7), freq="D")
    fl = day_flags(ext)
    rows = []
    for t in origins:
        t = int(t)
        nxt = fl.iloc[t + 1:t + 8]
        prv = fl.iloc[max(t - 6, 0):t + 1]
        r = {"t": t}
        for c in FLAG_COLS:
            r[f"c_{c}_next7"] = float(nxt[c].sum())
        r["c_mega_prev7"], r["c_dd_prev7"], r["c_tet_off_prev7"] = float(prv["mega"].sum()), float(prv["dd"].sum()), float(prv["tet_off"].sum())
        rows.append(r)
    return pd.DataFrame(rows)
