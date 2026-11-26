"""Playground (giao diện thử nghiệm cục bộ): các API gọi đúng mã AI của dự án, từ chối đầu vào sai, và chỉ chạy bộ test trong danh sách cho phép."""
import pytest
from fastapi.testclient import TestClient

from playground import server


@pytest.fixture(scope="module")
def client():
    with TestClient(server.app, base_url="http://127.0.0.1", headers={"X-Playground-Token": server.TOKEN}) as c:
        yield c


@pytest.fixture(scope="module")
def dataset(client):
    r = client.post("/api/forecast/dataset", json={"source": "synthetic", "params": {"seed": 3, "days": 300}})
    assert r.status_code == 200
    return r.json()


def test_index_and_status(client):
    assert "Octoflow AI Playground" in client.get("/").text
    s = client.get("/api/status").json()
    assert s["forecast_model"] is not None and "forecast" in s["test_suites"]


def test_synthetic_dataset_has_one_known_pattern_per_sku(dataset):
    names = {s["sku"] for s in dataset["skus"]}
    assert {"ON-DINH", "TANG", "GIAM-VONG-DOI", "THEO-TUAN", "BAN-CHAM", "MOI-RA-MAT", "DOT-BIEN", "TUY-CHINH"} <= names and dataset["n_days"] == 300


def test_forecast_run_returns_served_forecast_methods_and_actual(client, dataset):
    r = client.post("/api/forecast/run", json={"id": dataset["id"], "sku": "ON-DINH", "cutoff": 280, "horizon": 7})
    assert r.status_code == 200
    j = r.json()
    assert j["served"]["lower_units"] <= j["served"]["expected_units"] <= j["served"]["upper_units"] and j["actual_sum"] is not None
    assert {"Naive (7 ngày gần nhất)", "ARIMA (chuỗi tuần)"} <= {m["method"] for m in j["methods"]}
    assert all(m["value"] is None or m["value"] >= 0 for m in j["methods"])


def test_the_model_only_sees_data_up_to_the_cutoff(client, dataset):
    a = client.post("/api/forecast/run", json={"id": dataset["id"], "sku": "TANG", "cutoff": 200, "horizon": 7}).json()
    assert a["cutoff_date"] < dataset["last"] and len(a["history"]["qty"]) == 120
    assert a["actual_sum"] is not None and len(a["future"]["qty"]) == 28


def test_forecast_rejects_unknown_ids_and_skus_never_sold(client, dataset):
    assert client.post("/api/forecast/run", json={"id": "nope", "sku": "X", "cutoff": 10}).status_code == 404
    assert client.post("/api/forecast/run", json={"id": dataset["id"], "sku": "ZZZ", "cutoff": 100}).status_code == 404
    r = client.post("/api/forecast/run", json={"id": dataset["id"], "sku": "MOI-RA-MAT", "cutoff": 120})   # chưa bán ngày nào tới ngày cắt
    assert r.status_code == 422


@pytest.mark.parametrize("text", ["a,b\n1,2\n", "date,sku,qty\n2026-01-01,A,-1\n", "date,sku,qty\nnot-a-date,A,1\n", "date,sku,qty\n"])
def test_bad_csv_is_rejected(client, text):
    assert client.post("/api/forecast/dataset", json={"source": "csv", "text": text}).status_code == 422


def test_csv_upload_round_trip(client):
    rows = "\n".join(f"2026-0{1 + d // 28}-{1 + d % 28:02d},A,{2 + d % 3}" for d in range(90))
    r = client.post("/api/forecast/dataset", json={"source": "csv", "text": "date,sku,qty\n" + rows})
    assert r.status_code == 200 and r.json()["skus"][0]["sku"] == "A"


def test_buffer_matches_the_policy_and_defaults_to_off(client):
    off = client.post("/api/buffer", json={"on_hand": 100, "reserved": 0, "expected_units": 700, "sync_delay_s": 900, "penalty_ratio": 3}).json()
    on = client.post("/api/buffer", json={"on_hand": 100, "reserved": 10, "expected_units": 700, "sync_delay_s": 7200, "penalty_ratio": 30}).json()
    assert off["result"]["source"] == "disabled" and off["result"]["buffer"] == 0
    assert on["result"]["source"] == "dynamic" and 0 < on["result"]["buffer"] <= on["result"]["cap"] == 90
    bad = client.post("/api/buffer", json={"on_hand": 100, "reserved": 0, "expected_units": 700, "sync_delay_s": 7200, "penalty_ratio": 30, "method": "magic"}).json()
    assert bad["result"]["source"] == "forecast_invalid" and bad["result"]["buffer"] == 0


def test_monitor_outage_raises_the_alarm_only_after_two_windows_and_normal_does_not(client):
    def run(scn):
        w = client.post("/api/monitor/preset", json={"scenario": scn, "length": 24, "fault_len": 6, "seed": 0}).json()["windows"]
        return client.post("/api/monitor/score", json={"windows": w}).json()["results"]
    out, ok = run("outage"), run("normal")
    assert out[-1]["alarm"] and not out[-6]["alarm"] and not any(x["alarm"] for x in ok)
    assert client.post("/api/monitor/score", json={"windows": [{"fail_rate": 3}]}).status_code in (422,)


def test_lock_detects_a_livestream_burst_and_oversell_is_reported(client):
    j = client.post("/api/lock", json={"seed": 101, "kind": "livestream"}).json()
    assert j["detectors"]["poisson"]["detected"] and j["detectors"]["poisson"]["delay_s"] < 120
    assert set(j["policy"]) == {"Không lock (cố định)", "Lock lý tưởng (biết trước)", "Lock theo kiểm Poisson"}
    assert client.post("/api/lock", json={"kind": "tsunami"}).status_code == 422


def test_writes_need_the_session_token_and_a_local_origin_and_host(client):
    body = {"suite": "rm -rf /"}
    assert client.post("/api/tests", json=body, headers={"X-Playground-Token": "wrong"}).status_code == 403
    assert client.post("/api/tests", json=body, headers={"X-Playground-Token": ""}).status_code == 403
    assert client.post("/api/tests", json=body, headers={"Origin": "https://evil.example"}).status_code == 403
    assert client.post("/api/tests", json=body, headers={"Origin": "http://127.0.0.1:8765"}).status_code == 422      # qua cổng bảo vệ, bị từ chối vì suite lạ
    assert client.get("/api/status", headers={"Host": "evil.example"}).status_code == 400                           # DNS rebinding
    page = client.get("/").text
    assert server.TOKEN in page and "__SESSION_TOKEN__" not in page


def test_only_whitelisted_test_suites_run(client):
    assert client.post("/api/tests", json={"suite": "rm -rf /"}).status_code == 422
