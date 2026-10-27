"""Kiểm thử Sync Health Monitor: lược đồ, đầu vào sai, tính tái lập, artifact, luật và debounce."""
import json
import shutil

import numpy as np
import pytest

from sync_health import FEATURES, ForestDetector, InvalidWindow, Monitor, RuleDetector, validate
from sync_health.detectors import debounce
from sync_health.simulate import simulate_day


def good_row(**kw):
    row = {f: 0.0 for f in FEATURES}
    row.update(lat_mean_ms=300.0, lat_p95_ms=900.0, staleness_s=5.0)
    row.update(kw)
    return row


@pytest.fixture(scope="module")
def monitor(tmp_path_factory):
    train = np.vstack([simulate_day(s)["X"] for s in (1, 2)])
    clean = np.vstack([simulate_day(s, clean=True)["X"] for s in (21,)])
    det = ForestDetector(n_estimators=50, max_samples=256).fit(train)
    return Monitor(det, Monitor.calibrate(det, clean), info={"simulated": True})


def test_validate_accepts_good_and_nan_latency():
    assert validate(good_row(lat_mean_ms=float("nan"), lat_p95_ms=float("nan")))["fail_rate"] == 0.0


@pytest.mark.parametrize("bad", [{"fail_rate": -0.1}, {"fail_rate": 1.5}, {"staleness_s": float("inf")}, {"fail_rate": float("nan")},
                                 {"queue_age_s": "abc"}, {"pending_depth": None}])
def test_validate_rejects_bad_values(bad):
    with pytest.raises(InvalidWindow):
        validate(good_row(**bad))


def test_validate_rejects_missing_feature():
    row = good_row()
    del row["mismatch_rate"]
    with pytest.raises(InvalidWindow):
        validate(row)


def test_validate_caps_staleness_at_one_hour():
    assert validate(good_row(staleness_s=99999.0))["staleness_s"] == 3600.0


def test_simulation_is_reproducible_and_seeds_differ():
    a, b, c = simulate_day(5), simulate_day(5), simulate_day(6)
    assert np.array_equal(a["X"], b["X"], equal_nan=True) and a["events"] == b["events"]
    assert not np.array_equal(a["X"], c["X"], equal_nan=True)


def test_clean_day_has_no_events_and_no_fault_signal():
    r = simulate_day(21, clean=True)
    assert r["events"] == [] and set(r["labels"]) == {"normal"}
    assert np.nanmax(r["X"][:, FEATURES.index("mismatch_rate")]) == 0.0


def test_debounce_needs_consecutive_windows():
    flags = np.array([1, 0, 1, 1, 1, 0], bool)
    assert debounce(flags, 2).tolist() == [False, False, False, True, True, False]


def test_rules_fire_on_outage_like_window_and_not_on_normal():
    X = np.array([[good_row(fail_rate=1.0, staleness_s=300.0)[f] for f in FEATURES], [good_row()[f] for f in FEATURES]], float)
    s = RuleDetector().score(X)
    assert s[0] >= 1.0 > s[1]


def test_monitor_scores_rows_and_explains_only_flagged(monitor):
    out = monitor.score_rows([good_row(), good_row(fail_rate=1.0, staleness_s=900.0, queue_age_s=900.0, fail_streak=12.0, pending_depth=30.0),
                              good_row(fail_rate=1.0, staleness_s=900.0, queue_age_s=900.0, fail_streak=12.0, pending_depth=30.0)])
    assert [o["over_threshold"] for o in out] == [False, True, True]
    assert out[2]["alarm"] and not out[1]["alarm"]                  # cần 2 cửa sổ liên tiếp
    assert out[0]["explanation"] == [] and len(out[1]["explanation"]) == 3
    assert all(set(o) == {"score", "threshold", "over_threshold", "alarm", "explanation"} for o in out)


def test_monitor_rejects_invalid_rows(monitor):
    with pytest.raises(InvalidWindow):
        monitor.score_rows([good_row(fail_rate=2.0)])


def test_artifact_round_trip_and_tamper_rejected(monitor, tmp_path):
    meta = monitor.save(tmp_path / "m.joblib")
    assert meta["scores_are_probabilities"] is False and meta["info"]["simulated"] is True
    loaded = Monitor.load(tmp_path / "m.joblib")
    rows = [good_row(), good_row(fail_rate=1.0, staleness_s=900.0)]
    assert [o["score"] for o in loaded.score_rows(rows)] == [o["score"] for o in monitor.score_rows(rows)]
    (tmp_path / "m.joblib").write_bytes((tmp_path / "m.joblib").read_bytes() + b"x")
    with pytest.raises(ValueError, match="sha256"):
        Monitor.load(tmp_path / "m.joblib")


def test_manifest_lists_the_feature_schema(monitor, tmp_path):
    monitor.save(tmp_path / "m.joblib")
    meta = json.loads((tmp_path / "m.json").read_text(encoding="utf-8"))
    assert meta["features"] == FEATURES
