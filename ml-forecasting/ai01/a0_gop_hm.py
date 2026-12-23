"""Gộp 31.788.324 dòng giao dịch H&M thành số chiếc bán theo ngày, mã hàng và kênh.

Đầu vào: bảy tệp Parquet do `datasets/hm-original/download.py` tải về.
Đầu ra:  ml-forecasting/data/hm_raw/daily_article_channel.parquet, dùng cho a1_du_lieu.py.
Mỗi dòng giao dịch là một chiếc. article_id giữ dạng chữ vì có số 0 ở đầu.
"""
from pathlib import Path

import pandas as pd

ROOT = Path(__file__).resolve().parents[2]
SRC = ROOT / "apps/ai/results/hm_all/transactions"
OUT = ROOT / "ml-forecasting/data/hm_raw/daily_article_channel.parquet"
KEYS = ["t_dat", "article_id", "sales_channel_id"]
ROWS = 31_788_324


def main():
    files = sorted(SRC.glob("*.parquet"))
    if len(files) != 7:
        raise SystemExit(f"Cần 7 tệp trong {SRC}, đang có {len(files)}. Chạy datasets/hm-original/download.py trước.")
    parts = []
    for path in files:
        part = pd.read_parquet(path, columns=KEYS)
        part["t_dat"] = pd.to_datetime(part["t_dat"])
        part["article_id"] = part["article_id"].astype(str).str.zfill(10)
        part["sales_channel_id"] = part["sales_channel_id"].astype("int8")
        parts.append(part.groupby(KEYS, observed=True).size())
    daily = pd.concat(parts).groupby(level=KEYS).sum().rename("units").reset_index()
    if daily["units"].sum() != ROWS:
        raise SystemExit(f"Tổng {daily['units'].sum():,} chiếc, cần {ROWS:,}")
    OUT.parent.mkdir(parents=True, exist_ok=True)
    daily.to_parquet(OUT, index=False)
    print(f"{len(daily):,} dòng, {ROWS:,} chiếc, {daily['t_dat'].nunique()} ngày -> {OUT}")


if __name__ == "__main__":
    main()
