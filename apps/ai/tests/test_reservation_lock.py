"""Kiểm thử Reservation Lock: chia ATS có lock, vòng đời session, bất biến, bộ sinh và bộ phát hiện."""
import numpy as np
import pytest

from reservation_lock import LockManager, PoissonDetector, alarm_flags, allocate, simulate_stream, windows
from reservation_lock.session import ACTIVE, ATS_FRACTION, EXPIRED, EXT_S, MAX_EXT, QUIET_S, RELEASED, TTL_S, Lock


def test_allocate_without_lock_is_largest_remainder_and_sums_to_ats():
    assert allocate(5, {"A": 3, "B": 2}) == {"A": 3, "B": 2}
    assert sum(allocate(1, {"A": 1, "B": 1}).values()) == 1
    assert allocate(0, {"A": 1, "B": 1}) == {"A": 0, "B": 0}
    assert allocate(-3, {"A": 1, "B": 1}) == {"A": 0, "B": 0}


def test_allocate_with_lock_gives_hold_to_session_channel_and_never_exceeds_ats():
    lk = Lock(variant=1, channel="A", opened_at=0, budget=9)
    q = allocate(10, {"A": 1, "B": 1}, lk)
    assert q == {"A": 10, "B": 0}        # hold 9 về A; 1 đơn vị còn lại chia đều, hoà thì kênh đứng trước theo tên được 1


def test_hold_shrinks_with_stock_and_is_zero_when_closed():
    lk = Lock(variant=1, channel="A", opened_at=0, budget=9)
    assert lk.hold(100) == 9 and lk.hold(4) == 4 and lk.hold(0) == 0 and lk.hold(-5) == 0
    lk.state = RELEASED
    assert lk.hold(100) == 0


def test_open_budget_is_ninety_percent_of_ats_and_needs_at_least_one_unit():
    m = LockManager()
    assert m.open(1, "A", 0, 1) is None                                    # floor(0,9) = 0
    lk = m.open(1, "A", 0, 100)
    assert lk.budget == int(ATS_FRACTION * 100) == 90
    assert m.open(1, "B", 5, 100) is None                                  # đã có lock cho biến thể này
    assert m.open(2, "A", 5, 100) is not None


def test_quiet_period_releases_and_ttl_expires_when_burst_has_ended_or_extension_limit_reached():
    m = LockManager()
    m.open(1, "A", 0, 100)
    base = 1.0 / 3600
    m.tick(1, 10, 0.0, base)                                               # yên lặng bắt đầu
    m.tick(1, 10 + QUIET_S - 1, 0.0, base)
    assert m.active(1) is not None
    m.tick(1, 10 + QUIET_S, 0.0, base)
    assert m.locks[1].state == RELEASED and m.locks[1].reason == "quiet"
    m2 = LockManager(); m2.open(1, "A", 0, 100)
    t = TTL_S
    for k in range(MAX_EXT):                                               # sóng còn: gia hạn tới tối đa
        m2.tick(1, t, 1.0, base)
        assert m2.locks[1].extensions == k + 1
        t += EXT_S
    m2.tick(1, t, 1.0, base)
    assert m2.locks[1].state == EXPIRED and m2.locks[1].reason == "ttl"


def test_closed_lock_ignores_further_ticks_and_allows_reopen():
    m = LockManager()
    m.open(1, "A", 0, 100)
    m.release(1, 5, "manual")
    m.release(1, 6, "again")                                               # lặp lại không đổi gì
    assert m.locks[1].closed_at == 5 and m.locks[1].reason == "manual"
    m.tick(1, 9999, 5.0, 0.0)
    assert m.locks[1].state == RELEASED
    assert m.open(1, "B", 10, 50) is not None and len(m.history) == 2


def test_random_operation_sequences_keep_invariants():
    rng = np.random.default_rng(0)
    for _ in range(300):
        m = LockManager()
        ats = int(rng.integers(0, 200))
        weights = {"A": int(rng.integers(1, 6)), "B": int(rng.integers(1, 6)), "C": int(rng.integers(1, 6))}
        now = 0.0
        for _step in range(30):
            now += float(rng.integers(1, 400))
            op = rng.choice(["open", "tick", "release", "drain"])
            if op == "open":
                m.open(0, str(rng.choice(["A", "B", "C"])), now, ats)
            elif op == "tick":
                m.tick(0, now, float(rng.uniform(0, 0.1)), 0.001)
            elif op == "release":
                m.release(0, now)
            else:
                ats = max(ats - int(rng.integers(0, 40)), 0)
            lk = m.active(0)
            q = allocate(ats, weights, lk)
            assert sum(q.values()) == ats and all(v >= 0 for v in q.values())
            if lk is not None:
                assert lk.hold(ats) <= lk.budget and lk.hold(ats) <= ats and lk.state == ACTIVE
        assert all(l.state in (RELEASED, EXPIRED) or l is m.locks[0] for l in m.history)


def test_stream_is_reproducible_and_forced_livestream_has_one_event():
    a, b = simulate_stream(7), simulate_stream(7)
    assert np.array_equal(a["t"], b["t"]) and a["events"] == b["events"]
    f = simulate_stream(8, forced="livestream")
    assert [e["kind"] for e in f["events"]] == ["livestream"] and np.all(np.diff(f["t"]) >= 0)
    assert simulate_stream(9, clean=True)["events"] == []


def test_poisson_detector_flags_a_real_wave_and_ignores_a_blip():
    s = simulate_stream(11, clean=True)
    lam = s["lam_hat"].copy(); lam[:] = 1e-4
    s["lam_hat"] = lam
    base_t, base_v = s["t"], s["v"]
    wave = np.sort(np.random.default_rng(0).uniform(3000, 3600, 80))
    blip = np.array([5000.0, 5004.0, 5009.0, 5013.0])
    for name, extra, expect in (("wave", wave, True), ("blip", blip, False)):
        t = np.concatenate([base_t, extra]); v = np.concatenate([base_v, np.full(len(extra), 3)])
        o = np.argsort(t, kind="stable")
        s2 = dict(s, t=t[o], v=v[o], ch=np.zeros(len(t), int))
        X, meta = windows(s2)
        fl = alarm_flags(PoissonDetector().score(X, meta, s2), meta, PoissonDetector.threshold)
        hit = fl & (meta[:, 0] == 3)
        assert bool(hit.any()) is expect, name


def test_alarm_needs_two_adjacent_bins():
    meta = np.array([[1, 5, 60, 0, 0], [1, 7, 80, 0, 0], [1, 8, 90, 0, 0], [2, 8, 90, 0, 0]], float)
    out = alarm_flags(np.array([9.0, 9.0, 9.0, 9.0]), meta, 5.0)
    assert out.tolist() == [False, False, True, False]
