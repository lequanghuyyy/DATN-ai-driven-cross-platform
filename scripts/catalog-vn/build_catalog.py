"""Chọn lọc sản phẩm local brand Việt (Teelab, YaMe) từ feed công khai /products.json, tải ảnh, xuất catalog cho Octoflow.

  python build_catalog.py --fetch    # tải feed công khai vào scripts/catalog-vn/raw (không commit), rồi chọn lọc
  python build_catalog.py            # dùng lại feed đã tải; ghi
      apps/api/internal/platform/seed/catalog_vn.sql   (nạp DB bằng `dbtool seed-vn`)
      apps/seller/public/catalog/<MASTER_SKU>/n.webp   (ảnh)
      docs/data/catalog-vn/catalog.json                (dữ liệu + URL nguồn)

Chọn theo hạn mức mỗi loại để shop có đủ áo/quần/khoác/phụ kiện/giày; mỗi "họ" sản phẩm lấy 1 (YaMe tách mỗi màu thành một sản phẩm).
"""
from __future__ import annotations

import glob
import hashlib
import html
import io
import json
import pathlib
import re
import sys
import time
import unicodedata
import urllib.request
import uuid

from PIL import Image

HERE = pathlib.Path(__file__).resolve().parent
REPO = HERE.parents[1]
RAW = HERE / "raw"
SQL_OUT = REPO / "apps/api/internal/platform/seed/catalog_vn.sql"
IMG_OUT = REPO / "apps/seller/public/catalog"
JSON_OUT = REPO / "docs/data/catalog-vn/catalog.json"
UA = {"User-Agent": "Mozilla/5.0 (Octoflow student project catalog import)"}
NS = uuid.UUID("0c70f10f-0000-4000-8000-0a7a10000000")
IMG_PER_PRODUCT, IMG_MAX_W = 3, 900

TEELAB_QUOTA = {"Áo Thun (TS)": 14, "Áo khoác (AK)": 7, "Quần dài (PS)": 6, "Hoodie sweater (HD)": 6, "Phụ kiện (AC)": 8,
                "Quần short (SH)": 4, "Áo sơ mi (SS)": 3, "Áo polo (AP)": 2}
YAME_QUOTA = {"Áo Thun Cổ Tròn": 5, "Áo Thun Cổ Polo & Henley": 3, "Áo Sơ Mi Tay Ngắn": 3, "Áo Sơ Mi Tay Dài": 3, "Quần Đùi Lưng Thun": 3,
              "Quần Dài Lưng Thun": 2, "Quần Jeans": 3, "Áo Thun Tank Top": 1, "Áo Khoác Thun": 2, "Áo Khoác Dù": 2, "Áo Khoác Jean": 1,
              "Quần Tây": 2, "Nón Dad Hat": 1, "Nón Baseball Cap": 1, "Tất Vớ Cổ Thấp": 1, "Thắt Lưng Bản Dây 3.4cm": 1, "Dép Đế Trấu": 1,
              "Dép Đế Thấp": 1, "Giày Da Thật": 1, "Balo Đi Học": 1, "Ví Da Bò": 1, "Túi Tote": 1, "Túi Cross": 1}
# Vài tiêu đề YaMe bị rút gọn cụt khi tự động tách; sửa tay (đã soi từng cái).
NAME_FIX = {"YM-0022533": "Giày Sneaker Miền Gió Cát 018 - Be", "YM-0023572": "Áo Thun Ba Lỗ The No Style 174 - Đen",
            "YM-2625170": "Ví Da Bò Dáng Ngang #Y2010 265 - Xanh Dương Đậm", "YM-0022213": "Dép Slide Siêu Nhẹ #Y2010 036 - Đen",
            "YM-0024965": "Combo 3 Vớ Cổ Ngắn #Y2010 161 - Xám"}
FOOTWEAR = ("Dép", "Giày")
ACCESSORY = ("Nón", "Tất", "Thắt Lưng", "Balo", "Ví", "Túi", "Phụ kiện")


def ascii_up(s: str) -> str:
    s = s.replace("đ", "d").replace("Đ", "D")
    s = unicodedata.normalize("NFKD", s).encode("ascii", "ignore").decode()
    return re.sub(r"[^A-Z0-9]+", "-", s.upper()).strip("-")


def text_of(h: str, limit=700) -> str:
    h = re.sub(r"(?is)<(script|style).*?</\1>", "", h)
    h = re.sub(r"(?i)<br\s*/?>|</(p|li|h\d|div)>", "\n", h)
    t = html.unescape(re.sub(r"<[^>]+>", "", h)).replace("\xa0", " ")
    t = re.split(r"(?i)chính sách bảo hành|chính sách đổi trả|hướng dẫn bảo quản", t)[0]
    lines = [re.sub(r"\s+", " ", l).strip(" -•") for l in t.split("\n")]
    t = "\n".join(l for l in lines if l and not l.startswith("----"))
    return (t[:limit].rsplit("\n", 1)[0] if len(t) > limit else t).strip()


def category(ptype: str) -> str:
    if ptype.startswith(FOOTWEAR):
        return "FOOTWEAR"
    if ptype.startswith(ACCESSORY):
        return "ACCESSORIES"
    return "APPAREL"


def norm_size(s: str | None) -> str:
    s = ascii_up(s or "") or "FREE"
    return "FREE" if s in {"FREE-SIZE", "FREESIZE", "ONE-SIZE", "F"} else s[:32]


def pick(items, quota, key):
    got, seen = {}, set()
    for p in items:
        t = key(p)
        if got.get(t, 0) >= quota.get(t, 0):
            continue
        fam = family(p)
        if fam in seen:
            continue
        seen.add(fam)
        got[t] = got.get(t, 0) + 1
        yield p


def family(p) -> str:
    h = re.search(r"(?is)<h1>(.*?)</h1>", p.get("body_html", "") or "")
    return ascii_up((h.group(1) if h else p.get("title") or p.get("name")).split(" - ")[0])


def load(prefix):
    out = []
    for f in sorted(glob.glob(str(RAW / f"{prefix}_p*.json")), key=lambda x: int(re.search(r"_p(\d+)", x).group(1))):
        out += json.load(open(f, encoding="utf-8")).get("products", [])
    return out


def teelab_items():
    items = [p for p in load("teelab") if p.get("available") and len(p.get("images", [])) >= 2 and p.get("variants")]
    for p in pick(items, TEELAB_QUOTA, lambda p: p["product_type"]):
        code = re.sub(r"-\d+$", "", p["variants"][0]["sku"] or p["alias"].split("-")[-1]).upper()
        master = "TLB-" + ascii_up(code)
        vs = []
        for v in p["variants"]:
            if not v.get("available") or not v.get("price"):
                continue
            color = v["option1"] if len(p["options"]) >= 1 and "Màu" in p["options"][0]["name"] else None
            size = v["option2"] if len(p["options"]) >= 2 else (v["option1"] if color is None else None)
            vs.append((color or "Mặc định", norm_size(size), int(v["price"]), v.get("compare_at_price")))
        if not vs:
            continue
        yield {"source": "teelab", "master_sku": master, "name": p["name"].strip(), "brand": "Teelab", "ptype": p["product_type"],
               "description": text_of(p["content"] or ""), "images": [i if isinstance(i, str) else i["src"] for i in p["images"]],
               "url": "https://teelab.vn" + p["url"], "variants": vs}


SERIES = r"(The [A-Z][a-z]+(?: [A-Z][a-z]+)?|Seventy Seven|Non Branded|Multi Color Jean|#Y2010|NB|NS|Miền Gió Cát)\s+(\d{2,4})"


def yame_color_name(title: str, ptype: str):
    """Tiêu đề YaMe là chuỗi quảng cáo dài 'mô tả - Series NNN Màu'; rút gọn thành 'Loại Series NNN' và tách màu."""
    m = re.search(SERIES, title)
    head = " ".join(ptype.split()[:3]).lower()
    if not title.lower().startswith(head):  # nhãn loại của shop không khớp tiêu đề (vd 'Giày Da Thật' nhưng là sneaker)
        ptype = " ".join(title.split()[:3])
    if not m:
        return "Mặc định", f"{ptype} {title.split(' - ')[0][:70].strip()}".strip()
    tail = re.sub(r"^[\s\-]+", "", title[m.end():]).split(" - ")[-1]
    tail = re.sub(r"^Màu\s+", "", tail.strip())
    tail = re.sub(r"[\s\d]+$", "", tail)
    return (tail or "Mặc định"), f"{ptype} {m.group(1)} {m.group(2)}"


def yame_items():
    items = [p for p in load("yame") if len(p.get("images", [])) >= 3 and any(v.get("available") for v in p["variants"])]
    for p in pick(items, YAME_QUOTA, lambda p: p["product_type"]):
        color, label = yame_color_name(p["title"], p["product_type"])
        vs = [(color, norm_size(v["option1"]), int(float(v["price"])), v.get("compare_at_price") and int(float(v["compare_at_price"])))
              for v in p["variants"] if v.get("available") and float(v["price"]) > 0]
        if not vs:
            continue
        sk = re.sub(r"\D", "", p["variants"][0]["sku"])[:7]
        yield {"source": "yame", "master_sku": "YM-" + sk, "name": f"{label} - {color}" if color != "Mặc định" else label,
               "brand": "YaMe", "ptype": p["product_type"], "description": text_of(p["body_html"] or ""), "images": [i["src"] for i in p["images"]],
               "url": f"https://yame.vn/products/{p['handle']}", "variants": vs}


def fetch_image(url: str, dest: pathlib.Path) -> bool:
    if dest.exists():
        return True
    if url.startswith("//"):
        url = "https:" + url
    try:
        raw = urllib.request.urlopen(urllib.request.Request(url, headers=UA), timeout=30).read()
        im = Image.open(io.BytesIO(raw)).convert("RGB")
        if im.width > IMG_MAX_W:
            im = im.resize((IMG_MAX_W, round(im.height * IMG_MAX_W / im.width)), Image.LANCZOS)
        dest.parent.mkdir(parents=True, exist_ok=True)
        im.save(dest, "WEBP", quality=80)
        return True
    except Exception as e:  # ảnh lỗi thì bỏ ảnh đó, không bỏ sản phẩm
        print("  ảnh lỗi", url[:80], e)
        return False


def fetch_raw():
    """Teelab: 1 trang 250; YaMe: nhiều trang. Giãn nhịp 1 giây giữa các request."""
    RAW.mkdir(exist_ok=True)
    for shop, base, pages in (("teelab", "https://teelab.vn", 2), ("yame", "https://yame.vn", 8)):
        for pg in range(1, pages + 1):
            data = urllib.request.urlopen(urllib.request.Request(f"{base}/products.json?limit=250&page={pg}", headers=UA), timeout=60).read()
            (RAW / f"{shop}_p{pg}.json").write_bytes(data)
            time.sleep(1)


def main():
    if "--fetch" in sys.argv:
        fetch_raw()
    JSON_OUT.parent.mkdir(parents=True, exist_ok=True)
    catalog, used_master, used_sku = [], set(), set()
    for p in list(teelab_items()) + list(yame_items()):
        if p["master_sku"] in used_master:
            continue
        used_master.add(p["master_sku"])
        saved = []
        for n, url in enumerate(p["images"][:IMG_PER_PRODUCT + 3], 1):
            if len(saved) >= IMG_PER_PRODUCT:
                break
            rel = f"{p['master_sku']}/{len(saved) + 1}.webp"
            if fetch_image(url, IMG_OUT / rel):
                saved.append(rel)
            time.sleep(0.15)
        if not saved:
            used_master.discard(p["master_sku"])
            continue
        variants = []
        for color, size, price, compare in p["variants"]:
            sku = f"{p['master_sku']}-{ascii_up(color)[:20]}-{size}"[:64]
            if sku in used_sku:
                continue
            used_sku.add(sku)
            variants.append({"sku": sku, "color": ascii_up(color)[:64] or "DEFAULT", "color_description": color, "size": size, "price_minor": price,
                             "compare_at_minor": int(compare) if compare else None})
        p["name"] = NAME_FIX.get(p["master_sku"], p["name"])
        cat = category(p["ptype"])
        catalog.append({"id": str(uuid.uuid5(NS, p["master_sku"])), "master_sku": p["master_sku"], "name": p["name"][:200], "category": cat, "brand": p["brand"],
                        "product_type": p["ptype"], "description": p["description"], "images": saved, "source_url": p["url"], "source": p["source"], "variants": variants})
        print(f"{p['master_sku']:14s} {cat:11s} {len(variants):3d} biến thể  {len(saved)} ảnh  {p['name'][:60]}", flush=True)
    for pr in catalog:
        for v in pr["variants"]:
            v["id"] = str(uuid.uuid5(NS, v["sku"]))
    JSON_OUT.write_text(json.dumps(catalog, ensure_ascii=False, indent=1), encoding="utf-8")
    write_sql(catalog)
    nv = sum(len(p["variants"]) for p in catalog)
    print(f"\nTổng {len(catalog)} sản phẩm, {nv} biến thể; ảnh {sum(len(p['images']) for p in catalog)}")


def q(s: str) -> str:
    return "'" + s.replace("'", "''") + "'"


def write_sql(catalog):
    L = ["-- Catalogue local brand Việt (Teelab, YaMe) do build_catalog.py cào từ feed công khai. Tồn kho 0, giá VND.",
         "INSERT INTO products (id,name,category,brand,description,master_sku,currency,status,is_active) VALUES"]
    L.append(",\n".join(f"({q(p['id'])},{q(p['name'])},{q(p['category'])},{q(p['brand'])},{q(p['description'])},{q(p['master_sku'])},'VND','active',true)" for p in catalog))
    L.append("ON CONFLICT (id) DO UPDATE SET name=EXCLUDED.name,category=EXCLUDED.category,brand=EXCLUDED.brand,description=EXCLUDED.description;\n")
    L.append("INSERT INTO product_variants (id,product_id,sku,color,size,price_minor,color_description) VALUES")
    L.append(",\n".join(f"({q(v['id'])},{q(p['id'])},{q(v['sku'])},{q(v['color'])},{q(v['size'])},{v['price_minor']},{q(v['color_description'])})" for p in catalog for v in p["variants"]))
    L.append("ON CONFLICT (id) DO UPDATE SET price_minor=EXCLUDED.price_minor,color_description=EXCLUDED.color_description;\n")
    L.append("INSERT INTO inventory_balances (variant_id,on_hand,reserved,safety_buffer) VALUES")
    L.append(",\n".join(f"({q(v['id'])},0,0,0)" for p in catalog for v in p["variants"]))
    L.append("ON CONFLICT (variant_id) DO NOTHING;")
    SQL_OUT.write_text("\n".join(L) + "\n", encoding="utf-8")


if __name__ == "__main__":
    main()
