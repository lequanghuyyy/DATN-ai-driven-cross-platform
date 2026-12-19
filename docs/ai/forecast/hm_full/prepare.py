"""Build a dated count matrix without loading customer identifiers or dropping repeats."""
import csv
import json
import sys
from datetime import date, timedelta
from pathlib import Path

import numpy as np
from download import OUT, CACHE, digest

sys.path.insert(0, str(CACHE / "lib"))
import duckdb

START, END = date(2018, 9, 20), date(2020, 9, 22)
DAYS = (END - START).days + 1


def check_previous(q, articles):
    base = OUT.parents[3] / "octoflow_hm_products/octoflow_hm_products"
    sales = base / "du_lieu_ban_hang/sales_daily.csv"
    if not sales.exists():
        return None
    with next(base.rglob("san_pham.csv")).open(encoding="utf-8-sig") as f:
        codes = {r["sku_bien_the"]: int(r["ma_article_H&M"]) for r in csv.DictReader(f)}
    with sales.open(encoding="utf-8-sig") as f:
        actual = list(csv.DictReader(f))
    ix = {s: j for j, s in enumerate(sorted({r["sku"] for r in actual}))}
    subset = np.zeros((len(ix), DAYS), dtype=np.int64)
    for r in actual:
        subset[ix[r["sku"]], (date.fromisoformat(r["date"]) - START).days] += int(r["qty"])
    ids = np.array([codes[s] for s in ix])
    i = np.searchsorted(articles, ids)
    np.testing.assert_array_equal(articles[i], ids)
    return dict(articles=len(ix), calendar_cells=int(subset.size),
                differences=int((q[i] != subset).sum()), units=int(subset.sum()))


def run():
    db = duckdb.connect(config={"threads": 2, "memory_limit": "160MB"})
    manifest = json.loads((OUT / "source.json").read_text())
    for info in manifest["files"]:
        if digest(CACHE / info["name"]) != info["sha256"]:
            raise ValueError("Unexpected source file " + info["name"])
    meta = db.execute("SELECT article_id, product_code FROM read_parquet(?) ORDER BY article_id",
                      [str(CACHE / "articles/*.parquet")]).fetchnumpy()
    ids, groups = meta["article_id"], meta["product_code"]
    assert len(ids) == 105542 and (np.diff(ids) > 0).all()
    q = np.zeros((len(ids), DAYS), dtype=np.int32)
    channels = np.zeros(3, dtype=np.int64)
    for info in manifest["files"]:
        if not info["name"].startswith("transactions/"):
            continue
        cursor = db.execute("""SELECT (CAST(t_dat AS DATE) - DATE '2018-09-20') AS d,
                             article_id, sales_channel_id AS channel FROM read_parquet(?)""",
                            [str(CACHE / info["name"])])
        while True:
            x = cursor.fetch_df_chunk(64)
            if not len(x):
                break
            assert not x.isnull().values.any()
            a, d = x.article_id.values, x.d.values
            j = np.searchsorted(ids, a)
            assert d.min() >= 0 and d.max() < DAYS and (ids[j] == a).all()
            np.add.at(q, (j, d), 1)
            channels += np.bincount(x.channel.values, minlength=3)
        print(info["name"], int(channels.sum()), flush=True)
    db.close()
    assert int(q.sum()) == int(channels.sum()) == 31788324 and not channels[0]
    assert q.max() < 65536 and q[:, 0].sum() and q[:, -1].sum()
    first = np.argmax(q > 0, axis=1)
    first[q.sum(axis=1) == 0] = DAYS
    np.save(CACHE / "q.npy", q.astype(np.uint16))
    np.savez(CACHE / "meta.npz", ids=ids, groups=groups, first=first)
    stats = dict(duckdb=duckdb.__version__, rows=int(q.sum()), articles=len(ids),
                 products=len(np.unique(groups)), with_sales=int((first < DAYS).sum()),
                 units_by_channel=channels[1:].tolist(), start=str(START), end=str(END),
                 days=DAYS, min_history=7, max_units=int(q.max()),
                 article_days_with_sales=int(np.count_nonzero(q)),
                 eligible_ever=int((first + 7 < DAYS).sum()),
                 check_183=check_previous(q, ids), matrix_sha256=digest(CACHE / "q.npy"))
    print(stats)
    (OUT / "data.json").write_text(json.dumps(stats, indent=2) + "\n")


if __name__ == "__main__":
    run()
