"""M5 (Walmart) -> ma trận ngày x chuỗi, mẫu 3.000 chuỗi item-store ngẫu nhiên (seed cố định).

Đây là dữ liệu NGOÀI MIỀN. Không chọn hay chỉnh gì dựa trên nó.
  python prepare_m5.py          -> B: seed 20261021 (đã dùng trong v2)          -> panel.npz
  python prepare_m5.py C        -> C: seed 20261022, rời hẳn B, chưa từng được nhìn -> panel_C.npz
  python prepare_m5.py D        -> D (v4): seed 20261023, rời hẳn B và C, chưa từng được nhìn -> panel_D.npz
Mọi lần chạy cũng ghi data/m5/cal.npz (lịch sự kiện/SNAP theo ngày, dùng cho v4).
"""
import hashlib
import json
import pathlib
import sys
import zipfile

import numpy as np
import pandas as pd

ROOT = pathlib.Path(__file__).resolve().parents[2]
OUT = ROOT / "data/m5"
NAME = sys.argv[1] if len(sys.argv) > 1 else "B"
SEED = {"B": 20261021, "C": 20261022, "D": 20261023}[NAME]
N = 3000

z = zipfile.ZipFile(OUT / "m5.zip")
sales = pd.read_csv(z.open("sales_train_evaluation.csv"))
cal = pd.read_csv(z.open("calendar.csv"))
cal["d"] = ["d_%d" % (i + 1) for i in range(len(cal))]  # bản mirror không có cột d; hàng theo thứ tự d_1..d_1969
pick_b = np.sort(np.random.default_rng(20261021).choice(len(sales), N, replace=False))
if NAME == "B":
    pick = pick_b
else:  # C: lấy từ phần còn lại, rời hẳn B; D: rời hẳn B và C
    rest = np.setdiff1d(np.arange(len(sales)), pick_b)
    pick_c = np.sort(np.random.default_rng(20261022).choice(rest, N, replace=False))
    if NAME == "C":
        pick = pick_c
    else:
        rest = np.setdiff1d(rest, pick_c)
        pick = np.sort(np.random.default_rng(SEED).choice(rest, N, replace=False))
        assert not np.intersect1d(pick, pick_c).size
    assert not np.intersect1d(pick, pick_b).size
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
ev = cal.set_index("d").loc[dcols]
et = lambda k: ((ev["event_type_1"] == k) | (ev["event_type_2"] == k)).to_numpy(np.float32)
np.savez_compressed(OUT / "cal.npz", dates=dates.values.astype("datetime64[ns]"),
                    ev_any=(ev["event_name_1"].notna() | ev["event_name_2"].notna()).to_numpy(np.float32),
                    ev_sport=et("Sporting"), ev_cult=et("Cultural"), ev_nat=et("National"), ev_rel=et("Religious"),
                    snap_CA=ev["snap_CA"].to_numpy(np.float32), snap_TX=ev["snap_TX"].to_numpy(np.float32), snap_WI=ev["snap_WI"].to_numpy(np.float32))
first = np.array([int(np.argmax(Q[:, j] > 0)) if (Q[:, j] > 0).any() else Q.shape[0] for j in range(Q.shape[1])])
FILE = "panel.npz" if NAME == "B" else f"panel_{NAME}.npz"
np.savez_compressed(OUT / FILE, Q=Q, P=P, dates=dates.values.astype("datetime64[ns]"), first=first,
                    ids=(sub["item_id"] + "_" + sub["store_id"]).to_numpy().astype(str), cat=sub["cat_id"].to_numpy().astype(str), store=sub["store_id"].to_numpy().astype(str))
manifest = {"name": NAME, "source": "M5 Forecasting (Walmart) via Nixtla mirror; sales_train_evaluation.csv", "series_total": int(len(sales)),
            "series_sampled": N, "seed": SEED, "days": int(Q.shape[0]), "date_min": str(dates[0].date()), "date_max": str(dates[-1].date()),
            "zero_share": float((Q == 0).mean()), "sha256_panel": hashlib.sha256((OUT / FILE).read_bytes()).hexdigest()}
(OUT / ("manifest.json" if NAME == "B" else f"manifest_{NAME}.json")).write_text(json.dumps(manifest, indent=2))
print(manifest)
