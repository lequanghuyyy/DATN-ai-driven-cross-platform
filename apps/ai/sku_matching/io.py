"""Read authorized local catalogues without changing source data."""
from __future__ import annotations

import csv
import hashlib
import json
import re
from collections import Counter
from pathlib import Path

from PIL import Image


class DatasetError(ValueError):
    pass


def require(condition, message):
    if not condition:
        raise DatasetError(message)


def digest(value):
    return hashlib.sha256(json.dumps(value, sort_keys=True, ensure_ascii=False, separators=(",", ":"), allow_nan=False).encode()).hexdigest()


def read_json(path):
    return json.loads(Path(path).read_text(encoding="utf-8-sig"))


def read_csv(path):
    # csv never casts identifiers to floats/integers, so leading zeroes survive.
    with Path(path).open(encoding="utf-8-sig", newline="") as stream:
        return list(csv.DictReader(stream))


def image_info(root, relative):
    path = (root / relative).resolve()
    require(path.is_relative_to(root.resolve()), "image path escapes images-root")
    if not path.is_file():
        return None
    raw = path.read_bytes()
    try:
        with Image.open(path) as image:
            rgb = image.convert("RGB")
            pixels = rgb.width.to_bytes(8, "big") + rgb.height.to_bytes(8, "big") + rgb.tobytes()
    except (OSError, ValueError) as error:
        raise DatasetError(f"unreadable image: {relative}") from error
    return {"read_path": str(path), "byte_sha256": hashlib.sha256(raw).hexdigest(),
            "pixel_sha256": hashlib.sha256(pixels).hexdigest()}


def load_catalog(catalog_path, csv_path=None, images_root=None, source="hm_local"):
    catalog_path = Path(catalog_path)
    catalog = read_json(catalog_path)
    require(isinstance(catalog, list) and catalog, "catalog must be a nonempty product list")
    family_ids, variant_ids, articles, skus = [], [], [], []
    missing_images, assets = 0, {}
    for product in catalog:
        require(product.get("id") and product.get("variants"), "family ID/variants missing")
        family_ids.append(str(product["id"]))
        for variant in product["variants"]:
            require(variant.get("id"), "variant ID missing")
            variant_ids.append(str(variant["id"]))
            if variant.get("article_id") is not None:
                articles.append(str(variant["article_id"]))
            if variant.get("sku"):
                skus.append(variant["sku"])
        product["_assets"] = []
        for relative in product.get("images", []):
            info = image_info(Path(images_root), relative) if images_root else None
            if info is None:
                missing_images += 1
            else:
                assets[info["byte_sha256"]] = info
                product["_assets"].append(info["byte_sha256"])
    for name, values in [("family ID", family_ids), ("variant ID", variant_ids), ("article ID", articles), ("source SKU", skus)]:
        require(len(values) == len(set(values)), f"duplicate {name}")
    csv_audit = {"status": "NOT_SUPPLIED"}
    if csv_path:
        rows = read_csv(csv_path)
        by_id = {str(v["id"]): (p, v) for p in catalog for v in p["variants"]}
        seen = set()
        for row in rows:
            key = row.get("uuid_bien_the", "")
            require(key in by_id and key not in seen, "CSV unknown/duplicate variant ID")
            seen.add(key)
            p, v = by_id[key]
            checks = {"uuid_san_pham": p["id"], "master_sku": p["master_sku"], "sku_bien_the": v.get("sku", ""),
                      "mau_ascii": v.get("color", ""), "ten_mau": v.get("color_description", ""), "size": v.get("size", "")}
            require(all(row.get(k) == str(expected) for k, expected in checks.items()), "CSV/catalog identity/attribute mismatch")
            require(row.get("ma_article_H&M", "").lstrip("0") == str(v.get("article_id", "")).lstrip("0"), "CSV/catalog article mismatch")
            require(row.get("gia_vnd") == str(v.get("price_minor", "")), "CSV/catalog price mismatch")
        require(seen == set(by_id), "CSV/catalog variant coverage mismatch")
        csv_audit = {"status": "PASS", "rows": len(rows), "encoding": "utf-8-sig",
                     "sha256": hashlib.sha256(Path(csv_path).read_bytes()).hexdigest()}
    all_variants = [v for p in catalog for v in p["variants"]]
    report = {"source": source, "families": len(catalog), "variants": len(all_variants),
              "families_by_category": dict(Counter(p.get("category", "") for p in catalog)),
              "variants_by_category": dict(Counter(p.get("category", "") for p in catalog for v in p["variants"])),
              "duplicate_identity_counts": {"family_id": 0, "variant_id": 0, "article_id": 0, "source_sku": 0},
              "image_references": sum(len(p.get("images", [])) for p in catalog), "readable_images": len(assets),
              "image_files_on_disk": sum(p.is_file() for p in Path(images_root).rglob("*")) if images_root else None,
              "missing_image_references": missing_images, "unique_pixel_images": len({v["pixel_sha256"] for v in assets.values()}),
              "size_values": dict(Counter(v.get("size", "") for v in all_variants)),
              "missing_fields": {key: sum(not v.get(key) for v in all_variants) for key in ["sku", "color", "color_description", "size", "article_id"]},
              "csv": csv_audit, "catalog_sha256": hashlib.sha256(catalog_path.read_bytes()).hexdigest()}
    return catalog, assets, report


def load_articles(path, images_root=None, limit_families=None):
    """Optional original H&M metadata route; never reads or invents sales."""
    require(limit_families is None or limit_families > 0, "limit-families must be positive")
    rows = read_csv(path)
    required = {"article_id", "product_code", "prod_name", "product_group_name", "product_type_name", "colour_group_name"}
    require(rows and required <= rows[0].keys(), "articles.csv missing required columns")
    families = sorted({row["product_code"] for row in rows})
    keep = set(families[:limit_families] if limit_families else families)
    products, assets, seen = {}, {}, set()
    for row in rows:
        if row["product_code"] not in keep:
            continue
        aid, family = row["article_id"], row["product_code"]
        require(aid and family and aid not in seen, "duplicate/missing original article identity")
        seen.add(aid)
        group = row["product_group_name"]
        category = "FOOTWEAR" if group == "Shoes" else "ACCESSORIES" if group in {"Accessories", "Socks & Tights"} else "APPAREL"
        p = products.setdefault(family, {"id": family, "master_sku": "HM-" + family, "name": row["prod_name"],
            "brand": "H&M", "category": category, "product_type": row["product_type_name"], "product_group": group,
            "description": row.get("detail_desc", ""), "images": [], "_assets": [], "variants": []})
        p["variants"].append({"id": aid, "article_id": aid, "sku": aid, "color": row["colour_group_name"],
                              "color_description": row["colour_group_name"], "size": "FREE"})
        if images_root:
            relative = f"{aid.zfill(10)[:3]}/{aid.zfill(10)}.jpg"
            info = image_info(Path(images_root), relative)
            if info:
                assets[info["byte_sha256"]] = info
                p["_assets"].append(info["byte_sha256"])
    return list(products.values()), assets, {"source": "hm_original", "families": len(products), "variants": len(seen),
        "readable_images": len(assets), "catalog_sha256": hashlib.sha256(Path(path).read_bytes()).hexdigest(),
        "csv": {"status": "ORIGINAL_METADATA"}, "limit_families": limit_families}


def source_tokens(catalog):
    result = set()
    for p in catalog:
        values = [p["id"], p.get("master_sku", "")] + [v.get(k, "") for v in p["variants"] for k in ["id", "sku", "article_id"]]
        for value in values:
            if str(value):
                result.add(str(value).casefold())
                result.update(re.findall(r"\d{6,}", str(value)))
    return result
