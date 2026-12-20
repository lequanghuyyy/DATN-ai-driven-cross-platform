"""Kiểm tra máy mô phỏng mới.
1. Tồn chung và tồn riêng tĩnh phải cho ĐÚNG kết quả của hàm day() trong bản mô phỏng cũ (mo_phong_che_do_ban.py) trên cùng dãy đơn.
2. Các bất biến: tồn riêng không bao giờ bán vượt; trễ 0 thì tồn chung không bán vượt; tổng các loại kết quả bằng số yêu cầu.
3. Hàm phân phối dist() khớp scipy.
Chạy: python kiem_may_mo_phong.py
"""
import sys
from pathlib import Path
import numpy as np
from scipy import stats
sys.path.insert(0, str(Path(__file__).resolve().parent.parent))
from mo_phong_che_do_ban import day as day_cu
import may_mo_phong as M

rng = np.random.default_rng(7)


def engine(orders, S, C, L, quota, w, pp):
    N = len(orders)
    tm = np.array([o[0] for o in orders] + [0.0]); ch = np.array([o[1] for o in orders] + [0], np.int64); order = np.arange(N)
    cap = (N + 2) * (C + 1) + 64
    heap = [np.empty(cap), np.empty(cap, np.int64), np.empty(cap, np.int64), np.empty(cap, np.int64), np.empty(cap, np.int64)]
    st = np.zeros(12, np.int64); st[0] = st[1] = S; st[2] = 0 if quota is None else 1
    Vv = np.full(C, S, np.int64) if quota is None else np.array(quota, np.int64)
    Qk = Vv.copy()
    M.day_engine(tm, ch, order, N, st, Vv, Qk, np.zeros(C, np.int64), np.empty(C), np.zeros(C, np.bool_), *heap, np.array(w), C, L / 2, L / 2,
                 np.array(pp, float), False, 0, 0.0, 0.0, 0.0, 1.0, 0.0)
    return st, Vv


# ---- 1. so với bản cũ
bad = 0
for case in range(4000):
    C = int(rng.integers(2, 5)); N = int(rng.integers(0, 60)); S = int(rng.integers(0, 40))
    L = float(rng.choice([0.0, 30 / 86400, 5 / 1440, 60 / 1440, 0.2]))
    t = np.sort(np.round(rng.uniform(0, 1, N), 6) if rng.random() < .5 else np.round(.5 + rng.uniform(0, .02, N), 6))
    orders = [(float(a), int(b)) for a, b in zip(t, rng.integers(0, C, N))]
    w = rng.dirichlet(np.ones(C)); q = np.zeros(C, np.int64); M.split_quota(S, w, C, q, np.empty(C))
    assert q.sum() == S and (S < C or q.min() >= 1)
    for quota in (None, q.tolist()):
        ref = day_cu(S, orders, L, quota, [0] * C, C)
        st, _ = engine(orders, S, C, L, quota, w, [0 if quota is None else 1, 0, 0, 0, 0, 0, 0, 3, 2, 1, 0, 0])
        got = (int(st[0]), int(st[4]), int(st[5]), int(st[6]))
        if got != tuple(int(x) for x in ref):
            bad += 1
            if bad < 5:
                print("LỆCH", case, quota, L, ref, got)
        assert st[3] == N and st[4] + st[5] + st[6] + st[7] == N
print("1. so với bản mô phỏng cũ: 8000 ca, lệch", bad)
assert bad == 0

# ---- 2. bất biến trên dữ liệu ngẫu nhiên, mọi chính sách
n, C, nd = 400, 3, 30
lam = rng.gamma(1.0, 6.0, n)
Y = rng.poisson(lam[:, None, None] * rng.dirichlet(np.ones(C), n)[:, :, None] * np.ones((1, 1, 28 + nd))).astype(np.int32)
hist = np.stack([Y[:, :, t:t + 28].sum((1, 2)) for t in range(nd)], 1).astype(float)
WTv = 2.0 ** (-np.arange(27, -1, -1) / 7)
W = np.stack([(Y[:, :, t:t + 28] * WTv).sum(2) + .5 for t in range(nd)], 1); W = W / W.sum(2, keepdims=True)
mu = np.stack([(Y[:, :, t + 21:t + 28].sum((1, 2)) + .5) / 7 for t in range(nd)], 1); al = np.full_like(mu, 0.3)
P = lambda kind, tr=0, re=0, K=10, p=.1, g=1.0: np.array([kind, tr, re, K, 2 * K, p, p / 10, 3.0, 2.0, g, 1e-3, 1 / 24], float)
for L in (0.0, 30 / 86400, 60 / 1440):
    for burst in (0, 1):
        for qout in (0.0, 1.0):
            sc = np.array([.6, 1.1, burst, L / 2, L / 2, qout, 3 / 24, 5 / 1440], float)
            R = {}
            for nm, pp in {"chung": P(0), "rieng": P(1), "rieng+chuyen": P(1, 1), "nguong": P(2, 1), "xs": P(3, 1), "chi phi": P(4, 1), "chung+pu": P(0, 0, 1),
                           "xs+pu": P(3, 1, 1), "chi phi+pu": P(4, 1, 2), "rieng+chuyen+pu": P(1, 1, 1)}.items():
                o = M.run(Y, hist, W, mu, al, pp, sc, 1); R[nm] = o.sum(0)
                assert (o[:, 0] == o[:, 1:5].sum(1)).all(), nm
                assert (o[:, 0] == Y[:, :, 28:].sum((1, 2))).all()
                if nm.startswith("rieng"):
                    assert o[:, 2].sum() == 0, (nm, L, burst, qout, o[:, 2].sum())
                if L == 0 and qout == 0:
                    assert o[:, 2].sum() == 0, (nm, o[:, 2].sum())
            assert R["rieng+chuyen"][1] >= R["rieng"][1]
            d = R["chung"][0]
            print(f"L={L * 1440:5.1f}p don={burst} suco={qout:.0f} | " + " | ".join(f"{k} giao {v[1] / d * 1000:5.1f} vượt {v[2] / d * 1000:5.2f}" for k, v in R.items() if k in ("chung", "rieng", "rieng+chuyen", "xs", "chi phi", "chung+pu", "chi phi+pu")))
o1 = M.run(Y, hist, W, mu, al, P(4, 1, 2), sc, 5); o2 = M.run(Y, hist, W, mu, al, P(4, 1, 2), sc, 5)
assert (o1 == o2).all()
print("2. bất biến đạt; chạy lại cùng seed cho đúng cùng kết quả")

# ---- 3. dist() so với scipy
worst = 0.0
for _ in range(3000):
    m = float(np.exp(rng.uniform(-4, 6.5))); a = float(rng.choice([0.0, 0.05, 0.3, 1.0, 3.0])); S = int(rng.integers(0, int(m * 3 + 20)))
    if a > 1 and m > 5:
        a = 0.5          # alpha lớn chỉ gặp ở hàng bán rất chậm (alpha giảm theo mức bán)
    p, e = M.dist(m, a, S)
    D = stats.poisson(m) if a == 0 else stats.nbinom(1 / a, (1 / a) / (1 / a + m))
    k = np.arange(0, int(m + 40 * np.sqrt(m + a * m * m) + 60))
    pm = D.pmf(k); pr = D.sf(S - 1); er = (np.minimum(k, S) * pm).sum() + S * max(0.0, 1 - pm.sum())
    worst = max(worst, abs(p - pr), abs(e - er) / max(1.0, er))
print("3. dist(): sai lệch lớn nhất so với scipy", worst)
assert worst < 2e-6
print("TẤT CẢ ĐẠT")
