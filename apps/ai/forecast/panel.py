"""Đọc doanh số hằng ngày của Octoflow (xuất từ PostgreSQL bằng sql/extract_sales.sql) thành ma trận ngày x SKU.

sales_daily.csv : date, sku, qty, orders, unit_price [, returned_qty, channel]
variants.csv    : sku, product_id, category, color, size, price   (thuộc tính lấy từ danh mục, KHÔNG suy từ chuỗi SKU)

Quy tắc nhu cầu (đặt trước, ghi vào manifest): đơn huỷ đã bị loại ngay trong SQL; mặc định nhu cầu = SỐ LƯỢNG ĐÃ ĐẶT (gross),
`demand="net"` trừ thêm returned_qty. Ngày chốt theo Asia/Ho_Chi_Minh (SQL đã đổi múi giờ). Ngày không có dòng nào = 0 đơn vị.
"""
from __future__ import annotations

import hashlib
import pathlib
from dataclasses import dataclass

import numpy as np
import pandas as pd


@dataclass
class Panel:
    dates: pd.DatetimeIndex
    skus: np.ndarray
    Q: np.ndarray       # [ngày, SKU] số lượng
    P: np.ndarray       # giá (VND), NaN khi chưa bán
    O: np.ndarray       # số đơn
    first: np.ndarray   # chỉ số ngày bắt đầu bán của từng SKU
    attrs: pd.DataFrame | None
    data_hash: str
    demand: str


def file_hash(*paths):
    h = hashlib.sha256()
    for p in paths:
        if p and pathlib.Path(p).exists():
            h.update(pathlib.Path(p).read_bytes())
    return h.hexdigest()


def load_panel(sales_csv, variants_csv=None, demand="gross", end_date=None) -> Panel:
    df = pd.read_csv(sales_csv, parse_dates=["date"])
    need = {"date", "sku", "qty"}
    if not need <= set(df.columns):
        raise ValueError(f"sales_daily.csv thiếu cột {need - set(df.columns)}")
    if (df.qty < 0).any():
        raise ValueError("qty âm trong sales_daily.csv")
    if "orders" not in df:
        df["orders"] = (df.qty > 0).astype(float)
    if "unit_price" not in df:
        df["unit_price"] = np.nan
    if demand == "net":
        df["qty"] = (df.qty - df.get("returned_qty", 0)).clip(lower=0)
    elif demand != "gross":
        raise ValueError("demand phải là gross hoặc net")
    last = pd.Timestamp(end_date) if end_date else df.date.max()
    dates = pd.date_range(df.date.min(), last, freq="D")
    skus = np.array(sorted(df.sku.unique()))
    d_idx = dates.get_indexer(df.date)
    keep = d_idx >= 0
    s_idx = pd.Index(skus).get_indexer(df.sku)
    shape = (len(dates), len(skus))
    Q, O = np.zeros(shape, np.float32), np.zeros(shape, np.float32)
    P = np.full(shape, np.nan, np.float32)
    np.add.at(Q, (d_idx[keep], s_idx[keep]), df.qty.to_numpy(np.float32)[keep])
    np.add.at(O, (d_idx[keep], s_idx[keep]), df.orders.to_numpy(np.float32)[keep])
    P[d_idx[keep], s_idx[keep]] = df.unit_price.to_numpy(np.float32)[keep]
    P = pd.DataFrame(P).ffill().to_numpy(np.float32)  # giá giữ nguyên đến lần đổi giá kế tiếp
    first = np.full(len(skus), len(dates), np.int64)
    np.minimum.at(first, s_idx[keep], d_idx[keep])
    attrs = None
    if variants_csv and pathlib.Path(variants_csv).exists():
        attrs = pd.read_csv(variants_csv).drop_duplicates("sku").set_index("sku").reindex(skus).reset_index()
    return Panel(dates, skus, Q, P, O, first, attrs, file_hash(sales_csv, variants_csv), demand)
