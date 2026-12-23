"""Thăm dò AI-01 trên H&M 183 mã, đối chiếu kết quả ngoại tuyến và API Python.

Chạy bằng Python 3.12. Dùng đúng mã tại REF trong Git cục bộ, không đổi nhánh.
Không gọi backend, không ghi sàn, không mở M5. Kết quả JSON in ra stdout.
"""
import hashlib
import json
import os
import subprocess
import sys
from importlib.metadata import version
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest.mock import patch

import numpy as np
from fastapi import FastAPI
from fastapi.testclient import TestClient
from scipy.stats import poisson
from threadpoolctl import threadpool_limits

ROOT = Path(__file__).resolve().parents[3]
REF = "f863c06fd635435f56ab44bfe6c152964a35ea1b"
HM = ROOT / "octoflow_hm_products/octoflow_hm_products"
SHA = "bb87bef017dda9cd0b61e038bf5c557b224a984fccecc5651c59fa9f110818cc"
STOCKS = np.array([1, 2, 3, 5, 10, 12])


def load_source(folder):
    package = folder / "sku24h"
    package.mkdir()
    for name in ("__init__", "data", "features", "model", "metrics", "run_hm", "serve24"):
        spec = f"{REF}:apps/ai/forecast/sku24h/{name}.py"
        code = subprocess.check_output(["git", "show", spec], cwd=ROOT)
        (package / f"{name}.py").write_bytes(code)
    sys.path.insert(0, str(folder))


def check_api(panel, te, predictions, model_path):
    # Chỉ gắn router nghiên cứu vào ứng dụng FastAPI trong tiến trình thử nghiệm.
    from sku24h.serve24 import router
    app = FastAPI()
    app.include_router(router)
    max_error = {m: 0.0 for m in predictions}
    rows = 0
    with TestClient(app) as client:
        for t, batch in te.groupby("t"):
            day = panel.dates[t]
            items = []
            for j in batch.j:
                start = max(int(panel.first[j]), t - 28)
                items.append({"key": str(panel.skus[j]), "weekday": day.weekday(),
                              "history": panel.Q[start:t, j].tolist()})
            body = {"cutoff": str(day.date()), "items": items}
            for method in ("poisson", "mean7", "auto"):
                response = client.post("/forecast/skus", json={**body, "method": method})
                response.raise_for_status()
                result = response.json()["results"]
                by_key = {row["key"]: row for row in result}
                if len(result) != len(items) or set(by_key) != {x["key"] for x in items}:
                    raise ValueError("API trả thiếu, trùng hoặc sai SKU")
                actual = [by_key[item["key"]] for item in items]
                expected_method = "mean7" if method == "auto" else method
                if any(row["status"] != "ok" or row["method"] != expected_method or
                       not row["model"]["poisson_loaded"] or row.get("fallback_reason") for row in actual):
                    raise ValueError("Sai phương pháp thực thi hoặc chưa nạp mô hình")
                mu = np.array([row["expected"] for row in actual])
                target = predictions[expected_method][batch.index.to_numpy()]
                np.testing.assert_allclose(mu, target, rtol=0, atol=1e-9)
                if method != "auto":
                    max_error[method] = max(max_error[method], float(np.max(np.abs(mu - target))))
                for key, q in (("p10", .1), ("p50", .5), ("p90", .9)):
                    np.testing.assert_array_equal([r[key] for r in actual], poisson.ppf(q, target))
            rows += len(items)
    return {"sku_days_per_method": rows, "auto_selected": "mean7", "max_abs_error": max_error,
            "model_sha256": hashlib.sha256(model_path.read_bytes()).hexdigest()}


def run(model_path):
    from sku24h.data import load_hm
    from sku24h.features import build_rows, mean7_baseline
    from sku24h.metrics import cluster_bootstrap_diff
    from sku24h.model import select_alpha, neg_log_score
    from sku24h.run_hm import split, matrices

    panel = load_hm(HM)
    if panel.data_sha256 != SHA:
        raise ValueError("Không phải mẫu H&M 183 mã đã được đối chiếu")
    periods = split(panel)

    def rows(part):
        return build_rows(panel.Q, panel.first, panel.dates, periods[part]).reset_index(drop=True)

    tr, va = rows("train"), rows("val")
    model, _ = select_alpha(*matrices(tr), *matrices(va))
    model.meta = {"label": "exploratory", "ref": REF, "data_sha256": SHA}
    model.save(model_path)
    te = rows("test")
    x, y = matrices(te)
    predictions = {"poisson": model.predict(x), "mean7": mean7_baseline(te.sum7.to_numpy())}
    groups = panel.product[te.j.to_numpy()]
    report = {"label": "exploratory_hm183", "ref": REF, "data_sha256": SHA,
              "alpha": model.alpha, "sku_days": len(te), "skus": len(panel.skus),
              "packages": {n: version(n) for n in ("numpy", "scipy", "pandas", "scikit-learn",
                                                   "fastapi", "httpx", "starlette", "pydantic")}}
    losses = {}
    for name, mu in predictions.items():
        # Một trọng số như nhau cho mỗi mức S giả định, mỗi SKU-ngày chỉ có một điểm.
        probability = poisson.sf(STOCKS - 1, mu[:, None])
        hit = y[:, None] >= STOCKS
        brier = np.mean((probability - hit) ** 2, axis=1)
        losses[name] = {"nll": neg_log_score(y, mu), "brier": brier, "mae": np.abs(y - mu)}
        report[name] = {m: float(values.mean()) for m, values in losses[name].items()}
        report[name]["wape"] = float(np.sum(np.abs(y - mu)) / y.sum())
    report["poisson_minus_mean7"] = {
        m: cluster_bootstrap_diff(losses["poisson"][m] - losses["mean7"][m], groups)
        for m in losses["poisson"]
    }
    report["hypothetical_stocks"] = STOCKS.tolist()
    report["api_check"] = check_api(panel, te, predictions, model_path)
    return report


if __name__ == "__main__":
    with TemporaryDirectory() as tmp, threadpool_limits(limits=1):
        folder = Path(tmp)
        load_source(folder)
        path = folder / "model.json"
        with patch.dict(os.environ, {"SKU24H_MODEL": str(path)}):
            print(json.dumps(run(path), indent=2))
