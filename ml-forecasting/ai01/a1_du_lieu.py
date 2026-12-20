"""Bước 1 - dựng bảng số bán theo ngày x nơi bán cho H&M và M5.

Chọn mã hàng CHỈ bằng 56 ngày ngay trước kỳ validation, nên việc chọn không nhìn thấy validation hay test.
Chạy:  python a1_du_lieu.py
Ra  :  out/hm_panel.npz, out/m5_panel.npz, out/du_lieu.json
"""
import hashlib, json, sys, zipfile
from pathlib import Path
import numpy as np, pandas as pd

HERE = Path(__file__).resolve().parent
OUT = HERE / "out"
HM_SRC = HERE.parent / "data" / "hm_raw" / "daily_article_channel.parquet"
M5_SRC = HERE.parent / "data" / "m5" / "m5.zip"
TEST_DAYS, VAL_DAYS, SEL_DAYS = 56, 28, 56
SEED_EXTRA = 20261219
HM_EXTRA = 6000          # mã bán chậm thêm vào tập train để mô hình gặp cả hàng thưa
MIN_RATE, MIN_PER_PLACE = 0.2, 3
M5_FIRST_D, M5_LAST_D = 1100, 1941   # giữ d_1100..d_1941; d_1942..d_1969 KHÔNG đọc (để dành)
SHOPS = {"CA": ["CA_1", "CA_2", "CA_3", "CA_4"], "TX": ["TX_1", "TX_2", "TX_3"], "WI": ["WI_1", "WI_2", "WI_3"]}


def sha(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for b in iter(lambda: f.read(1 << 20), b""):
            h.update(b)
    return h.hexdigest()


def hm():
    h = pd.read_parquet(HM_SRC)
    h["t_dat"] = pd.to_datetime(h.t_dat)
    dates = pd.date_range(h.t_dat.min(), h.t_dat.max(), freq="D")
    T = len(dates)
    test0, val0 = T - TEST_DAYS, T - TEST_DAYS - VAL_DAYS
    sel0 = val0 - SEL_DAYS
    di = dates.get_indexer(h.t_dat)
    w = h[(di >= sel0) & (di < val0)]
    p = w.pivot_table(index="article_id", columns="sales_channel_id", values="units", aggfunc="sum", fill_value=0)
    rate = p.sum(axis=1) / SEL_DAYS
    sim = p.index[(rate >= MIN_RATE) & (p[1] >= MIN_PER_PLACE) & (p[2] >= MIN_PER_PLACE)]
    rest = p.index.difference(sim)
    extra = pd.Index(pd.Series(rest).sample(n=HM_EXTRA, random_state=SEED_EXTRA).to_numpy())
    ids = np.array(sorted(sim.tolist() + extra.tolist()))
    ix = pd.Index(ids)
    k = h[h.article_id.isin(ix)]
    Y = np.zeros((len(ids), 2, T), np.int32)
    np.add.at(Y, (ix.get_indexer(k.article_id), k.sales_channel_id.to_numpy().astype(int) - 1, dates.get_indexer(k.t_dat)), k.units.to_numpy())
    tot = Y.sum(1)
    first = np.where(tot.any(1), (tot > 0).argmax(1), T).astype(np.int32)
    in_sim = ix.isin(sim)
    cluster = np.array([str(a).zfill(10)[:7] for a in ids])
    wd = dates.weekday.to_numpy().astype(np.int8)
    np.savez_compressed(OUT / "hm_panel.npz", ids=ids.astype(str), Y=Y, first=first, in_sim=in_sim, cluster=cluster, weekday=wd,
                        dates=dates.strftime("%Y-%m-%d").to_numpy().astype(str), val0=val0, test0=test0, sel0=sel0)
    return {"nguon": str(HM_SRC.name), "sha256": sha(HM_SRC), "ngay": [str(dates[0].date()), str(dates[-1].date())], "so_ngay": T,
            "cua_so_chon": [str(dates[sel0].date()), str(dates[val0 - 1].date())], "validation": [str(dates[val0].date()), str(dates[test0 - 1].date())],
            "test": [str(dates[test0].date()), str(dates[-1].date())], "ma_mo_phong": int(in_sim.sum()), "ma_train_them": int((~in_sim).sum()),
            "cum_san_pham_mo_phong": int(len(set(cluster[in_sim]))), "ti_le_noi_1_trong_cua_so_chon": float(p.loc[sim, 1].sum() / p.loc[sim].to_numpy().sum()),
            "quy_tac_chon": f"TB >= {MIN_RATE}/ngay va moi noi ban >= {MIN_PER_PLACE} cai trong cua so chon; them {HM_EXTRA} ma ngau nhien (seed {SEED_EXTRA}) chi de train"}


def m5():
    z = zipfile.ZipFile(M5_SRC)
    use = lambda c: c in ("item_id", "store_id") or (c[:2] == "d_" and M5_FIRST_D <= int(c[2:]) <= M5_LAST_D)
    m = pd.read_csv(z.open("sales_train_evaluation.csv"), usecols=use)
    dcols = [f"d_{d}" for d in range(M5_FIRST_D, M5_LAST_D + 1)]
    T = len(dcols)
    test0, val0 = T - TEST_DAYS, T - TEST_DAYS - VAL_DAYS
    sel0 = val0 - SEL_DAYS
    dates = pd.date_range("2011-01-29", periods=M5_LAST_D, freq="D")[M5_FIRST_D - 1:]
    items = np.array(sorted(m.item_id.unique()))
    out, info = {}, {}
    for shop, stores in SHOPS.items():
        g = m[m.store_id.isin(stores)].sort_values(["item_id", "store_id"])
        assert (g.item_id.to_numpy().reshape(-1, len(stores))[:, 0] == items).all()
        Y = g[dcols].to_numpy(np.int32).reshape(len(items), len(stores), T)
        w = Y[:, :, sel0:val0]
        in_sim = (w.sum((1, 2)) / SEL_DAYS >= MIN_RATE) & (w.sum(2).min(1) >= MIN_PER_PLACE)
        tot = Y.sum(1)
        # ngày đầu có bán trong đoạn giữ lại; mã bán từ trước d_1100 coi như đã biết từ ngày đầu của đoạn
        out[f"Y_{shop}"], out[f"in_sim_{shop}"] = Y, in_sim
        out[f"first_{shop}"] = np.where(tot.any(1), (tot > 0).argmax(1), T).astype(np.int32)
        info[shop] = {"noi_ban": stores, "ma_mo_phong": int(in_sim.sum())}
    np.savez_compressed(OUT / "m5_panel.npz", ids=items.astype(str), weekday=dates.weekday.to_numpy().astype(np.int8),
                        dates=dates.strftime("%Y-%m-%d").to_numpy().astype(str), val0=val0, test0=test0, sel0=sel0, **out)
    return {"nguon": "m5.zip/sales_train_evaluation.csv", "sha256": sha(M5_SRC), "ngay_d": [M5_FIRST_D, M5_LAST_D], "so_ngay": T,
            "cua_so_chon_d": [M5_FIRST_D + sel0, M5_FIRST_D + val0 - 1], "validation_d": [M5_FIRST_D + val0, M5_FIRST_D + test0 - 1],
            "test_d": [M5_FIRST_D + test0, M5_LAST_D], "khong_doc": "d_1942..d_1969 (sales_test_evaluation.csv) de danh, chua mo", "shop": info,
            "quy_tac_chon": f"TB >= {MIN_RATE}/ngay va moi cua hang >= {MIN_PER_PLACE} cai trong cua so chon"}


if __name__ == "__main__":
    OUT.mkdir(exist_ok=True)
    r = {"hm": hm(), "m5": m5()}
    (OUT / "du_lieu.json").write_text(json.dumps(r, indent=1, ensure_ascii=False), encoding="utf-8")
    print(json.dumps(r, indent=1, ensure_ascii=False))
