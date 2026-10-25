"""EX02: so sánh naive / SES / MA91 / ARIMA / LSTM nhỏ trên cùng các lần rút shop thu nhỏ (docs/ai/forecast/PROTOCOL_EX02.md).

  python -m forecast.ex02 train-lstm --source m5 --out models/lstm_m5.pt          # chỉ trên panel B (cần GPU khi dữ liệu lớn; CPU vẫn chạy được)
  python -m forecast.ex02 run --source m5 --lstm models/lstm_m5.pt --seeds 101..130 --out results/ex02_m5.json
  python -m forecast.ex02 report --inputs results/ex02_m5.json results/ex02_hm.json --pipeline m5=results/v5_emulation_prior.json hm=results/v6_emulation_hm.json
"""
from __future__ import annotations

import argparse
import json
import pathlib
import tempfile
import time
import warnings

import numpy as np

from .baselines import ses_levels
from .core import H, make_table, metrics, shop_split
from .features import Cum

ROOT = pathlib.Path(__file__).resolve().parents[1]
WEEKS = 13
ARIMA_ORDERS = [(0, 0, 0), (1, 0, 0), (1, 0, 1), (0, 1, 1)]
WINDOW = 330
LSTM_CFG = dict(hidden=32, lr=2e-3, batch=1024, max_epochs=40, patience=5, seed=0)


# ---------------------------------------------------------------- chuỗi tuần
def weekly_history(Q: np.ndarray, first: np.ndarray, t: int, weeks: int = WEEKS):
    """Tổng theo tuần, cũ -> mới, kết thúc tại ngày gốc t: (hist [weeks, S], active [weeks, S]).
    Tuần kết thúc trước ngày bắt đầu bán của SKU là 0 và active=0; tuần bắt đầu giữa chừng tính phần đã có."""
    cs = np.vstack([np.zeros((1, Q.shape[1])), np.cumsum(Q, axis=0, dtype=np.float64)])
    hist = np.zeros((weeks, Q.shape[1]))
    act = np.zeros((weeks, Q.shape[1]))
    for k in range(weeks):
        end = t - 7 * k
        start = end - 6
        if end < 0:
            continue
        lo = max(start, 0)
        hist[weeks - 1 - k] = cs[end + 1] - cs[lo]
        act[weeks - 1 - k] = (first <= end).astype(float)
    return hist, act


# ---------------------------------------------------------------- ARIMA
def _aicc(res, n):
    k = len(res.params)
    return res.aic + (2 * k * (k + 1)) / max(n - k - 1, 1)


def arima_one(y: np.ndarray, fallback: float) -> float:
    """Dự báo tuần kế tiếp từ chuỗi tuần y. Chuỗi quá ngắn hoặc toàn 0 dùng `fallback` (SES)."""
    from statsmodels.tsa.arima.model import ARIMA
    y = np.asarray(y, float)
    if len(y) < 8 or not np.any(y > 0):
        return fallback
    best, best_f = np.inf, fallback
    with warnings.catch_warnings():
        warnings.simplefilter("ignore")
        for order in ARIMA_ORDERS:
            try:
                res = ARIMA(y, order=order, trend="c" if order[1] == 0 else "n").fit()
                a = _aicc(res, len(y))
                if np.isfinite(a) and a < best:
                    f = float(res.forecast(1)[0])
                    if np.isfinite(f):
                        best, best_f = a, f
            except Exception:
                continue
    return max(best_f, 0.0)


def arima_rows(p, tab, ses7: np.ndarray, n_jobs: int = 1) -> np.ndarray:
    """ARIMA cho từng dòng (t, sku_idx) của tab."""
    t_arr, s_arr = tab.t.to_numpy(), tab.sku_idx.to_numpy()
    cache = {}
    for t in np.unique(t_arr):
        hist, act = weekly_history(p.Q, p.first, int(t), 26)
        cache[int(t)] = (hist, act)

    def one(i):
        hist, act = cache[int(t_arr[i])]
        j = int(s_arr[i])
        start = int(np.argmax(act[:, j] > 0)) if act[:, j].any() else 26
        return arima_one(hist[start:, j], float(ses7[i]))

    if n_jobs > 1:
        from joblib import Parallel, delayed
        return np.array(Parallel(n_jobs=n_jobs)(delayed(one)(i) for i in range(len(tab))))
    return np.array([one(i) for i in range(len(tab))])


# ---------------------------------------------------------------- LSTM
def lstm_windows(Q: np.ndarray, first: np.ndarray, origins, with_target=True):
    """Mẫu cho LSTM: x [n, WEEKS, 3] (tổng tuần/thang, mặt nạ, log thang), thang [n], y [n], chỉ số (t, sku)."""
    xs, scales, ys, idx = [], [], [], []
    cs = np.vstack([np.zeros((1, Q.shape[1])), np.cumsum(Q, axis=0, dtype=np.float64)])
    for t in origins:
        hist, act = weekly_history(Q, first, int(t))
        elig = (first <= t - 27) & ((cs[t + 1] - cs[max(t - 90, 0)]) > 0)
        j = np.flatnonzero(elig)
        if len(j) == 0:
            continue
        h, a = hist[:, j], act[:, j]
        scale = (h * a).sum(axis=0) / np.maximum(a.sum(axis=0), 1) + 1.0
        x = np.stack([h / scale, a, np.broadcast_to(np.log1p(scale) / 4.0, h.shape)], axis=-1).transpose(1, 0, 2)
        xs.append(x); scales.append(scale); idx.append(np.column_stack([np.full(len(j), t), j]))
        if with_target:
            ys.append(cs[t + 1 + H][j] - cs[t + 1][j])
    X = np.concatenate(xs).astype(np.float32) if xs else np.empty((0, WEEKS, 3), np.float32)
    S = np.concatenate(scales).astype(np.float32) if scales else np.empty(0, np.float32)
    Y = np.concatenate(ys).astype(np.float32) if ys else np.empty(0, np.float32)
    return X, S, Y, (np.concatenate(idx) if idx else np.empty((0, 2), int))


def make_lstm(hidden=32):
    import torch
    from torch import nn

    class WeeklyLSTM(nn.Module):
        def __init__(self):
            super().__init__()
            self.rnn = nn.LSTM(3, hidden, batch_first=True)
            self.out = nn.Linear(hidden, 1)

        def forward(self, x, scale):
            h, _ = self.rnn(x)
            return scale * torch.nn.functional.softplus(self.out(h[:, -1]).squeeze(-1))

    return WeeklyLSTM()


def train_lstm(Xtr, Str, Ytr, Xva, Sva, Yva, cfg=LSTM_CFG, device=None, log=print):
    import torch
    torch.manual_seed(cfg["seed"])
    np.random.seed(cfg["seed"])
    device = device or ("cuda" if torch.cuda.is_available() else "cpu")
    model = make_lstm(cfg["hidden"]).to(device)
    opt = torch.optim.Adam(model.parameters(), lr=cfg["lr"])
    T = lambda a: torch.as_tensor(a, device=device)
    xtr, st, yt, xva, sv, yv = T(Xtr), T(Str), T(Ytr), T(Xva), T(Sva), T(Yva)
    best, best_state, bad, hist = np.inf, None, 0, []
    t0 = time.time()
    g = torch.Generator().manual_seed(cfg["seed"])
    for ep in range(cfg["max_epochs"]):
        model.train()
        perm = torch.randperm(len(xtr), generator=g).to(device)
        for i in range(0, len(perm), cfg["batch"]):
            b = perm[i:i + cfg["batch"]]
            loss = ((model(xtr[b], st[b]) - yt[b]).abs() / st[b]).mean()
            opt.zero_grad(); loss.backward(); opt.step()
        model.eval()
        with torch.no_grad():
            v = float((model(xva, sv) - yv).abs().sum() / yv.sum().clamp(min=1e-9))        # WAPE trên validation
        hist.append(v)
        log(f"epoch {ep + 1:2d} val WAPE {v:.4f}")
        if v < best - 1e-5:
            best, bad = v, 0
            best_state = {k: x.detach().cpu().clone() for k, x in model.state_dict().items()}
        else:
            bad += 1
            if bad >= cfg["patience"]:
                break
    model.load_state_dict(best_state)
    return model.cpu().eval(), {"val_wape": best, "epochs": len(hist), "seconds": round(time.time() - t0, 1), "device": device, "cfg": cfg, "val_curve": hist,
                                "train_rows": int(len(Xtr)), "val_rows": int(len(Xva))}


def lstm_predict(model, X, S):
    import torch
    with torch.no_grad():
        return model(torch.as_tensor(X), torch.as_tensor(S)).numpy().astype(float)


def train_lstm_from_panel(source: str, max_series: int = 0, log=print, seed: int = 0):
    """Huấn luyện trên panel B của `source`: nhãn kết thúc trước WINDOW ngày cuối, validation = 8 ngày gốc hằng tuần cuối của phần đó."""
    from .prior import PANEL_FILES
    z = np.load(ROOT / "data" / PANEL_FILES[source]["B"])
    Q = z["Q"].astype(np.float32)
    first = np.array([int(np.argmax(Q[:, j] > 0)) if (Q[:, j] > 0).any() else Q.shape[0] for j in range(Q.shape[1])])
    if max_series:
        keep = np.sort(np.random.default_rng(1).choice(Q.shape[1], min(max_series, Q.shape[1]), replace=False))
        Q, first = Q[:, keep], first[keep]
    D = Q.shape[0]
    t_max = D - 1 - H - WINDOW
    val_o = list(range(t_max - 49, t_max + 1, 7))
    tr_o = list(range(91, val_o[0] - H + 1, 3))
    Xtr, Str, Ytr, _ = lstm_windows(Q, first, tr_o)
    Xva, Sva, Yva, _ = lstm_windows(Q, first, val_o)
    log(f"{source}: train {len(Xtr):,} mẫu, val {len(Xva):,} mẫu")
    return train_lstm(Xtr, Str, Ytr, Xva, Sva, Yva, cfg={**LSTM_CFG, "seed": seed}, log=log)


# ---------------------------------------------------------------- đánh giá một lần rút
def mape_zero(y, f):
    m = y > 0
    return {"mape_pos": float(np.mean(np.abs(f[m] - y[m]) / y[m])) if m.any() else None, "share_y_pos": float(m.mean())}


def evaluate_draw(p, lstm_model=None, n_jobs=1, with_arima=True):
    """Chạy mọi phương pháp trên các dòng kiểm hợp lệ của một shop; trả về {phương_pháp: {chỉ số, ms_per_row}} và số dòng.

    `lstm_model` là một mô hình (tên "lstm") hoặc dict {tên: mô hình} khi so nhiều seed huấn luyện."""
    sp = shop_split(len(p.dates))
    if sp is None:
        return None
    tab = make_table(p, sp["test"], [])
    y = tab.y.to_numpy(float)
    t_arr, s_arr = tab.t.to_numpy(), tab.sku_idx.to_numpy()
    out = {}

    def add(name, f, secs):
        f = np.maximum(np.asarray(f, float), 0)
        out[name] = {**metrics(y, f), **mape_zero(y, f), "ms_per_row": 1000 * secs / max(len(y), 1)}

    t0 = time.perf_counter(); add("naive", tab.s7.to_numpy(float), time.perf_counter() - t0)
    t0 = time.perf_counter(); ses7 = ses_levels(p.Q, p.first, 0.1)[t_arr, s_arr] * H; add("ses", ses7, time.perf_counter() - t0)
    t0 = time.perf_counter(); add("ma91", tab.s91.to_numpy(float) / 13.0, time.perf_counter() - t0)
    if with_arima:
        t0 = time.perf_counter(); fa = arima_rows(p, tab, ses7, n_jobs); add("arima", fa, time.perf_counter() - t0)
    if lstm_model is not None:
        models = lstm_model if isinstance(lstm_model, dict) else {"lstm": lstm_model}
        X, S, Y, idx = lstm_windows(p.Q, p.first, sorted(set(t_arr.tolist())), with_target=True)
        key = {(int(a), int(b)): k for k, (a, b) in enumerate(idx)}
        for name, m in models.items():
            t0 = time.perf_counter()
            pred = lstm_predict(m, X, S)
            f = np.array([pred[key[(int(t), int(s))]] if (int(t), int(s)) in key else ses7[i] for i, (t, s) in enumerate(zip(t_arr, s_arr))])
            add(name, f, time.perf_counter() - t0)
    return {"rows": int(len(y)), "methods": out}


# ---------------------------------------------------------------- CLI
def _seeds(items):
    seeds = []
    for s in items:
        seeds += list(range(int(s.split("..")[0]), int(s.split("..")[1]) + 1)) if ".." in s else [int(s)]
    return seeds


def cmd_run(a):
    from .emulate import one_draw
    from .panel import load_panel
    model = None
    if a.lstm:
        import torch
        loaded = {}
        for path in a.lstm:
            m = make_lstm(LSTM_CFG["hidden"])
            m.load_state_dict(torch.load(path, map_location="cpu", weights_only=True))
            loaded[pathlib.Path(path).stem if len(a.lstm) > 1 else "lstm"] = m.eval()
        model = loaded if len(loaded) > 1 else next(iter(loaded.values()))
    res = []
    for seed in _seeds(a.seeds):
        sales, var, st = one_draw("D", seed, a.source)
        tmp = pathlib.Path(tempfile.mkdtemp())
        sales.to_csv(tmp / "sales_daily.csv", index=False)
        var.to_csv(tmp / "variants.csv", index=False)
        p = load_panel(tmp / "sales_daily.csv", tmp / "variants.csv")
        r = evaluate_draw(p, model, a.jobs, with_arima=not a.no_arima)
        if r is None:
            continue
        res.append({"seed": seed, "store": st, "skus": len(p.skus), **r})
        print(f"seed {seed} {st} " + " ".join(f"{k} {v['wape']:.3f}" for k, v in r["methods"].items()), flush=True)
    pathlib.Path(a.out).parent.mkdir(parents=True, exist_ok=True)
    pathlib.Path(a.out).write_text(json.dumps({"source": a.source, "draws": res}, indent=1, ensure_ascii=False), encoding="utf-8")


def cmd_train(a):
    import torch
    model, info = train_lstm_from_panel(a.source, a.max_series, seed=a.seed)
    pathlib.Path(a.out).parent.mkdir(parents=True, exist_ok=True)
    torch.save(model.state_dict(), a.out)
    pathlib.Path(a.out).with_suffix(".json").write_text(json.dumps(info, indent=1), encoding="utf-8")
    print({k: v for k, v in info.items() if k != "val_curve"})


def summarize(draws, pipeline=None):
    rng = np.random.default_rng(5)
    names = list(draws[0]["methods"])
    base = np.array([d["methods"]["ses"]["wape"] for d in draws])
    rows = {}
    for n in names:
        w = np.array([d["methods"][n]["wape"] for d in draws])
        diff = w - base
        boots = [rng.choice(diff, len(diff)).mean() for _ in range(5000)]
        rows[n] = {"wape_median": float(np.median(w)), "ratio_vs_ses_median": float(np.median(w / base)), "delta_mean": float(diff.mean()),
                   "delta_ci90": [float(np.percentile(boots, 5)), float(np.percentile(boots, 95))], "wins": int((w < base - 1e-9).sum()), "losses": int((w > base + 1e-9).sum()),
                   "rmse_median": float(np.median([d["methods"][n]["rmse"] for d in draws])), "mae_median": float(np.median([d["methods"][n]["mae"] for d in draws])),
                   "bias_median": float(np.median([d["methods"][n]["bias"] for d in draws])), "mape_pos_median": float(np.median([d["methods"][n]["mape_pos"] for d in draws if d["methods"][n]["mape_pos"] is not None])),
                   "ms_per_row_median": float(np.median([d["methods"][n]["ms_per_row"] for d in draws]))}
        rows[n]["better_than_ses"] = bool(rows[n]["ratio_vs_ses_median"] < 1 and rows[n]["delta_ci90"][1] < 0)
    if pipeline:
        pw = {d["seed"]: d["wape_final"] for d in pipeline["draws"]}
        both = [(d["methods"]["ses"]["wape"], pw[d["seed"]]) for d in draws if d["seed"] in pw]
        if both:
            b, w = np.array([x[0] for x in both]), np.array([x[1] for x in both])
            diff = w - b
            boots = [rng.choice(diff, len(diff)).mean() for _ in range(5000)]
            rows["pipeline"] = {"wape_median": float(np.median(w)), "ratio_vs_ses_median": float(np.median(w / b)), "delta_mean": float(diff.mean()),
                                "delta_ci90": [float(np.percentile(boots, 5)), float(np.percentile(boots, 95))], "wins": int((w < b - 1e-9).sum()), "losses": int((w > b + 1e-9).sum()),
                                "better_than_ses": bool(np.median(w / b) < 1 and np.percentile(boots, 95) < 0), "note": "từ kết quả v5/v6 (SES tuỳ chỉnh), cùng seed"}
    return rows


def cmd_report(a):
    pipes = dict(x.split("=", 1) for x in (a.pipeline or []))
    out = {}
    for f in a.inputs:
        d = json.load(open(f, encoding="utf-8"))
        pl = json.load(open(pipes[d["source"]], encoding="utf-8")) if d["source"] in pipes else None
        out[d["source"]] = {"draws": len(d["draws"]), "methods": summarize(d["draws"], pl)}
    pathlib.Path(a.out).write_text(json.dumps(out, indent=1, ensure_ascii=False), encoding="utf-8")
    for src, o in out.items():
        print(f"== {src} ({o['draws']} lần rút)")
        for n, r in o["methods"].items():
            print(f"  {n:9s} WAPE trung vị {r['wape_median']:.3f} | tỉ lệ vs SES {r['ratio_vs_ses_median']:.3f} | hiệu {r['delta_mean']:+.4f} [{r['delta_ci90'][0]:+.4f}; {r['delta_ci90'][1]:+.4f}] | thắng/thua {r['wins']}/{r['losses']} | tốt hơn SES: {r['better_than_ses']}")


def main():
    ap = argparse.ArgumentParser()
    sub = ap.add_subparsers(dest="cmd", required=True)
    t = sub.add_parser("train-lstm"); t.add_argument("--source", default="m5", choices=["m5", "hm"]); t.add_argument("--out", required=True); t.add_argument("--max-series", type=int, default=0); t.add_argument("--seed", type=int, default=0)
    r = sub.add_parser("run"); r.add_argument("--source", default="m5", choices=["m5", "hm"]); r.add_argument("--lstm", nargs="+"); r.add_argument("--no-arima", action="store_true"); r.add_argument("--seeds", nargs="+", default=["101..130"])
    r.add_argument("--jobs", type=int, default=1); r.add_argument("--out", required=True)
    q = sub.add_parser("report"); q.add_argument("--inputs", nargs="+", required=True); q.add_argument("--pipeline", nargs="*"); q.add_argument("--out", default="ex02_report.json")
    a = ap.parse_args()
    {"train-lstm": cmd_train, "run": cmd_run, "report": cmd_report}[a.cmd](a)


if __name__ == "__main__":
    main()
