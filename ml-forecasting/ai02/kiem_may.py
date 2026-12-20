"""Kiểm tra máy mô phỏng AI-02 trước khi dùng (chỉ dùng validation, không đụng test).

  1. Phần chép từ AI-01 không đổi: với cách làm của AI-01 (chia lại mỗi sáng, chỉ gọi chuyển khi hết, tắt chuyển buổi sáng),
     kết quả trùng TỪNG SỐ với tệp validation đã lưu của AI-01 (ai01/out/hm_sim_val.npz).
  2. Chia tối ưu theo dự báo đúng là tối ưu: so với vét cạn trên ca nhỏ.
  3. Luật chuyển buổi sáng ra đúng hai ca mẫu của sản phẩm (sku_transfer_test.go): tổng 4 giữ nguyên (lợi 0,135), tổng 12 chuyển
     2 chiếc từ L2 sang L1 (lợi 1,106).
  4. Khi luôn chia riêng thì không bao giờ bán vượt, với mọi cách làm đầu kỳ và mọi mức gọi chuyển.
Chạy: python kiem_may.py
"""
import itertools, sys, time
from pathlib import Path
import numpy as np

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "ai01"))
import a3_mo_phong as A3          # noqa: E402  (bộ nạp dữ liệu và điều kiện của AI-01)
import may_ai02 as M               # noqa: E402

EXT0 = [0.0, -1.0, 2.0, 1.0, 0.0]  # pp[12..16]: chia lại mỗi sáng, tắt chuyển buổi sáng, 2 chiếc, giữ 1, gọi khi hết


def ext(pp, morning=0, tau=-1.0, r=0):
    return np.concatenate([pp, [morning, tau, 2.0, 1.0, r]])


def check_ai01():
    D = A3.load("hm", "val")
    z = np.load(HERE.parent / "ai01" / "out" / "hm_sim_val.npz")
    names = [str(x) for x in z["names"]]
    G = A3.grid()
    pick = ["chung", "rieng", "rieng+chuyen", "cp2:lgbm_nb@40.0", "cp_kc:lgbm_nb@20.0", "xs:lgbm_nb@0.35"]
    bad = 0
    t0 = time.time()
    for ci, c in enumerate(A3.CONDS):
        sc = A3.scen(c)
        for nm in pick:
            v, pp = G[nm]
            acc = np.zeros((D["n"], M.NOUT))
            for sd in (1, 2, 3):
                acc += M.run(D["Y"], D["hist"], D["W"], D["MU"][v], D["AL"][v], ext(pp), sc, sd)
            acc /= 3
            want = z["tot"][names.index(nm), ci, 0]
            got = acc.sum(0)[:10]
            if not np.allclose(got, want, rtol=0, atol=1e-6):
                bad += 1
                print("  KHÁC", c, nm, got - want)
    print(f"1. trùng AI-01 trên validation H&M: {len(A3.CONDS) * len(pick) - bad}/{len(A3.CONDS) * len(pick)} ô ({time.time() - t0:.0f}s)")
    return bad == 0


def served(q, mu, al, w):
    return sum(M.dist(mu * w[c], al, int(q[c]))[1] for c in range(len(w)))


def check_opt():
    rng = np.random.default_rng(1)
    bad = 0
    for _ in range(400):
        C = int(rng.integers(2, 5)); S = int(rng.integers(0, 10))
        w = rng.dirichlet(np.ones(C)); mu = float(rng.gamma(1.5, 2.0)); al = float(rng.choice([0.0, 0.3, 1.5]))
        q = np.zeros(C, np.int64); fr = np.zeros(C); tab = np.zeros((C, 4097))
        M.alloc_opt(S, mu, al, w, C, q, fr, tab)
        best = -1.0
        for x in itertools.product(range(S + 1), repeat=C):
            if sum(x) != S or (S >= C and min(x) < 1):
                continue
            best = max(best, served(x, mu, al, w))
        if q.sum() != S or (S >= C and q.min() < 1) or abs(served(q, mu, al, w) - best) > 1e-9:
            bad += 1
    print(f"2. chia tối ưu = vét cạn: {400 - bad}/400 ca")
    return bad == 0


def check_morning():
    w = np.array([0.5, 0.1, 0.3, 0.1]); tab = np.zeros((4, 4097)); ok = True
    for mu, moved, src, dst in ((4.0, 0, None, None), (12.0, 2, 1, 0)):
        Q = np.full(4, 3, np.int64); Q0 = Q.copy()
        n = M.morning_transfer(Q, mu, w, 4, 0.25, 2, 1, tab)
        d = Q - Q0
        good = n == moved and (moved == 0 or (d[src] == -2 and d[dst] == 2 and abs(d).sum() == 4))
        # lợi ích: tính lại bằng Poisson
        print(f"3. tổng dự báo {mu:g}: chuyển {n} chiếc, thay đổi {d.tolist()} -> {'đúng' if good else 'SAI'}")
        ok &= good
    # in lợi ích để so với số của sản phẩm (0,135 và 1,106)
    for mu in (4.0, 12.0):
        Q = np.full(4, 3, np.int64)
        base = served(Q, mu, 0.0, w)
        best = max(served(Q + np.eye(4, dtype=int)[b] * n - np.eye(4, dtype=int)[a] * n, mu, 0.0, w) - base
                   for a in range(4) for b in range(4) if a != b for n in (1, 2))
        print(f"   lợi ích tốt nhất khi tổng {mu:g}: {best:.3f}")
    return ok


def check_never_oversell():
    D = A3.load("hm", "val")
    k = np.arange(0, D["n"], 7)
    sub = {x: (np.ascontiguousarray(D[x][k]) if x in ("Y", "hist", "W") else None) for x in ("Y", "hist", "W")}
    mu = np.ascontiguousarray(D["MU"]["lgbm_nb"][k]); al = np.ascontiguousarray(D["AL"]["lgbm_nb"][k])
    bad = 0; n = 0
    for c in A3.CONDS:
        sc = A3.scen(c)
        for morning, tau in ((0, -1.0), (1, -1.0), (1, 0.1), (2, -1.0)):
            for tr, r in ((0, 0), (1, 0), (1, 1), (1, 2)):
                pp = ext(A3.pol(1, tr), morning, tau, r)
                o = M.run(sub["Y"], sub["hist"], sub["W"], mu, al, pp, sc, 5)
                n += 1
                if o[:, 2].sum() != 0 or (o[:, 1] + o[:, 2] + o[:, 3] + o[:, 4] != o[:, 0]).any():
                    bad += 1
                    print("  LỖI", c, morning, tau, tr, r, o[:, 2].sum())
    print(f"4. luôn chia riêng không bán vượt, đơn cộng đủ: {n - bad}/{n} cấu hình")
    return bad == 0


if __name__ == "__main__":
    r = [check_opt(), check_morning(), check_never_oversell(), check_ai01()]
    print("TẤT CẢ ĐẠT" if all(r) else "CÓ LỖI")
