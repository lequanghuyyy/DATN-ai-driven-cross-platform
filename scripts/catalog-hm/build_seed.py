"""Dựng dữ liệu nạp DB và ảnh cho app từ thư mục hm_catalog do notebook octoflow_hm_catalog.ipynb sinh ra.

  python build_seed.py --src path/to/hm_catalog

Ghi:
  apps/api/internal/platform/seed/catalog_hm.sql      (nạp DB bằng `dbtool seed-hm`; tồn kho 0)
  apps/seller/public/catalog/<MASTER_SKU>/<n>.webp    (ảnh, rộng <= 900px; KHÔNG commit, xem .gitignore)
  docs/data/catalog-hm/catalog.json, selection.json   (danh mục + tham số chọn; không có lịch sử bán)
Lịch sử bán (sales_daily.csv, variants.csv) KHÔNG ghi vào repo: chép sang thư mục dữ liệu mô hình để chạy dự báo.
"""
from __future__ import annotations

import argparse
import json
import pathlib
import shutil

from PIL import Image

REPO = pathlib.Path(__file__).resolve().parents[2]
SQL_OUT = REPO / "apps/api/internal/platform/seed/catalog_hm.sql"
IMG_OUT = REPO / "apps/seller/public/catalog"
DOC_OUT = REPO / "docs/data/catalog-hm"
IMG_MAX_W = 900


def q(s: str) -> str:
    return "'" + s.replace("'", "''") + "'"


def convert_images(src: pathlib.Path, catalog: list) -> int:
    n = 0
    for p in catalog:
        webp = []
        for rel in p["images"]:
            f = src / "images" / rel
            if not f.exists():
                continue
            dest = IMG_OUT / p["master_sku"] / f"{len(webp) + 1}.webp"
            dest.parent.mkdir(parents=True, exist_ok=True)
            im = Image.open(f).convert("RGB")
            if im.width > IMG_MAX_W:
                im = im.resize((IMG_MAX_W, round(im.height * IMG_MAX_W / im.width)), Image.LANCZOS)
            im.save(dest, "WEBP", quality=80, method=6)
            webp.append(f"{p['master_sku']}/{dest.name}")
            n += 1
        p["images"] = webp
    return n


def write_sql(catalog: list) -> None:
    L = ["-- Danh mục thời trang lấy từ dataset H&M Personalized Fashion Recommendations (Kaggle), do scripts/catalog-hm/build_seed.py sinh. Tồn kho 0, giá VND (đã quy đổi).",
         "INSERT INTO products (id,name,category,brand,description,master_sku,currency,status,is_active) VALUES"]
    L.append(",\n".join(f"({q(p['id'])},{q(p['name'])},{q(p['category'])},{q(p['brand'])},{q(p['description'])},{q(p['master_sku'])},'VND','active',true)" for p in catalog))
    L.append("ON CONFLICT (id) DO NOTHING;\n")
    L.append("INSERT INTO product_variants (id,product_id,sku,color,size,price_minor,color_description) VALUES")
    L.append(",\n".join(f"({q(v['id'])},{q(p['id'])},{q(v['sku'])},{q(v['color'])},{q(v['size'])},{v['price_minor']},{q(v['color_description'])})" for p in catalog for v in p["variants"]))
    L.append("ON CONFLICT (id) DO NOTHING;\n")
    L.append("INSERT INTO inventory_balances (variant_id,on_hand,reserved,safety_buffer) VALUES")
    L.append(",\n".join(f"({q(v['id'])},0,0,0)" for p in catalog for v in p["variants"]))
    L.append("ON CONFLICT (variant_id) DO NOTHING;")
    L.append("INSERT INTO hm_catalog_items(article_id,product_id,variant_id,master_sku,sku,catalog_price_vnd,image_expected) VALUES")
    L.append(",\n".join(
        f"({q(str(v['article_id']).zfill(10))},{q(p['id'])},{q(v['id'])},{q(p['master_sku'])},{q(v['sku'])},{v['price_minor']},{str(i < len(p['images'])).lower()})"
        for p in catalog for i, v in enumerate(p["variants"])))
    L.append("ON CONFLICT (article_id) DO NOTHING;")
    SQL_OUT.write_text("\n".join(L) + "\n", encoding="utf-8", newline="\n")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--src", required=True)
    a = ap.parse_args()
    src = pathlib.Path(a.src)
    catalog = json.loads((src / "catalog.json").read_text(encoding="utf-8"))
    assert len({v["sku"] for p in catalog for v in p["variants"]}) == sum(len(p["variants"]) for p in catalog), "SKU trùng"
    imgs = convert_images(src, catalog)
    write_sql(catalog)
    DOC_OUT.mkdir(parents=True, exist_ok=True)
    (DOC_OUT / "catalog.json").write_text(json.dumps(catalog, indent=1, ensure_ascii=False), encoding="utf-8")
    shutil.copy(src / "selection.json", DOC_OUT / "selection.json")
    print(f"{len(catalog)} sản phẩm, {sum(len(p['variants']) for p in catalog)} biến thể, {imgs} ảnh webp -> {IMG_OUT}")


if __name__ == "__main__":
    main()
