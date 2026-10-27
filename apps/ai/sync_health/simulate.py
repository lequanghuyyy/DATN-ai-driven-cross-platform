"""Bộ sinh log đồng bộ MÔ PHỎNG cho Sync Health Monitor (xem docs/ai/sync-health-monitor/PROTOCOL.md).

Mỗi lần gọi `simulate_day` tạo một ngày của một kênh: các cửa sổ 60 giây với 10 đặc trưng, nhãn từng cửa sổ và danh sách sự kiện lỗi/âm tính khó.
Độ trễ đẩy bình thường lấy từ log thật của harness (lognormal, xem hằng số). Lỗi và đợt đơn tăng đột biến do bộ sinh tạo ra: nhãn "lỗi" là nhãn do mã gán.
"""
from __future__ import annotations

import numpy as np

from .schema import FEATURES, MAX_SECONDS, WINDOW_SECONDS

DAY = 86400
CYCLE = 5                      # giây giữa hai chu kỳ đồng bộ
ROLL = 5                       # số cửa sổ 60 giây gộp lại (cửa sổ trượt 5 phút) cho các tỉ lệ và độ trễ
N_LISTINGS = 40
LAT_MU, LAT_SIGMA = 5.484, 1.026   # ln(ms), từ evidence/experiments/*/polling-attempts.jsonl (142 lần thành công)
P_FAIL0, P_SKIP = 0.003, 0.13      # lỗi nền (giả định); tỉ lệ bỏ qua "snapshot bị thay thế" (21/165 trong log thật)
FAULT_KINDS = ("outage", "latency", "stuck", "drift", "storm", "partial")
DURATION = {"outage": (120, 600), "latency": (180, 900), "stuck": (120, 600), "drift": (300, 1200), "storm": (180, 600), "partial": (300, 1200)}
SUBTLE_KINDS = ("drift", "partial", "storm")          # cùng latency nhẹ (<6x) tạo nhóm "lỗi tinh tế"


def _place(rng, durations, taken, gap=300):
    """Đặt các khoảng không chồng nhau (cách nhau >= gap giây) trong một ngày."""
    out = []
    for d in durations:
        for _ in range(200):
            s = int(rng.integers(600, DAY - d - 600))
            if all(s + d + gap < a or s > b + gap for a, b in taken):
                taken.append((s, s + d))
                out.append((s, s + d))
                break
        else:
            out.append(None)
    return out


def simulate_day(seed: int, orders_per_min: float = 12.0, n_faults: int | None = None, contaminate: bool = True,
                 clean: bool = False) -> dict:
    """clean=True: ngày hoàn toàn bình thường (không lỗi, không âm tính khó) — dùng để hiệu chuẩn ngưỡng."""
    rng = np.random.default_rng(seed)
    n_cyc = DAY // CYCLE
    p_fail = np.full(n_cyc, P_FAIL0)
    lat_mult = np.ones(n_cyc)
    att_mult = np.ones(n_cyc)
    stuck = np.zeros(n_cyc, bool)
    p_mis = np.zeros(n_cyc)
    order_mult = np.ones(n_cyc)
    events = []
    if not clean:
        taken: list = []
        nf = int(rng.integers(3, 7)) if n_faults is None else n_faults
        if not contaminate:
            nf = 0
        kinds = list(rng.choice(FAULT_KINDS, nf))
        spans = _place(rng, [int(rng.integers(*DURATION[k])) for k in kinds], taken)
        n_sg = int(rng.integers(1, 4))
        n_dp = int(rng.integers(0, 3))
        sg = _place(rng, [int(rng.integers(300, 1200)) for _ in range(n_sg)], taken)
        dp = _place(rng, [int(rng.integers(20, 46)) for _ in range(n_dp)], taken)
        for kind, sp in zip(kinds, spans):
            if sp is None:
                continue
            a, b = sp[0] // CYCLE, sp[1] // CYCLE
            sev = None
            if kind == "outage":
                p_fail[a:b] = 1.0
            elif kind == "latency":
                sev = float(rng.uniform(3, 15)); lat_mult[a:b] = sev
            elif kind == "stuck":
                stuck[a:b] = True
            elif kind == "drift":
                sev = float(rng.uniform(0.05, 0.40)); p_mis[a:b] = sev
            elif kind == "storm":
                sev = float(rng.uniform(0.3, 0.7)); att_mult[a:b] = 4.0; p_fail[a:b] = sev
            elif kind == "partial":
                sev = float(rng.uniform(0.15, 0.50)); p_fail[a:b] = sev
            events.append({"kind": kind, "start": sp[0], "end": sp[1], "severity": sev})
        for sp in sg:
            if sp is None:
                continue
            a, b = sp[0] // CYCLE, sp[1] // CYCLE
            order_mult[a:b] = float(rng.uniform(5, 15)); lat_mult[a:b] *= float(rng.uniform(1.2, 1.5))
            events.append({"kind": "surge", "start": sp[0], "end": sp[1], "severity": None})
        for sp in dp:
            if sp is None:
                continue
            a, b = sp[0] // CYCLE, max(sp[1] // CYCLE, sp[0] // CYCLE + 1)
            stuck[a:b] = True
            events.append({"kind": "deploy", "start": sp[0], "end": sp[1], "severity": None})
    t = np.arange(n_cyc) * CYCLE
    rate = orders_per_min / 60.0 * (1 + 0.6 * np.sin(2 * np.pi * (t / DAY - 0.3))) * order_mult      # đơn/giây
    n_win = DAY // WINDOW_SECONDS
    cyc_per_win = WINDOW_SECONDS // CYCLE
    raw = {k: np.zeros(n_win) for k in ('att', 'skip', 'fail', 'succ', 'mism', 'retry', 'streak', 'stale', 'qage', 'pend')}
    lat_by_win: list = []
    pend, oldest, last_progress, streak = 0, None, 0.0, 0
    for w in range(n_win):
        att = skip = fail = succ = mism = retry = 0
        lats = []
        wstreak = 0
        for c in range(w * cyc_per_win, (w + 1) * cyc_per_win):
            tc = c * CYCLE
            n_ord = rng.poisson(rate[c] * CYCLE)
            new = 0
            if n_ord > 0 and pend < N_LISTINGS:
                new = int(rng.binomial(N_LISTINGS - pend, 1 - (1 - 1 / N_LISTINGS) ** n_ord))
                pend += new
                if oldest is None and pend > 0:
                    oldest = tc
            attempts = 0 if (stuck[c] or pend == 0) else int(round(pend * att_mult[c]))
            if attempts > 0:
                sk = int(rng.binomial(attempts, P_SKIP))
                eff = attempts - sk
                fl = int(rng.binomial(eff, p_fail[c])) if eff > 0 else 0
                ok = eff - fl
                ms = int(rng.binomial(ok, p_mis[c])) if (ok > 0 and p_mis[c] > 0) else 0
                good = ok - ms
                if ok > 0:
                    lats.append(rng.lognormal(LAT_MU, LAT_SIGMA, ok) * lat_mult[c])
                att += attempts; skip += sk; fail += fl; succ += ok; mism += ms
                retry += max(attempts - new, 0)
                if fl > 0 and good == 0:
                    streak += 1
                    wstreak = max(wstreak, streak)
                elif good > 0:
                    streak = 0
                if good > 0:
                    pend = max(pend - good, 0)
                    last_progress = tc
            else:
                if pend == 0:
                    last_progress = tc
            if pend == 0:
                oldest = None
                last_progress = tc
        t_end = (w + 1) * WINDOW_SECONDS
        for k, v in (("att", att), ("skip", skip), ("fail", fail), ("succ", succ), ("mism", mism), ("retry", retry), ("streak", wstreak),
                     ("stale", min(t_end - last_progress, MAX_SECONDS)), ("qage", 0.0 if oldest is None else min(t_end - oldest, MAX_SECONDS)), ("pend", pend)):
            raw[k][w] = v
        lat_by_win.append(np.concatenate(lats) if lats else np.empty(0))
    X = np.full((n_win, len(FEATURES)), np.nan)
    for w in range(n_win):                                   # đặc trưng gộp ROLL cửa sổ gần nhất (giảm nhiễu do mỗi cửa sổ chỉ có vài lần đẩy)
        lo = max(0, w - ROLL + 1)
        sm = lambda k: raw[k][lo:w + 1].sum()
        lat = np.concatenate(lat_by_win[lo:w + 1])
        att_, skip_, succ_ = sm("att"), sm("skip"), sm("succ")
        X[w] = [sm("fail") / max(att_ - skip_, 1), skip_ / max(att_, 1), sm("retry") / max(att_, 1),
                lat.mean() if lat.size else np.nan, np.percentile(lat, 95) if lat.size else np.nan,
                sm("mism") / max(succ_, 1), raw["stale"][w], raw["qage"][w], raw["streak"][lo:w + 1].max(), raw["pend"][w]]
    labels = np.array(["normal"] * n_win, dtype=object)
    for ev in events:
        a, b = ev["start"], ev["end"]
        for w in range(a // WINDOW_SECONDS, min((b - 1) // WINDOW_SECONDS, n_win - 1) + 1):
            overlap = min(b, (w + 1) * WINDOW_SECONDS) - max(a, w * WINDOW_SECONDS)
            if overlap >= 30 and (labels[w] == "normal" or ev["kind"] in FAULT_KINDS):
                labels[w] = ev["kind"]
    for ev in events:
        ev["w_start"] = ev["start"] // WINDOW_SECONDS
        ev["w_end"] = min((ev["end"] - 1) // WINDOW_SECONDS, n_win - 1)
    return {"seed": seed, "X": X, "labels": labels, "events": events, "orders_per_min": orders_per_min}
