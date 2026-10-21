"""Chạy thật dịch vụ qua TestClient: SKU bán đều, SKU thưa, SKU mới, kèm và không kèm ngữ cảnh cửa hàng."""
import json, sys, pathlib
from datetime import date, timedelta
sys.path.insert(0, str(pathlib.Path(__file__).parent))
from fastapi.testclient import TestClient
import serve

end = date(2026, 10, 20)
def days(n, f):
    return [{"date": str(end - timedelta(days=n - 1 - i)), "qty": f(i)} for i in range(n)]
series = [
    {"sku": "FAST-1", "daily": days(200, lambda i: 8 + (i % 7))},            # bán đều, nhiều
    {"sku": "SLOW-1", "daily": days(200, lambda i: 1 if i % 9 == 0 else 0)},  # thưa, ít
    {"sku": "NEW-1", "daily": days(20, lambda i: 3)},                          # quá mới
    {"sku": "DEAD-1", "daily": days(200, lambda i: 4 if i < 60 else 0)},       # ngừng bán >91 ngày
]
shop = [{"date": str(end - timedelta(days=199 - i)), "qty": 5000 + 10 * (i % 7)} for i in range(200)]
with TestClient(serve.app) as c:
    print("health", c.get("/health").json())
    r = c.post("/forecast", json={"series": series}).json()
    print(json.dumps(r, indent=1, ensure_ascii=False))
    r2 = c.post("/forecast", json={"series": series, "shop_daily_totals": shop, "catalog_prices": [100000, 250000, 990000]}).json()
    print("with context degraded:", r2["degraded_features"], [(f["sku"], f["method"], round(f["expected_units"], 1)) for f in r2["forecasts"]])
    r3 = c.post("/forecast", json={"series": series, "horizon_days": 14}).json()
    print("14d:", [(f["sku"], round(f["expected_units"], 1)) for f in r3["forecasts"]], r3["scaled_to_horizon"])
    print("bad:", c.post("/forecast", json={"series": [{"sku": "X", "daily": [{"date": "2026-10-01", "qty": -3}]}]}).status_code)
