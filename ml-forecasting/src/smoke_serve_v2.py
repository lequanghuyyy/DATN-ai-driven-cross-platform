import json, sys, pathlib, time
from datetime import date, timedelta
sys.path.insert(0, str(pathlib.Path(__file__).parent))
from fastapi.testclient import TestClient
import serve_v2

end = date(2026, 10, 20)
days = lambda n, f: [{"date": str(end - timedelta(days=n - 1 - i)), "qty": f(i)} for i in range(n)]
series = [
    {"sku": "FAST-1", "daily": days(200, lambda i: 8 + (i % 7))},
    {"sku": "MID-1", "daily": days(200, lambda i: 3 if i % 4 == 0 else 0)},
    {"sku": "SLOW-1", "daily": days(200, lambda i: 1 if i % 9 == 0 else 0)},
    {"sku": "NEW-1", "daily": days(20, lambda i: 3)},
    {"sku": "DEAD-1", "daily": days(200, lambda i: 4 if i < 60 else 0)},
]
with TestClient(serve_v2.app) as c:
    print("health", c.get("/health").json())
    t = time.time(); r = c.post("/forecast", json={"series": series}).json(); print("latency", round(time.time() - t, 2), "s")
    for f in r["forecasts"]: print({k: (round(v, 2) if isinstance(v, float) else v) for k, v in f.items() if k != "rationale"})
    print("omitted", r["omitted"])
    r14 = c.post("/forecast", json={"series": series, "horizon_days": 14}).json()
    print("14d", [(f["sku"], round(f["expected_units"], 1)) for f in r14["forecasts"]])
    print("bad", c.post("/forecast", json={"series": [{"sku": "X", "daily": [{"date": "2026-10-01", "qty": -3}]}]}).status_code)
    big = [{"sku": f"S{i}", "daily": days(120, lambda j, i=i: (i + j) % 5)} for i in range(300)]
    t = time.time(); rb = c.post("/forecast", json={"series": big}).json(); print("300 SKU:", len(rb["forecasts"]), "forecasts,", round(time.time() - t, 2), "s")
