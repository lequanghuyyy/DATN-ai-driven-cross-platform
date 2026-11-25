"""Dịch vụ chấm điểm Sync Health: hợp đồng /score, đầu vào sai, null cho độ trễ, báo động sau debounce, nạp artifact có kiểm sha256."""
import numpy as np
import pytest
from fastapi.testclient import TestClient

from sync_health import ForestDetector, Monitor
from sync_health import serve
from sync_health.simulate import simulate_day


def window(**kw):
    row = dict(fail_rate=0.0, skip_rate=0.1, retry_share=0.0, lat_mean_ms=300.0, lat_p95_ms=900.0, mismatch_rate=0.0,
               staleness_s=5.0, queue_age_s=0.0, fail_streak=0.0, pending_depth=0.0)
    row.update(kw)
    return row


BAD = dict(fail_rate=1.0, skip_rate=0.0, retry_share=1.0, lat_mean_ms=20000.0, lat_p95_ms=60000.0, mismatch_rate=0.9,
           staleness_s=900.0, queue_age_s=900.0, fail_streak=50.0, pending_depth=500.0)


@pytest.fixture(scope="module")
def client(tmp_path_factory):
    train = np.vstack([simulate_day(s)["X"] for s in (1, 2)])
    clean = simulate_day(21, clean=True)["X"]
    det = ForestDetector(n_estimators=50, max_samples=256).fit(train)
    path = tmp_path_factory.mktemp("monitor") / "m.joblib"
    Monitor(det, Monitor.calibrate(det, clean), info={"simulated": True}).save(path)
    serve.MODEL_PATH = path
    with TestClient(serve.app) as c:
        yield c


def test_health_reports_the_model_and_that_it_was_trained_on_simulated_data(client):
    h = client.get("/health").json()
    assert h["status"] == "ok" and h["detector"] == "iforest" and h["simulated_training_data"] is True and h["window_seconds"] == 60


def test_score_returns_one_result_per_window_and_never_calls_scores_probabilities(client):
    r = client.post("/score", json={"channel": "shop-a", "windows": [window(), window(), window()]}).json()
    assert len(r["results"]) == 3 and r["scores_are_probabilities"] is False and r["channel"] == "shop-a"
    assert all(np.isfinite(x["score"]) and not x["alarm"] for x in r["results"])


def test_a_broken_channel_raises_the_alarm_only_after_two_consecutive_windows(client):
    r = client.post("/score", json={"windows": [window(), window(**BAD), window(**BAD)]}).json()["results"]
    assert [x["over_threshold"] for x in r] == [False, True, True]
    assert [x["alarm"] for x in r] == [False, False, True]
    assert r[1]["explanation"] and {e["feature"] for e in r[2]["explanation"]}


def test_null_latency_is_a_window_with_no_successful_push(client):
    r = client.post("/score", json={"windows": [window(lat_mean_ms=None, lat_p95_ms=None)]})
    assert r.status_code == 200 and np.isfinite(r.json()["results"][0]["score"])


@pytest.mark.parametrize("body", [
    {"windows": []},
    {"windows": [window(fail_rate=1.5)]},
    {"windows": [window(fail_rate=-0.1)]},
    {"windows": [window(pending_depth=-1)]},
    {"windows": [{"fail_rate": 0.0}]},
    {"windows": [window()] * 241},
    {"windows": [window(staleness_s="soon")]},
])
def test_invalid_input_is_rejected_with_422(client, body):
    assert client.post("/score", json=body).status_code == 422


def test_a_tampered_artifact_is_refused_at_startup(tmp_path):
    train = simulate_day(1)["X"]
    det = ForestDetector(n_estimators=20, max_samples=128).fit(train)
    Monitor(det, 0.7, info={"simulated": True}).save(tmp_path / "m.joblib")
    (tmp_path / "m.joblib").write_bytes((tmp_path / "m.joblib").read_bytes() + b"x")
    old, serve.MODEL_PATH = serve.MODEL_PATH, tmp_path / "m.joblib"
    try:
        with pytest.raises(ValueError, match="sha256"):
            with TestClient(serve.app):
                pass
    finally:
        serve.MODEL_PATH = old
