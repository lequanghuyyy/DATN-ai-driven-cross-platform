"""GRU toàn cục trên chuỗi tuần: 26 tuần log1p + mặt nạ -> tốc độ bán tuần kế tiếp (mất mát Poisson).

Số epoch chọn bằng early stopping trên VALIDATION của từng fold; test chỉ được dự báo bởi mô hình refit với số epoch đó.
"""
from __future__ import annotations

import time

import numpy as np
import torch
from torch import nn

from exp_common import JOBS, device, load, save_pred, split, table_for
from features import Cum

W = 26
_dev = device()
DEV = _dev if _dev.type == 'cuda' else torch.device('cpu')  # nn.GRU không chạy được trên DirectML
torch.manual_seed(7)
np.random.seed(7)


def contexts(cum, first, df):
    """[n, W, 2]: kênh 0 = log1p(tổng tuần), kênh 1 = mặt nạ (1 nếu SKU đã tồn tại tuần đó). Cũ -> mới."""
    n = len(df)
    x = np.zeros((n, W, 2), dtype=np.float32)
    t_arr = df.t.to_numpy()
    s_arr = df.sku_idx.to_numpy()
    for k in range(W):
        hi = t_arr - 7 * k
        lo = np.maximum(hi - 6, 0)
        ok = hi >= 0
        week = np.where(ok, cum.q[np.maximum(hi, 0) + 1, s_arr] - cum.q[lo, s_arr], 0.0)
        valid = ok & (first[s_arr] <= hi)
        col = W - 1 - k
        x[:, col, 0] = np.where(valid, np.log1p(week), 0.0)
        x[:, col, 1] = valid
    return x


class Net(nn.Module):
    def __init__(self):
        super().__init__()
        self.gru = nn.GRU(2, 64, batch_first=True)
        self.head = nn.Sequential(nn.Linear(64 + 1, 32), nn.ReLU(), nn.Linear(32, 1))

    def forward(self, x, scale):
        _, h = self.gru(x)
        z = self.head(torch.cat([h[-1], torch.log1p(scale)[:, None]], dim=1))[:, 0]
        return scale * torch.exp(torch.clamp(z, -4, 4))  # nhân với quy mô gần đây: SKU lớn/nhỏ học cùng một quy luật


def scale_of(df):
    return np.maximum((df.s28.to_numpy() / 4.0 + df.s91.to_numpy() / 13.0) / 2.0, 0.5).astype(np.float32)


def poisson_loss(rate, y):
    return (rate - y * torch.log(rate + 1e-6)).mean()


def train(x, sc, y, epochs, x_val=None, sc_val=None, y_val=None, max_rows=500_000):
    net = Net().to(DEV)
    opt = torch.optim.Adam(net.parameters(), lr=2e-3)
    n = len(x)
    best = (1e18, 0)
    hist = []
    rng = np.random.default_rng(7)
    for ep in range(1, epochs + 1):
        idx = rng.permutation(n)[:max_rows]
        net.train()
        for s in range(0, len(idx), 1024):
            b = idx[s:s + 1024]
            opt.zero_grad()
            loss = poisson_loss(net(torch.from_numpy(x[b]).to(DEV), torch.from_numpy(sc[b]).to(DEV)), torch.from_numpy(y[b]).to(DEV))
            loss.backward()
            nn.utils.clip_grad_norm_(net.parameters(), 1.0)
            opt.step()
        if x_val is not None:
            v = float(poisson_loss(predict_t(net, x_val, sc_val), torch.from_numpy(y_val).to(DEV)))
            hist.append(v)
            if v < best[0]:
                best = (v, ep)
            print(f"   epoch {ep} val_poisson {v:.4f}", flush=True)
    return net, best[1], hist


def predict_t(net, x, sc):
    net.eval()
    out = []
    with torch.no_grad():
        for s in range(0, len(x), 4096):
            out.append(net(torch.from_numpy(x[s:s + 4096]).to(DEV), torch.from_numpy(sc[s:s + 4096]).to(DEV)))
    return torch.cat(out)  # ở lại thiết bị; gọi .cpu().numpy() khi cần


def main():
    torch.set_num_threads(8)
    print('Thiết bị GRU:', DEV, flush=True)
    for ds, fold, stride in JOBS:
        t0 = time.time()
        data = load(ds)
        cum = Cum(data.Q, data.O)
        sp = split(data.D, fold, stride)
        tab = table_for(data, sp["train"] + sp["val"] + sp["test"] + sp["refit"], f"f{fold}")
        tr = tab[tab.t.isin(sp["train"])].reset_index(drop=True)
        va = tab[tab.t.isin(sp["val"])].reset_index(drop=True)
        rf = tab[tab.t.isin(sp["refit"])].reset_index(drop=True)
        te = tab[tab.t.isin(sp["test"])].reset_index(drop=True)
        X = {k: contexts(cum, data.first, d) for k, d in (("tr", tr), ("va", va), ("rf", rf), ("te", te))}
        S = {k: scale_of(d) for k, d in (("tr", tr), ("va", va), ("rf", rf), ("te", te))}
        Y = {k: d.y.to_numpy().astype(np.float32) for k, d in (("tr", tr), ("va", va), ("rf", rf), ("te", te))}
        net, best_ep, hist = train(X["tr"], S["tr"], Y["tr"], 6, X["va"], S["va"], Y["va"])
        va["f_gru"] = predict_t(net, X["va"], S["va"]).cpu().numpy()
        save_pred("gru_val", ds, fold, va, ["f_gru"])
        net2, _, _ = train(X["rf"], S["rf"], Y["rf"], max(best_ep, 1))
        te["f_gru"] = predict_t(net2, X["te"], S["te"]).cpu().numpy()
        save_pred("gru_test", ds, fold, te, ["f_gru"])
        print(ds, fold, "best_epoch", best_ep, f"{time.time()-t0:.0f}s", flush=True)


if __name__ == "__main__":
    main()
