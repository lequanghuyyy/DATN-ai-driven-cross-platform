"""Mô phỏng giá trị của session lock trên một biến thể có sóng livestream (PROTOCOL.md, phần B).

Hai kênh A, B có hạn ngạch bằng nhau (QuotaPolicy mặc định); POS bán thẳng từ kho gốc. Mỗi kênh đồng bộ lại hạn ngạch mỗi 15 giây
từ ATS hiện tại; giữa hai lần đồng bộ kênh nhận đơn đến hết hạn ngạch mà không hỏi kho gốc.
"""
from __future__ import annotations

import numpy as np

from .session import LockManager, allocate

SYNC_S = 15
WEIGHTS = {"A": 1, "B": 1}
CH_NAMES = ["A", "B", "POS"]


def run_policy(arr_t, arr_ch, base_rate, stock0, policy, open_times, burst_start, burst_end, phases, sync_s=SYNC_S):
    """policy: 'fixed' | 'oracle' | 'lock'. open_times: các thời điểm (giây) mà bộ phát hiện báo cho biến thể này (dùng khi policy='lock')."""
    mgr = LockManager()
    onhand = int(stock0)
    pub, acc = {"A": 0, "B": 0}, {"A": 0, "B": 0}
    by_sec: dict[int, list[int]] = {}
    for t, c in zip(arr_t.tolist(), arr_ch.tolist()):
        by_sec.setdefault(int(t), []).append(c)
    open_times = sorted(open_times)
    oi = 0
    sold = {"A": 0, "B": 0, "POS": 0}
    lost = {"A": 0, "B": 0}
    over = opens = false_opens = 0
    oracle_done = False
    horizon = 10800
    for t in range(horizon):
        if policy != "fixed" and t % 10 == 0:
            c120 = np.searchsorted(arr_t, t, "right") - np.searchsorted(arr_t, t - 120, "right")
            mgr.tick(0, t, c120 / 120.0, base_rate)
            want = False
            if policy == "oracle":
                if not oracle_done and t >= burst_start:
                    want, oracle_done, ch = True, True, "A"
            else:
                while oi < len(open_times) and open_times[oi] <= t:
                    want, oi = True, oi + 1
                if want:
                    lo = np.searchsorted(arr_t, t - 120, "left")
                    hi = np.searchsorted(arr_t, t, "right")
                    cnt = np.bincount(arr_ch[lo:hi], minlength=3)[:2]
                    ch = "A" if cnt[0] >= cnt[1] else "B"
            if want and mgr.open(0, ch, t, onhand) is not None:
                opens += 1
                if not (burst_start - 60 <= t <= burst_end + 120):
                    false_opens += 1
        for ci, nm in enumerate(("A", "B")):
            if (t - phases[ci]) % sync_s == 0:
                q = allocate(onhand, WEIGHTS, mgr.active(0))
                pub[nm], acc[nm] = q[nm], 0
        for c in by_sec.get(t, ()):
            if c == 2:
                if onhand >= 1:
                    onhand -= 1; sold["POS"] += 1
                continue
            nm = CH_NAMES[c]
            if 1 <= pub[nm] - acc[nm]:
                acc[nm] += 1
                if onhand >= 1:
                    onhand -= 1; sold[nm] += 1
                else:
                    over += 1
            elif onhand >= 1:
                lost[nm] += 1
    return {"sold": sum(sold.values()), "sold_A": sold["A"], "sold_B": sold["B"], "lost_A": lost["A"], "lost_B": lost["B"], "oversell": over,
            "leftover": onhand, "opens": opens, "false_opens": false_opens}
