"""Reservation Lock: phát hiện sóng đơn (livestream) và session lock có ngân sách/TTL. Chỉ chia lại ATS giữa các kênh, không tạo tồn."""
from .detectors import ForestDetector, PoissonDetector, RuleDetector, alarm_flags, windows  # noqa: F401
from .session import Lock, LockManager, allocate  # noqa: F401
from .stream import simulate_stream  # noqa: F401
