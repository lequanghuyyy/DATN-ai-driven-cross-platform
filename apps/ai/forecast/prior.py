"""Tiền huấn luyện cho shop nhỏ: học từ nhiều chuỗi bán lẻ để làm ứng viên "prior" (PROTOCOL_v5.md).

Mỗi cửa hàng M5 được coi như một "shop" riêng (đặc trưng cả-shop tính trong từng cửa hàng), chỉ dùng đặc trưng không phụ thuộc shop/lịch/danh mục
(PRIOR_COLS) nên đem sang shop khác được. Nhãn của dữ liệu huấn luyện kết thúc TRƯỚC cửa sổ 330 ngày cuối: phép đo thu nhỏ (emulate_shop.py)
không bao giờ thấy giai đoạn này, giống tình huống thật: mô hình dựng sẵn từ trước, shop dùng sau.

  python train_prior.py --panel B --out ../models/prior_m5        # ghi prior_m5.txt + prior_m5.json
Chỉ dùng panel B (3.000 chuỗi). Panel C và D không được đụng tới: C để gỡ lỗi, D để báo cáo.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import pathlib

import lightgbm as lgb
import numpy as np
import pandas as pd

from .core import H, PRIOR_COLS, make_table
from .panel import Panel

ROOT = pathlib.Path(__file__).resolve().parents[1]
PANEL_FILES = {"m5": {"B": "m5/panel.npz", "C": "m5/panel_C.npz", "D": "m5/panel_D.npz"},
               "hm": {"B": "hm/panel_B.npz", "C": "hm/panel_C.npz", "D": "hm/panel_D.npz"}}
WINDOW = 330  # cửa sổ cuối của M5 dành cho phép đo thu nhỏ; prior không được thấy nhãn nằm trong đó
PARAMS = dict(objective="tweedie", tweedie_variance_power=1.5, learning_rate=0.05, num_leaves=31, min_data_in_leaf=200, feature_fraction=0.8,
              bagging_fraction=0.8, bagging_freq=1, lambda_l2=20.0, max_bin=127, verbose=-1, seed=7, num_threads=2)


def store_panels(panel_name, max_series=0, seed=1, source="m5"):
    z = np.load(ROOT / "data" / PANEL_FILES[source][panel_name])
    dates = pd.DatetimeIndex(z["dates"])
    Q, P, store, ids = z["Q"].astype(np.float32), z["P"].astype(np.float32), z["store"].astype(str), z["ids"].astype(str)
    keep = np.arange(len(ids))
    if max_series and len(ids) > max_series:
        keep = np.sort(np.random.default_rng(seed).choice(len(ids), max_series, replace=False))
    for st in sorted(set(store[keep])):
        idx = keep[store[keep] == st]
        q, pr = Q[:, idx], P[:, idx]
        first = np.array([int(np.argmax(q[:, j] > 0)) if (q[:, j] > 0).any() else q.shape[0] for j in range(q.shape[1])])
        yield st, Panel(dates, ids[idx], q, pr, (q > 0).astype(np.float32), first, None, "", "gross")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--panel", default="B", choices=["B"])  # cố ý chỉ cho phép B
    ap.add_argument("--source", default="m5", choices=["m5", "hm"])
    ap.add_argument("--out", required=True)
    ap.add_argument("--stride", type=int, default=7)
    ap.add_argument("--max-series", type=int, default=0, help="chỉ để kiểm tra mã nhanh; không dùng khi huấn luyện thật")
    a = ap.parse_args()
    tr_frames, va_frames = [], []
    for st, p in store_panels(a.panel, a.max_series, source=a.source):
        D = len(p.dates)
        t_max = D - 1 - H - WINDOW                     # nhãn của ngày gốc này kết thúc ngay trước cửa sổ đo
        val_origins = list(range(t_max - 7 * 7, t_max + 1, 7))
        train_origins = list(range(91, val_origins[0] - H + 1, a.stride))
        tab = make_table(p, sorted(set(train_origins + val_origins)), [], with_target=True)
        tab["store"] = st
        tr_frames.append(tab[tab.t.isin(train_origins)])
        va_frames.append(tab[tab.t.isin(val_origins)])
        print(st, "dòng train", len(tr_frames[-1]), "val", len(va_frames[-1]), flush=True)
    tr, va = pd.concat(tr_frames, ignore_index=True), pd.concat(va_frames, ignore_index=True)
    d = lgb.Dataset(tr[PRIOR_COLS], tr.y)
    b = lgb.train(PARAMS, d, num_boost_round=1500, valid_sets=[lgb.Dataset(va[PRIOR_COLS], va.y, reference=d)], callbacks=[lgb.early_stopping(100, verbose=False)])
    out = pathlib.Path(a.out)
    out.parent.mkdir(parents=True, exist_ok=True)
    model_file = out.with_suffix(".txt")
    b.save_model(str(model_file), num_iteration=b.best_iteration)
    pv = b.predict(va[PRIOR_COLS], num_iteration=b.best_iteration)
    info = {"trained_on": f"{a.source.upper()} panel {a.panel} ({int(tr.sku_idx.nunique())} chỉ số SKU x {tr.store.nunique()} cửa hàng)", "rows_train": int(len(tr)), "rows_val": int(len(va)),
            "best_iteration": int(b.best_iteration), "val_wape": float(np.abs(pv - va.y).sum() / max(va.y.sum(), 1)), "val_wape_ma91": float(np.abs(va.s91 / 13 - va.y).sum() / max(va.y.sum(), 1)),
            "features": PRIOR_COLS, "label_cutoff_note": f"nhãn kết thúc trước {WINDOW} ngày cuối của {a.source.upper()}", "sha256": hashlib.sha256(model_file.read_bytes()).hexdigest()}
    out.with_suffix(".json").write_text(json.dumps(info, indent=2, ensure_ascii=False), encoding="utf-8")
    print(info)


if __name__ == "__main__":
    main()
