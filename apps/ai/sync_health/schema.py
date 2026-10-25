"""Hợp đồng đặc trưng của Sync Health Monitor và kiểm tra đầu vào."""
from __future__ import annotations

import math

SCHEMA_VERSION = "sync-health-features/v1"
WINDOW_SECONDS = 60
FEATURES = ["fail_rate", "skip_rate", "retry_share", "lat_mean_ms", "lat_p95_ms", "mismatch_rate",
            "staleness_s", "queue_age_s", "fail_streak", "pending_depth"]
RATE_FEATURES = {"fail_rate", "skip_rate", "retry_share", "mismatch_rate"}      # trong [0, 1]
LOG_FEATURES = ["lat_mean_ms", "lat_p95_ms", "staleness_s", "queue_age_s", "fail_streak", "pending_depth"]
MAX_SECONDS = 3600.0                                                             # staleness và tuổi hàng đợi chặn ở 1 giờ


class InvalidWindow(ValueError):
    pass


def validate(row: dict) -> dict:
    """Trả về hàng đã chuẩn hoá (float) hoặc ném InvalidWindow. NaN chỉ hợp lệ ở lat_* (cửa sổ không có lần đẩy thành công)."""
    out = {}
    for name in FEATURES:
        if name not in row:
            raise InvalidWindow(f"thiếu đặc trưng {name}")
        try:
            v = float(row[name])
        except (TypeError, ValueError) as e:
            raise InvalidWindow(f"{name} không phải số") from e
        if math.isnan(v):
            if not name.startswith("lat_"):
                raise InvalidWindow(f"{name} không được NaN")
        elif math.isinf(v) or v < 0:
            raise InvalidWindow(f"{name} phải hữu hạn và không âm")
        elif name in RATE_FEATURES and v > 1.0:
            raise InvalidWindow(f"{name} phải trong [0, 1]")
        out[name] = v if math.isnan(v) else min(v, MAX_SECONDS) if name in ("staleness_s", "queue_age_s") else v
    return out
