"""Dựng ba mẫu rời nhau B/C/D từ H&M Personalized Fashion Recommendations (xem PROTOCOL_v6.md).

  python prepare_hm.py --transactions data/hm_raw/transactions_train.csv --articles data/hm_raw/articles.csv --out data/hm

Ghi data/hm/panel_B.npz, panel_C.npz, panel_D.npz (khoá Q, P, dates, first, ids, cat, store, product) và manifest.json.
Định dạng giống panel của M5 nên train_prior.py / emulate_shop.py dùng lại được. "store" ở đây là nhóm shop ngẫu nhiên.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import pathlib

import numpy as np
import pandas as pd

WINDOW = 330                     # cửa sổ đo cuối (như v5)
SEED_SPLIT, SEED_B, SEED_C, SEED_D = 20261101, 20261102, 20261103, 20261104
SPLIT = {"B": 0.5, "C": 0.1, "D": 0.4}
MIN_PRE_B, MIN_WIN_CD = 100, 50


def aggregate(path, chunksize=4_000_000, max_rows=0):
    """(ngày, article) -> số dòng và tổng giá. Đọc theo khối để vừa RAM Colab."""
    frames, read = [], 0
    for ch in pd.read_csv(path, usecols=["t_dat", "article_id", "price"], dtype={"article_id": "int64", "price": "float64"}, chunksize=chunksize):
        if max_rows and read >= max_rows:
            break
        read += len(ch)
        ch["d"] = pd.to_datetime(ch["t_dat"], format="%Y-%m-%d")
        frames.append(ch.groupby(["d", "article_id"]).price.agg(q="size", psum="sum").reset_index())
        print(f"  đã đọc {read:,} dòng", flush=True)
    agg = pd.concat(frames, ignore_index=True).groupby(["d", "article_id"], as_index=False).sum()
    return agg


def build(agg, articles, out, n_b, n_c, n_d, g_b, g_c, g_d):
    dmin, dmax = agg.d.min(), agg.d.max()
    dates = pd.date_range(dmin, dmax, freq="D")
    D = len(dates)
    agg = agg.assign(di=(agg.d - dmin).dt.days.to_numpy())
    cut = D - WINDOW
    pre = agg[agg.di < cut].groupby("article_id").q.sum()
    win = agg[agg.di >= cut].groupby("article_id").q.sum()
    art = articles.drop_duplicates("article_id").set_index("article_id")
    codes = np.unique(art.product_code.to_numpy())
    rng = np.random.default_rng(SEED_SPLIT)
    rng.shuffle(codes)
    nb, nc = int(len(codes) * SPLIT["B"]), int(len(codes) * SPLIT["C"])
    pool_codes = {"B": set(codes[:nb]), "C": set(codes[nb:nb + nc]), "D": set(codes[nb + nc:])}
    spec = {"B": (SEED_B, n_b, g_b, pre, MIN_PRE_B), "C": (SEED_C, n_c, g_c, win, MIN_WIN_CD), "D": (SEED_D, n_d, g_d, win, MIN_WIN_CD)}
    manifest = {"source": "H&M Personalized Fashion Recommendations (Kaggle)", "days": D, "date_min": str(dates[0].date()), "date_max": str(dates[-1].date()), "window": WINDOW, "pools": {}}
    pool_articles = {}
    for name, (seed, n, g, count, thr) in spec.items():
        ok = count[count >= thr].index
        ok = ok[ok.isin(art.index)]
        ok = np.array([a for a in ok if art.product_code[a] in pool_codes[name]])
        r = np.random.default_rng(seed)
        pick = np.sort(r.choice(ok, min(n, len(ok)), replace=False)) if len(ok) else ok
        pool_articles[name] = pick
        manifest["pools"][name] = {"eligible": int(len(ok)), "sampled": int(len(pick)), "group_size": g, "min_units": thr}
    all_sets = [set(v.tolist()) for v in pool_articles.values()]
    assert not (all_sets[0] & all_sets[1] or all_sets[0] & all_sets[2] or all_sets[1] & all_sets[2]), "các mẫu phải rời nhau"
    out = pathlib.Path(out)
    out.mkdir(parents=True, exist_ok=True)
    for name, pick in pool_articles.items():
        sub = agg[agg.article_id.isin(pick)]
        col = pd.Index(pick).get_indexer(sub.article_id)
        Q = np.zeros((D, len(pick)), np.float32)
        P = np.full((D, len(pick)), np.nan, np.float32)
        Q[sub.di.to_numpy(), col] = sub.q.to_numpy()
        P[sub.di.to_numpy(), col] = (sub.psum / sub.q).to_numpy()
        P = pd.DataFrame(P).ffill().to_numpy(np.float32)       # giá hiện hành: giữ giá gần nhất
        first = np.array([int(np.argmax(Q[:, j] > 0)) if (Q[:, j] > 0).any() else D for j in range(Q.shape[1])])
        g = spec[name][2]
        perm = np.random.default_rng(spec[name][0] + 100).permutation(len(pick))
        store = np.empty(len(pick), dtype=object)
        for k, idx in enumerate(np.array_split(perm, max(1, round(len(pick) / g)))):
            store[idx] = f"G{k:02d}"
        meta = art.loc[pick]
        f = out / f"panel_{name}.npz"
        np.savez_compressed(f, Q=Q, P=P, dates=dates.values.astype("datetime64[ns]"), first=first, ids=pick.astype(str),
                            cat=meta.product_group_name.fillna("?").to_numpy().astype(str), store=store.astype(str), product=meta.product_code.to_numpy().astype(str))
        manifest["pools"][name].update({"file": f.name, "sha256": hashlib.sha256(f.read_bytes()).hexdigest(), "zero_share": float((Q == 0).mean()),
                                        "median_units_window": float(np.median(Q[cut:].sum(axis=0)))})
    (out / "manifest.json").write_text(json.dumps(manifest, indent=2, ensure_ascii=False), encoding="utf-8")
    print(json.dumps(manifest, indent=1, ensure_ascii=False))


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--transactions", required=True)
    ap.add_argument("--articles", required=True)
    ap.add_argument("--out", default="data/hm")
    ap.add_argument("--max-rows", type=int, default=0, help="chỉ để kiểm tra mã")
    ap.add_argument("--n-b", type=int, default=3000)
    ap.add_argument("--n-c", type=int, default=1000)
    ap.add_argument("--n-d", type=int, default=3000)
    ap.add_argument("--g-b", type=int, default=300)
    ap.add_argument("--g-c", type=int, default=100)
    ap.add_argument("--g-d", type=int, default=100)
    a = ap.parse_args()
    articles = pd.read_csv(a.articles, usecols=["article_id", "product_code", "product_group_name"], dtype={"article_id": "int64"})
    build(aggregate(a.transactions, max_rows=a.max_rows), articles, a.out, a.n_b, a.n_c, a.n_d, a.g_b, a.g_c, a.g_d)


if __name__ == "__main__":
    main()
