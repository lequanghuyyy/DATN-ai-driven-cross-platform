"""AI-02: từ dự báo tổng của một SKU đến đề xuất chuyển quota giữa các kênh (TASK T05).

Không có cơ sở dữ liệu, không có đồng hồ, không có cách ghi tồn: nhận số, trả đề xuất. Bản Go
(`apps/api/internal/modules/ai/sku_transfer.go`) làm cùng phép tính và được đối chiếu bằng các ca trong
`tests/test_sku24h_allocate.py` và `sku_transfer_test.go`.

Giả định thực nghiệm: tổng ~ Poisson(μ), mỗi lượt gán cho kênh theo tỷ trọng cố định, nên D_i ~ Poisson(μ·w_i).
"""
from __future__ import annotations

from dataclasses import dataclass, field

import numpy as np
from scipy.stats import poisson

STRATEGY = "sku_rw_24h_v1"
HALF_LIFE_DAYS = 7.0
SMOOTH = 0.5
LOOKBACK = 28
MIN_COMMON_PERIODS = 7
# SKU mới: dưới 28 kỳ đủ dữ liệu thì dự báo vẫn hiện nhưng chỉ để tham khảo, không đề xuất chuyển quota.
# Căn cứ: thí nghiệm SKU mới trên H&M (results/sku24h/report.json, new_sku) cho điểm log âm ~4,0 ở 7–27 ngày đầu
# so với ~1,3 từ ngày thứ 28. Đây là ngưỡng thăm dò, khóa trước khi chạy trên shop thật.
MIN_PERIODS_FOR_TRANSFER = 28
GAIN_TOL = 1e-10

# Mã lý do không chuyển
KEEP_BELOW_THRESHOLD = "keep_below_threshold"
KEEP_NO_FEASIBLE_PAIR = "keep_no_feasible_pair"
BLOCK_SINGLE_LISTING = "single_listing"
BLOCK_NO_BUDGET = "no_budget"
BLOCK_INSUFFICIENT_HISTORY = "insufficient_history"
BLOCK_NO_SALES_EVIDENCE = "no_sales_evidence"
BLOCK_UNHEALTHY = "channel_alarm"
BLOCK_SCOPE_MISMATCH = "forecast_scope_mismatch"
BLOCK_NEW_SKU = "new_sku_reference_only"
BLOCK_SCOPE_TOO_LARGE = "scope_too_large"
MAX_LISTINGS = 4  # bản đầu chuyển quota giữa 2–4 listing, không tự bỏ bớt listing để vừa phạm vi


@dataclass(frozen=True)
class Channel:
    id: str                       # listing id; dùng để phá hòa theo thứ tự tăng dần
    quota: int
    daily: list[float] | None     # số bán 28 kỳ gần nhất, cũ → mới; None = chưa biết (không có bằng chứng)
    healthy: bool = True          # False khi kênh ở trạng thái alarm hoặc mất quyền ghi
    cap: int | None = None        # trần quota của kênh (None = không giới hạn)


@dataclass(frozen=True)
class Limits:
    max_units: int = 2
    min_keep_source: int = 1
    threshold: float = 0.25


@dataclass
class Decision:
    action: str                   # transfer | keep_current | blocked
    reason: str | None
    mu: float
    weights: dict[str, float] = field(default_factory=dict)
    lam: dict[str, float] = field(default_factory=dict)
    source: str | None = None
    dest: str | None = None
    units: int = 0
    gain: float = 0.0
    best_gain: float = 0.0
    threshold: float = 0.0
    risk_before: dict[str, float] = field(default_factory=dict)
    risk_after: dict[str, float] = field(default_factory=dict)
    periods_used: int = 0
    strategy: str = STRATEGY


def sales_shares(channels: list[Channel]) -> tuple[dict[str, float] | None, int, str | None]:
    """Tỷ trọng bán RW chưa điều chỉnh sức khỏe. Trả (tỷ trọng, số kỳ dùng, lý do nếu không tính được)."""
    series = []
    for c in channels:
        if c.daily is None:
            return None, 0, BLOCK_INSUFFICIENT_HISTORY
        series.append(np.asarray(c.daily, dtype=float)[-LOOKBACK:])
    n = min(len(s) for s in series)
    if n < MIN_COMMON_PERIODS:
        return None, n, BLOCK_INSUFFICIENT_HISTORY
    series = [s[-n:] for s in series]
    age = np.arange(n - 1, -1, -1, dtype=float)       # ngày gần nhất tuổi 0, không nén khi thiếu ngày
    decay = 2.0 ** (-age / HALF_LIFE_DAYS)
    s = np.array([SMOOTH + float((x * decay).sum()) for x in series])
    if sum(float(x.sum()) for x in series) == 0:       # chỉ có số 0: làm trơn không phải bằng chứng
        return None, n, BLOCK_NO_SALES_EVIDENCE
    w = s / s.sum()
    return {c.id: float(wi) for c, wi in zip(channels, w)}, n, None


def served(lam: float, q: int) -> float:
    """U(q) = E[min(D, q)] = Σ_{k=1..q} P(D ≥ k)."""
    if q <= 0:
        return 0.0
    k = np.arange(1, q + 1)
    return float(poisson.sf(k - 1, lam).sum())


def short_risk(lam: float, q: int) -> float:
    """P(D > q): xác suất thiếu ít nhất một chiếc."""
    return float(poisson.sf(q, lam))


def _served_table(lam: float, qmax: int) -> np.ndarray:
    """U(0..qmax) trong một lần gọi scipy: U(q) = Σ_{k=1..q} P(D ≥ k)."""
    if qmax <= 0:
        return np.zeros(1)
    k = np.arange(1, qmax + 1)
    return np.concatenate(([0.0], np.cumsum(poisson.sf(k - 1, lam))))


def best_transfer(quota: dict[str, int], lam: dict[str, float], caps: dict[str, int | None], lim: Limits):
    """Duyệt mọi (nguồn, đích, n). Trả (gain tốt nhất, nguồn, đích, n) hoặc None nếu không có cặp khả thi."""
    ids = sorted(quota)
    qmax = max(quota.values()) + lim.max_units
    U = {i: _served_table(lam[i], qmax) for i in ids}
    best = None
    for a in ids:
        room = quota[a] - lim.min_keep_source
        for b in ids:
            if a == b:
                continue
            nmax = min(lim.max_units, room)
            if caps.get(b) is not None:
                nmax = min(nmax, caps[b] - quota[b])
            for n in range(1, nmax + 1):
                g = float(U[a][quota[a] - n] + U[b][quota[b] + n] - U[a][quota[a]] - U[b][quota[b]])
                # hòa (trong GAIN_TOL): n nhỏ hơn, rồi nguồn, rồi đích tăng dần (duyệt theo thứ tự nên chỉ cần > tuyệt đối)
                if best is None or g > best[0] + GAIN_TOL or (abs(g - best[0]) <= GAIN_TOL and (n, a, b) < (best[3], best[1], best[2])):
                    best = (g, a, b, n)
    return best


def decide(mu: float, channels: list[Channel], online_budget: int, lim: Limits = Limits()) -> Decision:
    """Một quyết định cho một SKU và một kỳ: chuyển đúng một cặp, giữ nguyên, hoặc bị chặn kèm lý do."""
    d = Decision("blocked", None, float(mu), threshold=lim.threshold)
    if len(channels) < 2:
        d.reason = BLOCK_SINGLE_LISTING
        return d
    if len(channels) > MAX_LISTINGS:
        d.reason = BLOCK_SCOPE_TOO_LARGE
        return d
    if online_budget <= 0 or sum(c.quota for c in channels) <= 0:
        d.reason = BLOCK_NO_BUDGET
        return d
    if any(not c.healthy for c in channels):
        d.reason = BLOCK_UNHEALTHY            # không tự bỏ bớt kênh để đủ điều kiện
        return d
    w, used, why = sales_shares(channels)
    d.periods_used = used
    if w is None:
        d.reason = why
        return d
    if used < MIN_PERIODS_FOR_TRANSFER:
        d.action, d.reason = "keep_current", BLOCK_NEW_SKU
        d.weights = w
        d.lam = {k: mu * v for k, v in w.items()}
        return d
    d.weights = w
    d.lam = {k: mu * v for k, v in w.items()}
    quota = {c.id: c.quota for c in channels}
    d.risk_before = {k: short_risk(d.lam[k], quota[k]) for k in quota}
    bt = best_transfer(quota, d.lam, {c.id: c.cap for c in channels}, lim)
    if bt is None:
        d.action, d.reason = "keep_current", KEEP_NO_FEASIBLE_PAIR
        return d
    gain, a, b, n = bt
    d.best_gain = gain
    if gain > lim.threshold + GAIN_TOL:
        d.action, d.source, d.dest, d.units, d.gain = "transfer", a, b, n, gain
        after = dict(quota)
        after[a] -= n
        after[b] += n
        d.risk_after = {k: short_risk(d.lam[k], after[k]) for k in after}
    else:
        d.action, d.reason = "keep_current", KEEP_BELOW_THRESHOLD
    return d


def brute_force(quota: dict[str, int], lam: dict[str, float], caps: dict[str, int | None], lim: Limits):
    """Đối chứng độc lập: liệt kê mọi vector quota mới chỉ khác quota cũ ở đúng hai kênh, tổng không đổi."""
    ids = sorted(quota)
    base = sum(served(lam[i], quota[i]) for i in ids)
    best = None
    for a in ids:
        for b in ids:
            if a == b:
                continue
            for n in range(1, lim.max_units + 1):
                if quota[a] - n < lim.min_keep_source:
                    continue
                if caps.get(b) is not None and quota[b] + n > caps[b]:
                    continue
                new = dict(quota)
                new[a] -= n
                new[b] += n
                g = sum(served(lam[i], new[i]) for i in ids) - base
                key = (round(-g / GAIN_TOL), n, a, b)
                if best is None or key < best[0]:
                    best = (key, g, a, b, n)
    return None if best is None else (best[1], best[2], best[3], best[4])
