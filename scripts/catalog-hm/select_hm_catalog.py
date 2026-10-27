"""Chọn sản phẩm cho shop từ H&M Personalized Fashion Recommendations và xuất catalog + lịch sử bán (chạy trên Colab).

  python select_hm_catalog.py --transactions transactions_train.csv --articles articles.csv --out hm_catalog [--fetch-images]

Ghi vào --out:
  catalog.json      sản phẩm + biến thể (màu; dữ liệu H&M không có size nên size = FREE), giá VND (quy đổi, xem README)
  variants.csv      sku,product_id,category,color,size,price   (định dạng đầu vào của dịch vụ dự báo)
  sales_daily.csv   date,sku,qty,orders,unit_price           (lịch sử bán thật của chính các mã này, giữ nguyên ngày gốc 2018-2020)
  selection.json    tham số, số mã đủ điều kiện mỗi nhóm, hệ số quy đổi giá
  images/HM-<mã>/n.jpg   (khi --fetch-images)

Chọn sản phẩm CHỈ từ nhóm mã sản phẩm "D" của PROTOCOL_v6 (cùng cách chia với prepare_hm.py), tức là các mã mà LSTM/prior tiền huấn luyện
(chỉ thấy nhóm B) chưa từng thấy; vì vậy kết quả dự báo trên shop này không bị rò rỉ từ huấn luyện.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import pathlib
import re
import shutil
import subprocess
import sys
import tempfile
import unicodedata
import uuid
import zipfile

import numpy as np
import pandas as pd

COMPETITION = "h-and-m-personalized-fashion-recommendations"
WINDOW = 330                                  # như prepare_hm.py
SEED_SPLIT, SEED_PICK = 20261101, 20261201
SPLIT_B, SPLIT_C = 0.5, 0.1                   # phần còn lại (0.4) là nhóm D
MIN_PRE, MIN_WIN = 60, 50                     # đơn vị bán trước cửa sổ cuối / trong cửa sổ cuối để một mã đủ điều kiện
MAX_COLORS = 4
NS = uuid.UUID("0c70f10f-0000-4000-8000-0a7a10000001")
QUOTA = {"Garment Upper body": 36, "Garment Lower body": 24, "Garment Full body": 14, "Accessories": 14, "Underwear": 8, "Shoes": 8,
         "Swimwear": 6, "Nightwear": 5, "Socks & Tights": 5}
CATEGORY = {"Accessories": "ACCESSORIES", "Shoes": "FOOTWEAR", "Socks & Tights": "ACCESSORIES"}
TARGET_MEDIAN_VND = 390_000
PRICE_MIN, PRICE_MAX = 79_000, 1_990_000


def aggregate(path, chunksize=4_000_000, max_rows=0):
    """(ngày, article) -> số dòng và tổng giá, đọc theo khối."""
    frames, read = [], 0
    for ch in pd.read_csv(path, usecols=["t_dat", "article_id", "price"], dtype={"article_id": "int64", "price": "float64"}, chunksize=chunksize):
        if max_rows and read >= max_rows:
            break
        read += len(ch)
        ch["d"] = pd.to_datetime(ch["t_dat"], format="%Y-%m-%d")
        frames.append(ch.groupby(["d", "article_id"]).price.agg(q="size", psum="sum").reset_index())
        print(f"  đã đọc {read:,} dòng", flush=True)
    return pd.concat(frames, ignore_index=True).groupby(["d", "article_id"], as_index=False).sum()


def ascii_up(s: str) -> str:
    s = unicodedata.normalize("NFKD", str(s)).encode("ascii", "ignore").decode()
    return re.sub(r"[^A-Z0-9]+", "-", s.upper()).strip("-") or "NA"


def pool_d_codes(codes: np.ndarray) -> set:
    """Cùng cách chia B/C/D như prepare_hm.build: trộn các mã sản phẩm bằng SEED_SPLIT, 50% B, 10% C, 40% D."""
    codes = np.unique(codes)
    rng = np.random.default_rng(SEED_SPLIT)
    rng.shuffle(codes)
    nb, nc = int(len(codes) * SPLIT_B), int(len(codes) * SPLIT_C)
    return set(codes[nb + nc:].tolist())


def select(agg: pd.DataFrame, articles: pd.DataFrame, quota=QUOTA):
    dmin, dmax = agg.d.min(), agg.d.max()
    D = (dmax - dmin).days + 1
    cut = D - WINDOW
    agg = agg.assign(di=(agg.d - dmin).dt.days.to_numpy())
    pre = agg[agg.di < cut].groupby("article_id").q.sum()
    win = agg[agg.di >= cut].groupby("article_id").q.sum()
    art = articles.drop_duplicates("article_id").set_index("article_id")
    d_codes = pool_d_codes(art.product_code.to_numpy())
    stat = pd.DataFrame({"pre": pre, "win": win}).fillna(0).join(art[["product_code", "product_group_name"]], how="inner")
    stat = stat[(stat.pre >= MIN_PRE) & (stat.win >= MIN_WIN) & stat.product_code.isin(d_codes)]
    rng = np.random.default_rng(SEED_PICK)
    chosen, eligible = [], {}
    for group, n in quota.items():
        g = stat[stat.product_group_name == group]
        prods = np.array(sorted(g.product_code.unique()))
        eligible[group] = int(len(prods))
        pick = rng.choice(prods, min(n, len(prods)), replace=False) if len(prods) else []
        for code in sorted(int(x) for x in pick):
            top = g[g.product_code == code].sort_values(["win", "pre"], ascending=False).head(MAX_COLORS)
            chosen += [(int(a), int(code), group) for a in top.index]
    return chosen, eligible, agg, dmin, D


def build(chosen, agg, articles, dmin, out: pathlib.Path):
    art = articles.drop_duplicates("article_id").set_index("article_id")
    ids = [a for a, _, _ in chosen]
    sub = agg[agg.article_id.isin(ids)].copy()
    mean_price = (sub.groupby("article_id").psum.sum() / sub.groupby("article_id").q.sum())
    factor = TARGET_MEDIAN_VND / float(np.median(mean_price.reindex(ids).dropna()))
    vnd = lambda p: int(min(max(round(p * factor / 1000) * 1000, PRICE_MIN), PRICE_MAX))
    products, variants_rows, sku_of = {}, [], {}
    for a, code, group in chosen:
        r = art.loc[a]
        mp = products.setdefault(code, {"master_sku": f"HM-{code}", "id": str(uuid.uuid5(NS, f"HM-{code}")), "name": str(r.prod_name), "category": CATEGORY.get(group, "APPAREL"),
                                        "brand": "H&M", "product_type": str(r.product_type_name), "product_group": group,
                                        "description": re.sub(r"\s+", " ", str(r.detail_desc if isinstance(r.detail_desc, str) else "")).strip(),
                                        "source": "H&M Personalized Fashion Recommendations (Kaggle)", "images": [], "variants": []})
        color = ascii_up(r.colour_group_name)
        used = {v["color"] for v in mp["variants"]}
        base, k = color, 2
        while color in used:
            color, k = f"{base}-{k}", k + 1
        sku = f"HM-{code}-{color}"
        price = vnd(mean_price.get(a, np.median(mean_price)))
        mp["variants"].append({"sku": sku, "color": color, "color_description": str(r.colour_group_name), "size": "FREE", "price_minor": price,
                               "article_id": a, "id": str(uuid.uuid5(NS, sku))})
        variants_rows.append({"sku": sku, "product_id": mp["id"], "category": mp["category"], "color": color, "size": "FREE", "price": price})
        sku_of[a] = (sku, price)
    sub["sku"] = sub.article_id.map(lambda a: sku_of[a][0])
    sub["unit_price"] = (sub.psum / sub.q * factor / 1000).round() * 1000
    sub["unit_price"] = sub.unit_price.clip(PRICE_MIN, PRICE_MAX).astype(int)
    sales = pd.DataFrame({"date": sub.d.dt.strftime("%Y-%m-%d"), "sku": sub.sku, "qty": sub.q.astype(int), "orders": sub.q.astype(int), "unit_price": sub.unit_price,
                          "returned_qty": 0}).sort_values(["date", "sku"])
    out.mkdir(parents=True, exist_ok=True)
    plist = sorted(products.values(), key=lambda p: p["master_sku"])
    (out / "catalog.json").write_text(json.dumps(plist, indent=1, ensure_ascii=False), encoding="utf-8")
    pd.DataFrame(variants_rows).to_csv(out / "variants.csv", index=False)
    sales.to_csv(out / "sales_daily.csv", index=False)
    return plist, factor, sales


# ---------------------------------------------------------------- ảnh
def _fetch_one(rel: str, dest: pathlib.Path) -> bool:
    """Tải một ảnh trong cuộc thi. Thử API Python của kaggle, rồi CLI; trả về True nếu có file."""
    tmp = pathlib.Path(tempfile.mkdtemp())
    try:
        try:
            from kaggle.api.kaggle_api_extended import KaggleApi
            api = KaggleApi(); api.authenticate()
            api.competition_download_file(COMPETITION, rel, path=str(tmp), quiet=True)
        except Exception:
            subprocess.run(["kaggle", "competitions", "download", "-c", COMPETITION, "-f", rel, "-p", str(tmp), "-q"], check=False, capture_output=True)
        for f in tmp.rglob("*"):
            if f.is_file():
                if f.suffix == ".zip":
                    with zipfile.ZipFile(f) as z:
                        name = next((n for n in z.namelist() if n.lower().endswith((".jpg", ".jpeg"))), None)
                        if name:
                            dest.write_bytes(z.read(name))
                            return True
                    continue
                shutil.copy(f, dest)
                return True
        return False
    finally:
        shutil.rmtree(tmp, ignore_errors=True)


def fetch_images(plist, out: pathlib.Path, per_product=3):
    ok = fail = 0
    for p in plist:
        folder = out / "images" / p["master_sku"]
        for v in p["variants"][:per_product]:
            aid = f"{v['article_id']:010d}"
            dest = folder / f"{len(p['images']) + 1}.jpg"
            folder.mkdir(parents=True, exist_ok=True)
            if _fetch_one(f"images/{aid[:3]}/{aid}.jpg", dest):
                p["images"].append(f"{p['master_sku']}/{dest.name}")
                ok += 1
            else:
                fail += 1
                if ok == 0 and fail >= 3:
                    print("CẢNH BÁO: 3 ảnh đầu đều không tải được (kiểm tra token / đã bấm Accept chưa). Bỏ qua ảnh.", file=sys.stderr)
                    return ok, fail
        if not p["images"] and folder.exists():
            folder.rmdir()
    (out / "catalog.json").write_text(json.dumps(plist, indent=1, ensure_ascii=False), encoding="utf-8")
    return ok, fail


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--transactions", required=True)
    ap.add_argument("--articles", required=True)
    ap.add_argument("--out", default="hm_catalog")
    ap.add_argument("--max-rows", type=int, default=0, help="chỉ để kiểm tra mã")
    ap.add_argument("--fetch-images", action="store_true")
    a = ap.parse_args()
    articles = pd.read_csv(a.articles, dtype={"article_id": "int64"})
    chosen, eligible, agg, dmin, D = select(aggregate(a.transactions, max_rows=a.max_rows), articles)
    out = pathlib.Path(a.out)
    plist, factor, sales = build(chosen, agg, articles, dmin, out)
    img = fetch_images(plist, out) if a.fetch_images else None
    sel = {"products": len(plist), "variants": sum(len(p["variants"]) for p in plist), "eligible_products_per_group": eligible, "quota": QUOTA,
           "seeds": {"split": SEED_SPLIT, "pick": SEED_PICK}, "min_units": {"pre": MIN_PRE, "win": MIN_WIN}, "window_days": WINDOW,
           "price_factor_vnd_per_unit": factor, "target_median_vnd": TARGET_MEDIAN_VND, "date_min": str(dmin.date()), "days": D,
           "sales_rows": int(len(sales)), "units": int(sales.qty.sum()), "images_ok_fail": img,
           "sha256_sales": hashlib.sha256((out / "sales_daily.csv").read_bytes()).hexdigest()}
    (out / "selection.json").write_text(json.dumps(sel, indent=1, ensure_ascii=False), encoding="utf-8")
    print(json.dumps(sel, indent=1, ensure_ascii=False))


if __name__ == "__main__":
    main()
