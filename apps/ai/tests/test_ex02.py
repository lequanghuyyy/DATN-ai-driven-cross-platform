"""Kiểm thử EX02: chuỗi tuần, rò rỉ tương lai, ARIMA, LSTM nhỏ, thống kê tóm tắt."""
import numpy as np
import pytest

from forecast import ex02


def test_weekly_history_sums_and_active_mask():
    Q = np.zeros((40, 2))
    Q[:, 0] = 1.0                      # SKU 0 bán 1 đơn vị mỗi ngày từ ngày 0
    Q[20:, 1] = 2.0                    # SKU 1 bắt đầu bán từ ngày 20
    first = np.array([0, 20])
    hist, act = ex02.weekly_history(Q, first, t=34, weeks=4)
    assert hist.shape == (4, 2)
    assert hist[:, 0].tolist() == [7.0, 7.0, 7.0, 7.0]
    # tuần kết thúc ở ngày 13, 20, 27, 34: SKU 1 bán từ ngày 20 nên 0, 2 (chỉ ngày 20), 14, 14
    assert hist[:, 1].tolist() == [0.0, 2.0, 14.0, 14.0]
    assert act[:, 0].tolist() == [1, 1, 1, 1] and act[:, 1].tolist() == [0, 1, 1, 1]


def test_lstm_windows_target_is_next_week_and_no_future_leak():
    rng = np.random.default_rng(0)
    Q = rng.poisson(1.0, (200, 3)).astype(float)
    first = np.zeros(3, int)
    X, S, Y, idx = ex02.lstm_windows(Q, first, [120])
    assert X.shape == (len(Y), ex02.WEEKS, 3) and (S >= 1.0).all()
    t, j = idx[0]
    assert t == 120 and abs(Y[0] - Q[t + 1:t + 8, j].sum()) < 1e-6
    Q2 = Q.copy(); Q2[t + 1:, :] = 999.0                                    # đổi tương lai (sau ngày gốc) không được đổi đầu vào
    X2, S2, _, _ = ex02.lstm_windows(Q2, first, [120], with_target=False)
    assert np.array_equal(X, X2) and np.array_equal(S, S2)


def test_arima_falls_back_on_short_or_zero_and_is_non_negative():
    assert ex02.arima_one(np.array([1.0, 2.0, 3.0]), fallback=4.2) == 4.2
    assert ex02.arima_one(np.zeros(20), fallback=1.5) == 1.5
    y = np.array([3, 4, 5, 3, 4, 6, 5, 4, 3, 4, 5, 6, 4, 5, 4, 3], float)
    f = ex02.arima_one(y, fallback=0.0)
    assert np.isfinite(f) and f >= 0 and 1.0 < f < 10.0


def test_summarize_flags_a_clearly_better_method():
    rng = np.random.default_rng(1)
    draws = []
    for seed in range(30):
        base = 0.4 + 0.05 * rng.standard_normal()
        mk = lambda w: {"wape": w, "mae": 1.0, "rmse": 2.0, "bias": 0.0, "mape_pos": 0.5, "share_y_pos": 0.5, "ms_per_row": 0.1}
        draws.append({"seed": seed, "methods": {"ses": mk(base), "good": mk(base * 0.9), "same": mk(base)}})
    r = ex02.summarize(draws)
    assert r["good"]["better_than_ses"] is True and r["same"]["better_than_ses"] is False and r["ses"]["better_than_ses"] is False
    assert r["good"]["wins"] == 30


def test_lstm_trains_and_predicts_non_negative():
    pytest.importorskip("torch")
    rng = np.random.default_rng(0)
    Q = rng.poisson(2.0, (260, 40)).astype(float)
    first = np.zeros(40, int)
    Xtr, Str, Ytr, _ = ex02.lstm_windows(Q, first, range(100, 200, 3))
    Xva, Sva, Yva, _ = ex02.lstm_windows(Q, first, range(205, 250, 7))
    cfg = dict(ex02.LSTM_CFG, max_epochs=3, patience=2)
    model, info = ex02.train_lstm(Xtr, Str, Ytr, Xva, Sva, Yva, cfg=cfg, device="cpu", log=lambda *a: None)
    pred = ex02.lstm_predict(model, Xva, Sva)
    assert np.isfinite(info["val_wape"]) and info["epochs"] <= 3 and (pred >= 0).all() and pred.shape == Yva.shape


def test_train_seed_is_honoured_and_reproducible():
    torch = pytest.importorskip("torch")
    rng = np.random.default_rng(0)
    Q = rng.poisson(2.0, (260, 40)).astype(float)
    first = np.zeros(40, int)
    Xtr, Str, Ytr, _ = ex02.lstm_windows(Q, first, range(100, 200, 3))
    Xva, Sva, Yva, _ = ex02.lstm_windows(Q, first, range(205, 250, 7))

    def fit(seed):
        cfg = dict(ex02.LSTM_CFG, max_epochs=2, patience=2, seed=seed)
        m, _ = ex02.train_lstm(Xtr, Str, Ytr, Xva, Sva, Yva, cfg=cfg, device="cpu", log=lambda *a: None)
        return ex02.lstm_predict(m, Xva, Sva)

    a, b, a2 = fit(1), fit(2), fit(1)
    assert np.allclose(a, a2) and not np.allclose(a, b)
