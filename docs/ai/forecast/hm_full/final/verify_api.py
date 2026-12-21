"""Exercise the existing forecast route in an isolated process, without updating the shop."""
import os
import sys

import numpy as np
from fastapi import FastAPI
from fastapi.testclient import TestClient

from export import HERE, TARGET, SOURCE, read, sha, write


def inputs():
    rng = np.random.default_rng(20200922)
    for n in range(7, 29):
        for day in range(7):
            history = rng.poisson([0, .1, .5, 2, 10, 70, 500][day], n).tolist()
            yield {"key":f"n{n}_day{day}", "history":history, "weekday":day}


def run():
    assert __debug__
    assert len(sys.argv) == 1 or sys.argv[1:] == ["--reference"]
    os.environ["SKU24H_LGBM"] = str(TARGET)
    from forecast.sku24h import serve24
    from forecast.sku24h.features import GBM_COLUMNS, gbm_features
    app = FastAPI()
    app.include_router(serve24.router)
    cases = list(inputs())
    parity = read(HERE/"parity.json")
    assert serve24.LGBM_PATH == TARGET and sha(TARGET) == parity["exported"]
    assert sha(TARGET.with_suffix(".json")) == parity["metadata"]
    report = HERE/"api_reference.json"
    if len(sys.argv)>1:
        import lightgbm as lgb
        from export import reference
        fold, fitted = reference()
        data = np.array([[v[c] for c in GBM_COLUMNS] for v in
                         (gbm_features(row["history"], row["weekday"]) for row in cases)])
        data[:,:6] = (data[:,:6]-fold["mean"])/fold["scale"]
        expected = lgb.Booster(model_file=str(SOURCE)).predict(data.astype("f"), num_threads=2)
        write(report, dict(model=sha(SOURCE), mu=expected.tolist(),
                           alpha=fitted["validation"]["alpha"], synthetic_cases=len(cases)))
    golden = read(report)
    assert golden["model"] == parity["source"]
    payload = dict(cutoff="2020-09-22", method="lgbm_nb", items=cases+[
        dict(key="short",history=[1]*6,weekday=1)])
    with TestClient(app) as client:
        result = client.post("/forecast/skus",json=payload)
        assert result.status_code == 200
        rows = result.json()["results"]
        assert rows[-1]["status"] == "insufficient_history" and rows[-1]["needed"] == 7
        assert len(rows) == len(cases)+1
        for row, item, target in zip(rows[:-1],cases,golden["mu"],strict=True):
            assert row["status"] == "ok" and row["key"] == item["key"]
            assert row["method"] == "lgbm_nb" and "fallback_reason" not in row
            assert row["distribution"] == "nb2" and row["p10"]<=row["p50"]<=row["p90"]
            np.testing.assert_allclose(row["expected"],target,rtol=1e-12,atol=1e-12)
            np.testing.assert_allclose(row["dispersion"],golden["alpha"],rtol=1e-12)
    print(len(cases), "API forecasts matched, short history refused, candidate",sha(TARGET))


if __name__ == "__main__":
    run()
