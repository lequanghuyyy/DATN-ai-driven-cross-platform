"""Chuẩn hoá Online Retail II thành bảng doanh số theo ngày × SKU.

Quy tắc (ghi rõ để tái lập, không chọn mẫu có lợi):
- Bỏ hoá đơn huỷ (Invoice bắt đầu bằng 'C') và dòng số lượng <= 0 hoặc giá <= 0.
- Bỏ mã không phải hàng hoá (POST, DOT, M, BANK CHARGES, ADJUST... không bắt đầu bằng chữ số).
- Mục tiêu = tổng số lượng bán theo ngày lịch (UTC) cho từng StockCode.
- Ngày không có đơn = 0 (đã đủ dải ngày của từng SKU từ lần bán đầu tiên).
"""
import pandas as pd, numpy as np, hashlib, json, pathlib, zipfile

root = pathlib.Path(__file__).resolve().parents[1]
raw = root / "data/raw"
out = root / "data/processed"
out.mkdir(parents=True, exist_ok=True)

zf = zipfile.ZipFile(raw / "online_retail_ii.zip")
zf.extract("online_retail_II.xlsx", raw)
sheets = pd.read_excel(raw / "online_retail_II.xlsx", sheet_name=None, dtype={"Invoice": str, "StockCode": str})
df = pd.concat(sheets.values(), ignore_index=True)
print("raw rows", len(df), list(df.columns))

n0 = len(df)
df = df[~df["Invoice"].astype(str).str.startswith("C")]
df = df[(df["Quantity"] > 0) & (df["Price"] > 0)]
df = df[df["StockCode"].astype(str).str.match(r"^\d")]
df["date"] = pd.to_datetime(df["InvoiceDate"]).dt.normalize()
daily = df.groupby(["StockCode", "date"], as_index=False).agg(qty=("Quantity", "sum"), price=("Price", "median"), orders=("Invoice", "nunique"))
print("kept rows", len(df), "of", n0, "| sku", daily.StockCode.nunique(), "| days", daily.date.nunique(), daily.date.min(), daily.date.max())

all_days = pd.date_range(daily.date.min(), daily.date.max(), freq="D")
first = daily.groupby("StockCode")["date"].min()
frames = []
for sku, g in daily.groupby("StockCode"):
    g = g.set_index("date").reindex(all_days[all_days >= first[sku]])
    g["StockCode"] = sku
    g["qty"] = g["qty"].fillna(0)
    g["orders"] = g["orders"].fillna(0)
    g["price"] = g["price"].ffill()
    frames.append(g.rename_axis("date").reset_index())
panel = pd.concat(frames, ignore_index=True)
panel.to_parquet(out / "panel.parquet")
h = hashlib.sha256((out / "panel.parquet").read_bytes()).hexdigest()
manifest = {"source": "UCI Online Retail II (id 502), CC BY 4.0", "raw_rows": int(n0), "kept_rows": int(len(df)),
            "skus": int(panel.StockCode.nunique()), "panel_rows": int(len(panel)),
            "date_min": str(all_days[0].date()), "date_max": str(all_days[-1].date()), "panel_sha256": h}
(out / "manifest.json").write_text(json.dumps(manifest, indent=2))
print(manifest)
