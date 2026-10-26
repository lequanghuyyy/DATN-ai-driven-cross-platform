"""Policy Dynamic Safety Buffer (bản tham chiếu để cài lại trong Go; xem docs/ai/buffer/RESULTS.md).

Từ dự báo nhu cầu và độ trễ đồng bộ, đề xuất một lượng buffer. Đây là ĐỀ XUẤT: giá trị áp dụng và thời hạn hiệu lực được tách riêng
(`apply`), dự báo hỏng hoặc quá cũ luôn cho buffer 0, và buffer không bao giờ vượt `on_hand - reserved`.

Quy tắc rút ra từ EX03 (mô phỏng): bán quá tồn do độ trễ đồng bộ rất hiếm, nên buffer mặc định là 0. Buffer động chỉ được bật khi đồng bộ chậm
(>= 60 phút) VÀ phạt bán quá tồn rất cao (>= 25 lần giá trị một đơn bán hụt); khi đó buffer = phân vị p của nhu cầu NGOÀI KÊNH (POS, điều chỉnh tay)
trong cửa sổ độ trễ, theo phân phối nhị thức âm. Buffer cố định hoặc theo % tồn không được cung cấp vì EX03 cho thấy chúng làm mất đơn gấp 4-5 lần.
"""
from __future__ import annotations

import math
from dataclasses import dataclass

UNITS_PER_ORDER = 1.1
ALLOWED_METHODS = {"ses", "tsb", "ma91", "glm", "lgb", "ens", "ensemble", "prior", "v2", "lstm", "ses_fallback"}


@dataclass(frozen=True)
class Config:
    p: float = 0.90                      # phân vị nhu cầu cần phủ
    window_multiple: float = 1.0         # cửa sổ = bội số của độ trễ đồng bộ
    dispersion_k: float = 4.0            # độ phân tán nhị thức âm shop giả định
    out_of_channel_share: float = 0.30   # tỉ lệ nhu cầu không đi qua kênh (POS...) mà hạn ngạch kênh không che được
    min_sync_delay_s: float = 3600.0     # chỉ bật khi đồng bộ chậm
    min_penalty_ratio: float = 25.0      # và phạt bán quá tồn / giá trị một đơn bán hụt đủ cao
    forecast_max_age_s: float = 2 * 86400
    validity_s: float = 3600.0           # đề xuất hết hiệu lực sau 1 giờ (phải tính lại)


@dataclass(frozen=True)
class Forecast:
    expected_units: float                # tổng nhu cầu kỳ dự báo
    horizon_days: float
    method: str
    age_s: float                         # tuổi của dự báo


@dataclass(frozen=True)
class Proposal:
    buffer_units: int
    cap_units: int
    source: str                          # dynamic | disabled | no_forecast | forecast_invalid | forecast_stale | no_stock | bad_input
    reason: str
    valid_until_s: float
    mean_units: float | None = None


def nb_quantile(p: float, mean: float, k: float) -> int:
    """Phân vị p của nhị thức âm với trung bình `mean` và tham số phân tán k (số nguyên nhỏ nhất có CDF >= p)."""
    if not (0.0 < p < 1.0) or not math.isfinite(mean) or mean < 0 or k <= 0:
        raise ValueError("tham số không hợp lệ")
    if mean < 1e-12:
        return 0
    q = mean / (k + mean)
    pmf = (k / (k + mean)) ** k
    cdf, n = pmf, 0
    while cdf < p and n < 100000:
        pmf *= (n + k) / (n + 1) * q
        n += 1
        cdf += pmf
    return n


def propose(on_hand: int, reserved: int, forecast: Forecast | None, sync_delay_s: float, now_s: float, penalty_ratio: float = 3.0,
            cfg: Config = Config()) -> Proposal:
    until = now_s + cfg.validity_s
    ints = isinstance(on_hand, int) and isinstance(reserved, int) and not isinstance(on_hand, bool) and not isinstance(reserved, bool)
    if not ints or on_hand < 0 or reserved < 0 or not math.isfinite(now_s):
        return Proposal(0, 0, "bad_input", "on_hand/reserved phải là số nguyên không âm", until)
    cap = max(on_hand - reserved, 0)
    if cap == 0:
        return Proposal(0, 0, "no_stock", "không còn tồn khả dụng", until)
    if forecast is None:
        return Proposal(0, cap, "no_forecast", "chưa có dự báo (SKU mới hoặc dịch vụ không phản hồi)", until)
    if (not all(math.isfinite(x) for x in (forecast.expected_units, forecast.horizon_days, forecast.age_s)) or forecast.expected_units < 0
            or forecast.horizon_days <= 0 or forecast.age_s < 0 or forecast.method not in ALLOWED_METHODS):
        return Proposal(0, cap, "forecast_invalid", "dự báo không hợp lệ", until)
    if forecast.age_s > cfg.forecast_max_age_s:
        return Proposal(0, cap, "forecast_stale", "dự báo quá cũ", until)
    if not math.isfinite(sync_delay_s) or sync_delay_s <= 0:
        return Proposal(0, cap, "bad_input", "độ trễ đồng bộ không hợp lệ", until)
    if sync_delay_s < cfg.min_sync_delay_s or penalty_ratio < cfg.min_penalty_ratio:
        return Proposal(0, cap, "disabled", "EX03: đồng bộ nhanh hoặc phạt thấp thì buffer chỉ làm mất đơn; mặc định 0", until)
    window = cfg.window_multiple * sync_delay_s
    mean_units = forecast.expected_units / forecast.horizon_days / 86400.0 * cfg.out_of_channel_share * window
    buf = math.ceil(nb_quantile(cfg.p, mean_units / UNITS_PER_ORDER, cfg.dispersion_k) * UNITS_PER_ORDER)
    buf = max(0, min(buf, cap))
    return Proposal(buf, cap, "dynamic", f"phân vị {cfg.p:.0%} nhu cầu ngoài kênh trong {window / 60:.0f} phút", until, mean_units)


def apply(proposal: Proposal, now_s: float) -> int:
    """Giá trị buffer thực sự áp dụng: đề xuất hết hạn không được áp dụng (về 0)."""
    return proposal.buffer_units if now_s < proposal.valid_until_s else 0
