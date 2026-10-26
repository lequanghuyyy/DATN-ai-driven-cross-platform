"""Các mô hình đối chứng (baseline) chạy trên cùng bảng đặc trưng với mô hình học máy."""
from __future__ import annotations

import numpy as np

from .features import HORIZON


def ses_levels(Q, first, alpha):
    """Mức SES theo ngày (vector hoá theo SKU). level[d] dùng dữ liệu <= d."""
    D, S = Q.shape
    out = np.zeros((D, S), dtype=np.float32)
    level = np.zeros(S, dtype=np.float32)
    for d in range(D):
        started = first <= d
        is_first = first == d
        level = np.where(is_first, Q[d], np.where(started, alpha * Q[d] + (1 - alpha) * level, 0.0))
        out[d] = level
    return out


def tsb_levels(Q, first, alpha, beta):
    """Teunter-Syntetos-Babai: xác suất có đơn x cỡ đơn trung bình, hợp cho nhu cầu thưa."""
    D, S = Q.shape
    out = np.zeros((D, S), dtype=np.float32)
    p = np.zeros(S, dtype=np.float32)
    m = np.zeros(S, dtype=np.float32)
    for d in range(D):
        started = first <= d
        z = (Q[d] > 0).astype(np.float32)
        is_first = first == d
        p = np.where(is_first, z, np.where(started, p + beta * (z - p), 0.0))
        m = np.where(is_first, np.where(z > 0, Q[d], 0.0),
                     np.where(started & (z > 0), np.where(m == 0, Q[d], m + alpha * (Q[d] - m)), m))
        out[d] = p * m
    return out


def attach(table, Q, first, params):
    """Thêm cột dự báo của từng baseline vào bảng (đã có cột t, sku_idx)."""
    t = table["t"].to_numpy()
    s = table["sku_idx"].to_numpy()
    table["f_naive_w1"] = table["s7"]
    table["f_ma28"] = table["s28"] / 4.0
    table["f_ma91"] = table["s91"] / 13.0
    ses = ses_levels(Q, first, params["ses_alpha"])
    table["f_ses"] = ses[t, s] * HORIZON
    tsb = tsb_levels(Q, first, params["tsb_alpha"], params["tsb_beta"])
    table["f_tsb"] = tsb[t, s] * HORIZON
    # cùng kỳ năm trước, nhân với tốc độ tăng gần đây (chỉ có khi SKU đã tồn tại năm trước)
    table["f_yoy"] = table["yoy_next"] * np.clip(table["yoy_growth"], 0.2, 5.0)
    return table
