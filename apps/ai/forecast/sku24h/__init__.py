"""Dự báo tổng số chiếc của một SKU cho một kỳ 24 giờ (AI-01).

Khác với `forecast.serve` (mô hình tuần, chỉ nhân tỉ lệ khi đổi tầm nhìn): ở đây nhãn là số chiếc bán trong
đúng một ngày, đặc trưng chỉ lấy từ các ngày trước ngày đó, và đối chứng là Mean7 của OctoFlow.
"""
SCHEMA_VERSION = "sku24h.v1"
