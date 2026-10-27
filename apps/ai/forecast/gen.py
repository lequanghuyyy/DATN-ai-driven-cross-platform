"""Sinh lịch sử bán MÔ PHỎNG cho catalog demo của Octoflow, dùng để kiểm tra đường ống (trích xuất → huấn luyện → phục vụ → buffer).

Cảnh báo trung thực: dữ liệu này do mã này tự tạo, nên mọi hiệu ứng (lịch sale, khuyến mãi, mùa vụ) là cái mã đã bỏ vào.
Mô hình tìm lại được chúng chỉ chứng minh đường ống chạy đúng, KHÔNG chứng minh dự báo tốt ngoài đời. Bằng chứng về độ chính xác
phải lấy từ dữ liệu thật (M5, Online Retail II, H&M hoặc doanh số thật của shop). File sinh ra luôn có manifest ghi rõ "simulated".

  python shop_gen.py --catalog <catalog.sql> --out ../data/shop_sim --start 2025-10-01 --end 2026-10-20 --seed 7
Ghi: sales_daily.csv, variants.csv, sim_manifest.json (seed, tham số, hash).
"""
from __future__ import annotations

import argparse
import hashlib
import json
import pathlib
import re

import numpy as np
import pandas as pd

from .shop_calendar import day_flags

VARIANT_RE = re.compile(r"\('([0-9a-f-]{36})','([0-9a-f-]{36})','([A-Z0-9._-]+)','([A-Z0-9._-]+)','([A-Z0-9._-]+)',(\d+),")
PRODUCT_RE = re.compile(r"\('([0-9a-f-]{36})','([^']*)','([A-Z_]+)','[^']*',")
GENERATOR_VERSION = "shop-gen/1"


def parse_catalog(path):
    if str(path).endswith(".json"):  # docs/data/catalog-vn/catalog.json (catalogue Teelab + YaMe của dự án)
        rows = [{"sku": v["sku"], "product_id": pr["id"], "category": pr["category"], "color": v["color"], "size": v["size"], "price": int(v["price_minor"])}
                for pr in json.loads(pathlib.Path(path).read_text(encoding="utf-8")) for v in pr["variants"]]
        return pd.DataFrame(rows).drop_duplicates("sku").reset_index(drop=True)
    text = pathlib.Path(path).read_text(encoding="utf-8")
    prods = {m.group(1): (m.group(2), m.group(3)) for m in PRODUCT_RE.finditer(text.split("INSERT INTO product_variants")[0])}
    rows = []
    for m in VARIANT_RE.finditer(text):
        pid = m.group(2)
        rows.append({"sku": m.group(3), "product_id": pid, "category": prods.get(pid, ("", ""))[1], "color": m.group(4),
                     "size": m.group(5), "price": int(m.group(6))})
    if not rows:
        raise SystemExit("không đọc được biến thể nào từ catalog.sql")
    return pd.DataFrame(rows).drop_duplicates("sku").reset_index(drop=True)


def simulate(var: pd.DataFrame, start, end, seed):
    rng = np.random.default_rng(seed)
    dates = pd.date_range(start, end, freq="D")
    fl = day_flags(dates)
    D, S = len(dates), len(var)
    # --- nhu cầu gốc: sản phẩm bán chạy khác nhau nhiều (lognormal), biến thể chia theo "đường cong size" và màu
    prods = var.product_id.unique()
    prod_rate = dict(zip(prods, np.exp(rng.normal(np.log(0.9), 0.8, len(prods)))))  # đơn vị/ngày/sản phẩm
    share = np.zeros(S)
    for pid in prods:
        idx = np.flatnonzero(var.product_id == pid)
        w = np.exp(rng.normal(0, 0.45, len(idx)))  # mức ưa chuộng màu/size
        sz = pd.to_numeric(var["size"].iloc[idx], errors="coerce").to_numpy()
        if np.isfinite(sz).all() and len(idx) > 1:  # size số (giày): đường cong hình chuông quanh size giữa
            w = w * np.exp(-0.5 * ((sz - np.median(sz)) / 1.5) ** 2)
        share[idx] = w / w.sum()
    base = np.array([prod_rate[p] for p in var.product_id]) * share * len(var.product_id.unique()) / max(len(prods), 1)
    # --- vòng đời: SKU ra mắt muộn, vài SKU giảm dần
    launch = np.where(rng.random(S) < 0.15, rng.integers(20, max(D // 2, 21), S), 0)
    decline = np.where(rng.random(S) < 0.12, -rng.uniform(0.002, 0.006, S), 0.0)
    drift = np.cumsum(rng.normal(0, 0.012, (D, S)), axis=0) * 0.35  # trôi chậm của sở thích
    t = np.arange(D)[:, None]
    level = base[None, :] * np.exp(drift + decline[None, :] * t)
    level = np.where(t >= launch[None, :], level, 0.0)
    # --- thứ trong tuần (cuối tuần bán mạnh) và mùa vụ danh mục (giày/áo tăng cuối năm)
    dow = np.where(dates.dayofweek >= 5, 1.3, np.where(dates.dayofweek == 4, 1.1, 0.92))[:, None]
    season = (1 + 0.12 * np.sin(2 * np.pi * (dates.dayofyear.to_numpy() - 300) / 365.25))[:, None]
    # --- lịch Việt Nam: sale đôi/mega/Black Friday tăng, trước Tết dồn đơn, nghỉ Tết gần như không bán
    cal = (1 + 0.35 * fl["dd"].to_numpy() + 1.6 * fl["mega"].to_numpy() + 1.2 * fl["bf"].to_numpy() + 0.25 * fl["hol"].to_numpy()
           + 0.3 * fl["gift"].to_numpy() + 0.45 * fl["tet_pre"].to_numpy())[:, None] * np.where(fl["tet_off"].to_numpy() > 0, 0.2, 1.0)[:, None]
    # --- khuyến mãi theo SKU: giảm giá 10-30% trong 3-9 ngày, co giãn giá -1,6
    price = np.tile(var.price.to_numpy(float), (D, 1))
    for j in range(S):
        for _ in range(rng.integers(1, 5)):
            s0 = rng.integers(0, max(D - 10, 1))
            price[s0:s0 + rng.integers(3, 10), j] *= 1 - rng.uniform(0.1, 0.3)
    price = np.round(price / 1000) * 1000
    elastic = (price / var.price.to_numpy(float)[None, :]) ** -1.6
    mean = level * dow * season * cal * elastic
    # --- nhiễu đếm quá phân tán (negative binomial, r = 3) rồi nhân kích thước đơn 1-2
    r = 3.0
    orders = rng.negative_binomial(r, r / (r + mean))
    qty = orders + (rng.random((D, S)) < 0.15) * orders
    sold = np.argwhere(qty > 0)
    cancel = rng.random(len(sold)) < 0.04
    ret = rng.random(len(sold)) < 0.03
    rows = []
    for (d, j), c, rt in zip(sold, cancel, ret):
        if c:
            continue
        rows.append((dates[d].date().isoformat(), var.sku[j], int(qty[d, j]), int(orders[d, j]), int(price[d, j]), int(min(qty[d, j], 1)) if rt else 0))
    sales = pd.DataFrame(rows, columns=["date", "sku", "qty", "orders", "unit_price", "returned_qty"])
    return sales


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--catalog", required=True)
    ap.add_argument("--out", required=True)
    ap.add_argument("--start", default="2025-10-01")
    ap.add_argument("--end", default="2026-10-20")
    ap.add_argument("--seed", type=int, default=7)
    a = ap.parse_args()
    out = pathlib.Path(a.out)
    out.mkdir(parents=True, exist_ok=True)
    var = parse_catalog(a.catalog)
    sales = simulate(var, a.start, a.end, a.seed)
    sales.to_csv(out / "sales_daily.csv", index=False)
    var.to_csv(out / "variants.csv", index=False)
    man = {"simulated": True, "generator": GENERATOR_VERSION, "seed": a.seed, "start": a.start, "end": a.end, "variants": int(len(var)),
           "rows": int(len(sales)), "units": int(sales.qty.sum()),
           "sha256_sales": hashlib.sha256((out / "sales_daily.csv").read_bytes()).hexdigest(),
           "note": "Dữ liệu mô phỏng do shop_gen.py tạo; không phải doanh số thật và không dùng làm bằng chứng độ chính xác."}
    (out / "sim_manifest.json").write_text(json.dumps(man, indent=2, ensure_ascii=False), encoding="utf-8")
    print(man)


if __name__ == "__main__":
    main()
