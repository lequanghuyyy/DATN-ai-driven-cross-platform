"""Export local, dated H&M quantities. No database access or order timestamps."""
import argparse
import csv
import hashlib
import io
import json
from collections import Counter
from datetime import date, timedelta
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
CATALOG = ROOT / "docs/data/catalog-hm"
SALES = ROOT / "octoflow_hm_products/octoflow_hm_products/du_lieu_ban_hang/sales_daily.csv"


def export(csv_path: Path, output: Path, target: date, days: int, skus=None):
    if not 7 <= days <= 28:
        raise ValueError("Chọn từ 7 đến 28 ngày.")
    data = csv_path.read_bytes()
    digest = hashlib.sha256(data).hexdigest()
    if digest != json.loads((CATALOG / "selection.json").read_text("utf-8"))["sha256_sales"]:
        raise ValueError("SHA-256 không khớp bộ dữ liệu đã chọn.")
    products = json.loads((CATALOG / "catalog.json").read_text("utf-8"))
    known = {v["sku"] for p in products for v in p["variants"]}
    selected = skus or ["HM-634426-WHITE", "HM-634426-DARK-GREEN"]
    if not set(selected).issubset(known):
        raise ValueError("SKU không thuộc danh mục H&M đã chọn.")
    totals = {sku: Counter() for sku in selected}
    observed = set()
    for row in csv.DictReader(io.StringIO(data.decode("utf-8-sig"))):
        day = date.fromisoformat(row["date"])
        observed.add(day)
        if row["sku"] in totals and day < target:
            qty = int(row["qty"])
            if qty < 0:
                raise ValueError("Số lượng âm.")
            totals[row["sku"]][day] += qty
    dates = [target - timedelta(days=i) for i in range(days, 0, -1)]
    if not observed.issuperset(dates) or any(not t or min(t) > dates[0] for t in totals.values()):
        raise ValueError("Thiếu ngày quan sát hoặc kỳ bắt đầu trước lần bán đầu tiên.")
    output.mkdir(parents=True, exist_ok=True)
    for sku, counts in totals.items():
        payload = dict(sku=sku, source="hm_user", target_date=str(target), dataset_version=digest,
                       days=[dict(date=str(d), quantity=counts[d]) for d in dates])
        path = output / f"{sku}-{target}.json"
        path.write_text(json.dumps(payload, indent=2) + "\n", encoding="utf-8")
        print(path, sum(counts[d] for d in dates), "units", sum(counts[d] > 0 for d in dates), "active days")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--sales", type=Path, default=SALES)
    parser.add_argument("--out", type=Path, default=ROOT / ".hm-demo/pa3")
    parser.add_argument("--target", type=date.fromisoformat, default=date(2020, 8, 19))
    parser.add_argument("--days", type=int, default=28)
    parser.add_argument("--sku", action="append", help="H&M SKU. Repeat for more. Defaults to both Samantha colors.")
    args = parser.parse_args()
    export(args.sales, args.out, args.target, args.days, args.sku)
