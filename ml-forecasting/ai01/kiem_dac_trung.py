"""Kiểm tra: 12 cột đặc trưng tính theo lô ở a2_train phải TRÙNG với hàm row_features mà ứng dụng dùng khi phục vụ.
Chạy: python kiem_dac_trung.py <đường dẫn apps/ai>
"""
import sys
import numpy as np
sys.path.insert(0, sys.argv[1])
from forecast.sku24h.features import row_features, COLUMNS   # code của ứng dụng
import a2_train as A

D = A.load("hm")
rng = np.random.default_rng(1)
rows = rng.choice(len(D["Q"]), 300, replace=False)
days = np.arange(7, D["Q"].shape[1])
f, ok = A.features(D["Q"][rows], D["first"][rows], D["weekday"], days)
ii, jj = np.nonzero(ok)
pick = rng.choice(len(ii), 4000, replace=False)
worst = 0.0
for k in pick:
    i, t = rows[ii[k]], days[jj[k]]
    lo = max(D["first"][i], t - 28)
    ref = row_features(D["Q"][i, lo:t], int(D["weekday"][t]))
    for c in COLUMNS:
        worst = max(worst, abs(ref[c] - f[c][ii[k], jj[k]]))
    # đặc trưng thêm: so với cách tính trực tiếp
    w = D["Q"][i, lo:t].astype(float); n = len(w)
    chk = {"log_max7": np.log1p(w[-7:].max()), "log_max28": np.log1p(w.max()), "nz7": (w[-7:] > 0).sum(),
           "days_since_sale": (n if not (w > 0).any() else n - 1 - np.nonzero(w > 0)[0][-1]), "log_mean14": np.log((w[-14:].sum() + .5) / min(n, 14)),
           "log_std28": np.log1p(w.std()), "log_std7": np.log1p(w[-7:].std()), "log_lag3": np.log1p(w[-3]),
           "log_ewm": np.log(((w * A.WT[-n:]).sum() + .5) / A.WT[-n:].sum()),
           "log_same_wd": np.log((sum(w[-k] for k in (7, 14, 21, 28) if n >= k) + .5) / max(1, sum(n >= k for k in (7, 14, 21, 28)))),
           "trend": (np.log((w[-7:].sum() + .5) / 7) - np.log((w[-14:-7].sum() + .5) / 7)) if n >= 14 else 0.0}
    for c, v in chk.items():
        d = abs(v - f[c][ii[k], jj[k]])
        assert d < 1e-6, (c, v, f[c][ii[k], jj[k]], n)
print("12 cột của ứng dụng: lệch lớn nhất", worst)
assert worst < 1e-9
print("OK: đặc trưng theo lô trùng với code phục vụ của ứng dụng, đặc trưng thêm đúng với cách tính trực tiếp")
