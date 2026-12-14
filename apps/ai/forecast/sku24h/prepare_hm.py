"""Dựng đầu vào cho run_hm từ bộ H&M gốc của Kaggle (transactions_train.csv + articles.csv).

    python -m forecast.sku24h.prepare_hm --transactions transactions_train.csv.zip --articles articles.csv.zip \
        --out <thu_muc> --top 200

Mỗi dòng giao dịch là một chiếc bán ra. SKU = article_id, số bán = tổng cả hai kênh (đúng đơn vị app dự báo: tổng
một biến thể trên mọi kênh). Chọn `top` mẫu bán nhiều nhất trong 365 ngày NGAY TRƯỚC kỳ validation của run_hm, nên
việc chọn không nhìn thấy ngày validation hay test. product_id = product_code (cụm bootstrap: các màu của cùng một mẫu),
category = product_group_name.
"""
from __future__ import annotations

import argparse
import hashlib
import json
from pathlib import Path

import pandas as pd

from .run_hm import TEST_DAYS, VAL_DAYS

LOOKBACK = 365
SAMPLE_SEED = 20261214


def main(argv=None) -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--transactions", required=True, type=Path)
    ap.add_argument("--articles", required=True, type=Path)
    ap.add_argument("--out", required=True, type=Path)
    ap.add_argument("--top", type=int, default=200)
    ap.add_argument("--sample-rest", type=int, default=0,
                    help="thêm N mẫu ngẫu nhiên (seed cố định) trong số còn lại có bán trong cửa sổ chọn, để model gặp cả hàng bán chậm")
    a = ap.parse_args(argv)

    tx = pd.read_csv(a.transactions, usecols=["t_dat", "article_id", "price"],
                     dtype={"t_dat": "string", "article_id": "string", "price": "float64"})
    tx["t_dat"] = pd.to_datetime(tx["t_dat"])
    last = tx["t_dat"].max()
    val_start = last - pd.Timedelta(days=TEST_DAYS + VAL_DAYS - 1)
    sel_from = val_start - pd.Timedelta(days=LOOKBACK)
    window = tx[(tx["t_dat"] >= sel_from) & (tx["t_dat"] < val_start)]
    ranked = window.groupby("article_id").size().sort_values(ascending=False)
    top = ranked.index[: a.top]
    if a.sample_rest:
        rest = ranked.index[a.top:].to_series().sample(n=min(a.sample_rest, len(ranked) - a.top), random_state=SAMPLE_SEED)
        top = top.append(pd.Index(rest.to_numpy()))

    keep = tx[tx["article_id"].isin(top)]
    daily = keep.groupby(["t_dat", "article_id"]).agg(qty=("price", "size"), avg_price=("price", "mean")).reset_index()
    sales = pd.DataFrame({"date": daily["t_dat"].dt.strftime("%Y-%m-%d"), "sku": "HM-" + daily["article_id"], "qty": daily["qty"],
                          "orders": daily["qty"], "unit_price": daily["avg_price"].round(6), "returned_qty": 0})

    art = pd.read_csv(a.articles, dtype=str).set_index("article_id").loc[list(top)]
    var = pd.DataFrame({"sku": "HM-" + art.index, "product_id": art["product_code"].to_numpy(), "category": art["product_group_name"].to_numpy(),
                        "color": art["colour_group_name"].to_numpy(), "size": "FREE", "price": 0, "name": art["prod_name"].to_numpy()})

    d = a.out / "du_lieu_ban_hang"
    d.mkdir(parents=True, exist_ok=True)
    sales.sort_values(["date", "sku"]).to_csv(d / "sales_daily.csv", index=False)
    var.sort_values("sku").to_csv(d / "variants.csv", index=False)
    manifest = {
        "source": "Kaggle H&M Personalized Fashion Recommendations (transactions_train.csv, articles.csv)",
        "rule": f"top {a.top} article_id theo số chiếc bán trong [{sel_from.date()}, {val_start.date()}) — trước kỳ validation/test của run_hm"
                + (f"; cộng {a.sample_rest} mẫu ngẫu nhiên (seed {SAMPLE_SEED}) trong số còn lại có bán trong cửa sổ đó" if a.sample_rest else ""),
        "transactions_rows": int(len(tx)), "dates": [str(tx["t_dat"].min().date()), str(last.date())],
        "skus": int(len(var)), "products": int(var["product_id"].nunique()), "units": int(sales["qty"].sum()),
        "categories": var["category"].value_counts().to_dict(),
        "sales_daily_sha256": hashlib.sha256((d / "sales_daily.csv").read_bytes()).hexdigest(),
    }
    (a.out / "selection.json").write_text(json.dumps(manifest, indent=1, ensure_ascii=False), encoding="utf-8")
    print(json.dumps(manifest, indent=1, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
