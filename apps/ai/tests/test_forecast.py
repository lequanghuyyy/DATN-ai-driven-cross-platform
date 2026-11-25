"""Kiểm thử dịch vụ dự báo: huấn luyện → phục vụ → khớp huấn luyện/phục vụ, SKU mới, horizon, đầu vào sai, artifact mặc định."""
import json
import pathlib

import numpy as np
import pandas as pd
import pytest
from fastapi.testclient import TestClient

from forecast import gen, serve, train
from forecast.core import make_table
from forecast.model import Deployed
from forecast.panel import load_panel

CATALOG = pathlib.Path(__file__).resolve().parents[3] / "apps/api/internal/platform/seed/catalog.sql"


@pytest.fixture(scope="module")
def shop(tmp_path_factory):
    d = tmp_path_factory.mktemp("shop")
    var = gen.parse_catalog(CATALOG)
    sales = gen.simulate(var, "2025-10-01", "2026-10-20", 7)
    sales.to_csv(d / "sales_daily.csv", index=False)
    var.to_csv(d / "variants.csv", index=False)
    (d / "sim_manifest.json").write_text(json.dumps({"simulated": True}))
    man = train.run(d / "sales_daily.csv", d / "variants.csv", d / "model", quiet=True)
    return d, var, man


def request_for(p, var, skus=None, last_rows=None, horizon=7):
    meta = var.set_index("sku")
    series = []
    for j, sku in enumerate(p.skus):
        if skus is not None and sku not in skus:
            continue
        idx = range(len(p.dates)) if last_rows is None else range(max(len(p.dates) - last_rows, 0), len(p.dates))
        daily = [{"date": p.dates[i].date().isoformat(), "qty": float(p.Q[i, j]), "orders": float(p.O[i, j]),
                  "price": float(p.P[i, j]) if np.isfinite(p.P[i, j]) else None} for i in idx]
        series.append({"sku": sku, "daily": daily, "product_id": meta.loc[sku, "product_id"], "category": meta.loc[sku, "category"], "size": str(meta.loc[sku, "size"])})
    return {"horizon_days": horizon, "series": series}


@pytest.fixture(scope="module")
def client(shop):
    d, _, _ = shop
    serve.MODEL_DIR = d / "model"
    with TestClient(serve.app) as c:
        yield c


def test_training_records_a_known_method_and_marks_simulated_data(shop):
    _, _, man = shop
    assert man["final"] in ("ses", "tsb", "ma91", "glm", "lgb", "ens") and man["simulated_data"] is True and not man.get("fallback_only")


def test_forecast_invariants_and_no_omissions(shop, client):
    d, var, _ = shop
    p = load_panel(d / "sales_daily.csv", d / "variants.csv")
    out = client.post("/forecast", json=request_for(p, var)).json()
    fc = pd.DataFrame(out["forecasts"])
    assert len(fc) > 0 and not out["omitted"] and out["simulated_training_data"] is True
    assert (fc.expected_units >= 0).all()
    assert (fc.lower_units <= fc.expected_units + 1e-9).all() and (fc.expected_units <= fc.upper_units + 1e-9).all() and (fc.upper_units <= fc.q95_units + 1e-9).all()


def test_serving_matches_training_pipeline(shop, client):
    d, var, man = shop
    p = load_panel(d / "sales_daily.csv", d / "variants.csv")
    fc = pd.DataFrame(client.post("/forecast", json=request_for(p, var)).json()["forecasts"]).set_index("sku")
    art = Deployed.load(d / "model")
    direct = art.predict(p, make_table(p, [len(p.dates) - 1], man["cat_levels"], with_target=False)).set_index("sku_idx").expected
    for j, v in direct.items():
        sku = p.skus[j]
        if sku in fc.index and fc.loc[sku, "method"] != "ses_fallback":
            assert abs(fc.loc[sku, "expected_units"] - v) < 1e-6


def test_the_chosen_method_is_forced_and_named(shop, client):
    d, var, _ = shop
    p = load_panel(d / "sales_daily.csv", d / "variants.csv")
    skus = set(p.skus[:6])
    ses = client.post("/forecast", json={**request_for(p, var, skus=skus), "method": "ses"}).json()["forecasts"]
    naive = client.post("/forecast", json={**request_for(p, var, skus=skus), "method": "naive"}).json()["forecasts"]
    assert ses and naive
    assert {f["method"] for f in ses} == {"ses"} and {f["method"] for f in naive} == {"naive"}
    # naive = tổng 7 ngày gần nhất, đúng nghĩa đen
    sku_index = {s: j for j, s in enumerate(p.skus)}
    for f in naive:
        assert abs(f["expected_units"] - float(p.Q[-7:, sku_index[f["sku"]]].sum())) < 1e-6
        assert f["lower_units"] <= f["expected_units"] <= f["upper_units"] <= f["q95_units"] + 1e-9


def test_auto_is_the_default_and_unknown_methods_are_refused(shop, client):
    d, var, _ = shop
    p = load_panel(d / "sales_daily.csv", d / "variants.csv")
    base = request_for(p, var, skus=set(p.skus[:3]))
    assert client.post("/forecast", json=base).json() == client.post("/forecast", json={**base, "method": "auto"}).json()
    assert client.post("/forecast", json={**base, "method": "oracle"}).status_code == 422


def test_horizon_scales_linearly(shop, client):
    d, var, _ = shop
    p = load_panel(d / "sales_daily.csv", d / "variants.csv")
    one = {f["sku"]: f["expected_units"] for f in client.post("/forecast", json=request_for(p, var, skus=set(p.skus[:5]), horizon=7)).json()["forecasts"]}
    two = client.post("/forecast", json=request_for(p, var, skus=set(p.skus[:5]), horizon=14)).json()
    assert two["scaled_to_horizon"] is True
    for f in two["forecasts"]:
        assert abs(f["expected_units"] - 2 * one[f["sku"]]) < 1e-6


def test_short_history_falls_back_or_is_omitted(shop, client):
    d, var, _ = shop
    p = load_panel(d / "sales_daily.csv", d / "variants.csv")
    req = request_for(p, var, skus={p.skus[0], p.skus[1]})
    first = [dict(x) for x in req["series"][0]["daily"]]
    req["series"][0]["daily"] = first[-60:] if len(first) >= 60 else first          # ngắn nhưng còn bán gần đây
    req["series"][1]["daily"] = [{"date": "2026-10-19", "qty": 1.0}]                   # 1 ngày
    out = client.post("/forecast", json=req).json()
    assert any(o["sku"] == p.skus[1] and o["reason"] == "insufficient_history" for o in out["omitted"])


@pytest.mark.parametrize("body", [{"horizon_days": 0, "series": []}, {"horizon_days": 200, "series": []},
                                  {"series": [{"sku": "X", "daily": [{"date": "2026-01-01", "qty": -1}]}]},
                                  {"series": [{"sku": "X", "daily": [{"date": "not-a-date", "qty": 1}]}]}])
def test_invalid_requests_are_rejected(client, body):
    assert client.post("/forecast", json=body).status_code == 422


@pytest.mark.parametrize("body", [
    {"series": [{"sku": "X", "daily": [{"date": "1900-01-01", "qty": 1}]}]},                                            # quá xa trong quá khứ
    {"series": [{"sku": "X", "daily": [{"date": "2020-01-01", "qty": 1}, {"date": "2026-10-01", "qty": 1}]}]},         # span > 1100 ngày
    {"as_of": "9999-12-31", "series": [{"sku": "X", "daily": [{"date": "2026-10-01", "qty": 1}]}]},                   # as_of quá xa
    {"as_of": "2026-01-01", "series": [{"sku": "X", "daily": [{"date": "2026-10-01", "qty": 1}]}]},                   # as_of sớm hơn dữ liệu: span âm không gây lỗi
    {"series": [{"sku": "X", "first_sale_date": "1999-01-01", "daily": [{"date": "2026-10-01", "qty": 1}]}]},          # first_sale_date ngoài khoảng
    {"series": [{"sku": "X", "daily": [{"date": "2026-10-01", "qty": 1}] * 4000}]},                                    # quá nhiều dòng một SKU
])
def test_oversized_or_out_of_range_requests_are_rejected_before_allocating(client, body):
    assert client.post("/forecast", json=body).status_code == 422


def test_request_at_the_span_limit_is_accepted(client):
    days = pd.date_range("2023-10-17", periods=1100)
    body = {"series": [{"sku": "X", "daily": [{"date": d.date().isoformat(), "qty": float(i % 3 == 0)} for i, d in enumerate(days)]}]}
    assert client.post("/forecast", json=body).status_code == 200


def test_empty_series_returns_empty_forecast(client):
    out = client.post("/forecast", json={"series": []}).json()
    assert out["forecasts"] == [] and out["omitted"] == []


def test_default_artifact_serves_ses_with_wide_intervals(tmp_path):
    train.write_default(tmp_path / "m")
    serve.MODEL_DIR = tmp_path / "m"
    days = pd.date_range("2026-08-01", periods=60)
    body = {"series": [{"sku": "A", "daily": [{"date": d.date().isoformat(), "qty": float(i % 3)} for i, d in enumerate(days)]}]}
    with TestClient(serve.app) as c:
        h = c.get("/health").json()
        assert h["fallback_only"] is True and h["final"] == "ses"
        f = c.post("/forecast", json=body).json()["forecasts"][0]
    assert f["method"] == "ses_fallback" and f["upper_units"] > f["expected_units"] > f["lower_units"] >= 0
