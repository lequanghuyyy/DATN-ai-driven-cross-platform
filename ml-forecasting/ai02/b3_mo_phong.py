"""Bước 3 (AI-02) - mô phỏng các cách giữ phần riêng của từng kênh.

Hai khung so sánh (cùng 24 điều kiện của AI-01: 3 mức tồn x 2 kiểu đơn x 4 tình trạng đồng bộ):
  R|...  luôn chia riêng: tách riêng tác dụng của cách giữ phần (không có bán vượt, chỉ còn bán mất vì hàng nằm sai kênh)
  Q|...  cả hệ thống: luật AI-01 chọn chung/riêng mỗi sáng (bản 1 khi không chuyển trong ngày, bản 2 khi có), cộng cách giữ phần

Tên cấu hình: <khung>|<đầu kỳ>|<trong ngày>|<mô hình>[@hệ số luật AI-01][#tỉ lệ kênh]
  đầu kỳ    : giu (như sản phẩm: giữ phần hôm trước), sang<t> (giữ + một lần chuyển buổi sáng như AI-02, ngưỡng t),
              chialai (chia lại theo tỉ lệ mỗi sáng, như AI-01), toiuu (chia lại tối ưu theo dự báo mỗi sáng)
  trong ngày: khong, het (chuyển khi một kênh hết, như AI-01), som1 / som2 (chuyển khi một kênh còn <= 1 / 2 chiếc)

  python b3_mo_phong.py <hm|m5ca|m5tx|m5wi> val          -> lưới đầy đủ trên validation, lưu out/<ds>_sim_val.npz
  python b3_mo_phong.py <ds> val_them <tên,tên,...>       -> chạy thêm cấu hình trên validation, ghép vào tệp trên
  python b3_mo_phong.py <ds> test                         -> chỉ sau khi khoá: các cấu hình trong out/chon.json, seed test
"""
import json, sys, time
from pathlib import Path
import numpy as np

HERE = Path(__file__).resolve().parent
OUT = HERE / "out"
sys.path.insert(0, str(HERE.parent / "ai01"))
import a3_mo_phong as A3   # noqa: E402  (điều kiện, tham số và bộ nạp validation của AI-01)
import may_ai02 as M        # noqa: E402

CONDS, VARS = A3.CONDS, A3.VARS
HEALTH = list(A3.HEALTH)
MORNING = {"giu": (1, -1.0), "sang0.05": (1, 0.05), "sang0.25": (1, 0.25), "sang0.5": (1, 0.5), "chialai": (0, -1.0), "toiuu": (2, -1.0)}
INTRA = {"khong": (0, 0), "het": (1, 0), "som1": (1, 1), "som2": (1, 2)}
G_GRID = (5.0, 10.0, 20.0, 40.0, 80.0)
SEEDS = {"val": (1, 2, 3), "test": (11, 12, 13, 14)}
CO = (1.0, 3.0, 10.0)


def parse(name):
    """Tên -> (mô hình, tham số pp, tên cách ước lượng tỉ lệ kênh)."""
    if name == "chung":
        return "tb7", np.concatenate([A3.pol(0, 0), [0, -1, 2, 1, 0]]), "rw7"
    share = "rw7"
    if "#" in name:
        name, share = name.split("#")
    frame, morning, intra, rest = name.split("|")
    g = None
    if "@" in rest:
        rest, g = rest.split("@"); g = float(g)
    model = rest
    mo, tau = MORNING[morning]
    tr, r = INTRA[intra]
    if frame == "R":
        base = A3.pol(1, tr)
    else:
        base = A3.pol(5 if tr else 4, tr, 2, 0, 0.0, g)     # luật chi phí AI-01: bản 2 khi có chuyển trong ngày, bản 1 khi không
    return model, np.concatenate([base, [mo, tau, 2.0, 1.0, r]]), share


def grid_val():
    names = ["chung"]
    for mo in ("giu", "sang0.05", "sang0.25", "sang0.5", "chialai", "toiuu"):
        for it in INTRA:
            names.append(f"R|{mo}|{it}|lgbm_nb")
    for mo in ("sang0.25", "toiuu"):
        for it in INTRA:
            names.append(f"R|{mo}|{it}|tb7_nb")
    for mo in ("giu", "sang0.05", "sang0.25", "chialai", "toiuu"):
        for it in INTRA:
            for g in G_GRID:
                names.append(f"Q|{mo}|{it}|lgbm_nb@{g}")
    return names


def share_W(Y, nd, est, g):
    """Tỉ lệ kênh cho từng ngày mô phỏng theo cách ước lượng `est` (rw7 = cách AI-01/sản phẩm)."""
    age = np.arange(27, -1, -1)
    if est.startswith("rw"):
        h = float(est[2:]); wt = 2.0 ** (-age / h)
        W = np.stack([(Y[:, :, t:t + 28] * wt).sum(2) + 0.5 for t in range(nd)], 1)
        return np.ascontiguousarray(W / W.sum(2, keepdims=True))
    if est.startswith("co"):
        h, k = est[2:].split("_"); wt = 2.0 ** (-age / float(h)); k = float(k)
        S = np.stack([(Y[:, :, t:t + 28] * wt).sum(2) for t in range(nd)], 1)
        W = (S + k * g[None, None, :]) / (S.sum(2, keepdims=True) + k)
        return np.ascontiguousarray(W)
    if est == "deu":
        return np.full((Y.shape[0], nd, Y.shape[1]), 1.0 / Y.shape[1])
    raise ValueError(est)


def load_m5x(z, shop, w0, w1, p):
    """Bộ nạp cho bảng M5 nối dài, cùng cách của a3_mo_phong.load (AI-01): ngày w0..w1-1 và 28 ngày trước đó."""
    k = ("CA", "TX", "WI").index(shop)
    Yall, sim, cl = z[f"Y_{shop}"], np.nonzero(z[f"in_sim_{shop}"])[0], z["ids"]
    n_item = len(z["ids"])
    rows = np.nonzero(p["sim_rows"] // n_item == k)[0]
    assert (p["sim_rows"][rows] % n_item == sim).all()
    assert (p["days"] == np.arange(w0, w1)).all()
    Y = np.ascontiguousarray(Yall[sim][:, :, w0 - 28:w1]).astype(np.int64)
    nd = w1 - w0
    hist = np.stack([Y[:, :, t:t + 28].sum((1, 2)) for t in range(nd)], 1).astype(float)
    sel0, val0 = int(z["sel0"]), int(z["val0"])
    rate = Yall[sim][:, :, sel0:val0].sum((1, 2)) / (val0 - sel0)
    strata = np.array([next(j for j, (lo, hi) in enumerate(A3.STRATA) if lo <= r < hi) for r in rate])
    D = {"Y": Y, "hist": hist, "W": share_W(Y, nd, "rw7", None), "cluster": cl[sim], "strata": strata, "n": len(sim), "C": Y.shape[1], "nd": nd,
         "MU": {v: np.ascontiguousarray(p[f"mu_{v}"][rows].astype(float)) for v in VARS},
         "AL": {v: np.ascontiguousarray(p[f"al_{v}"][rows].astype(float)) for v in VARS}}
    return D, Yall, sim


def load(ds, stage):
    if stage == "val" or ds == "hm":
        D = A3.load(ds, stage)        # validation của AI-01; test H&M của AI-01 (đã mở một lần cho AI-01)
        if ds == "hm":
            z = np.load(HERE.parent / "ai01" / "out" / "hm_panel.npz", allow_pickle=False)
            Yall, sim = z["Y"], np.nonzero(z["in_sim"])[0]
        else:
            z = np.load(HERE.parent / "ai01" / "out" / "m5_panel.npz", allow_pickle=False)
            Yall, sim = z[f"Y_{ds[2:].upper()}"], np.nonzero(z[f"in_sim_{ds[2:].upper()}"])[0]
        sel0, val0 = int(z["sel0"]), int(z["val0"])
    else:                              # M5 test của AI-02: d_1942..d_1969, chưa ai mở
        z = np.load(OUT / "m5x_panel.npz", allow_pickle=False)
        D, Yall, sim = load_m5x(z, ds[2:].upper(), int(z["test2_0"]), z["Y_CA"].shape[2], np.load(OUT / "m5_pred_test2.npz"))
        sel0, val0 = int(z["sel0"]), int(z["val0"])
    g = Yall[sim][:, :, sel0:val0].sum((0, 2)).astype(float); D["g"] = g / g.sum()
    D["Wcache"] = {"rw7": D["W"]}
    return D


def run_all(D, names, seeds):
    """tot (cấu hình, điều kiện, chỉ số) và theo SKU: tổng qua các điều kiện của từng tình trạng đồng bộ (cấu hình, SKU, 4, chỉ số)."""
    tot = np.zeros((len(names), len(CONDS), M.NOUT))
    sku = np.zeros((len(names), D["n"], len(HEALTH), M.NOUT), np.float32)
    t0 = time.time()
    for ci, c in enumerate(CONDS):
        sc = A3.scen(c); hi = HEALTH.index(c[2])
        for pi, nm in enumerate(names):
            v, pp, share = parse(nm)
            if share not in D["Wcache"]:
                D["Wcache"][share] = share_W(D["Y"], D["nd"], share, D["g"])
            W = D["Wcache"][share]
            acc = np.zeros((D["n"], M.NOUT))
            for sd in seeds:
                acc += M.run(D["Y"], D["hist"], W, D["MU"][v], D["AL"][v], pp, sc, sd)
            acc /= len(seeds)
            tot[pi, ci] = acc.sum(0)
            sku[pi, :, hi] += acc
        print(f"  điều kiện {ci + 1}/{len(CONDS)} {c} xong, {time.time() - t0:.0f}s", flush=True)
    return tot, sku


def cost(tot, names, co):
    """Chi phí trên 1000 chiếc khách muốn mua, theo (cấu hình, điều kiện): co x bán vượt + số giao ít hơn tồn chung."""
    b = tot[names.index("chung")]
    return (co * tot[:, :, 2] + (b[None, :, 1] - tot[:, :, 1])) / b[None, :, 0] * 1000


def main(ds, stage):
    D = load(ds, "val" if stage.startswith("val") else "test")
    print(f"[{ds} {stage}] {D['n']} mã, {D['C']} nơi bán, {D['nd']} ngày, {int(D['Y'][:, :, 28:].sum()):,} chiếc khách muốn mua", flush=True)
    f = OUT / f"{ds}_sim_{'val' if stage.startswith('val') else 'test'}.npz"
    if stage == "val":
        names = grid_val()
        tot, sku = run_all(D, names, SEEDS["val"])
    elif stage == "val_them":
        z = np.load(f)
        old = [str(x) for x in z["names"]]
        new = [n for n in sys.argv[3].split(",") if n not in old]
        t2, s2 = run_all(D, new, SEEDS["val"])
        names, tot, sku = old + new, np.concatenate([z["tot"], t2]), np.concatenate([z["sku"], s2])
    else:
        assert (OUT / "KHOA_PROTOCOL.json").exists(), "chưa khoá protocol"
        chon = json.loads((OUT / "chon.json").read_text(encoding="utf-8"))
        names = chon["test_names"][ds]
        print(f"  {len(names)} cấu hình đã chọn trước", flush=True)
        tot, sku = run_all(D, names, SEEDS["test"])
    np.savez_compressed(f, tot=tot, sku=sku, names=np.array(names), conds=np.array(["|".join(c) for c in CONDS]),
                        cluster=D["cluster"].astype(str), strata=D["strata"], health=np.array(HEALTH))
    c3 = cost(tot, names, 3.0)
    print("== chi phí TB 24 điều kiện (hệ số 3), trên 1000 chiếc khách muốn mua | lượt ghi / đơn | chuyển trong ngày / 100 mã-ngày | chuyển sáng / 100 mã-ngày")
    dem = tot[names.index("chung"), :, 0].sum()
    for i in np.argsort(c3.mean(1)):
        nm = names[i]
        print(f"  {nm:34s} {c3[i].mean():7.3f} | ghi {tot[i, :, 8].sum() / dem:5.2f} | trong ngày {tot[i, :, 9].sum() / (D['n'] * D['nd'] * len(CONDS)) * 100:5.1f} | "
              f"sáng {tot[i, :, 10].sum() / (D['n'] * D['nd'] * len(CONDS)) * 100:5.1f} | ngày riêng {tot[i, :, 5].sum() / (D['n'] * D['nd'] * len(CONDS)):5.1%}")


if __name__ == "__main__":
    main(sys.argv[1], sys.argv[2])
