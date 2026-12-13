"""Đặc trưng cho một kỳ 24 giờ. Chỉ dùng các ngày *trước* ngày đích t (TASK T03.2).

Một dòng = (SKU j, ngày đích t). Đủ điều kiện khi có ít nhất MIN_PERIODS ngày liên tiếp đã biết ngay trước t
(Mean7 của OctoFlow cần 7). Dùng chung điều kiện cho Poisson và Mean7 để so sánh công bằng.
"""
from __future__ import annotations

import numpy as np
import pandas as pd

MIN_PERIODS = 7
LONG = 28
NUMERIC = ["log_mean7", "log_mean28", "log_lag1", "log_lag7", "share_sold28", "log_periods"]
DOW = [f"dow{d}" for d in range(1, 7)]  # thứ hai là mốc
COLUMNS = NUMERIC + DOW


def mean7_baseline(sum7: np.ndarray | float) -> np.ndarray | float:
    """Mean7 của OctoFlow: (tổng 7 ngày + 0,5) / 7."""
    return (np.asarray(sum7, dtype=float) + 0.5) / 7.0


def row_features(window: np.ndarray, weekday: int) -> dict[str, float]:
    """`window`: số bán các ngày đã biết ngay trước ngày đích, cũ → mới, độ dài >= MIN_PERIODS."""
    w = np.asarray(window, dtype=float)[-LONG:]
    n = len(w)
    sum7 = w[-7:].sum()
    f = {
        "sum7": sum7,
        "log_mean7": float(np.log(mean7_baseline(sum7))),
        "log_mean28": float(np.log((w.sum() + 0.5) / n)),
        "log_lag1": float(np.log1p(w[-1])),
        "log_lag7": float(np.log1p(w[-7])),
        "share_sold28": float((w > 0).mean()),
        "log_periods": float(np.log(n)),
    }
    for d in range(1, 7):
        f[f"dow{d}"] = 1.0 if weekday == d else 0.0
    return f


def build_rows(Q: np.ndarray, first: np.ndarray, dates: pd.DatetimeIndex, origins: list[int]) -> pd.DataFrame:
    """Dựng bảng dòng cho các ngày đích `origins` (chỉ số ngày). Chỉ dòng đủ điều kiện được giữ."""
    out = []
    for t in origins:
        wd = dates[t].weekday()
        for j in range(Q.shape[1]):
            hist = t - first[j]
            if hist < MIN_PERIODS:
                continue
            lo = max(first[j], t - LONG)
            r = row_features(Q[lo:t, j], wd)
            r.update(t=t, j=j, y=float(Q[t, j]), hist=int(hist))
            out.append(r)
    return pd.DataFrame(out)
