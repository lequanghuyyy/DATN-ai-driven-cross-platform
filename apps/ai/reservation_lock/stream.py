"""Luồng đơn MÔ PHỎNG cho Reservation Lock (xem docs/ai/reservation-lock/PROTOCOL.md).

Mỗi lần gọi tạo cửa sổ 3 giờ của cả shop (466 biến thể): đơn nền Poisson theo biến thể + sóng đơn (dương) + âm tính khó.
Kênh của đơn: A 40%, B 35%, POS 25%; sóng livestream chủ yếu rơi vào kênh A (một phiên chạy trên một nền tảng).
"""
from __future__ import annotations

import numpy as np

N_VAR = 466
WINDOW = 3 * 3600
CHAN_P = (0.40, 0.35, 0.25)
UNITS_PER_ORDER = 1.1


def _burst_times(rng, t0, kind, mult=1.0):
    """Thời điểm đơn của một sóng bằng làm mỏng Poisson; trả về (times, end)."""
    if kind == "livestream":
        ramp, peak, dur = rng.uniform(30, 60), mult * rng.uniform(3, 20) / 60.0, rng.uniform(300, 1500)
        end = t0 + dur + 300
        grid = np.sort(rng.uniform(t0, end, rng.poisson(peak * (end - t0))))
        x = grid - t0
        r = np.where(x < dur, peak * np.minimum(1.0, x / ramp), peak * np.exp(-(x - dur) / 60.0))
    else:                                                               # ramp: tăng chậm tới đỉnh thấp hơn
        rise, peak, hold = rng.uniform(600, 1200), rng.uniform(1, 6) / 60.0, 1200.0
        end = t0 + rise + hold
        grid = np.sort(rng.uniform(t0, end, rng.poisson(peak * (end - t0))))
        x = grid - t0
        r = peak * np.minimum(1.0, x / rise)
    keep = rng.random(len(grid)) < r / peak
    return grid[keep], end


def simulate_stream(seed: int, scale: float = 1.0, clean: bool = False, forced: str | None = None, peak_mult: float = 1.0) -> dict:
    """clean=True: chỉ đơn nền. forced='livestream': đúng một sóng livestream trên biến thể bán chạy vừa phải (dùng cho mô phỏng chính sách)."""
    rng = np.random.default_rng(seed)
    mu = scale * 0.3 * np.exp(1.3 * rng.standard_normal(N_VAR))         # đơn vị/ngày
    rate = mu / 86400.0 / UNITS_PER_ORDER                               # đơn/giây
    lam_hat = rate * np.exp(0.3 * rng.standard_normal(N_VAR))           # tốc độ nền dự kiến lấy từ dự báo (có nhiễu)
    ts, vs, ch, events = [], [], [], []
    n = rng.poisson(rate * WINDOW)
    for v in np.flatnonzero(n):
        ts.append(rng.uniform(0, WINDOW, n[v]))
        vs.append(np.full(n[v], v))
        ch.append(rng.choice(3, n[v], p=CHAN_P))
    if not clean:
        taken = []

        def free(t0, t1):
            return all(t1 + 600 < a or t0 > b + 600 for a, b in taken)

        if not forced:
            if rng.random() < 0.4:                                           # sale: toàn shop ×4, không tập trung
                dur = float(rng.uniform(1800, 3600))
                for _try in range(100):
                    t0 = float(rng.uniform(1800, WINDOW - dur - 600))
                    if free(t0, t0 + dur):
                        break
                else:
                    t0 = None
                if t0 is not None:
                    taken.append((t0, t0 + dur))
                    extra = rng.poisson(3 * rate * dur)
                    for v in np.flatnonzero(extra):
                        ts.append(rng.uniform(t0, t0 + dur, extra[v])); vs.append(np.full(extra[v], v)); ch.append(rng.choice(3, extra[v], p=CHAN_P))
                    events.append({"kind": "sale", "variants": list(range(N_VAR)), "start": t0, "end": t0 + dur})

        specs = []
        if forced:
            specs = [(forced, None)]
        else:
            specs = [(str(k), None) for k in rng.choice(["livestream", "ramp"], int(rng.integers(2, 6)), p=[0.7, 0.3])]
        used = set()
        for kind, _ in specs:
            for _try in range(100):
                t0 = float(rng.uniform(1800, WINDOW - 2700))
                nv = 1 if forced else int(rng.integers(1, 4))
                vars_ = [int(x) for x in rng.choice(np.setdiff1d(np.arange(N_VAR), list(used)), nv, replace=False)]
                tt, end = _burst_times(rng, t0, kind, peak_mult)
                if free(t0, end):
                    break
            else:
                continue
            taken.append((t0, end))
            for v in vars_:
                used.add(v)
                tt, _end = _burst_times(rng, t0, kind, peak_mult)
                ts.append(tt); vs.append(np.full(len(tt), v))
                p = (0.95, 0.03, 0.02) if kind == "livestream" else CHAN_P
                ch.append(rng.choice(3, len(tt), p=p))
            events.append({"kind": kind, "variants": vars_, "start": t0, "end": end})
        if not forced:
            for _ in range(int(rng.integers(1, 5))):                         # blip: 3-5 đơn trong 20 giây
                t0 = float(rng.uniform(900, WINDOW - 900))
                v = int(rng.integers(0, N_VAR)); k = int(rng.integers(3, 6))
                ts.append(rng.uniform(t0, t0 + 20, k)); vs.append(np.full(k, v)); ch.append(rng.choice(3, k, p=CHAN_P))
                events.append({"kind": "blip", "variants": [v], "start": t0, "end": t0 + 20})
    t = np.concatenate(ts) if ts else np.empty(0)
    v = np.concatenate(vs) if vs else np.empty(0, int)
    c = np.concatenate(ch) if ch else np.empty(0, int)
    o = np.argsort(t, kind="stable")
    return {"seed": seed, "t": t[o], "v": v[o].astype(int), "ch": c[o].astype(int), "rate": rate, "lam_hat": lam_hat, "events": events, "scale": scale}
