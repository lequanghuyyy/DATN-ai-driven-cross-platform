"""Mạng nơ-ron toàn cục chạy trên GPU: CUDA (Colab) hoặc DirectML (AMD, .venv-gpu, torch 2.4.1 + torch-directml).

Đầu vào: 52 tuần gần nhất (log1p tổng tuần + mặt nạ) qua Conv1d, cộng đặc trưng thiết kế (cùng danh sách với LightGBM v1.1).
Đầu ra: tốc độ bán 7 ngày tới = quy_mô x exp(z), mất mát Poisson. Ensemble 3 seed.
nn.GRU/LSTM không chạy được trên DirectML (toán tử _thnn_fused_gru_cell), nên dùng kiến trúc Conv + MLP.
Số epoch chọn bằng early stopping trên VALIDATION; test chỉ được dự báo bởi mô hình refit với số epoch đó.
"""
from __future__ import annotations

import time
import warnings

import numpy as np
import torch
from torch import nn

from exp_common import JOBS, device, load, save_pred, split, table_for
from features import Cum
from train import FEATURES

warnings.filterwarnings("ignore")
DEV = device()
W = 52
F = [f for f in FEATURES if f not in {"doy", "month", "days_to_xmas"}]
SEEDS = (7, 11, 13)
MAX_ROWS, BATCH, MAX_EPOCHS = 600_000, 4096, 12


def seq_context(cum, first, df):
    n = len(df)
    x = np.zeros((n, 2, W), dtype=np.float32)  # [kênh, tuần]; cũ -> mới
    t_arr, s_arr = df.t.to_numpy(), df.sku_idx.to_numpy()
    for k in range(W):
        hi = t_arr - 7 * k
        lo = np.maximum(hi - 6, 0)
        ok = hi >= 0
        week = np.where(ok, cum.q[np.maximum(hi, 0) + 1, s_arr] - cum.q[lo, s_arr], 0.0)
        valid = ok & (first[s_arr] <= hi)
        x[:, 0, W - 1 - k] = np.where(valid, np.log1p(week), 0.0)
        x[:, 1, W - 1 - k] = valid
    return x


def tab_matrix(df, mu=None, sd=None):
    a = df[F].to_numpy(np.float64)
    nan = np.isnan(a)
    a = np.sign(a) * np.log1p(np.abs(np.nan_to_num(a)))
    if mu is None:
        mu, sd = np.where(nan, np.nan, a), None
        mu = np.nanmean(mu, axis=0)
        sd = np.nanstd(np.where(nan, np.nan, a), axis=0) + 1e-6
    a = np.where(nan, 0.0, (a - mu) / sd)
    flag = nan[:, [F.index("yoy_next")]].astype(np.float64)  # có dữ liệu cùng kỳ năm trước hay không
    return np.hstack([np.clip(a, -6, 6), flag]).astype(np.float32), mu, sd


def scale_of(df):
    return np.maximum((df.s28.to_numpy() / 4.0 + df.s91.to_numpy() / 13.0) / 2.0, 0.5).astype(np.float32)


class Net(nn.Module):
    def __init__(self, n_tab):
        super().__init__()
        self.conv = nn.Sequential(nn.Conv1d(2, 32, 3, padding=1), nn.ReLU(), nn.Conv1d(32, 32, 3, padding=1), nn.ReLU())
        self.seq = nn.Sequential(nn.Linear(32 * W, 96), nn.ReLU())
        self.tab = nn.Sequential(nn.Linear(n_tab, 96), nn.ReLU())
        self.head = nn.Sequential(nn.Linear(192, 96), nn.ReLU(), nn.Linear(96, 1))

    def forward(self, xs, xt, sc):
        h = torch.cat([self.seq(self.conv(xs).flatten(1)), self.tab(xt)], dim=1)
        z = self.head(h)[:, 0]
        return sc * torch.exp(torch.clamp(z, -4, 4))


def poisson(rate, y):
    return (rate - y * torch.log(rate + 1e-6)).mean()


def predict(net, xs, xt, sc):
    net.eval()
    out = []
    with torch.no_grad():
        for s in range(0, len(xs), 8192):
            sl = slice(s, s + 8192)
            out.append(net(torch.from_numpy(xs[sl]).to(DEV), torch.from_numpy(xt[sl]).to(DEV), torch.from_numpy(sc[sl]).to(DEV)).cpu())
    return torch.cat(out).numpy()


def fit(data, epochs, seed, val=None):
    xs, xt, sc, y = data
    torch.manual_seed(seed)
    net = Net(xt.shape[1]).to(DEV)
    opt = torch.optim.Adam(net.parameters(), lr=2e-3, weight_decay=1e-5)
    rng = np.random.default_rng(seed)
    best, best_ep, best_state = 1e18, 0, None
    for ep in range(1, epochs + 1):
        net.train()
        idx = rng.permutation(len(xs))[:MAX_ROWS]
        for s in range(0, len(idx), BATCH):
            b = idx[s:s + BATCH]
            opt.zero_grad()
            loss = poisson(net(torch.from_numpy(xs[b]).to(DEV), torch.from_numpy(xt[b]).to(DEV), torch.from_numpy(sc[b]).to(DEV)),
                           torch.from_numpy(y[b]).to(DEV))
            loss.backward()
            nn.utils.clip_grad_norm_(net.parameters(), 1.0)
            opt.step()
        if val is not None:
            vx, vt, vs, vy = val
            v = float(np.mean(predict(net, vx, vt, vs) - vy * np.log(predict(net, vx, vt, vs) + 1e-6)))
            if v < best:
                best, best_ep = v, ep
            if ep - best_ep >= 3:
                break
    return net, best_ep


def main():
    print("Thiết bị:", DEV, flush=True)
    for ds, fold, stride in JOBS:
        t0 = time.time()
        data = load(ds)
        cum = Cum(data.Q, data.O)
        sp = split(data.D, fold, stride)
        tab = table_for(data, sp["train"] + sp["val"] + sp["test"] + sp["refit"], f"f{fold}")
        rng = np.random.default_rng(7)

        def prep(df, mu=None, sd=None):
            xt, mu, sd = tab_matrix(df, mu, sd)
            return (seq_context(cum, data.first, df), xt, scale_of(df), df.y.to_numpy().astype(np.float32)), mu, sd

        tr = tab[tab.t.isin(sp["train"])]
        tr = tr.iloc[np.sort(rng.choice(len(tr), min(len(tr), 900_000), replace=False))].reset_index(drop=True)
        rf = tab[tab.t.isin(sp["refit"])]
        rf = rf.iloc[np.sort(rng.choice(len(rf), min(len(rf), 900_000), replace=False))].reset_index(drop=True)
        va = tab[tab.t.isin(sp["val"])].reset_index(drop=True)
        te = tab[tab.t.isin(sp["test"])].reset_index(drop=True)
        dtr, mu, sd = prep(tr)
        dva, _, _ = prep(va, mu, sd)
        drf, mu2, sd2 = prep(rf)
        dte, _, _ = prep(te, mu2, sd2)
        pv, pt, eps = [], [], []
        for seed in SEEDS:
            net, ep = fit(dtr, MAX_EPOCHS, seed, dva)
            pv.append(predict(net, dva[0], dva[1], dva[2]))
            eps.append(ep)
            net2, _ = fit(drf, max(ep, 1), seed)
            pt.append(predict(net2, dte[0], dte[1], dte[2]))
        va["f_nn"], te["f_nn"] = np.mean(pv, axis=0), np.mean(pt, axis=0)
        save_pred("nn_val", ds, fold, va, ["f_nn"])
        save_pred("nn_test", ds, fold, te, ["f_nn"])
        print(ds, fold, "best_epochs", eps, f"{time.time()-t0:.0f}s", flush=True)


if __name__ == "__main__":
    main()
