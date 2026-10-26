"""Vòng đời session lock và cách chia ATS khi có lock (đặc tả ở docs/ai/reservation-lock/SESSION_SPEC.md).

Lock KHÔNG tạo tồn: nó chỉ đổi cách chia ATS giữa các kênh. ATS_total = on_hand - reserved - safety_buffer; hold lấy từ ATS_total, nên
tổng hạn ngạch đăng cho các kênh luôn <= ATS_total (không cộng trùng với reserved hoặc buffer, không làm ATS hiệu dụng âm).
"""
from __future__ import annotations

from dataclasses import dataclass

ATS_FRACTION = 0.9          # ngân sách giữ tối đa 90% ATS lúc mở
TTL_S = 900                 # 15 phút
EXT_S = 300                 # mỗi lần gia hạn 5 phút
MAX_EXT = 3
RELEASE_FACTOR = 2.0        # tốc độ <= 2x nền được coi là hết sóng
QUIET_S = 240               # yên lặng liên tục 4 phút thì nhả
ACTIVE, RELEASED, EXPIRED = "active", "released", "expired"


@dataclass
class Lock:
    variant: int
    channel: str
    opened_at: float
    budget: int
    ttl_s: float = TTL_S
    state: str = ACTIVE
    extensions: int = 0
    quiet_since: float | None = None
    closed_at: float | None = None
    reason: str | None = None

    @property
    def expires_at(self) -> float:
        return self.opened_at + self.ttl_s + self.extensions * EXT_S

    def hold(self, ats_total: int) -> int:
        """Số đơn vị đang giữ: không vượt ngân sách và không vượt ATS_total hiện tại (tồn giảm thì hold co lại)."""
        return min(self.budget, max(int(ats_total), 0)) if self.state == ACTIVE else 0


def allocate(ats_total: int, weights: dict[str, int], lock: Lock | None = None) -> dict[str, int]:
    """Chia ATS_total cho các kênh. Không lock: largest remainder theo trọng số (giống syncing.QuotaPolicy). Có lock: hold về kênh có sóng,
    phần còn lại chia theo trọng số cho mọi kênh (kể cả kênh có sóng). Tổng luôn bằng ats_total (không lớn hơn)."""
    ats_total = max(int(ats_total), 0)
    hold = lock.hold(ats_total) if lock is not None else 0
    rest = ats_total - hold
    total_w = sum(weights.values())
    out = {c: 0 for c in weights}
    if total_w > 0 and rest > 0:
        base = {c: rest * w // total_w for c, w in weights.items()}
        left = rest - sum(base.values())
        for c in sorted(weights, key=lambda c: (-(rest * weights[c] % total_w), c))[:left]:
            base[c] += 1
        out = base
    if lock is not None and hold > 0 and lock.channel in out:
        out[lock.channel] += hold
    return out


class LockManager:
    """Tối đa một lock đang hoạt động cho mỗi biến thể."""

    def __init__(self):
        self.locks: dict[int, Lock] = {}
        self.history: list[Lock] = []

    def active(self, variant: int) -> Lock | None:
        lk = self.locks.get(variant)
        return lk if lk is not None and lk.state == ACTIVE else None

    def open(self, variant: int, channel: str, now: float, ats_total: int) -> Lock | None:
        if self.active(variant) is not None:
            return None
        budget = int(ATS_FRACTION * max(int(ats_total), 0))
        if budget < 1:
            return None
        lk = Lock(variant, channel, now, budget)
        self.locks[variant] = lk
        self.history.append(lk)
        return lk

    def release(self, variant: int, now: float, reason: str = "manual") -> None:
        lk = self.active(variant)
        if lk is not None:
            lk.state, lk.closed_at, lk.reason = RELEASED, now, reason

    def tick(self, variant: int, now: float, rate: float, base_rate: float) -> None:
        """rate: đơn/giây quan sát (trung bình 2 phút); base_rate: tốc độ nền dự kiến từ dự báo."""
        lk = self.active(variant)
        if lk is None:
            return
        high = rate > RELEASE_FACTOR * base_rate + 1.0 / 120.0               # trên nền hơn 2 lần và hơn 1 đơn mỗi 2 phút
        if not high:
            lk.quiet_since = now if lk.quiet_since is None else lk.quiet_since
            if now - lk.quiet_since >= QUIET_S:
                lk.state, lk.closed_at, lk.reason = RELEASED, now, "quiet"
                return
        else:
            lk.quiet_since = None
        if now >= lk.expires_at:
            if high and lk.extensions < MAX_EXT:
                lk.extensions += 1
            else:
                lk.state, lk.closed_at, lk.reason = EXPIRED, now, "ttl"
