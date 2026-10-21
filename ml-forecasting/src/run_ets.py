"""ETS tự động (statsmodels) trên chuỗi tuần, mẫu 600 dòng (ngày gốc x SKU) ngẫu nhiên mỗi tập (seed cố định).

Với mỗi chuỗi thử hai cấu hình (mức đơn; mức + xu hướng giảm dần) và lấy AIC nhỏ hơn. Lỗi khớp -> dùng trung bình 8 tuần.
Chỉ để so sánh trên cùng mẫu; không dùng làm mô hình triển khai (chậm, và chưa chắc ổn định trên chuỗi thưa).
"""
from __future__ import annotations

import warnings

import numpy as np
from statsmodels.tsa.holtwinters import ExponentialSmoothing

from exp_common import JOBS, H, load, save_pred, split, table_for
from features import Cum
from run_chronos import CONTEXT_WEEKS, contexts

N = 600
warnings.filterwarnings("ignore")


def forecast_one(series):
    s = series[~np.isnan(series)]
    if len(s) < 8:
        return float("nan"), "short"
    best, kind = None, "ses"
    for trend in (None, "add"):
        try:
            m = ExponentialSmoothing(s + 1e-3, trend=trend, damped_trend=(trend is not None), initialization_method="estimated").fit()
            if best is None or m.aic < best[0]:
                best, kind = (m.aic, float(m.forecast(1)[0])), "damped" if trend else "ses"
        except Exception:
            continue
    if best is None:
        return float(s[-8:].mean()), "fallback"
    return max(best[1], 0.0), kind


def main():
    for ds, fold, stride in JOBS:
        data = load(ds)
        cum = Cum(data.Q, data.O)
        sp = split(data.D, fold, stride)
        tab = table_for(data, sp["train"] + sp["val"] + sp["test"] + sp["refit"], f"f{fold}")
        for part in ("val", "test"):
            df = tab[tab.t.isin(sp[part])].reset_index(drop=True)
            rng = np.random.default_rng(20261021 + fold)
            df = df.iloc[np.sort(rng.choice(len(df), N, replace=False))].reset_index(drop=True)
            f = np.full(len(df), np.nan)
            kinds = []
            for i, (t, s) in enumerate(zip(df.t.to_numpy(), df.sku_idx.to_numpy())):
                ctx = contexts(cum, data.first, int(t), np.array([s]))[0]
                f[i], k = forecast_one(ctx)
                kinds.append(k)
            df["f_ets"] = f
            save_pred(f"ets_{part}", ds, fold, df, ["f_ets"])
            print(ds, fold, part, "ets kinds", {k: kinds.count(k) for k in set(kinds)}, flush=True)


if __name__ == "__main__":
    main()
