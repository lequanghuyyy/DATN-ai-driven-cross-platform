"""Lõi dự báo cho shop nhỏ của Octoflow (v5): đặc trưng, ứng viên, khoảng dự báo, mô phỏng tồn kho.

Một đường mã duy nhất cho huấn luyện (shop_train.py) và phục vụ (serve_shop.py) để tránh lệch đặc trưng giữa hai nơi.
Thiết kế cho vài chục đến vài trăm SKU và vài tháng lịch sử: mô hình ít tham số, neo vào mức SES, cổng chọn mô hình ở shop_train.py.
"""
from __future__ import annotations

import warnings

import numpy as np
import pandas as pd

from .baselines import ses_levels, tsb_levels
from .features import HORIZON, Cum, eligible_mask, last_sale_age, origin_features
from .shop_calendar import CAL_COLS, window_table
from .panel import Panel

H = HORIZON
MIN_START = 56  # ngày gốc sớm nhất (cần đủ lịch sử để các cửa sổ 56 ngày có nghĩa)

BASE_COLS = ["hist_days", "s7", "s14", "s28", "s56", "s91", "w1", "w2", "w3", "w4", "w5", "w6", "w7", "w8",
             "act14", "act28", "act91", "ord28", "age", "avg_pos", "ratio7_28", "ratio28_91", "max91", "max28", "conc91",
             "cv2_pos", "adi", "trend28"]
PRICE_COLS = ["pr_vs_max91", "pr_vs_mean91", "pr_chg7"]            # chỉ dùng giá HIỆN TẠI và quá khứ, không cần biết giá kế hoạch
CROSS_COLS = ["x_shop7", "x_shop28", "x_prod_s28", "x_share91", "x_sib_n"]  # tổng cả shop và các biến thể cùng sản phẩm
ATTR_COLS = ["a_cat", "a_size", "a_logprice"]
LGB_COLS = BASE_COLS + PRICE_COLS + CROSS_COLS + ATTR_COLS + CAL_COLS
# Mô hình tiền huấn luyện (học từ nhiều chuỗi ở nơi khác) chỉ dùng đặc trưng không phụ thuộc shop/lịch/danh mục cụ thể
PRIOR_COLS = BASE_COLS + PRICE_COLS + ["x_shop7", "x_shop28"]
GLM_COLS = ["c_dd_next7", "c_mega_next7", "c_bf_next7", "c_hol_next7", "c_gift_next7", "c_tet_pre_next7", "c_tet_off_next7",
            "c_mega_prev7", "c_tet_off_prev7", "pr_vs_max91", "g_trend", "g_share"]


# ---------------------------------------------------------------- chia thời gian
def shop_split(D):
    """Test = n ngày gốc cuối (cách 7 ngày), validation = n ngày gốc liền trước, train = ngày gốc hằng ngày trước đó. None nếu quá ngắn."""
    last = D - 1 - H
    n = min(12, (last - MIN_START - 28) // 14)
    if n < 4:
        return None
    test = [last - 7 * k for k in range(n)][::-1]
    val = [test[0] - 7 * (k + 1) for k in range(n)][::-1]
    return {"n_eval": n, "train": list(range(MIN_START, val[0] - H + 1)), "val": val, "test": test,
            "refit": list(range(MIN_START, test[0] - H + 1)), "all": list(range(MIN_START, last + 1))}


# ---------------------------------------------------------------- đặc trưng
def group_codes(p: Panel):
    if p.attrs is not None and "product_id" in p.attrs:
        return pd.factorize(p.attrs.product_id.fillna("?").astype(str))[0]
    return np.arange(len(p.skus))


def attr_arrays(p: Panel, cat_levels):
    S = len(p.skus)
    if p.attrs is None:
        return np.full(S, np.nan), np.full(S, np.nan)
    cat = p.attrs.category.fillna("").astype(str).map({c: i for i, c in enumerate(cat_levels)}).to_numpy(np.float64)
    size = pd.to_numeric(p.attrs["size"], errors="coerce").to_numpy(np.float64)
    return cat, size


def make_table(p: Panel, origins, cat_levels, with_target=True):
    cum, age = Cum(p.Q, p.O), last_sale_age(p.Q)
    grp = group_codes(p)
    ng = grp.max() + 1
    a_cat, a_size = attr_arrays(p, cat_levels)
    sib_n = np.bincount(grp, minlength=ng)[grp].astype(np.float64)
    frames = []
    for t in origins:
        df = origin_features(int(t), p.dates, p.Q, p.P, cum, age, p.first)
        cur = p.P[t]
        with np.errstate(invalid="ignore", divide="ignore"), warnings.catch_warnings():
            warnings.simplefilter("ignore", category=RuntimeWarning)
            win = p.P[max(t - 90, 0):t + 1]
            df["pr_vs_max91"] = cur / np.nanmax(win, axis=0)
            df["pr_vs_mean91"] = cur / np.nanmean(win, axis=0)
            df["pr_chg7"] = cur / p.P[max(t - 7, 0)]
            tot7, tot28, tot91 = (float(cum.win(cum.q, t, k).sum()) for k in (7, 28, 91))
            df["x_shop7"], df["x_shop28"] = tot7 / max(tot91 / 13.0, 1.0), tot28 / max(tot91 / 3.25, 1.0)
            s28 = cum.win(cum.q, t, 28)
            s91 = cum.win(cum.q, t, 91)
            df["x_prod_s28"] = np.bincount(grp, weights=s28, minlength=ng)[grp]
            df["x_share91"] = s91 / np.maximum(np.bincount(grp, weights=s91, minlength=ng)[grp], 1.0)
            df["x_sib_n"] = sib_n
            df["a_cat"], df["a_size"] = a_cat, a_size
            df["a_logprice"] = np.log1p(np.nan_to_num(cur, nan=0.0))
            df["g_trend"] = np.log((df["s7"] + 1.0) / (df["s28"] / 4.0 + 1.0))
            df["g_share"] = df["x_share91"]
        if with_target:
            df["y"] = cum.q[t + 1 + H] - cum.q[t + 1]
        frames.append(df[eligible_mask(df)])
    tab = pd.concat(frames, ignore_index=True)
    cal = window_table(p.dates, sorted(set(int(t) for t in origins)))
    return tab.merge(cal, on="t", how="left")


# ---------------------------------------------------------------- baseline
def baseline_cols(p: Panel, tab, ses_alpha, tsb_ab):
    ses = ses_levels(p.Q, p.first, ses_alpha)
    tsb = tsb_levels(p.Q, p.first, *tsb_ab)
    t, s = tab.t.to_numpy(), tab.sku_idx.to_numpy()
    tab["f_ses"] = ses[t, s] * H
    tab["f_tsb"] = tsb[t, s] * H
    tab["f_ma91"] = tab["s91"] / 13.0
    return tab


# ---------------------------------------------------------------- GLM nhân tính trên mức SES
class UpliftGLM:
    """f = mức SES x exp(X.beta), X = lịch Việt Nam + giá + xu hướng + tỉ trọng trong sản phẩm. Poisson có phạt L2, ít tham số."""

    def __init__(self, alpha=1.0, cols=GLM_COLS):
        self.alpha, self.cols = alpha, list(cols)

    def fit(self, tab, level):
        from sklearn.linear_model import PoissonRegressor
        ok = level > 0.2
        X = tab.loc[ok, self.cols]
        self.fill = X.median().fillna(0.0)
        Xf = X.fillna(self.fill)
        self.mu = Xf.mean().to_numpy()
        sd = Xf.std(ddof=0).to_numpy()
        self.sd = np.where(sd < 1e-9, 1.0, sd)
        m = PoissonRegressor(alpha=self.alpha, max_iter=500)
        m.fit((Xf.to_numpy() - self.mu) / self.sd, tab.loc[ok, "y"].to_numpy() / level[ok], sample_weight=level[ok])
        self.coef, self.intercept = m.coef_, float(m.intercept_)
        return self

    def predict(self, tab, level):
        X = (tab[self.cols].fillna(self.fill).to_numpy(np.float64) - self.mu) / self.sd
        return level * np.exp(np.clip(X @ self.coef + self.intercept, -3, 3))

    def to_json(self):
        return {"alpha": self.alpha, "cols": self.cols, "mu": list(map(float, self.mu)), "sd": list(map(float, self.sd)),
                "fill": {k: float(v) for k, v in self.fill.items()}, "coef": list(map(float, self.coef)), "intercept": self.intercept}

    @classmethod
    def from_json(cls, d):
        m = cls(d["alpha"], d["cols"])
        m.mu, m.sd, m.fill = np.array(d["mu"]), np.array(d["sd"]), pd.Series(d["fill"])
        m.coef, m.intercept = np.array(d["coef"]), d["intercept"]
        return m


# ---------------------------------------------------------------- chỉ số
def wape(y, f):
    y, f = np.asarray(y, float), np.asarray(f, float)
    return float(np.abs(f - y).sum() / max(y.sum(), 1e-9))


def metrics(y, f):
    y, f = np.asarray(y, float), np.asarray(f, float)
    e = f - y
    return {"wape": wape(y, f), "mae": float(np.abs(e).mean()), "rmse": float(np.sqrt((e ** 2).mean())), "bias": float(e.sum() / max(y.sum(), 1e-9))}


def score(m, ref):
    return 0.5 * m["wape"] / max(ref["wape"], 1e-9) + 0.5 * m["rmse"] / max(ref["rmse"], 1e-9)


def calib(y, f, lo=0.85, hi=1.25):
    return float(np.clip(np.sum(y) / max(np.sum(f), 1e-9), lo, hi))


# ---------------------------------------------------------------- khoảng dự báo theo phần dư chuẩn hoá
def resid_quantiles(y, f, levels=(0.1, 0.9, 0.95)):
    """Phần dư chuẩn hoá r = (y - f)/sqrt(f + 1) (đếm: phương sai ~ trung bình). Trả phân vị của r."""
    r = (np.asarray(y, float) - np.asarray(f, float)) / np.sqrt(np.asarray(f, float) + 1.0)
    return {str(q): float(np.quantile(r, q)) for q in levels}


def interval(f, rq):
    f = np.asarray(f, float)
    s = np.sqrt(f + 1.0)
    return (np.maximum(f + rq["0.1"] * s, 0.0), f + np.maximum(rq["0.9"], 0.0) * s, f + np.maximum(rq["0.95"], 0.0) * s)


# ---------------------------------------------------------------- tồn kho ở cùng mức phục vụ
def find_k(y, f, target=0.95):
    y, f = np.asarray(y, float), np.asarray(f, float)
    lo, hi = 0.0, 50.0
    for _ in range(60):
        mid = (lo + hi) / 2
        if np.minimum(y, mid * f).sum() / max(y.sum(), 1e-9) >= target:
            hi = mid
        else:
            lo = mid
    return hi


def inventory(yv, fv, yt, ft, target=0.95):
    k = find_k(yv, fv, target)
    s = k * np.asarray(ft, float)
    yt = np.asarray(yt, float)
    return {"k": k, "fill_rate": float(np.minimum(yt, s).sum() / max(yt.sum(), 1e-9)), "stock_units": float(s.sum()),
            "excess_per_demand": float(np.maximum(s - yt, 0).sum() / max(yt.sum(), 1e-9))}


def bootstrap_wape(te, col, ref, rng, n=2000):
    """Hiệu WAPE (col - ref) bootstrap theo ngày gốc; trả (trung bình, p05, p95, số ngày gốc thắng, số ngày gốc)."""
    g = te.assign(a=(te[col] - te.y).abs(), b=(te[ref] - te.y).abs()).groupby("t")[["y", "a", "b"]].sum().to_numpy()
    idx = rng.integers(0, len(g), size=(n, len(g)))
    tot = g[idx].sum(axis=1)
    d = tot[:, 1] / tot[:, 0] - tot[:, 2] / tot[:, 0]
    return {"mean": float(d.mean()), "p05": float(np.percentile(d, 5)), "p95": float(np.percentile(d, 95)),
            "origins_beat": int((g[:, 1] < g[:, 2]).sum()), "origins": int(len(g))}
