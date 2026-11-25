"""Lựa chọn `lstm` ở dịch vụ dự báo: chỉ phục vụ khi trọng số đã nạp và khớp sha256; không bao giờ thay bằng phương pháp khác."""
import json
import pathlib
import shutil

import numpy as np
import pandas as pd
import pytest
from fastapi.testclient import TestClient

from forecast import gen, serve, train
from forecast.panel import load_panel

pytest.importorskip("torch")
ROOT = pathlib.Path(__file__).resolve().parents[1]
WEIGHTS = ROOT / "artifacts/forecast/lstm/lstm_m5.pt"
CATALOG = ROOT.parents[1] / "apps/api/internal/platform/seed/catalog.sql"


@pytest.fixture(scope="module")
def shop(tmp_path_factory):
    d = tmp_path_factory.mktemp("lstm_select")
    var = gen.parse_catalog(CATALOG)
    gen.simulate(var, "2025-10-01", "2026-10-20", 7).to_csv(d / "sales_daily.csv", index=False)
    var.to_csv(d / "variants.csv", index=False)
    (d / "sim_manifest.json").write_text(json.dumps({"simulated": True}))
    train.run(d / "sales_daily.csv", d / "variants.csv", d / "model", quiet=True)
    return d, var


def request_for(p, var, skus):
    meta = var.set_index("sku")
    series = []
    for j, sku in enumerate(p.skus):
        if sku not in skus:
            continue
        daily = [{"date": p.dates[i].date().isoformat(), "qty": float(p.Q[i, j]), "orders": float(p.O[i, j])} for i in range(len(p.dates)) if p.Q[i, j] > 0]
        series.append({"sku": sku, "daily": daily, "product_id": meta.loc[sku, "product_id"], "category": meta.loc[sku, "category"], "size": str(meta.loc[sku, "size"])})
    return {"horizon_days": 7, "series": series}


def serving(model_dir, lstm_path, monkeypatch):
    monkeypatch.setattr(serve, "MODEL_DIR", model_dir)
    monkeypatch.setattr(serve, "LSTM_PATH", str(lstm_path) if lstm_path else None)
    return TestClient(serve.app)


def test_health_lists_lstm_only_when_the_weights_loaded(shop, monkeypatch):
    d, _ = shop
    with serving(d / "model", None, monkeypatch) as c:
        h = c.get("/health").json()
        assert h["methods"] == ["auto", "ses", "naive"] and h["lstm_error"] is None
    with serving(d / "model", WEIGHTS, monkeypatch) as c:
        h = c.get("/health").json()
        assert h["methods"] == ["auto", "ses", "naive", "lstm"] and h["lstm_error"] is None


def test_selecting_lstm_serves_the_network_and_names_it(shop, monkeypatch):
    d, var = shop
    p = load_panel(d / "sales_daily.csv", d / "variants.csv")
    skus = set(p.skus[:12])
    body = request_for(p, var, skus)
    with serving(d / "model", WEIGHTS, monkeypatch) as c:
        lstm = c.post("/forecast", json={**body, "method": "lstm"}).json()
        ses = c.post("/forecast", json={**body, "method": "ses"}).json()
    assert lstm["forecasts"] and not lstm["omitted"]
    fc = pd.DataFrame(lstm["forecasts"]).set_index("sku")
    assert set(fc.method) == {"lstm"}
    assert (fc.expected_units >= 0).all()
    assert (fc.lower_units <= fc.expected_units + 1e-9).all() and (fc.expected_units <= fc.upper_units + 1e-9).all() and (fc.upper_units <= fc.q95_units + 1e-9).all()
    assert fc.rationale.str.contains("phần dư của SES").all()
    # a different model must give different numbers somewhere, otherwise this is SES with a new label
    other = pd.DataFrame(ses["forecasts"]).set_index("sku").expected_units.reindex(fc.index)
    assert not np.allclose(fc.expected_units.to_numpy(), other.to_numpy())


def test_lstm_without_loaded_weights_is_refused_not_substituted(shop, monkeypatch):
    d, var = shop
    p = load_panel(d / "sales_daily.csv", d / "variants.csv")
    body = request_for(p, var, set(p.skus[:3]))
    with serving(d / "model", None, monkeypatch) as c:
        r = c.post("/forecast", json={**body, "method": "lstm"})
        assert r.status_code == 409 and r.json()["detail"] == "lstm_not_loaded"
        # the other methods are unaffected
        assert c.post("/forecast", json={**body, "method": "ses"}).status_code == 200


def test_weights_with_a_wrong_sha_do_not_load_and_do_not_stop_the_service(shop, tmp_path, monkeypatch):
    d, var = shop
    shutil.copy(WEIGHTS, tmp_path / "w.pt")
    (tmp_path / "w.json").write_text(json.dumps({"sha256": "0" * 64}))
    p = load_panel(d / "sales_daily.csv", d / "variants.csv")
    body = request_for(p, var, set(p.skus[:3]))
    with serving(d / "model", tmp_path / "w.pt", monkeypatch) as c:
        h = c.get("/health").json()
        assert "lstm" not in h["methods"] and "sha256" in h["lstm_error"]
        assert c.post("/forecast", json={**body, "method": "lstm"}).status_code == 409
        assert c.post("/forecast", json=body).status_code == 200


def test_weights_without_a_recorded_sha_are_refused(shop, tmp_path, monkeypatch):
    d, _ = shop
    shutil.copy(WEIGHTS, tmp_path / "w.pt")
    (tmp_path / "w.json").write_text(json.dumps({"status": "no sha here"}))
    with serving(d / "model", tmp_path / "w.pt", monkeypatch) as c:
        h = c.get("/health").json()
        assert "lstm" not in h["methods"] and h["lstm_error"]
