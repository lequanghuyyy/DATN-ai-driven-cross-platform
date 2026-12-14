"""prepare_hm: chọn mẫu chỉ bằng số bán TRƯỚC kỳ validation/test, gộp hai kênh, đầu ra đọc được bằng load_hm."""
import json

import pandas as pd

from forecast.sku24h import prepare_hm
from forecast.sku24h.data import load_hm
from forecast.sku24h.run_hm import TEST_DAYS, VAL_DAYS


def _write_inputs(tmp_path):
    days = pd.date_range("2019-01-01", "2020-09-22", freq="D")
    val_start = days[-1] - pd.Timedelta(days=TEST_DAYS + VAL_DAYS - 1)
    rows = []
    for d in days:
        before = d < val_start
        rows += [(d, "0000000001", 1)] * (3 if before else 1)   # bán chạy trước kỳ chấm
        rows += [(d, "0000000002", 2)] * (1 if before else 0)   # bán chậm, kênh 2
        rows += [(d, "0000000003", 1)] * (0 if before else 50)  # chỉ bùng lên trong kỳ chấm: không được chọn
        if before and d.day == 1:
            rows += [(d, f"00000001{k:02d}", 1) for k in range(5)]  # hàng rất chậm cho --sample-rest
    tx = pd.DataFrame(rows, columns=["t_dat", "article_id", "sales_channel_id"])
    tx["t_dat"] = tx["t_dat"].dt.strftime("%Y-%m-%d")
    tx["customer_id"] = "c"
    tx["price"] = 0.05
    tx[["t_dat", "customer_id", "article_id", "price", "sales_channel_id"]].to_csv(tmp_path / "tx.csv", index=False)
    ids = ["0000000001", "0000000002", "0000000003"] + [f"00000001{k:02d}" for k in range(5)]
    pd.DataFrame({"article_id": ids, "product_code": [i[:7] for i in ids], "prod_name": ids, "product_group_name": "Garment Upper body",
                  "colour_group_name": "Black"}).to_csv(tmp_path / "articles.csv", index=False)


def test_selects_on_sales_before_the_scored_period_only(tmp_path):
    _write_inputs(tmp_path)
    out = tmp_path / "top2"
    assert prepare_hm.main(["--transactions", str(tmp_path / "tx.csv"), "--articles", str(tmp_path / "articles.csv"), "--out", str(out), "--top", "2"]) == 0
    v = pd.read_csv(out / "du_lieu_ban_hang" / "variants.csv", dtype=str)
    assert sorted(v["sku"]) == ["HM-0000000001", "HM-0000000002"]  # 0000000003 sells most overall, but only inside val/test
    s = pd.read_csv(out / "du_lieu_ban_hang" / "sales_daily.csv", dtype={"sku": str})
    assert s.loc[(s["sku"] == "HM-0000000001") & (s["date"] == "2019-01-01"), "qty"].item() == 3
    panel = load_hm(out)
    assert list(panel.skus) == ["HM-0000000001", "HM-0000000002"]
    assert json.loads((out / "selection.json").read_text(encoding="utf-8"))["skus"] == 2


def test_sample_rest_is_seeded_and_adds_distinct_slow_sellers(tmp_path):
    _write_inputs(tmp_path)
    picks = []
    for name in ("a", "b"):
        out = tmp_path / name
        prepare_hm.main(["--transactions", str(tmp_path / "tx.csv"), "--articles", str(tmp_path / "articles.csv"), "--out", str(out),
                         "--top", "1", "--sample-rest", "3"])
        picks.append(sorted(pd.read_csv(out / "du_lieu_ban_hang" / "variants.csv", dtype=str)["sku"]))
    assert picks[0] == picks[1]
    assert len(set(picks[0])) == 4 and "HM-0000000001" in picks[0] and "HM-0000000003" not in picks[0]
