"""LSTM tiền huấn luyện làm ứng viên của cổng: tải có kiểm sha256, không nhìn tương lai, qua cổng validation, phục vụ đúng."""
import hashlib
import json
import pathlib
import shutil

import numpy as np
import pytest
from fastapi.testclient import TestClient

from forecast import gen, serve, train
from forecast.core import make_table
from forecast.model import Deployed, load_lstm, lstm_member
from forecast.panel import load_panel

pytest.importorskip("torch")
ROOT = pathlib.Path(__file__).resolve().parents[1]
WEIGHTS = ROOT / "artifacts/forecast/lstm/lstm_m5.pt"
CATALOG = ROOT.parents[1] / "apps/api/internal/platform/seed/catalog.sql"
SHA = hashlib.sha256(WEIGHTS.read_bytes()).hexdigest()


@pytest.fixture(scope="module")
def shop(tmp_path_factory):
    d = tmp_path_factory.mktemp("lstm_shop")
    var = gen.parse_catalog(CATALOG)
    gen.simulate(var, "2025-10-01", "2026-10-20", 7).to_csv(d / "sales_daily.csv", index=False)
    var.to_csv(d / "variants.csv", index=False)
    (d / "sim_manifest.json").write_text(json.dumps({"simulated": True}))
    return d


def test_weights_with_wrong_sha_are_refused_before_loading(tmp_path):
    shutil.copy(WEIGHTS, tmp_path / "w.pt")
    with pytest.raises(ValueError, match="sha256"):
        load_lstm(tmp_path / "w.pt", "0" * 64)
    assert load_lstm(tmp_path / "w.pt", SHA) is not None


def test_artifact_with_lstm_but_no_recorded_sha_is_refused(tmp_path):
    train.write_default(tmp_path / "m")
    shutil.copy(WEIGHTS, tmp_path / "m" / "lstm.pt")
    with pytest.raises(ValueError, match="lstm_sha256"):
        Deployed.load(tmp_path / "m")


def test_sidecar_sha_mismatch_stops_training(shop, tmp_path):
    shutil.copy(WEIGHTS, tmp_path / "lstm_x.pt")
    (tmp_path / "lstm_x.json").write_text(json.dumps({"sha256": "f" * 64}))
    with pytest.raises(ValueError, match="không khớp"):
        train.run(shop / "sales_daily.csv", shop / "variants.csv", tmp_path / "o", quiet=True, lstm_path=tmp_path / "lstm_x.pt")


def test_lstm_member_ignores_the_future(shop):
    p = load_panel(shop / "sales_daily.csv", shop / "variants.csv")
    model = load_lstm(WEIGHTS, SHA)
    t = len(p.dates) - 60
    tab = make_table(p, [t], [], with_target=False).reset_index(drop=True)
    ses = np.ones(len(tab))
    a = lstm_member(model, p, tab, ses)
    p.Q[t + 1:] = 999.0                                  # đổi toàn bộ tương lai
    b = lstm_member(model, p, tab, ses)
    assert np.allclose(a, b) and (a >= 0).all() and np.isfinite(a).all()


def test_training_scores_lstm_on_validation_and_gate_decides(shop):
    out = shop / "with_lstm"
    man = train.run(shop / "sales_daily.csv", shop / "variants.csv", out, quiet=True, lstm_path=WEIGHTS)
    rep = json.loads((out / "report.json").read_text(encoding="utf-8"))
    assert "lstm" in rep["val_scores"] and np.isfinite(rep["val_scores"]["lstm"]["score"])
    uses_lstm = man["final"] == "lstm" or (man["final"] == "ens" and "lstm" in man["members"])
    assert man["uses_lstm"] == uses_lstm
    assert (out / "lstm.pt").exists() == uses_lstm
    if uses_lstm:
        assert rep["val_scores"]["lstm"]["score"] <= train.GATE or man["final"] == "ens" and man["gate"]["passed"]
        assert man["lstm_sha256"] == SHA
    else:
        assert "lstm_sha256" not in man


def test_serving_with_a_deployed_lstm(shop, tmp_path):
    train.write_default(tmp_path / "m")
    m = json.loads((tmp_path / "m/manifest.json").read_text(encoding="utf-8"))
    m.update(final="lstm", members=["lstm"], fallback_only=False, lstm_sha256=SHA, version="test-lstm", simulated_data=True)
    (tmp_path / "m/manifest.json").write_text(json.dumps(m), encoding="utf-8")
    shutil.copy(WEIGHTS, tmp_path / "m/lstm.pt")
    p = load_panel(shop / "sales_daily.csv", shop / "variants.csv")
    series = [{"sku": str(sku), "daily": [{"date": p.dates[i].date().isoformat(), "qty": float(p.Q[i, j])} for i in range(len(p.dates))]} for j, sku in enumerate(p.skus[:15])]
    serve.MODEL_DIR = tmp_path / "m"
    with TestClient(serve.app) as c:
        r = c.post("/forecast", json={"series": series})
    assert r.status_code == 200
    fc = r.json()["forecasts"]
    assert fc and {f["method"] for f in fc} <= {"lstm", "ses_fallback"} and "lstm" in {f["method"] for f in fc}
    assert all(f["lower_units"] <= f["expected_units"] <= f["upper_units"] and f["expected_units"] >= 0 and np.isfinite(f["expected_units"]) for f in fc)
