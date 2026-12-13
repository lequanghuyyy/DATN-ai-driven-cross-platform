"""Đọc lịch sử bán theo ngày thành ma trận (ngày × SKU).

Quy ước (TASK T02.1): ngày trước khi SKU xuất hiện lần đầu là *chưa biết* (NaN), không phải 0.
Ngày trống sau khi đã xuất hiện được quy ước 0 số bán.
"""
from __future__ import annotations

import hashlib
from dataclasses import dataclass
from pathlib import Path

import numpy as np
import pandas as pd


@dataclass(frozen=True)
class Panel:
    dates: pd.DatetimeIndex
    skus: np.ndarray          # (S,) chuỗi
    Q: np.ndarray             # (T, S) số chiếc; NaN = chưa biết
    first: np.ndarray         # (S,) chỉ số ngày xuất hiện đầu tiên
    product: np.ndarray       # (S,) mã sản phẩm (để gom cụm khi ước lượng độ bất định)
    category: np.ndarray      # (S,)
    data_sha256: str

    @property
    def n_days(self) -> int:
        return len(self.dates)


def file_sha256(path: Path) -> str:
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def load_hm(root: Path) -> Panel:
    """`root` là thư mục octoflow_hm_products (chứa du_lieu_ban_hang/)."""
    sales_path = Path(root) / "du_lieu_ban_hang" / "sales_daily.csv"
    var_path = Path(root) / "du_lieu_ban_hang" / "variants.csv"
    s = pd.read_csv(sales_path, dtype={"sku": str}, parse_dates=["date"])
    v = pd.read_csv(var_path, dtype=str)
    if s.duplicated(["date", "sku"]).any():
        raise ValueError("sales_daily có khóa (date, sku) trùng")
    if (s["qty"] < 0).any() or s["qty"].isna().any():
        raise ValueError("sales_daily có qty âm hoặc thiếu")
    skus = np.array(sorted(s["sku"].unique()))
    dates = pd.date_range(s["date"].min(), s["date"].max(), freq="D")
    di = dates.get_indexer(s["date"])
    si = np.searchsorted(skus, s["sku"].to_numpy())
    Q = np.zeros((len(dates), len(skus)))
    Q[di, si] = s["qty"].to_numpy()  # qty = số chiếc bán gộp trong ngày, không dùng `orders`
    first = np.full(len(skus), len(dates), dtype=int)
    np.minimum.at(first, si, di)
    for j, f in enumerate(first):
        Q[:f, j] = np.nan
    meta = v.set_index("sku")
    missing = set(skus) - set(meta.index)
    if missing:
        raise ValueError(f"{len(missing)} SKU không có trong variants.csv")
    return Panel(dates, skus, Q, first, meta.loc[skus, "product_id"].to_numpy(), meta.loc[skus, "category"].to_numpy(),
                 file_sha256(sales_path))
