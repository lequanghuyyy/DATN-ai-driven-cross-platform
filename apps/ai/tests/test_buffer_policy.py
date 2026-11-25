"""Kiểm thử policy Dynamic Safety Buffer: biên, dữ liệu cũ, SKU mới, dự báo không hợp lệ, so khớp scipy."""
import math

import numpy as np
import pytest
from scipy.stats import nbinom

from buffer.policy import Config, Forecast, apply, nb_quantile, propose

FC = Forecast(expected_units=700.0, horizon_days=7.0, method="ses", age_s=3600.0)      # 100 đơn vị/ngày
ON = dict(sync_delay_s=3600.0, now_s=1000.0, penalty_ratio=30.0)


def test_nb_quantile_matches_scipy():
    rng = np.random.default_rng(0)
    for _ in range(200):
        mean, k, p = float(rng.uniform(0.001, 50)), float(rng.choice([0.5, 1, 2, 4, 10])), float(rng.choice([0.5, 0.9, 0.95, 0.99]))
        assert nb_quantile(p, mean, k) == int(nbinom.ppf(p, k, k / (k + mean)))


def test_default_is_zero_when_sync_fast_or_penalty_low():
    assert propose(100, 0, FC, sync_delay_s=900, now_s=0, penalty_ratio=100).source == "disabled"
    r = propose(100, 0, FC, sync_delay_s=3600, now_s=0, penalty_ratio=3)
    assert r.source == "disabled" and r.buffer_units == 0


def test_dynamic_buffer_positive_for_hot_sku_and_within_cap():
    p = propose(100, 10, FC, **ON)
    assert p.source == "dynamic" and 0 < p.buffer_units <= 90 and p.cap_units == 90
    assert propose(3, 0, FC, **ON).buffer_units <= 3                                # chặn ở on_hand - reserved
    assert propose(100, 100, FC, **ON).buffer_units == 0 and propose(100, 150, FC, **ON).source == "no_stock"
    assert propose(0, 0, FC, **ON).source == "no_stock"


def test_buffer_monotone_in_forecast_rate_and_percentile():
    lo = propose(10_000, 0, Forecast(70.0, 7, "ses", 0), **ON).buffer_units
    hi = propose(10_000, 0, Forecast(7000.0, 7, "ses", 0), **ON).buffer_units
    assert hi > lo >= 0
    a = propose(10_000, 0, FC, cfg=Config(p=0.90), **ON).buffer_units
    b = propose(10_000, 0, FC, cfg=Config(p=0.99), **ON).buffer_units
    assert b >= a


def test_new_sku_stale_or_invalid_forecast_gives_zero_not_a_guess():
    assert propose(100, 0, None, **ON).source == "no_forecast"
    assert propose(100, 0, Forecast(700, 7, "ses", age_s=3 * 86400), **ON).source == "forecast_stale"
    for bad in (Forecast(float("nan"), 7, "ses", 0), Forecast(-1, 7, "ses", 0), Forecast(10, 0, "ses", 0), Forecast(10, 7, "magic", 0), Forecast(10, 7, "ses", -5)):
        r = propose(100, 0, bad, **ON)
        assert r.source == "forecast_invalid" and r.buffer_units == 0


@pytest.mark.parametrize("on_hand,reserved", [(-1, 0), (5, -1), (5.5, 0), ("5", 0), (True, 0)])
def test_bad_stock_inputs_are_rejected(on_hand, reserved):
    assert propose(on_hand, reserved, FC, **ON).source == "bad_input"


def test_bad_sync_delay_is_rejected():
    for d in (0.0, -5.0, float("inf"), float("nan")):
        assert propose(100, 0, FC, sync_delay_s=d, now_s=0, penalty_ratio=30).source == "bad_input"


def test_proposal_expires_and_is_not_applied_after_validity():
    p = propose(100, 0, FC, **ON)
    assert apply(p, ON["now_s"] + 10) == p.buffer_units and apply(p, p.valid_until_s) == 0 and apply(p, p.valid_until_s + 1) == 0


def test_buffer_never_exceeds_cap_for_random_inputs():
    rng = np.random.default_rng(1)
    for _ in range(500):
        oh, rs = int(rng.integers(0, 300)), int(rng.integers(0, 300))
        f = Forecast(float(rng.uniform(0, 5000)), float(rng.choice([1, 7, 14])), "ses", float(rng.uniform(0, 1e5)))
        r = propose(oh, rs, f, sync_delay_s=float(rng.uniform(1, 20000)), now_s=0, penalty_ratio=float(rng.uniform(1, 60)))
        assert 0 <= r.buffer_units <= max(oh - rs, 0) and math.isfinite(r.valid_until_s)
