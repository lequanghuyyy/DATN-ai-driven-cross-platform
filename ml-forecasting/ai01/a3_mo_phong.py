"""Bước 3 - chạy mô phỏng các chính sách chọn chế độ tồn.

  python a3_mo_phong.py <hm|m5ca|m5tx|m5wi> val    -> thử cả lưới tham số trên validation, chọn tham số cho từng họ chính sách
  python a3_mo_phong.py <hm|m5ca|m5tx|m5wi> test   -> chỉ chạy các cấu hình ĐÃ chọn, lưu kết quả từng SKU (chỉ sau khi khoá protocol)
"""
import json, sys, time
from pathlib import Path
import numpy as np
import may_mo_phong as M

HERE = Path(__file__).resolve().parent
OUT = HERE / "out"
WT = 2.0 ** (-np.arange(27, -1, -1) / 7)
VARS = ["tb7", "tb7_nb", "pois", "pois_nb", "nb2", "lgbm_nb"]
STOCK = {"khan": (0.6, 1.1), "vua": (1.0, 1.6), "nhieu": (1.6, 2.4)}
ARR = {"deu": 0, "don": 1}
S30, M5_, M60 = 30 / 86400, 5 / 1440, 60 / 1440
HEALTH = {"tre30s": (S30, 0.0), "tre5p": (M5_, 0.0), "tre60p": (M60, 0.0), "suco": (S30, 0.2)}   # (độ trễ thấy nhau L, xác suất ngày có sự cố 3 giờ)
DUR, DET, ASSUME = 3 / 24, 5 / 1440, 1 / 24
CONDS = [(s, a, h) for s in STOCK for a in ARR for h in HEALTH]
CO = (1.0, 3.0, 10.0)        # một chiếc bán vượt tệ bằng bao nhiêu chiếc bán mất; 3 là mức chính
K_GRID = (1, 2, 3, 5, 8, 12, 20, 30, 50)
P_GRID = (0.005, 0.01, 0.02, 0.05, 0.10, 0.20, 0.35, 0.50, 0.70)
G_GRID = (0.25, 0.5, 1.0, 2.0, 3.0, 4.0, 6.0, 10.0, 20.0, 40.0)
H_PEAK, EPS = 2.0, 1e-3
STRATA = [(0.2, 1), (1, 5), (5, 20), (20, 1e9)]


def pol(kind, tr=1, react=0, K=0, p=0.0, g=1.0):
    return np.array([kind, tr, react, K, 2 * K, p, p / 10, g, H_PEAK, 1.0, EPS, ASSUME], float)


def scen(c):
    s, a, h = c
    L, q = HEALTH[h]
    return np.array([*STOCK[s], ARR[a], L / 2, L / 2, q, DUR, DET], float)


def load(ds, stage):
    if ds == "hm":
        z = np.load(OUT / "hm_panel.npz", allow_pickle=False)
        Yall, sim, cl = z["Y"], np.nonzero(z["in_sim"])[0], z["cluster"]
        p = np.load(OUT / f"hm_pred_{stage}.npz"); rows = np.arange(len(sim))
    else:
        shop = ds[2:].upper(); k = ("CA", "TX", "WI").index(shop)
        z = np.load(OUT / "m5_panel.npz", allow_pickle=False)
        Yall, sim, cl = z[f"Y_{shop}"], np.nonzero(z[f"in_sim_{shop}"])[0], z["ids"]
        p = np.load(OUT / f"m5_pred_{stage}.npz"); n_item = len(z["ids"])
        rows = np.nonzero(p["sim_rows"] // n_item == k)[0]
        assert (p["sim_rows"][rows] % n_item == sim).all()
    val0, test0, sel0, T = int(z["val0"]), int(z["test0"]), int(z["sel0"]), Yall.shape[2]
    w0, w1 = (val0, test0) if stage == "val" else (test0, T)
    assert (p["days"] == np.arange(w0, w1)).all()
    Y = np.ascontiguousarray(Yall[sim][:, :, w0 - 28:w1]).astype(np.int64)   # giai đoạn val KHÔNG chứa ngày test
    nd = w1 - w0
    hist = np.stack([Y[:, :, t:t + 28].sum((1, 2)) for t in range(nd)], 1).astype(float)
    W = np.stack([(Y[:, :, t:t + 28] * WT).sum(2) + 0.5 for t in range(nd)], 1)
    W = np.ascontiguousarray(W / W.sum(2, keepdims=True))
    MU = {v: np.ascontiguousarray(p[f"mu_{v}"][rows].astype(float)) for v in VARS}
    AL = {v: np.ascontiguousarray(p[f"al_{v}"][rows].astype(float)) for v in VARS}
    rate = Yall[sim][:, :, sel0:val0].sum((1, 2)) / (val0 - sel0)
    strata = np.array([next(k for k, (lo, hi) in enumerate(STRATA) if lo <= r < hi) for r in rate])
    return {"Y": Y, "hist": hist, "W": W, "MU": MU, "AL": AL, "cluster": cl[sim], "strata": strata, "n": len(sim), "C": Y.shape[1], "nd": nd}


def grid():
    """Tên chính sách -> (biến thể dự báo, tham số). Tên họ = phần trước dấu '@'."""
    G = {"chung": ("tb7", pol(0, 0)), "chung+pu": ("tb7", pol(0, 0, 1)), "rieng": ("tb7", pol(1, 0)), "rieng+chuyen": ("tb7", pol(1, 1))}
    for K in K_GRID:
        G[f"nguong@{K}"] = ("tb7", pol(2, 1, 0, K))
        G[f"nguong_kc@{K}"] = ("tb7", pol(2, 0, 0, K))
    for v in VARS:
        for p in P_GRID:
            G[f"xs:{v}@{p}"] = (v, pol(3, 1, 0, 0, p))
            G[f"xs_kc:{v}@{p}"] = (v, pol(3, 0, 0, 0, p))
        G[f"xs+pu:{v}@0.1"] = (v, pol(3, 1, 1, 0, 0.10))
        for g in G_GRID:
            G[f"cp:{v}@{g}"] = (v, pol(4, 1, 2, 0, 0, g))
            G[f"cp_kc:{v}@{g}"] = (v, pol(4, 0, 2, 0, 0, g))
            G[f"cp2:{v}@{g}"] = (v, pol(5, 1, 2, 0, 0, g))
        for g in G_GRID + (80.0, 160.0):
            G[f"cp3:{v}@{g}"] = (v, pol(6, 1, 2, 0, 0, g))
            G[f"cp3_kc:{v}@{g}"] = (v, pol(6, 0, 2, 0, 0, g))
            if g > 40:
                G[f"cp2:{v}@{g}"] = (v, pol(5, 1, 2, 0, 0, g))
        for g in (320.0, 640.0):
            G[f"cp2:{v}@{g}"] = (v, pol(5, 1, 2, 0, 0, g))
    return G


def run_all(D, names, G, seeds, keep_sku):
    """Trả về tổng theo (chính sách, điều kiện, [tất cả + 4 nhóm tốc độ], chỉ số) và, nếu keep_sku, trung bình theo seed của từng SKU."""
    tot = np.zeros((len(names), len(CONDS), 5, M.NOUT))
    sku = np.zeros((len(names), len(CONDS), D["n"], M.NOUT), np.float32) if keep_sku else None
    t0 = time.time()
    for ci, c in enumerate(CONDS):
        sc = scen(c)
        for pi, nm in enumerate(names):
            v, pp = G[nm]
            acc = np.zeros((D["n"], M.NOUT))
            for sd in seeds:
                acc += M.run(D["Y"], D["hist"], D["W"], D["MU"][v], D["AL"][v], pp, sc, sd)
            acc /= len(seeds)
            tot[pi, ci, 0] = acc.sum(0)
            for k in range(4):
                tot[pi, ci, 1 + k] = acc[D["strata"] == k].sum(0)
            if keep_sku:
                sku[pi, ci] = acc
        print(f"  điều kiện {ci + 1}/{len(CONDS)} {c} xong, {time.time() - t0:.0f}s", flush=True)
    return tot, sku


def cost(tot, names, co):
    """Chi phí trên 1000 chiếc khách muốn mua = c_o * bán vượt + số giao ít hơn so với tồn chung. Dạng (chính sách, điều kiện)."""
    base = tot[names.index("chung"), :, 0]
    return (co * tot[:, :, 0, 2] + (base[None, :, 1] - tot[:, :, 0, 1])) / base[None, :, 0] * 1000


def test_names(chosen, prop):
    """Danh sách cấu hình chạy trên test. Mọi tham số đều đã chọn trên validation (tệp *_chon.json) hoặc định trước trong protocol."""
    PF, PV = prop["ho"], prop["mo_hinh"]
    KC = "cp3_kc" if PF == "cp3" else "cp_kc"
    names = ["chung", "chung+pu", "rieng", "rieng+chuyen"] + [f"xs:{v}@0.1" for v in VARS] + [f"xs+pu:{PV}@0.1", f"xs_kc:{PV}@0.1"]
    names += [f"{PF}:{PV}@{co}" for co in CO]                       # hệ số đặt đúng bằng tỉ lệ chi phí, không chỉnh
    c3 = chosen["3.0"]
    fams3 = ["nguong", "nguong_kc"] + [f"xs:{v}" for v in VARS] + [f"{PF}:{v}" for v in VARS]
    fams3 += [f"{k}:{v}" for k in ("cp", "cp2", "cp3") if k != PF for v in (PV, "tb7_nb")] + [f"xs_kc:{PV}", f"{KC}:{PV}", f"{KC}:tb7_nb"]
    names += [c3[f]["chung"] for f in fams3]
    for co in ("1.0", "10.0"):
        names += [chosen[co][f]["chung"] for f in ("nguong", f"xs:{PV}", "xs:tb7_nb", f"{PF}:{PV}", f"{PF}:tb7_nb", f"{PF}:tb7", f"{PF}:pois", f"{PF}:lgbm_nb")]
    names += [f"{PF}:{PV}@{g}" for g in prop.get("he_so_cheo", [])]   # hệ số chỉnh trên bộ dữ liệu KHÁC (thử độ nhạy)
    for f in ("nguong", f"xs:{PV}", f"{PF}:{PV}"):                  # tham số chọn riêng từng điều kiện (đối chứng mạnh)
        names += c3[f]["tung_dk"]
    return list(dict.fromkeys(names))


def main(ds, stage):
    # stage "thu": chạy đúng đường đi của test nhưng trên dữ liệu VALIDATION, chỉ để kiểm tra script báo cáo trước khi mở test
    D = load(ds, "val" if stage == "thu" else stage)
    G = grid()
    print(f"[{ds} {stage}] {D['n']} mã, {D['C']} nơi bán, {D['nd']} ngày, {int(D['Y'][:, :, 28:].sum()):,} chiếc khách muốn mua")
    if stage == "val":
        names = list(G)
        only = sys.argv[3] if len(sys.argv) > 3 else None
        if only:   # chỉ chạy thêm các chính sách có tên bắt đầu bằng `only`, ghép vào kết quả validation đã có (cùng seed nên so được)
            z = np.load(OUT / f"{ds}_sim_val.npz")
            old_names = [str(x) for x in z["names"]]
            new_names = [n for n in names if n.startswith(only) and n not in old_names]
            t2, _ = run_all(D, new_names, G, (1, 2, 3), False)
            names, tot = old_names + new_names, np.concatenate([z["tot"], t2])
        else:
            tot, _ = run_all(D, names, G, (1, 2, 3), False)
        fam = {}
        for nm in names:
            if "@" in nm:
                fam.setdefault(nm.split("@")[0], []).append(nm)
        chosen = {}
        for co in CO:
            cst = cost(tot, names, co)
            ch = {}
            for f, members in fam.items():
                idx = [names.index(m) for m in members]
                ch[f] = {"chung": members[int(np.argmin(cst[idx].mean(1)))], "tung_dk": [members[int(np.argmin(cst[idx, ci]))] for ci in range(len(CONDS))]}
            chosen[str(co)] = ch
        np.savez_compressed(OUT / f"{ds}_sim_val.npz", tot=tot, names=np.array(names), conds=np.array(["|".join(c) for c in CONDS]))
        (OUT / f"{ds}_chon.json").write_text(json.dumps(chosen, indent=1, ensure_ascii=False), encoding="utf-8")
        cst = cost(tot, names, 3.0)
        print("== validation, chi phí TB 24 điều kiện (c_o = 3), trên 1000 chiếc khách muốn mua")
        show = ["chung", "chung+pu", "rieng", "rieng+chuyen"] + [chosen["3.0"][f]["chung"] for f in fam]
        for nm in show:
            i = names.index(nm)
            b = tot[names.index("chung"), :, 0]
            print(f"  {nm:26s} chi phí {cst[i].mean():7.3f} | bán vượt {(tot[i, :, 0, 2] / b[:, 0] * 1000).mean():6.3f} | giao so với chung {((tot[i, :, 0, 1] - b[:, 1]) / b[:, 0] * 1000).mean():+7.3f} | ngày riêng {tot[i, :, 0, 5].mean() / D['n'] / D['nd']:5.1%}")
        return
    chosen = json.loads((OUT / f"{ds}_chon.json").read_text(encoding="utf-8"))
    names = test_names(chosen, json.loads((OUT / "de_xuat.json").read_text(encoding="utf-8")))
    print(f"  {len(names)} cấu hình đã chọn trước")
    tot, sku = run_all(D, names, G, (11, 12, 13, 14), True)
    assert stage in ("test", "thu")
    np.savez_compressed(OUT / f"{ds}_sim_{stage}.npz", tot=tot, sku=sku, names=np.array(names), conds=np.array(["|".join(c) for c in CONDS]),
                        cluster=D["cluster"].astype(str), strata=D["strata"])
    print("  đã lưu", OUT / f"{ds}_sim_{stage}.npz")


if __name__ == "__main__":
    main(sys.argv[1], sys.argv[2])
