"""Hạ tầng chung cho thí nghiệm v2: nạp dataset, chia thời gian, bảng đặc trưng, lưu dự báo.

Mọi thứ theo PROTOCOL_v2.md. Hàm ở đây không chứa quyết định chọn mô hình.
"""
from __future__ import annotations

import pathlib
import sys

import numpy as np
import pandas as pd

sys.path.insert(0, str(pathlib.Path(__file__).parent))
from features import HORIZON, build_table, load_matrices  # noqa: E402

ROOT = pathlib.Path(__file__).resolve().parents[1]
PRED = ROOT / "preds"
PRED.mkdir(exist_ok=True)
H = HORIZON

import os  # noqa: E402

# Bước lấy mẫu ngày gốc khi huấn luyện trên A (1 = dùng hết; Colab ít CPU đặt A_STRIDE=2 cho nhanh gấp đôi).
A_STRIDE = int(os.environ.get("A_STRIDE", "1"))
JOBS = [("A", 0, A_STRIDE), ("A", 1, A_STRIDE), ("A", 2, A_STRIDE), ("B", 0, 3)]


class Data:
    def __init__(self, name, dates, Q, P, O, first):
        self.name, self.dates, self.Q, self.P, self.O, self.first = name, dates, Q, P, O, first
        self.D, self.S = Q.shape


def load(name) -> Data:
    if name == "A":
        dates, skus, Q, P, O, first = load_matrices(ROOT / "data/processed/panel.parquet")
        return Data("A", dates, Q, P, O, first)
    if name == "B":  # M5
        z = np.load(ROOT / "data/m5/panel.npz")  # chỉ mảng số/chuỗi, không cần pickle
        Q = z["Q"].astype(np.float32)
        return Data("B", pd.DatetimeIndex(z["dates"]), Q, z["P"].astype(np.float32), (Q > 0).astype(np.float32), z["first"].astype(np.int64))
    raise ValueError(name)


def split(D, fold=0, train_stride=1):
    """fold 0 = 12 tuần cuối; fold k lùi thêm 12k tuần. Nhãn của train kết thúc trước validation."""
    last = D - 1 - H - 84 * fold
    test = [last - 7 * k for k in range(12)][::-1]
    val = [test[0] - 7 * (k + 1) for k in range(12)][::-1]
    train_cut = val[0] - H
    train = list(range(91, train_cut + 1, train_stride))
    refit_cut = test[0] - H
    refit = list(range(91, refit_cut + 1, train_stride))
    return {"train": train, "val": val, "test": test, "refit": refit}


def table_for(data: Data, origins, tag):
    cache = ROOT / f"data/table_{data.name}_{tag}.parquet"
    if cache.exists():
        return pd.read_parquet(cache)
    t = build_table(data.dates, data.Q, data.P, data.O, data.first, sorted(set(origins)))
    t.to_parquet(cache)
    return t


def save_pred(name, ds, fold, df, cols):
    out = df[["t", "sku_idx"] + cols]
    out.to_parquet(PRED / f"{ds}_f{fold}_{name}.parquet")


def load_pred(name, ds, fold):
    return pd.read_parquet(PRED / f"{ds}_f{fold}_{name}.parquet")


def metrics(y, f):
    y = np.asarray(y, dtype=np.float64)
    f = np.asarray(f, dtype=np.float64)
    e = f - y
    return {"n": int(len(y)), "wape": float(np.abs(e).sum() / max(y.sum(), 1e-9)), "mae": float(np.abs(e).mean()),
            "rmse": float(np.sqrt((e ** 2).mean())), "bias": float(e.sum() / max(y.sum(), 1e-9))}


def device():
    """CUDA (Colab/NVIDIA) -> DirectML (AMD trên Windows) -> CPU."""
    import torch
    if torch.cuda.is_available():
        return torch.device("cuda")
    try:
        import torch_directml
        return torch_directml.device()
    except Exception:
        return torch.device("cpu")
