"""Validate the selected local export and prepare private JPEGs for product_media."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import secrets
from PIL import Image

ROOT = Path(__file__).resolve().parents[2]
OUT = ROOT / ".hm-demo"


def prepare(src: Path):
    if not (src / "catalog.json").is_file():
        src = src / "octoflow_hm_products"
    src = src.resolve(strict=True)
    selected = json.loads((ROOT / "docs/data/catalog-hm/catalog.json").read_text("utf-8"))
    if selected != json.loads((src / "catalog.json").read_text("utf-8")):
        raise ValueError("Not the selected H&M catalogue")
    metadata = json.loads((ROOT / "docs/data/catalog-hm/selection.json").read_text("utf-8"))
    sales = src / "du_lieu_ban_hang" / "sales_daily.csv"
    if not sales.is_file() or not sales.resolve().is_relative_to(src):
        raise ValueError("Missing sales_daily.csv")
    content = sales.read_bytes()
    if hashlib.sha256(content).hexdigest() != metadata["sha256_sales"]:
        raise ValueError("Sales export differs from the selected H&M snapshot")
    assets = OUT / "images"
    assets.mkdir(parents=True, exist_ok=True)
    missing = []
    count = 0
    for product in selected:
        # The export enumerates at most the first three colours. Never shift a colour
        # across a gap. A partial manifest requires explicit article IDs instead.
        variants = product["variants"]
        paths = product["images"]
        if len(paths) != min(3, len(variants)):
            raise ValueError("Ambiguous article/image mapping")
        for index, variant in enumerate(variants):
            article = str(variant["article_id"]).zfill(10)
            output = assets / (article + ".jpg")
            ref = src / "anh_san_pham" / paths[index] if index < len(paths) else None
            if ref is None or not ref.is_file():
                missing.append(variant["sku"])
                output.unlink(missing_ok=True)
                continue
            if not ref.resolve().is_relative_to(src) or ref.parent.name != product["master_sku"] or ref.stem != str(index + 1):
                raise ValueError("Mismatched image")
            with Image.open(ref) as image:
                image.convert("RGB").save(output, "JPEG", quality=92, optimize=True)
            count += 1
    env = OUT / "runtime.env"
    if not env.exists():
        with open(env, "x", opener=lambda path, flags: os.open(path, flags, 0o600)) as file:
            file.write("HM_DB_PASSWORD=" + secrets.token_hex(24) + "\n")
            file.write("HM_ADMIN_PASSWORD=" + secrets.token_hex(20) + "\n")
    (OUT / "missing-images.txt").write_text("\n".join(missing) + "\n", encoding="utf-8")
    (OUT / "sales_daily.csv").write_bytes(content)
    print(f"{len(selected)} products, {count} mapped photos, {len(missing)} missing. See .hm-demo/missing-images.txt")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--src", type=Path, required=True)
    prepare(parser.parse_args().src)
