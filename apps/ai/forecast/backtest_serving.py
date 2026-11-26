"""Backtest của dịch vụ dự báo ĐANG PHỤC VỤ (đúng đường Go gọi) trên doanh số shop thật: 12 tuần gốc, so các phương pháp người bán chọn được.

Chạy: python -m forecast.backtest_serving DIR_APPS_AI DIR_DATA_SHOP   (DATA_SHOP có sales_daily.csv và variants.csv)
LSTM được nạp từ artifacts/forecast/lstm/lstm_hm.pt qua SHOP_LSTM_PATH như khi chạy thật."""
import pathlib
import sys

import numpy as np
import pandas as pd

AI = pathlib.Path(sys.argv[1])
DATA = pathlib.Path(sys.argv[2])
sys.path.insert(0, str(AI))

from fastapi.testclient import TestClient  # noqa: E402

from forecast import serve  # noqa: E402

serve.MODEL_DIR = AI / "artifacts" / "forecast" / "shop-hm"
serve.LSTM_PATH = str(AI / "artifacts" / "forecast" / "lstm" / "lstm_hm.pt")

sales = pd.read_csv(DATA / "sales_daily.csv", parse_dates=["date"])
var = pd.read_csv(DATA / "variants.csv").set_index("sku")
end = sales["date"].max()
piv = sales.pivot_table(index="date", columns="sku", values="qty", aggfunc="sum").reindex(pd.date_range(sales["date"].min(), end), fill_value=0).fillna(0)
orders = sales.pivot_table(index="date", columns="sku", values="orders", aggfunc="sum").reindex(piv.index, fill_value=0).fillna(0)


def request(origin, method):
    series = []
    lo = origin - pd.Timedelta(days=399)
    for sku in piv.columns:
        s = piv.loc[lo:origin, sku]
        nz = s[s > 0]
        if nz.empty:
            continue
        o = orders.loc[lo:origin, sku]
        daily = [{"date": d.date().isoformat(), "qty": float(q), "orders": float(o[d])} for d, q in nz.items()]
        meta = var.loc[sku]
        series.append({"sku": sku, "daily": daily, "product_id": meta["product_id"], "category": meta["category"], "size": str(meta["size"])})
    return {"horizon_days": 7, "as_of": origin.date().isoformat(), "method": method, "series": series}


def ses(origin, sku, alpha):
    s = piv.loc[:origin, sku].to_numpy()
    first = np.flatnonzero(s > 0)
    if len(first) == 0:
        return 0.0
    level = s[first[0]]
    for v in s[first[0] + 1:]:
        level = alpha * v + (1 - alpha) * level
    return level * 7


rows = []
with TestClient(serve.app) as client:
    origins = [end - pd.Timedelta(days=7 * k) for k in range(12, 0, -1)]
    for origin in origins:
        actual = piv.loc[origin + pd.Timedelta(days=1): origin + pd.Timedelta(days=7)].sum()
        for method in ("auto", "ses", "naive", "lstm"):
            out = client.post("/forecast", json=request(origin, method)).json()
            for f in out["forecasts"]:
                a = float(actual[f["sku"]])
                rows.append((origin, method, f["sku"], f["expected_units"], f["lower_units"], f["upper_units"], f["q95_units"], a, f["method"]))
        for sku in piv.columns:
            if piv.loc[:origin, sku].sum() > 0:
                a = float(actual[sku])
                rows.append((origin, "ses_alpha_0.1_reference", sku, ses(origin, sku, 0.1), np.nan, np.nan, np.nan, a, "ref"))

df = pd.DataFrame(rows, columns=["origin", "arm", "sku", "f", "lo", "hi", "q95", "a", "used"])
# compare arms on the SAME sku-origin pairs the service answered for
common = df[df.arm == "auto"][["origin", "sku"]].drop_duplicates()
print(f"origins: {df.origin.nunique()}, sku-origin pairs answered: {len(common)}, actual units in those pairs: {df.merge(common)[df.merge(common).arm=='auto'].a.sum():.0f}")
print()
print(f"{'arm':26s} {'WAPE':>7s} {'bias':>7s}")
for arm, g in df.merge(common).groupby("arm"):
    wape = (g.f - g.a).abs().sum() / g.a.sum()
    print(f"{arm:26s} {wape:7.3f} {g.f.sum() / g.a.sum() - 1:+7.1%}")
auto = df.merge(common)
auto = auto[auto.arm == "auto"]
print()
print("deployed 'auto' method(s) used:", auto.used.value_counts().to_dict())
l = df.merge(common); l = l[l.arm == "lstm"]
print("lstm methods used:", l.used.value_counts().to_dict())
print(f"LSTM 80% interval coverage: {((l.a >= l.lo) & (l.a <= l.hi)).mean():.3f}; actual above q95: {(l.a > l.q95).mean():.3f}")
print(f"80% interval coverage (target 0.80): {((auto.a >= auto.lo) & (auto.a <= auto.hi)).mean():.3f}")
print(f"actual above q95 (target <= 0.05):    {(auto.a > auto.q95).mean():.3f}")
print(f"share of pairs with zero actual sales: {(auto.a == 0).mean():.2f}")

c = df.merge(common)
per = {}
for arm in ("ses", "lstm", "naive"):
    g = c[c.arm == arm].groupby("origin")
    per[arm] = g.apply(lambda x: (x.f - x.a).abs().sum() / max(x.a.sum(), 1e-9))
d = (per["lstm"] - per["ses"])
print()
print("per-origin WAPE lstm - ses (negative = LSTM better):")
print(" ".join(f"{v:+.3f}" for v in d.to_numpy()))
print(f"LSTM better in {(d < 0).sum()}/{len(d)} origins; mean diff {d.mean():+.3f}; sd {d.std():.3f}; t-interval half-width {2.201 * d.std() / len(d) ** 0.5:.3f}")
d2 = (per["lstm"] - per["naive"])
print(f"LSTM vs naive better in {(d2 < 0).sum()}/{len(d2)} origins; mean diff {d2.mean():+.3f}")
