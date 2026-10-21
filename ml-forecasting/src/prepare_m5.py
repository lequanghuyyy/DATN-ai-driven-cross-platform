"""M5 (Walmart) -> ma trận ngày x chuỗi, mẫu 3.000 chuỗi item-store ngẫu nhiên (seed cố định).

Đây là dữ liệu NGOÀI MIỀN, chưa từng được nhìn khi thiết kế mô hình v1. Không chọn hay chỉnh gì dựa trên nó.
"""
import hashlib
import json
import pathlib
import zipfile

import numpy as np
import pandas as pd

ROOT = pathlib.Path(__file__).resolve().parents[1]
OUT = ROOT / "data/m5"
SEED = 20261021
N = 3000

z = zipfile.ZipFile(OUT / "m5.zip")
sales = pd.read_csv(z.open("sales_train_evaluation.csv"))
cal = pd.read_csv(z.open("calendar.csv"), usecols=["date", "wm_yr_wk"])
cal["d"] = ["d_%d" % (i + 1) for i in range(len(cal))]  # bản mirror không có cột d; hàng theo thứ tự d_1..d_1969
rng = np.random.default_rng(SEED)
pick = np.sort(rng.choice(len(sales), N, replace=False))
sub = sales.iloc[pick].reset_index(drop=True)
dcols = [c for c in sub.columns if c.startswith("d_")]
Q = sub[dcols].to_numpy(np.float32).T  # [ngày, chuỗi]
dates = pd.to_datetime(cal.set_index("d").loc[dcols, "date"].to_numpy())
wk = cal.set_index("d").loc[dcols, "wm_yr_wk"].to_numpy()

prices = pd.read_csv(z.open("sell_prices.csv"))
prices["key"] = prices["store_id"] + "|" + prices["item_id"]
prices = prices.set_index(["key", "wm_yr_wk"])["sell_price"]
keys = (sub["store_id"] + "|" + sub["item_id"]).to_numpy()
P = np.full(Q.shape, np.nan, dtype=np.float32)
uw = np.unique(wk)
wk_idx = np.searchsorted(uw, wk)
for j, k in enumerate(keys):
    try:
        s = prices.loc[k]
    except KeyError:
        continue
    arr = np.full(len(uw), np.nan, dtype=np.float32)
    weeks = s.index.to_numpy()
    keep = np.isin(weeks, uw)  # bảng giá có cả tuần ngoài giai đoạn bán
    arr[np.searchsorted(uw, weeks[keep])] = s.to_numpy(np.float32)[keep]
    P[:, j] = arr[wk_idx]
first = np.array([int(np.argmax(Q[:, j] > 0)) if (Q[:, j] > 0).any() else Q.shape[0] for j in range(Q.shape[1])])
np.savez_compressed(OUT / "panel.npz", Q=Q, P=P, dates=dates.values.astype("datetime64[ns]"), first=first,
                    ids=(sub["item_id"] + "_" + sub["store_id"]).to_numpy().astype(str), cat=sub["cat_id"].to_numpy().astype(str), store=sub["store_id"].to_numpy().astype(str))
manifest = {"source": "M5 Forecasting (Walmart) via Nixtla mirror; sales_train_evaluation.csv", "series_total": int(len(sales)),
            "series_sampled": N, "seed": SEED, "days": int(Q.shape[0]), "date_min": str(dates[0].date()), "date_max": str(dates[-1].date()),
            "zero_share": float((Q == 0).mean()), "sha256_panel": hashlib.sha256((OUT / "panel.npz").read_bytes()).hexdigest()}
(OUT / "manifest.json").write_text(json.dumps(manifest, indent=2))
print(manifest)
