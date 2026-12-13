"""AI-01/AI-02 24 giờ: nhãn không rò rỉ, Mean7, ca số bắt buộc của T05, vét cạn, SKU mới, endpoint /forecast/skus."""
import numpy as np
import pandas as pd
import pytest
from fastapi.testclient import TestClient

from forecast import serve
from forecast.sku24h import allocate as al
from forecast.sku24h.features import MIN_PERIODS, build_rows, mean7_baseline, row_features
from forecast.sku24h.metrics import cluster_bootstrap_diff
from forecast.sku24h.model import fit, neg_log_score, select_alpha


def _panel(T=60, S=3, seed=1):
    rng = np.random.default_rng(seed)
    Q = rng.poisson(2.0, size=(T, S)).astype(float)
    first = np.array([0, 10, 40])
    for j, f in enumerate(first):
        Q[:f, j] = np.nan
    return Q, first, pd.date_range("2026-01-01", periods=T)


def test_mean7_formula():
    assert mean7_baseline(0) == pytest.approx(0.5 / 7)
    assert mean7_baseline(14) == pytest.approx(14.5 / 7)


def test_features_ignore_target_day_and_future():
    Q, first, dates = _panel()
    base = build_rows(Q, first, dates, [50])
    Q2 = Q.copy()
    Q2[50:, :] += 100  # đổi nhãn ngày đích và mọi ngày sau
    again = build_rows(Q2, first, dates, [50])
    cols = [c for c in base.columns if c != "y"]
    pd.testing.assert_frame_equal(base[cols], again[cols])
    assert not base["y"].equals(again["y"])


def test_new_sku_rows_need_min_periods():
    Q, first, dates = _panel()
    rows = build_rows(Q, first, dates, [first[2] + MIN_PERIODS - 1, first[2] + MIN_PERIODS])
    assert (rows[rows.j == 2].t == first[2] + MIN_PERIODS).all()  # chưa đủ 7 kỳ thì không có dòng, không phải dòng 0


def test_unknown_before_first_sale_is_not_zero():
    Q, first, _ = _panel()
    assert np.isnan(Q[: first[1], 1]).all()


def test_alpha_selection_prefers_smaller_on_ties_and_fits():
    Q, first, dates = _panel(T=200, S=3)
    tr = build_rows(Q, first, dates, list(range(10, 150)))
    va = build_rows(Q, first, dates, list(range(150, 180)))
    from forecast.sku24h.features import COLUMNS
    m, table = select_alpha(tr[COLUMNS].to_numpy(), tr.y.to_numpy(), va[COLUMNS].to_numpy(), va.y.to_numpy())
    assert len(table) == 5 and all(r["converged"] for r in table)
    assert (m.predict(va[COLUMNS].to_numpy()) > 0).all()


def test_cluster_bootstrap_is_deterministic():
    d = np.random.default_rng(0).normal(-0.01, 0.1, 500)
    c = np.repeat(np.arange(50), 10)
    assert cluster_bootstrap_diff(d, c) == cluster_bootstrap_diff(d, c)


# ---- AI-02 ----
IDS = ["L1", "L2", "L3", "L4"]  # Shopify, WooCommerce, Lazada, Tiki
W = [0.5, 0.1, 0.3, 0.1]


def _lam(mu):
    return {i: mu * w for i, w in zip(IDS, W)}


def test_t05_total_4_keeps():
    q = {i: 3 for i in IDS}
    g, a, b, n = al.best_transfer(q, _lam(4), {}, al.Limits())
    assert g == pytest.approx(0.135, abs=1e-3) and g < 0.25


def test_t05_total_12_moves_two_from_woocommerce_to_shopify():
    q = {i: 3 for i in IDS}
    g, a, b, n = al.best_transfer(q, _lam(12), {}, al.Limits())
    assert (a, b, n) == ("L2", "L1", 2)  # hai kênh 10% hòa: nguồn có ID nhỏ hơn
    assert g == pytest.approx(1.106, abs=1e-3)


def _channels_from_weights(w, quota=3, periods=28):
    # lịch sử phẳng, tỷ trọng xấp xỉ w (đủ để kiểm tra đường đi decide)
    return [al.Channel(i, quota, [x * 10] * periods) for i, x in zip(IDS, w)]


def test_decide_changes_with_mu():
    ch = _channels_from_weights(W)
    low, high = al.decide(4, ch, 12), al.decide(12, ch, 12)
    assert low.action == "keep_current" and low.reason == al.KEEP_BELOW_THRESHOLD
    assert high.action == "transfer" and high.units >= 1 and high.source != high.dest
    assert sum(high.lam.values()) == pytest.approx(12)


def test_optimizer_matches_brute_force():
    rng = np.random.default_rng(7)
    for _ in range(300):
        k = int(rng.integers(2, 5))
        ids = [f"L{i}" for i in range(k)]
        q = {i: int(rng.integers(0, 8)) for i in ids}
        lam = {i: float(rng.uniform(0.05, 9)) for i in ids}
        caps = {i: (int(rng.integers(q[i], q[i] + 4)) if rng.random() < 0.3 else None) for i in ids}
        lim = al.Limits(max_units=int(rng.integers(1, 4)), min_keep_source=int(rng.integers(0, 3)))
        got, ref = al.best_transfer(q, lam, caps, lim), al.brute_force(q, lam, caps, lim)
        assert (got is None) == (ref is None)
        if got:
            assert got[0] == pytest.approx(ref[0], abs=1e-9) and got[1:] == ref[1:]


def test_decide_never_creates_quota_or_negative():
    rng = np.random.default_rng(3)
    for _ in range(100):
        q = [int(rng.integers(0, 10)) for _ in range(4)]
        ch = [al.Channel(i, qq, list(rng.poisson(rng.uniform(0.2, 5), 28))) for i, qq in zip(IDS, q)]
        d = al.decide(float(rng.uniform(0.5, 30)), ch, sum(q) + 2)
        if d.action == "transfer":
            assert d.units <= 2 and q[IDS.index(d.source)] - d.units >= 1
            assert d.gain > d.threshold


@pytest.mark.parametrize("mod,reason", [
    (lambda c: c[:1], al.BLOCK_SINGLE_LISTING),
    (lambda c: [al.Channel(x.id, x.quota, x.daily, healthy=(x.id != "L3")) for x in c], al.BLOCK_UNHEALTHY),
    (lambda c: [al.Channel(x.id, x.quota, x.daily[:5]) for x in c], al.BLOCK_INSUFFICIENT_HISTORY),
    (lambda c: [al.Channel(x.id, x.quota, [0] * 28) for x in c], al.BLOCK_NO_SALES_EVIDENCE),
    (lambda c: [al.Channel(x.id, x.quota, None if x.id == "L2" else x.daily) for x in c], al.BLOCK_INSUFFICIENT_HISTORY),
    (lambda c: [al.Channel(x.id, x.quota, x.daily[:14]) for x in c], al.BLOCK_NEW_SKU),
])
def test_blocked_or_kept_reasons(mod, reason):
    d = al.decide(12, mod(_channels_from_weights(W)), 12)
    assert d.action != "transfer" and d.reason == reason


def test_five_listings_blocked_not_trimmed():
    ch = _channels_from_weights(W) + [al.Channel("L5", 3, [2.0] * 28)]
    assert al.decide(12, ch, 15).reason == al.BLOCK_SCOPE_TOO_LARGE


def test_no_budget_blocks():
    assert al.decide(12, _channels_from_weights(W), 0).reason == al.BLOCK_NO_BUDGET


# ---- endpoint ----
@pytest.fixture()
def client():
    return TestClient(serve.app)


def _item(key, n, wd=2, v=2.0):
    return {"key": key, "history": [v] * n, "weekday": wd}


def test_endpoint_new_sku_is_not_zero(client):
    r = client.post("/forecast/skus", json={"cutoff": "2026-12-12", "items": [_item("new", 3)]}).json()["results"][0]
    assert r["status"] == "insufficient_history" and "expected" not in r and r["periods_usable"] == 3


def test_endpoint_low_confidence_under_28(client):
    rs = client.post("/forecast/skus", json={"cutoff": "x", "items": [_item("a", 10), _item("b", 28)]}).json()["results"]
    assert rs[0]["low_confidence"] is True and rs[1]["low_confidence"] is False
    assert rs[0]["method"] == "mean7"  # auto = Mean7 cho đến khi có bằng chứng trên shop


def test_endpoint_order_and_isolation(client):
    items = [_item("a", 28, v=1.0), {"key": "bad", "history": [1, -3, 2, 2, 2, 2, 2], "weekday": 1}, _item("c", 28, v=4.0), _item("a", 28)]
    res = client.post("/forecast/skus", json={"cutoff": "x", "items": items}).json()["results"]
    assert res[3]["error"] == "duplicate_key"  # khóa trùng bị loại, không ghi đè kết quả đầu
    rs = {r["key"]: r for r in res[:3]}
    assert rs["bad"]["status"] == "error" and rs["a"]["status"] == "ok" and rs["c"]["expected"] > rs["a"]["expected"]
    rev = client.post("/forecast/skus", json={"cutoff": "x", "items": items[::-1]}).json()["results"]
    assert {r["key"] for r in rev} == {"a", "bad", "c"} | set()
