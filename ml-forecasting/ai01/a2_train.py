"""Bước 2 - train và chấm các mô hình dự báo số bán 24 giờ của từng SKU (tổng mọi nơi bán).

Đầu vào của mọi mô hình giống ứng dụng: tối đa 28 ngày bán gần nhất của chính SKU + thứ trong tuần.
Mô hình: TB7 (không train), hồi quy Poisson, hồi quy nhị thức âm NB2, LightGBM (mục tiêu Poisson).
Độ phân tán NB cho TB7/Poisson/LightGBM được ước lượng trên 28 ngày cuối của tập train (không đụng validation/test).

Chạy:  python a2_train.py hm|m5 val     -> train, lưu mô hình, chấm trên validation
       python a2_train.py hm|m5 test    -> KHÔNG train lại; nạp mô hình đã lưu, chấm trên test (chỉ sau khi khoá protocol)
"""
import json, sys, time
from pathlib import Path
import numpy as np
from scipy import optimize, special, stats

HERE = Path(__file__).resolve().parent
OUT = HERE / "out"
MIN_PERIODS, LONG, CAL_DAYS = 7, 28, 28
WT = 2.0 ** (-np.arange(27, -1, -1) / 7)   # cũ -> mới, nửa đời 7 ngày
APP_NUM = ["log_mean7", "log_mean28", "log_lag1", "log_lag7", "share_sold28", "log_periods"]
APP_COLS = APP_NUM + [f"dow{d}" for d in range(1, 7)]
EXTRA = ["log_lag2", "log_lag3", "log_lag4", "log_lag5", "log_lag6", "log_mean14", "log_same_wd", "log_std7", "log_std28", "log_max7",
         "log_max28", "nz7", "days_since_sale", "trend", "log_ewm", "weekday"]
GBM_COLS = APP_NUM + EXTRA
RIDGE = 1e-4
SEED = 20261219
STRATA = [(0.2, 1), (1, 5), (5, 20), (20, 1e9)]


# ---------------------------------------------------------------- dữ liệu
def load(ds):
    if ds == "hm":
        z = np.load(OUT / "hm_panel.npz", allow_pickle=False)
        Q = z["Y"].sum(1).astype(np.float32)
        return {"Q": Q, "first": z["first"], "in_sim": z["in_sim"], "cluster": z["cluster"], "weekday": z["weekday"], "val0": int(z["val0"]),
                "test0": int(z["test0"]), "sel0": int(z["sel0"]), "t_start": MIN_PERIODS, "shop": np.zeros(len(Q), np.int8)}
    z = np.load(OUT / "m5_panel.npz", allow_pickle=False)
    Qs, fs, ss, cl, sh = [], [], [], [], []
    for k, shop in enumerate(("CA", "TX", "WI")):
        Qs.append(z[f"Y_{shop}"].sum(1).astype(np.float32)); fs.append(z[f"first_{shop}"]); ss.append(z[f"in_sim_{shop}"])
        cl.append(z["ids"]); sh.append(np.full(len(z["ids"]), k, np.int8))
    return {"Q": np.concatenate(Qs), "first": np.concatenate(fs), "in_sim": np.concatenate(ss), "cluster": np.concatenate(cl),
            "weekday": z["weekday"], "val0": int(z["val0"]), "test0": int(z["test0"]), "sel0": int(z["sel0"]), "t_start": LONG,
            "shop": np.concatenate(sh)}


# ---------------------------------------------------------------- đặc trưng
def features(Q, first, weekday, days):
    """Đặc trưng cho các ngày đích `days` (mảng chỉ số ngày tăng dần) của mọi chuỗi trong Q (m, T).
    Trả về dict cột -> (m, len(days)) và mặt nạ đủ điều kiện. Chỉ dùng các ngày TRƯỚC ngày đích."""
    Q = Q.astype(np.float64)
    m, T = Q.shape
    d = np.asarray(days)
    cs = np.concatenate([np.zeros((m, 1)), np.cumsum(Q, 1)], 1)
    cq = np.concatenate([np.zeros((m, 1)), np.cumsum(Q * Q, 1)], 1)
    cz = np.concatenate([np.zeros((m, 1)), np.cumsum(Q > 0, 1)], 1)
    n = np.clip(d[None, :] - first[:, None], 0, LONG).astype(np.float64)
    ok = (d[None, :] - first[:, None]) >= MIN_PERIODS
    nn = np.maximum(n, 1)
    win = lambda c, k: c[:, d] - c[:, np.maximum(d - k, 0)]
    lag = lambda k: Q[:, np.maximum(d - k, 0)]
    s7, s14, s28 = win(cs, 7), win(cs, 14), win(cs, 28)
    f = {"sum7": s7}
    f["log_mean7"] = np.log((s7 + 0.5) / 7)
    f["log_mean28"] = np.log((s28 + 0.5) / nn)
    f["log_lag1"], f["log_lag7"] = np.log1p(lag(1)), np.log1p(lag(7))
    f["share_sold28"] = win(cz, 28) / nn
    f["log_periods"] = np.log(nn)
    for k in range(2, 7):
        f[f"log_lag{k}"] = np.log1p(lag(k))
    f["log_mean14"] = np.log((s14 + 0.5) / np.minimum(nn, 14))
    tot, cnt = np.zeros_like(n), np.zeros_like(n)
    for k in (7, 14, 21, 28):
        a = (n >= k)
        tot += lag(k) * a; cnt += a
    f["log_same_wd"] = np.log((tot + 0.5) / np.maximum(cnt, 1))
    f["log_std7"] = np.log1p(np.sqrt(np.maximum(win(cq, 7) / 7 - (s7 / 7) ** 2, 0)))
    f["log_std28"] = np.log1p(np.sqrt(np.maximum(win(cq, 28) / nn - (s28 / nn) ** 2, 0)))
    # max của K ngày liền trước ngày đích
    for k in (7, 28):
        M = np.concatenate([np.zeros((m, 1)), _trailing_max(Q, k)], 1)   # M[:, t] = max Q[t-k:t]
        f[f"log_max{k}"] = np.log1p(M[:, d])
    f["nz7"] = win(cz, 7)
    idx = np.where(Q > 0, np.arange(T)[None, :], -1)
    last = np.concatenate([np.full((m, 1), -1), np.maximum.accumulate(idx, 1)], 1)[:, d]   # ngày bán cuối cùng trước ngày đích
    f["days_since_sale"] = np.minimum(np.where(last < 0, LONG, d[None, :] - 1 - last), n)
    prev7 = cs[:, np.maximum(d - 7, 0)] - cs[:, np.maximum(d - 14, 0)]
    f["trend"] = np.where(n >= 14, f["log_mean7"] - np.log((prev7 + 0.5) / 7), 0.0)
    ew, wsum = np.zeros_like(n), np.zeros_like(n)
    for k in range(1, LONG + 1):
        a = (n >= k)
        ew += WT[LONG - k] * lag(k) * a; wsum += WT[LONG - k] * a
    f["log_ewm"] = np.log((ew + 0.5) / np.maximum(wsum, 1e-9))
    wd = weekday[d].astype(np.float64)
    f["weekday"] = np.broadcast_to(wd[None, :], n.shape)
    for k in range(1, 7):
        f[f"dow{k}"] = np.broadcast_to((wd == k).astype(np.float64)[None, :], n.shape)
    return f, ok


def _trailing_max(Q, k):
    """out[:, t] = max(Q[:, max(0, t-k+1) : t+1])."""
    out = Q.copy()
    for s in range(1, k):
        out[:, s:] = np.maximum(out[:, s:], Q[:, :-s])
    return out


def table(D, rows, days, cols, chunk=1500):
    """Bảng dòng (chuỗi i thuộc `rows`, ngày đích thuộc `days`), chỉ giữ dòng đủ điều kiện."""
    X, Y, I, Tt, S7 = [], [], [], [], []
    for a in range(0, len(rows), chunk):
        r = rows[a:a + chunk]
        f, ok = features(D["Q"][r], D["first"][r], D["weekday"], days)
        ii, jj = np.nonzero(ok)
        X.append(np.stack([f[c][ii, jj] for c in cols], 1).astype(np.float32))
        Y.append(D["Q"][r][:, days][ii, jj]); I.append(r[ii]); Tt.append(np.asarray(days)[jj]); S7.append(f["sum7"][ii, jj])
    return np.concatenate(X), np.concatenate(Y).astype(np.float64), np.concatenate(I), np.concatenate(Tt), np.concatenate(S7)


# ---------------------------------------------------------------- mô hình
def nb_logpmf(y, mu, alpha):
    """alpha = 0 (vô hướng hoặc từng phần tử) -> Poisson."""
    mu = np.maximum(mu, 1e-12)
    a = np.broadcast_to(np.asarray(alpha, float), mu.shape)
    out = stats.poisson.logpmf(y, mu)
    k = a > 1e-9
    if k.any():
        r = 1.0 / a[k]
        out = out.copy()
        out[k] = special.gammaln(y[k] + r) - special.gammaln(r) - special.gammaln(y[k] + 1) + r * np.log(r / (r + mu[k])) + y[k] * np.log(mu[k] / (r + mu[k]))
    return out


def irls(X, y, alpha=0.0, ridge=RIDGE, iters=60, tol=1e-9):
    """Hồi quy log-link bằng IRLS. alpha = 0: Poisson; alpha > 0: NB2 với alpha cố định. X đã có cột chặn ở cuối."""
    n, p = X.shape
    mu = y + 0.5
    eta = np.log(mu)
    beta, prev = np.zeros(p), np.inf
    R = np.eye(p) * ridge * n
    R[-1, -1] = 0.0
    for it in range(iters):
        W = mu / (1 + alpha * mu)
        z = eta + (y - mu) / mu
        A, b = np.zeros((p, p)), np.zeros(p)
        for s in range(0, n, 1_000_000):
            Xs = X[s:s + 1_000_000].astype(np.float64)
            Ws = W[s:s + 1_000_000]
            A += (Xs * Ws[:, None]).T @ Xs
            b += Xs.T @ (Ws * z[s:s + 1_000_000])
        beta = np.linalg.solve(A + R, b)
        eta = np.clip(X.astype(np.float64) @ beta, -30, 15)
        mu = np.exp(eta)
        ll = -nb_logpmf(y, mu, alpha).sum()
        if abs(prev - ll) <= tol * max(1.0, abs(ll)):
            return beta, it + 1
        prev = ll
    raise RuntimeError("IRLS không hội tụ")


def fit_alpha(y, mu, form):
    """form 'const': alpha hằng số. form 'mu': log(alpha) = a + b*log(mu). Ước lượng hợp lý cực đại."""
    rng = np.random.default_rng(SEED)
    if len(y) > 1_000_000:
        k = rng.choice(len(y), 1_000_000, replace=False); y, mu = y[k], mu[k]
    lm = np.log(np.maximum(mu, 1e-12))
    if form == "const":
        r = optimize.minimize_scalar(lambda a: -nb_logpmf(y, mu, np.exp(a)).sum(), bounds=(-10, 3), method="bounded")
        return [float(r.x), 0.0]
    r = optimize.minimize(lambda p: -nb_logpmf(y, mu, np.exp(np.clip(p[0] + p[1] * lm, -12, 4))).sum(), x0=[-1.0, 0.0], method="Nelder-Mead",
                          options={"xatol": 1e-4, "fatol": 1e-3, "maxiter": 400})
    return [float(r.x[0]), float(r.x[1])]


def alpha_of(par, mu):
    if par is None:
        return np.zeros_like(mu)
    return np.exp(np.clip(par[0] + par[1] * np.log(np.maximum(mu, 1e-12)), -12, 4))


class GLM:
    def __init__(self, mean, scale, coef, intercept):
        self.mean, self.scale, self.coef, self.intercept = map(np.asarray, (mean, scale, coef, intercept))

    @staticmethod
    def fit(X, y, alpha=0.0):
        k = len(APP_NUM)
        mean, scale = X[:, :k].mean(0).astype(np.float64), X[:, :k].std(0).astype(np.float64)
        scale[scale == 0] = 1.0
        Z = np.concatenate([(X[:, :k] - mean) / scale, X[:, k:], np.ones((len(X), 1))], 1).astype(np.float32)
        beta, it = irls(Z, y, alpha)
        return GLM(mean, scale, beta[:-1], beta[-1]), it

    def predict(self, X):
        k = len(APP_NUM)
        Z = np.concatenate([(X[:, :k] - self.mean) / self.scale, X[:, k:]], 1).astype(np.float64)
        return np.exp(np.clip(Z @ self.coef + self.intercept, -30, 15))

    def to_app_json(self, meta):
        return {"schema_version": "sku24h.v1", "family": "poisson_log_link", "columns": APP_COLS, "alpha": RIDGE, "mean": self.mean.tolist(),
                "scale": self.scale.tolist(), "coef": self.coef.tolist(), "intercept": float(self.intercept), "meta": meta}


def tb7(s7):
    return (s7 + 0.5) / 7.0


# ---------------------------------------------------------------- chấm điểm
def quant(mu, alpha, q):
    a = np.broadcast_to(np.asarray(alpha, float), mu.shape)
    out = stats.poisson.ppf(q, np.maximum(mu, 1e-12))
    k = a > 1e-9
    if k.any():
        r = 1.0 / a[k]
        out = out.copy(); out[k] = stats.nbinom.ppf(q, r, r / (r + mu[k]))
    return out


def sf(kk, mu, alpha):
    """P(D >= kk)."""
    a = np.broadcast_to(np.asarray(alpha, float), mu.shape)
    out = stats.poisson.sf(kk - 1, np.maximum(mu, 1e-12))
    k = a > 1e-9
    if k.any():
        r = 1.0 / a[k]
        out = out.copy(); out[k] = stats.nbinom.sf(kk[k] - 1, r, r / (r + mu[k]))
    return out


def score(y, mu, alpha):
    err = mu - y
    p10, p90 = quant(mu, alpha, 0.1), quant(mu, alpha, 0.9)
    o = {"n": int(len(y)), "tb_ban": float(y.mean()), "nll": float(-nb_logpmf(y, mu, alpha).mean()), "mae": float(np.abs(err).mean()),
         "wape": float(np.abs(err).sum() / max(y.sum(), 1)), "lech": float(err.mean()), "phu_p10_p90": float(((y >= p10) & (y <= p90)).mean())}
    for q, nm in ((0.9, "10"), (0.99, "1")):   # độ đúng của xác suất quanh hai ngưỡng quyết định 10% và 1%
        k = quant(mu, alpha, q) + 1
        o[f"duoi_{nm}_du_bao"] = float(sf(k, mu, alpha).mean()); o[f"duoi_{nm}_thuc_te"] = float((y >= k).mean())
    return o


def boot_diff(d, cluster, draws=2000):
    ids, inv = np.unique(cluster, return_inverse=True)
    s, c = np.bincount(inv, weights=d, minlength=len(ids)), np.bincount(inv, minlength=len(ids)).astype(float)
    pick = np.random.default_rng(SEED).integers(0, len(ids), (draws, len(ids)))
    est = s[pick].sum(1) / c[pick].sum(1)
    return [float(d.mean()), float(np.percentile(est, 2.5)), float(np.percentile(est, 97.5))]


# ---------------------------------------------------------------- chạy
def main(ds, stage):
    import lightgbm as lgb
    D = load(ds)
    val0, test0, T = D["val0"], D["test0"], D["Q"].shape[1]
    cal0 = val0 - CAL_DAYS
    mdir = OUT / f"{ds}_models"; mdir.mkdir(exist_ok=True)
    allrows, sim = np.arange(len(D["Q"])), np.nonzero(D["in_sim"])[0]
    cols = APP_COLS + [c for c in GBM_COLS if c not in APP_COLS]
    ia, ig = [cols.index(c) for c in APP_COLS], [cols.index(c) for c in GBM_COLS]
    log = {"du_lieu": ds, "giai_doan": stage}
    t0 = time.time()
    if stage == "val":
        Xtr, ytr, itr, ttr, s7tr = table(D, allrows, np.arange(D["t_start"], val0), cols)
        early = ttr < cal0
        log["dong_train"] = int(len(ytr)); log["dong_train_som"] = int(early.sum()); log["tb_ban_train"] = float(ytr.mean())
        print(f"[{ds}] train {len(ytr):,} dòng, {time.time() - t0:.0f}s", flush=True)
        # giai đoạn 1: train tới trước 28 ngày cuối, ước lượng độ phân tán và số vòng LightGBM trên 28 ngày đó
        g1, _ = GLM.fit(Xtr[early][:, ia], ytr[early])
        P = dict(objective="poisson", learning_rate=0.05, num_leaves=63, min_data_in_leaf=200, feature_fraction=0.8, bagging_fraction=0.8,
                 bagging_freq=1, lambda_l2=1.0, verbose=-1, num_threads=12, seed=SEED)
        dtr = lgb.Dataset(Xtr[early][:, ig], ytr[early], feature_name=GBM_COLS, free_raw_data=False)
        dca = lgb.Dataset(Xtr[~early][:, ig], ytr[~early], reference=dtr)
        b1 = lgb.train(P, dtr, 3000, valid_sets=[dca], callbacks=[lgb.early_stopping(50, verbose=False)])
        rounds = int(b1.best_iteration)
        ycal = ytr[~early]
        mucal = {"tb7": tb7(s7tr[~early]), "pois": g1.predict(Xtr[~early][:, ia]), "lgbm": b1.predict(Xtr[~early][:, ig], num_iteration=rounds)}
        disp = {m: {f: fit_alpha(ycal, mu, f) for f in ("const", "mu")} for m, mu in mucal.items()}
        log["so_vong_lgbm"] = rounds; log["phan_tan_tren_28_ngay_cuoi_train"] = disp
        log["nll_28_ngay_cuoi_train"] = {m: {"poisson": float(-nb_logpmf(ycal, mu, 0.0).mean()), **{f: float(-nb_logpmf(ycal, mu, alpha_of(disp[m][f], mu)).mean()) for f in ("const", "mu")}} for m, mu in mucal.items()}
        print(f"[{ds}] giai đoạn 1 xong, LightGBM {rounds} vòng, {time.time() - t0:.0f}s", flush=True)
        # giai đoạn 2: train lại trên toàn bộ train
        g2, it = GLM.fit(Xtr[:, ia], ytr)
        a_nb, gnb = 0.5, None
        for _ in range(12):   # NB2: luân phiên hệ số | alpha
            gnb, _ = GLM.fit(Xtr[:, ia], ytr, a_nb)
            a_new = float(np.exp(fit_alpha(ytr, gnb.predict(Xtr[:, ia]), "const")[0]))
            if abs(a_new - a_nb) < 1e-4 * a_nb:
                a_nb = a_new; break
            a_nb = a_new
        b2 = lgb.train(P, lgb.Dataset(Xtr[:, ig], ytr, feature_name=GBM_COLS), int(round(rounds * 1.05)))
        meta = {"source": ds, "label": "ai01_protocol_2026-12-19", "train_rows": int(len(ytr)), "seed": SEED}
        (mdir / "pois.json").write_text(json.dumps(g2.to_app_json(meta), indent=1), encoding="utf-8")
        (mdir / "nb2.json").write_text(json.dumps({**gnb.to_app_json(meta), "family": "nb2_log_link", "dispersion": a_nb}, indent=1), encoding="utf-8")
        b2.save_model(str(mdir / "lgbm.txt"))
        (mdir / "phan_tan.json").write_text(json.dumps({"disp": disp, "nb2_alpha": a_nb, "lgbm_rounds": rounds}, indent=1), encoding="utf-8")
        log["nb2_alpha"] = a_nb; log["he_so_pois"] = dict(zip(APP_COLS, g2.coef.tolist())); log["he_so_nb2"] = dict(zip(APP_COLS, gnb.coef.tolist()))
        log["do_quan_trong_lgbm"] = dict(sorted(zip(GBM_COLS, (b2.feature_importance("gain") / b2.feature_importance("gain").sum()).round(4).tolist()), key=lambda x: -x[1]))
        del Xtr
        print(f"[{ds}] giai đoạn 2 xong, {time.time() - t0:.0f}s", flush=True)
    rd = lambda n: json.loads((mdir / n).read_text(encoding="utf-8"))
    jp, jn, dj = rd("pois.json"), rd("nb2.json"), rd("phan_tan.json")
    g2, gnb = GLM(jp["mean"], jp["scale"], jp["coef"], jp["intercept"]), GLM(jn["mean"], jn["scale"], jn["coef"], jn["intercept"])
    b2 = lgb.Booster(model_file=str(mdir / "lgbm.txt"))
    days = np.arange(val0, test0) if stage == "val" else np.arange(test0, T)
    X, y, ii, tt, s7 = table(D, sim, days, cols)
    mu = {"tb7": tb7(s7), "pois": g2.predict(X[:, ia]), "nb2": gnb.predict(X[:, ia]), "lgbm": b2.predict(X[:, ig])}
    # chọn dạng độ phân tán bằng NLL trên validation (lưu lại để giai đoạn test dùng đúng dạng đã chọn)
    if stage == "val":
        form = {m: min(("const", "mu"), key=lambda f: -nb_logpmf(y, mu[m], alpha_of(dj["disp"][m][f], mu[m])).mean()) for m in ("tb7", "pois", "lgbm")}
        dj["form"] = form
        (mdir / "phan_tan.json").write_text(json.dumps(dj, indent=1), encoding="utf-8")
    form = dj["form"]
    var = {"tb7": ("tb7", None), "tb7_nb": ("tb7", dj["disp"]["tb7"][form["tb7"]]), "pois": ("pois", None), "pois_nb": ("pois", dj["disp"]["pois"][form["pois"]]),
           "nb2": ("nb2", [float(np.log(dj["nb2_alpha"])), 0.0]), "lgbm": ("lgbm", None), "lgbm_nb": ("lgbm", dj["disp"]["lgbm"][form["lgbm"]])}
    rate = D["Q"][:, D["sel0"]:val0].mean(1)
    cl = np.char.add(D["shop"][ii].astype(str), D["cluster"][ii].astype(str))
    res, nll = {}, {}
    for v, (m, par) in var.items():
        al = alpha_of(par, mu[m])
        nll[v] = -nb_logpmf(y, mu[m], al)
        res[v] = {"tat_ca": score(y, mu[m], al)}
        for lo, hi in STRATA:
            k = (rate[ii] >= lo) & (rate[ii] < hi)
            res[v][f"toc_do_{lo}_{hi if hi < 1e8 else 'len'}"] = score(y[k], mu[m][k], al[k])
        if ds == "m5":
            for s, nm in enumerate(("CA", "TX", "WI")):
                k = D["shop"][ii] == s
                res[v][f"shop_{nm}"] = score(y[k], mu[m][k], al[k])
    log["diem"] = res
    log["chenh_nll_so_tb7"] = {v: boot_diff(nll[v] - nll["tb7"], cl) for v in var if v != "tb7"}
    order = ["tb7", "tb7_nb", "pois", "pois_nb", "nb2", "lgbm", "lgbm_nb"]
    log["chenh_nll_tung_cap"] = {f"{b}-{a}": boot_diff(nll[b] - nll[a], cl) for a in order for b in order if order.index(b) > order.index(a)}
    log["dang_phan_tan"] = form
    # lưu dự báo cho bước mô phỏng: (số mã mô phỏng, số ngày) cho từng biến thể
    pos = {s: k for k, s in enumerate(sim)}
    pi = np.array([pos[i] for i in ii]); pj = tt - days[0]
    save = {"sim_rows": sim, "days": days}
    for v, (m, par) in var.items():
        M = np.full((len(sim), len(days)), np.nan, np.float32); A = np.zeros((len(sim), len(days)), np.float32)
        M[pi, pj] = mu[m]; A[pi, pj] = alpha_of(par, mu[m])
        save[f"mu_{v}"], save[f"al_{v}"] = M, A
    np.savez_compressed(OUT / f"{ds}_pred_{stage}.npz", **save)
    if ds == "m5" and (OUT / "hm_models" / "pois.json").exists():   # mô hình học trên H&M đem sang M5 (không train lại)
        hp, hn, hd = (json.loads((OUT / "hm_models" / n).read_text(encoding="utf-8")) for n in ("pois.json", "nb2.json", "phan_tan.json"))
        gh, gn = GLM(hp["mean"], hp["scale"], hp["coef"], hp["intercept"]), GLM(hn["mean"], hn["scale"], hn["coef"], hn["intercept"])
        mh, mn = gh.predict(X[:, ia]), gn.predict(X[:, ia])
        log["mo_hinh_hm_tren_m5"] = {"pois": score(y, mh, 0.0), "nb2": score(y, mn, hd["nb2_alpha"]),
                                     "chenh_nll_pois_hm_so_tb7": boot_diff(-nb_logpmf(y, mh, 0.0) - nll["tb7"], cl),
                                     "chenh_nll_nb2_hm_so_nb2_m5": boot_diff(-nb_logpmf(y, mn, hd["nb2_alpha"]) - nll["nb2"], cl)}
    log["giay"] = round(time.time() - t0)
    (OUT / f"{ds}_du_bao_{stage}.json").write_text(json.dumps(log, indent=1, ensure_ascii=False), encoding="utf-8")
    print(f"== {ds} {stage}: {len(y):,} dòng, {log['giay']}s")
    for v in var:
        s = res[v]["tat_ca"]
        d = log["chenh_nll_so_tb7"].get(v, [0, 0, 0])
        print(f"  {v:8s} NLL {s['nll']:.4f} (so TB7 {d[0]:+.4f} [{d[1]:+.4f};{d[2]:+.4f}])  MAE {s['mae']:.3f}  WAPE {s['wape']:.1%}  lệch {s['lech']:+.3f}  "
              f"phủ {s['phu_p10_p90']:.1%}  đuôi10 {s['duoi_10_du_bao']:.3f}/{s['duoi_10_thuc_te']:.3f}  đuôi1 {s['duoi_1_du_bao']:.4f}/{s['duoi_1_thuc_te']:.4f}")


if __name__ == "__main__":
    main(sys.argv[1], sys.argv[2])
