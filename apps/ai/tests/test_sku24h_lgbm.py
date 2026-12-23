"""AI-01 24 giờ, LightGBM + nhị thức âm: 22 cột đặc trưng, tệp đi kèm và sha256, method lgbm_nb, lùi về Mean7, /health.

Kiểm tra bản bàn giao trong models và các mô hình nhỏ cài trong thư mục tạm.
"""
import hashlib
import importlib.util
import json
import os
import sys
from pathlib import Path

import numpy as np
import pytest
from fastapi.testclient import TestClient
from scipy.stats import nbinom, poisson

from forecast import serve
from forecast.sku24h import serve24
from forecast.sku24h.features import COLUMNS, GBM_COLUMNS, NUMERIC, gbm_features, row_features
from forecast.sku24h.install_lgbm import install
from forecast.sku24h.lgbm import DEFAULT_DISPERSION, DEFAULT_DISPERSION_PATH, LGBM_VERSION, LgbmModel, alpha_of, nb_quantiles
from forecast.sku24h.model import PoissonModel, fit, quantiles

DIST = {"expected", "p10", "p50", "p90", "distribution", "dispersion"}
# Cùng dạng với phan_tan.json của nghiên cứu; `form` chọn một trong hai bộ tham số cho từng mô hình.
PHAN_TAN = {"disp": {"tb7": {"const": [-0.7, 0.0], "mu": [-0.1, -0.4]}, "pois": {"const": [-0.9, 0.0], "mu": [-0.2, -0.5]},
                     "lgbm": {"const": [-1.0, 0.0], "mu": [-0.3, -0.5]}}, "form": {"tb7": "mu", "pois": "const", "lgbm": "mu"}}
H28 = [3, 0, 1, 4, 2, 0, 5, 1, 2, 2, 0, 3, 6, 1, 0, 2, 4, 1, 3, 0, 2, 5, 1, 0, 2, 3, 4, 1]


# ---- đặc trưng ----
def test_gbm_columns_keep_the_training_order():
    assert GBM_COLUMNS == ["log_mean7", "log_mean28", "log_lag1", "log_lag7", "share_sold28", "log_periods", "log_lag2", "log_lag3", "log_lag4",
                           "log_lag5", "log_lag6", "log_mean14", "log_same_wd", "log_std7", "log_std28", "log_max7", "log_max28", "nz7",
                           "days_since_sale", "trend", "log_ewm", "weekday"]
    assert list(gbm_features([1.0] * 9, 3)) == GBM_COLUMNS
    with pytest.raises(ValueError):
        gbm_features([1.0] * 6, 3)


def test_gbm_features_hand_computed_n7():
    f = gbm_features([0, 2, 0, 1, 3, 0, 4], 5)  # cũ → mới: tổng 10, tổng bình phương 30, bán 4 ngày
    wt = [2 ** (-k / 7) for k in range(7)]       # trọng số của độ trễ 1..7
    assert f == pytest.approx({
        "log_mean7": np.log(10.5 / 7), "log_mean28": np.log(10.5 / 7), "log_lag1": np.log(5), "log_lag7": 0.0, "share_sold28": 4 / 7,
        "log_periods": np.log(7), "log_lag2": 0.0, "log_lag3": np.log(4), "log_lag4": np.log(2), "log_lag5": 0.0, "log_lag6": np.log(3),
        "log_mean14": np.log(10.5 / 7), "log_same_wd": np.log(0.5), "log_std7": np.log1p(np.sqrt(110) / 7), "log_std28": np.log1p(np.sqrt(110) / 7),
        "log_max7": np.log(5), "log_max28": np.log(5), "nz7": 4.0, "days_since_sale": 0.0, "trend": 0.0,
        "log_ewm": np.log((4 * wt[0] + 3 * wt[2] + 1 * wt[3] + 2 * wt[5] + 0.5) / sum(wt)), "weekday": 5.0}, abs=1e-12)


def test_gbm_features_n13_n14_boundary():
    w = [5, 1, 0, 2, 0, 0, 3, 1, 1, 0, 2, 4, 0, 1]   # 7 ngày cũ tổng 11, 7 ngày mới tổng 9
    a, b = gbm_features(w[1:], 0), gbm_features(w, 0)  # cùng ngày đích, n = 13 và n = 14
    assert a["trend"] == 0.0 and b["trend"] == pytest.approx(np.log(9.5 / 11.5))
    assert a["log_mean14"] == pytest.approx(np.log(15.5 / 13)) and b["log_mean14"] == pytest.approx(np.log(20.5 / 14))
    assert a["log_mean28"] == pytest.approx(np.log(15.5 / 13)) and b["log_mean28"] == pytest.approx(np.log(20.5 / 14))
    assert a["log_same_wd"] == pytest.approx(np.log(1.5)) and b["log_same_wd"] == pytest.approx(np.log(6.5 / 2))  # trễ 7; trễ 7 và 14
    assert a["share_sold28"] == pytest.approx(8 / 13) and b["share_sold28"] == pytest.approx(9 / 14)
    assert a["log_max28"] == pytest.approx(np.log(5)) and b["log_max28"] == pytest.approx(np.log(6))
    assert a["log_periods"] == pytest.approx(np.log(13)) and a["log_mean7"] == b["log_mean7"] and a["log_std7"] == b["log_std7"]


def test_gbm_features_n28_and_longer_history_is_cut():
    w = [0.0] * 28
    w[0], w[7], w[14], w[21] = 7, 3, 2, 1  # đúng các độ trễ 28, 21, 14, 7
    f = gbm_features(w, 2)
    assert f["log_same_wd"] == pytest.approx(np.log(13.5 / 4)) and f["days_since_sale"] == 6 and f["nz7"] == 1
    assert f["log_mean28"] == pytest.approx(np.log(13.5 / 28)) and f["log_mean14"] == pytest.approx(np.log(3.5 / 14))
    assert f["trend"] == pytest.approx(np.log(1.5 / 2.5)) and f["share_sold28"] == pytest.approx(4 / 28)
    assert f["log_max7"] == pytest.approx(np.log(2)) and f["log_max28"] == pytest.approx(np.log(8))
    assert f["log_std28"] == pytest.approx(np.log1p(np.sqrt(63 / 28 - (13 / 28) ** 2)))
    ew = 1 * 2 ** (-6 / 7) + 2 * 2 ** (-13 / 7) + 3 * 2 ** (-20 / 7) + 7 * 2 ** (-27 / 7)
    assert f["log_ewm"] == pytest.approx(np.log((ew + 0.5) / sum(2 ** (-k / 7) for k in range(28))))
    assert gbm_features([9.0, 9.0] + w, 2) == f  # chỉ 28 kỳ gần nhất được dùng


@pytest.mark.parametrize("n", [7, 13, 14, 28])
def test_gbm_features_all_zero_window(n):
    f = gbm_features([0.0] * n, 6)
    assert f["days_since_sale"] == n and f["trend"] == 0.0 and f["nz7"] == 0 and f["share_sold28"] == 0 and f["weekday"] == 6
    assert all(f[c] == 0 for c in GBM_COLUMNS if c.startswith(("log_lag", "log_std", "log_max")))
    assert f["log_mean7"] == pytest.approx(np.log(0.5 / 7)) and f["log_mean28"] == pytest.approx(np.log(0.5 / n))
    assert f["log_mean14"] == pytest.approx(np.log(0.5 / min(n, 14))) and f["log_same_wd"] == pytest.approx(np.log(0.5 / (n // 7)))
    assert f["log_ewm"] == pytest.approx(np.log(0.5 / sum(2 ** (-k / 7) for k in range(n))))
    assert all(np.isfinite(v) for v in f.values())


@pytest.mark.parametrize("n", [7, 13, 14, 20, 21, 27, 28])
def test_gbm_features_match_direct_formulas(n):
    rng = np.random.default_rng(n)
    for _ in range(25):
        w, wd = rng.poisson(rng.uniform(0.1, 4), n).astype(float), int(rng.integers(0, 7))
        z = np.concatenate([np.zeros(28 - n), w])  # như bảng của nghiên cứu: các ngày trước lần bán đầu là 0
        lags, wt, sold = [k for k in (7, 14, 21, 28) if n >= k], 2.0 ** (-np.arange(n) / 7), np.flatnonzero(w > 0)
        want = {**{c: row_features(w, wd)[c] for c in NUMERIC}, **{f"log_lag{k}": np.log1p(w[-k]) for k in range(2, 7)},
                "log_mean14": np.log((z[-14:].sum() + 0.5) / min(n, 14)), "log_same_wd": np.log((sum(z[-k] for k in lags) + 0.5) / len(lags)),
                "log_std7": np.log1p(w[-7:].std()), "log_std28": np.log1p(w.std()), "log_max7": np.log1p(w[-7:].max()), "log_max28": np.log1p(z.max()),
                "nz7": (w[-7:] > 0).sum(), "days_since_sale": n - 1 - sold[-1] if len(sold) else n,
                "trend": np.log((z[-7:].sum() + 0.5) / (z[-14:-7].sum() + 0.5)) if n >= 14 else 0.0,
                "log_ewm": np.log(((w[::-1] * wt).sum() + 0.5) / wt.sum()), "weekday": wd}
        assert gbm_features(w, wd) == pytest.approx(want, abs=1e-9)


# ---- artifact ----
def _rows(seed, n=400):
    rng = np.random.default_rng(seed)
    W = [rng.poisson(rng.uniform(0.2, 6), int(rng.integers(7, 29))).astype(float) for _ in range(n)]
    return W, rng.poisson(np.array([w[-7:].mean() + 0.1 for w in W])).astype(float)


@pytest.fixture(scope="module")
def tiny(tmp_path_factory):
    """Booster LightGBM nhỏ, train tại chỗ rồi cài bằng đúng lệnh cài của dịch vụ vào thư mục tạm."""
    lgb = pytest.importorskip("lightgbm")
    d = tmp_path_factory.mktemp("lgbm")
    W, y = _rows(5)
    X = np.array([[gbm_features(w, i % 7)[c] for c in GBM_COLUMNS] for i, w in enumerate(W)], dtype=np.float32)
    b = lgb.train(dict(objective="poisson", num_leaves=4, min_data_in_leaf=5, verbose=-1, num_threads=1, seed=1),
                  lgb.Dataset(X, y, feature_name=GBM_COLUMNS), 8)
    b.save_model(str(d / "lgbm.txt"))
    (d / "phan_tan.json").write_text(json.dumps(PHAN_TAN), encoding="utf-8")
    return install(d / "lgbm.txt", d / "phan_tan.json", d / "models", {"source": "test"})


@pytest.fixture(scope="module")
def pois_path(tmp_path_factory):
    W, y = _rows(2, 300)
    X = np.array([[row_features(w, i % 7)[c] for c in COLUMNS] for i, w in enumerate(W)])
    p = tmp_path_factory.mktemp("pois") / "sku24h.json"
    fit(X, y, 0.01, {"label": "test"}).save(p)
    return p


@pytest.fixture()
def use(monkeypatch, tmp_path):
    """Client với artifact chỉ định; không chỉ định thì dịch vụ không có artifact nào."""
    def _use(lgbm=None, poisson=None):
        monkeypatch.setattr(serve24, "LGBM_PATH", Path(lgbm or tmp_path / "none.txt"))
        monkeypatch.setattr(serve24, "MODEL_PATH", Path(poisson or tmp_path / "none.json"))
        monkeypatch.setattr(serve24, "_state", {"model": None, "loaded": False, "lgbm": None, "lgbm_tried": False})
        return TestClient(serve.app)
    return _use


def _one(client, method, history=H28, wd=5):
    body = {"cutoff": "2026-12-19", "method": method, "items": [{"key": "a", "history": history, "weekday": wd}]}
    return client.post("/forecast/skus", json=body).json()["results"][0]


def _x(history=H28, wd=5):
    return np.array([[gbm_features(history, wd)[c] for c in GBM_COLUMNS]])


def test_install_writes_sidecar_with_chosen_dispersion(tiny):
    side = json.loads(tiny.with_suffix(".json").read_text(encoding="utf-8"))
    assert tiny.name == "sku24h_lgbm_hm.txt" and side["schema_version"] == LGBM_VERSION == "sku24h.lgbm.v1" and side["columns"] == GBM_COLUMNS
    assert side["sha256"] == hashlib.sha256(tiny.read_bytes()).hexdigest()
    assert side["dispersion"] == {"lgbm": [-0.3, -0.5], "mean7": [-0.1, -0.4], "poisson": [-0.9, 0.0]}  # theo `form`, không phải bộ còn lại
    assert side["meta"]["source"] == "test" and side["meta"]["dispersion_form"] == {"lgbm": "mu", "mean7": "mu", "poisson": "const"}


def test_model_predicts_on_float32_and_dispersion_follows_the_formula(tiny):
    m = LgbmModel.load(tiny)
    mu = m.predict(_x())
    assert mu.shape == (1,) and mu[0] > 0 and mu[0] == m.booster.predict(_x().astype(np.float32))[0]
    assert m.dispersion("lgbm", mu)[0] == pytest.approx(np.exp(-0.3 - 0.5 * np.log(mu[0])))
    assert m.dispersion("poisson", 123.0) == pytest.approx(np.exp(-0.9))
    assert alpha_of([0.0, 5.0], 100.0) == pytest.approx(np.exp(4)) and alpha_of([0.0, 5.0], 1e-9) == pytest.approx(np.exp(-12))  # chặn hai đầu
    with pytest.raises(ValueError):
        m.predict(_x()[:, :12])


def test_install_rejects_a_booster_with_other_columns(tmp_path):
    lgb = pytest.importorskip("lightgbm")
    W, y = _rows(3, 200)
    X = np.array([[row_features(w, i % 7)[c] for c in COLUMNS] for i, w in enumerate(W)], dtype=np.float32)
    lgb.train(dict(objective="poisson", num_leaves=4, min_data_in_leaf=5, verbose=-1, num_threads=1), lgb.Dataset(X, y, feature_name=COLUMNS), 3).save_model(str(tmp_path / "b.txt"))
    (tmp_path / "phan_tan.json").write_text(json.dumps(PHAN_TAN), encoding="utf-8")
    with pytest.raises(ValueError):
        install(tmp_path / "b.txt", tmp_path / "phan_tan.json", tmp_path / "models")
    assert not (tmp_path / "models").exists()


@pytest.mark.parametrize("damage", ["sha256", "booster_changed", "no_sidecar", "columns", "schema", "dispersion", "no_booster"])
def test_damaged_artifact_is_unavailable_not_an_error(tiny, tmp_path, use, damage):
    p = tmp_path / tiny.name
    js = p.with_suffix(".json")
    p.write_bytes(tiny.read_bytes())
    side = json.loads(tiny.with_suffix(".json").read_text(encoding="utf-8"))
    if damage == "sha256":
        side["sha256"] = "0" * 64
    elif damage == "booster_changed":
        p.write_bytes(tiny.read_bytes() + b"\n")  # booster vẫn nạp được bằng LightGBM nhưng không còn là tệp đã ghi sha256
    elif damage == "columns":
        side["columns"] = GBM_COLUMNS[::-1]
    elif damage == "schema":
        side["schema_version"] = "sku24h.lgbm.v0"
    elif damage == "dispersion":
        del side["dispersion"]["mean7"]
    elif damage == "no_booster":
        p.unlink()
    if damage != "no_sidecar":
        js.write_text(json.dumps(side), encoding="utf-8")
    with pytest.raises(Exception):
        LgbmModel.load(p)
    c = use(lgbm=p)
    r = _one(c, "lgbm_nb")
    assert r["status"] == "ok" and r["method"] == "mean7" and r["fallback_reason"] == "lgbm_unavailable"
    assert r["model"]["lgbm_loaded"] is False and r["shadow"]["lgbm_nb"] is None and r["shadow"]["mean7_nb"]["distribution"] == "nb2"
    assert c.get("/health").json()["sku24h_methods"] == ["mean7"]


# ---- endpoint ----
def test_endpoint_lgbm_nb_contract(tiny, use):
    r = _one(use(lgbm=tiny), "lgbm_nb")
    mu = float(LgbmModel.load(tiny).predict(_x())[0])
    al = float(np.exp(-0.3 - 0.5 * np.log(mu)))
    assert r["status"] == "ok" and r["method"] == "lgbm_nb" and "fallback_reason" not in r
    assert r["expected"] == pytest.approx(mu, rel=1e-12) and r["dispersion"] == pytest.approx(al, rel=1e-12) and r["distribution"] == "nb2"
    assert [r["p10"], r["p50"], r["p90"]] == [float(nbinom.ppf(q, 1 / al, (1 / al) / (1 / al + mu))) for q in (0.1, 0.5, 0.9)]
    assert r["p10"] <= r["p50"] <= r["p90"]
    sh = r["shadow"]
    assert set(sh) == {"mean7", "poisson", "mean7_nb", "lgbm_nb"} and sh["poisson"] is None
    assert all(set(sh[k]) == DIST for k in ("mean7", "mean7_nb", "lgbm_nb")) and sh["lgbm_nb"] == {k: r[k] for k in DIST}
    mu7 = (sum(H28[-7:]) + 0.5) / 7
    assert sh["mean7"]["expected"] == sh["mean7_nb"]["expected"] == pytest.approx(mu7)
    assert sh["mean7"]["distribution"] == "poisson" and sh["mean7"]["dispersion"] == 0.0
    assert sh["mean7_nb"]["distribution"] == "nb2" and sh["mean7_nb"]["dispersion"] == pytest.approx(np.exp(-0.1 - 0.4 * np.log(mu7)))  # số của tệp đi kèm
    assert r["model"]["lgbm_loaded"] is True and r["model"]["poisson_loaded"] is False and r["model"]["id"] == "sku24h"


def test_bundled_release_is_the_auto_forecast(use):
    pytest.importorskip("lightgbm")
    path = Path(__file__).resolve().parents[1] / "models/sku24h_lgbm_hm.txt"
    assert hashlib.sha256(path.with_suffix(".json").read_bytes()).hexdigest() == "2dbbb46b33b7a9565288db515ff5e1caa30c1a7e67ec2e5d678bc58e0f562ad7"
    client = use(lgbm=path)
    r = _one(client, "auto", [0] * 7, 0)
    assert r["method"] == "lgbm_nb" and r["requested_method"] == "auto"
    assert r["model_version"] == "hm_x22_last_walk_f0" and r["distribution"] == "nb2"
    assert r["model_sha256"] == "730fc26c9c1357ed34653c1a870802236ccae3e551b0830ac37f9b4507c23e10"
    assert r["expected"] == pytest.approx(0.014986333348110665, abs=1e-12)
    assert r["dispersion"] == pytest.approx(0.24253659839174654)
    assert _one(client, "lgbm_nb")["dispersion"] == r["dispersion"]
    assert _one(client, "auto", [0.5] * 7)["error"] == "history_invalid"


def test_explicit_mean7_poisson_keep_their_numbers(tiny, pois_path, use):
    pm = PoissonModel.load(pois_path)
    mus = {"mean7": (sum(H28[-7:]) + 0.5) / 7, "poisson": float(pm.predict(np.array([[row_features(np.array(H28, float), 5)[c] for c in COLUMNS]]))[0])}
    for lgbm in (None, tiny):
        c = use(lgbm=lgbm, poisson=pois_path)
        for method, chosen in (("mean7", "mean7"), ("poisson", "poisson")):
            r = _one(c, method)
            assert r["method"] == chosen and "fallback_reason" not in r and r["expected"] == mus[chosen]
            assert [r["p10"], r["p50"], r["p90"]] == [float(poisson.ppf(q, mus[chosen])) for q in (0.1, 0.5, 0.9)]
            assert r["distribution"] == "poisson" and r["dispersion"] == 0.0
            assert r["shadow"]["poisson"]["expected"] == mus["poisson"] and r["model"]["poisson_loaded"] is True and r["model"]["evidence"] == ("test" if chosen == "poisson" else "mean7_smoothed.v1")
            assert (r["shadow"]["lgbm_nb"] is not None) == (lgbm is not None) == r["model"]["lgbm_loaded"]


def test_lgbm_nb_falls_back_to_mean7_when_model_is_absent(use):
    c = use()
    r = _one(c, "lgbm_nb")
    assert r["status"] == "ok" and r["method"] == "mean7" and r["fallback_reason"] == "lgbm_unavailable"
    assert {k: r[k] for k in DIST} == r["shadow"]["mean7"] and r["distribution"] == "poisson"  # lùi như poisson: Mean7 với khoảng Poisson
    assert r["shadow"]["lgbm_nb"] is None and r["model"]["lgbm_loaded"] is False
    nb = r["shadow"]["mean7_nb"]  # vẫn có nhờ dispersion_hm.json
    assert nb["distribution"] == "nb2" and nb["dispersion"] == pytest.approx(float(alpha_of(DEFAULT_DISPERSION["mean7"], nb["expected"])))
    assert _one(c, "lgbm_nb", history=[1, 2, 3])["status"] == "insufficient_history"
    assert _one(c, "poisson")["fallback_reason"] == "poisson_unavailable"
    assert c.post("/forecast/skus", json={"cutoff": "x", "method": "lgbm", "items": []}).status_code == 422


@pytest.mark.parametrize("bad", ["raises", "nan", "negative"])
def test_broken_lgbm_never_turns_an_item_into_an_error(tiny, use, bad):
    class Broken:
        def predict(self, X):
            if bad == "raises":
                raise RuntimeError("hỏng")
            return np.array([np.nan if bad == "nan" else -1.0])
    c = use(lgbm=tiny)
    m = LgbmModel.load(tiny)
    m.booster = Broken()
    serve24._state.update(lgbm=m, lgbm_tried=True)
    for method in ("auto", "lgbm_nb"):
        r = _one(c, method)
        assert r["status"] == "ok" and r["method"] == "mean7" and r["shadow"]["lgbm_nb"] is None and r["shadow"]["mean7_nb"] is not None
        assert r["fallback_reason"] == "lgbm_unavailable" and r["model_version"] == "mean7_smoothed.v1"
        assert "model_sha256" not in r


@pytest.mark.parametrize("mu", [0.5 / 7, 0.5, 2.0, 5.0, 20.0, 80.0])
def test_nb_quantiles_monotone_and_wider_than_poisson(mu):
    for par in DEFAULT_DISPERSION.values():
        nb, po = nb_quantiles(np.array([mu]), float(alpha_of(par, mu))), quantiles(np.array([mu]))
        assert nb[0.1][0] <= nb[0.5][0] <= nb[0.9][0]
        assert nb[0.1][0] <= po[0.1][0] and nb[0.9][0] >= po[0.9][0]
        if mu >= 5:
            assert nb[0.9][0] - nb[0.1][0] > po[0.9][0] - po[0.1][0]


def test_endpoint_nb_interval_wider_than_poisson_for_the_same_mean(tiny, use):
    for c in (use(), use(lgbm=tiny)):
        for v in (0.0, 1.0, 6.0, 40.0):
            sh = _one(c, "auto", history=[v] * 28)["shadow"]
            a, b = sh["mean7_nb"], sh["mean7"]
            assert a["expected"] == b["expected"] and a["p10"] <= a["p50"] <= a["p90"] and a["p10"] <= b["p10"] and a["p90"] >= b["p90"]
            assert v < 6 or a["p90"] - a["p10"] > b["p90"] - b["p10"]


def test_health_lists_sku24h_methods(tiny, pois_path, use):
    assert use().get("/health").json()["sku24h_methods"] == ["mean7"]
    assert use(lgbm=tiny).get("/health").json()["sku24h_methods"] == ["mean7", "lgbm_nb"]
    assert use(poisson=pois_path).get("/health").json()["sku24h_methods"] == ["mean7", "poisson"]
    h = use(lgbm=tiny, poisson=pois_path).get("/health").json()
    assert h["sku24h_methods"] == ["mean7", "poisson", "lgbm_nb"]
    assert h["methods"][:3] == ["auto", "ses", "naive"] and {"status", "model", "horizon_days", "lstm_error"} <= set(h)  # khóa cũ giữ nguyên


def test_default_dispersion_file_has_mean7_and_poisson():
    d = json.loads(DEFAULT_DISPERSION_PATH.read_text(encoding="utf-8"))
    assert DEFAULT_DISPERSION == d["dispersion"] and set(d["dispersion"]) == {"mean7", "poisson"}
    assert d["meta"]["from"].endswith("phan_tan.json") and len(d["meta"]["from_sha256"]) == 64


# ---- trùng số với nghiên cứu ai01 (chỉ chạy khi máy có thư mục nghiên cứu) ----
RESEARCH = Path(os.environ.get("AI01_RESEARCH", Path(__file__).resolve().parents[4] / "ml-forecasting" / "ai01"))
NEEDED = [RESEARCH / "a2_train.py"] + [RESEARCH / "out" / n for n in ("hm_panel.npz", "hm_pred_test.npz", "hm_models/lgbm.txt", "hm_models/phan_tan.json")]


@pytest.mark.skipif(not all(p.exists() for p in NEEDED), reason="không có thư mục nghiên cứu ai01 (đặt AI01_RESEARCH)")
def test_matches_research_features_and_test_predictions(tmp_path, use, monkeypatch):
    out, rng = RESEARCH / "out", np.random.default_rng(20261219)
    pt = json.loads((out / "hm_models" / "phan_tan.json").read_text(encoding="utf-8"))
    assert DEFAULT_DISPERSION == {"mean7": pt["disp"]["tb7"][pt["form"]["tb7"]], "poisson": pt["disp"]["pois"][pt["form"]["pois"]]}
    z, p = np.load(out / "hm_panel.npz", allow_pickle=False), np.load(out / "hm_pred_test.npz")
    Q, first, wd, sim, days = z["Y"].sum(1), z["first"], z["weekday"], np.nonzero(z["in_sim"])[0], p["days"]
    window = lambda i, t: Q[i, max(first[i], t - 28):t]

    # 1) đặc trưng một dòng == features() theo lô của nghiên cứu, một nửa mẫu là SKU mới (n < 28)
    monkeypatch.setattr(sys, "dont_write_bytecode", True)  # không ghi gì vào thư mục nghiên cứu
    spec = importlib.util.spec_from_file_location("ai01_a2_train", RESEARCH / "a2_train.py")
    A = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(A)
    assert GBM_COLUMNS == A.GBM_COLS
    rows, d2 = rng.choice(len(Q), 200, replace=False), np.arange(7, Q.shape[1])
    f, ok = A.features(Q[rows].astype(np.float32), first[rows], wd, d2)
    ii, jj = np.nonzero(ok)
    young = d2[jj] - first[rows][ii] < 28
    for k in np.concatenate([rng.choice(np.flatnonzero(young), 1500, replace=False), rng.choice(np.flatnonzero(~young), 1500, replace=False)]):
        g = gbm_features(window(rows[ii[k]], d2[jj[k]]), int(wd[d2[jj[k]]]))
        assert all(abs(g[c] - f[c][ii[k], jj[k]]) < 1e-12 for c in GBM_COLUMNS), (rows[ii[k]], d2[jj[k]])

    # 2) endpoint với artifact H&M cài vào thư mục tạm == dự báo test đã lưu (float32) của nghiên cứu
    c = use(lgbm=install(out / "hm_models" / "lgbm.txt", out / "hm_models" / "phan_tan.json", tmp_path / "models"))
    ri, dj = np.nonzero(days[None, :] - first[sim][:, None] >= 7)
    pick, got = rng.choice(len(ri), 3000, replace=False), []
    for a in range(0, len(pick), 500):
        items = [{"key": str(k), "history": window(sim[ri[k]], days[dj[k]]).tolist(), "weekday": int(wd[days[dj[k]]])} for k in pick[a:a + 500]]
        for r in c.post("/forecast/skus", json={"cutoff": "x", "method": "lgbm_nb", "items": items}).json()["results"]:
            assert r["status"] == "ok" and r["method"] == "lgbm_nb"
            got.append([r["expected"], r["dispersion"], r["shadow"]["mean7_nb"]["expected"], r["shadow"]["mean7_nb"]["dispersion"]])
    got = np.array(got)
    for col, name in enumerate(("mu_lgbm_nb", "al_lgbm_nb", "mu_tb7_nb", "al_tb7_nb")):
        ref = p[name][ri[pick], dj[pick]].astype(float)
        diff = np.abs(got[:, col] - ref)
        assert diff.max() < 1e-5 and (diff / ref).max() < 1e-6, (name, diff.max())
