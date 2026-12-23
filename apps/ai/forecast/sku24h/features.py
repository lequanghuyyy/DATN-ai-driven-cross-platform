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
# Cột của LightGBM (nghiên cứu ai01, a2_train.py: GBM_COLS). Thứ tự phải đúng thứ tự lúc train.
GBM_EXTRA = ["log_lag2", "log_lag3", "log_lag4", "log_lag5", "log_lag6", "log_mean14", "log_same_wd", "log_std7", "log_std28", "log_max7",
             "log_max28", "nz7", "days_since_sale", "trend", "log_ewm", "weekday"]
GBM_COLUMNS = NUMERIC + GBM_EXTRA
EWM_WEIGHTS = 2.0 ** (-np.arange(LONG) / 7)  # trọng số của độ trễ k là EWM_WEIGHTS[k-1], nửa đời 7 ngày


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


def gbm_features(window: np.ndarray, weekday: int) -> dict[str, float]:
    """22 cột `GBM_COLUMNS` cho LightGBM, cùng đầu vào với `row_features` (n = len(window), 7 <= n <= 28).

    Phải trùng `features()` của nghiên cứu ai01 cho dòng có n kỳ đã biết: ngày trước lần bán đầu tiên không có trong
    `window` và được coi là 0 ở những chỗ nghiên cứu đọc số 0 (tổng 14/28 ngày, max 28 ngày), còn mẫu số thì theo n.
    """
    w = np.asarray(window, dtype=float)[-LONG:]
    n = len(w)
    if n < MIN_PERIODS:
        raise ValueError(f"cần ít nhất {MIN_PERIODS} kỳ")
    base = row_features(w, weekday)
    f = {c: base[c] for c in NUMERIC}
    for k in range(2, 7):
        f[f"log_lag{k}"] = float(np.log1p(w[-k]))
    s7, s28 = w[-7:].sum(), w.sum()
    f["log_mean14"] = float(np.log((w[-14:].sum() + 0.5) / min(n, 14)))
    same = [w[-k] for k in (7, 14, 21, 28) if n >= k]  # cùng thứ với ngày đích; chỉ các độ trễ nằm trong lịch sử đã biết
    f["log_same_wd"] = float(np.log((sum(same) + 0.5) / len(same)))
    f["log_std7"] = float(np.log1p(np.sqrt(max((w[-7:] ** 2).sum() / 7 - np.square(s7 / 7), 0.0))))
    f["log_std28"] = float(np.log1p(np.sqrt(max((w ** 2).sum() / n - np.square(s28 / n), 0.0))))
    f["log_max7"], f["log_max28"] = float(np.log1p(w[-7:].max())), float(np.log1p(w.max()))
    f["nz7"] = float((w[-7:] > 0).sum())
    sold = np.flatnonzero(w > 0)
    f["days_since_sale"] = float(n - 1 - sold[-1]) if len(sold) else float(n)  # không bán ngày nào trong window: n
    f["trend"] = float(f["log_mean7"] - np.log((w[-14:-7].sum() + 0.5) / 7)) if n >= 14 else 0.0
    ew = ws = 0.0
    for k in range(1, n + 1):  # cộng lần lượt theo độ trễ như nghiên cứu để trùng tới bit cuối
        ew += EWM_WEIGHTS[k - 1] * w[-k]
        ws += EWM_WEIGHTS[k - 1]
    f["log_ewm"] = float(np.log((ew + 0.5) / ws))
    f["weekday"] = float(weekday)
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
