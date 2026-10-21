"""Chronos-Bolt-small zero-shot: chuỗi tổng theo tuần (7 ngày) tới ngày gốc, dự báo 1 bước = tuần kế tiếp.

Kỳ vọng = trung bình 9 phân vị (0.1..0.9) mà Bolt dự báo trực tiếp; khoảng 80% = phân vị 0.1 và 0.9.
Không huấn luyện gì, nên không có chuyện chọn tham số trên test.
"""
from __future__ import annotations

import sys
import time

import numpy as np
import torch
from chronos import BaseChronosPipeline

from exp_common import JOBS, ROOT, H, load, save_pred, split, table_for
from features import Cum

LOCAL = ROOT / "models_ext/chronos-bolt-small"  # bản tải bằng curl từ huggingface.co/amazon/chronos-bolt-small
MODEL = str(LOCAL) if LOCAL.exists() else "amazon/chronos-bolt-small"
CONTEXT_WEEKS = 52
LEVELS = [0.1, 0.2, 0.3, 0.4, 0.5, 0.6, 0.7, 0.8, 0.9]


def contexts(cum, first, t, skus):
    """[n, CONTEXT_WEEKS] tuần cũ -> mới; NaN cho tuần trước lần bán đầu tiên của SKU."""
    out = np.full((len(skus), CONTEXT_WEEKS), np.nan, dtype=np.float32)
    for k in range(CONTEXT_WEEKS):  # k=0 là tuần gần nhất
        hi = t - 7 * k
        if hi < 0:
            continue
        lo = max(hi - 6, 0)
        week = (cum.q[hi + 1] - cum.q[lo])[skus]
        valid = first[skus] <= hi  # SKU đã tồn tại ít nhất đến cuối tuần đó
        col = CONTEXT_WEEKS - 1 - k
        out[:, col] = np.where(valid, week, np.nan)
    return out


def main():
    torch.set_num_threads(8)
    pipe = BaseChronosPipeline.from_pretrained(MODEL, device_map="cuda" if torch.cuda.is_available() else "cpu", torch_dtype=torch.float32)
    jobs = JOBS
    for ds, fold, stride in jobs:
        data = load(ds)
        cum = Cum(data.Q, data.O)
        sp = split(data.D, fold, stride)
        tab = table_for(data, sp["train"] + sp["val"] + sp["test"] + sp["refit"], f"f{fold}")
        for part, key in (("val", "val"), ("test", "test")):
            df = tab[tab.t.isin(sp[key])].reset_index(drop=True)
            mean = np.zeros(len(df))
            q10 = np.zeros(len(df))
            q90 = np.zeros(len(df))
            t0 = time.time()
            for t, g in df.groupby("t"):
                ctx = contexts(cum, data.first, int(t), g.sku_idx.to_numpy())
                for s in range(0, len(g), 512):
                    batch = [torch.tensor(r) for r in ctx[s:s + 512]]
                    qs, _ = pipe.predict_quantiles(batch, prediction_length=1, quantile_levels=LEVELS)
                    qs = qs[:, 0, :].numpy()  # [batch, 9]
                    idx = g.index[s:s + 512]
                    mean[idx] = np.maximum(qs.mean(axis=1), 0)
                    q10[idx], q90[idx] = np.maximum(qs[:, 0], 0), np.maximum(qs[:, -1], 0)
            df["f_chronos"], df["q10_chronos"], df["q90_chronos"] = mean, q10, q90
            save_pred(f"chronos_{part}", ds, fold, df, ["f_chronos", "q10_chronos", "q90_chronos"])
            print(ds, fold, part, len(df), f"{time.time()-t0:.0f}s", flush=True)


if __name__ == "__main__":
    main()
