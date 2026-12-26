"""Wire contracts, resource isolation, actual frozen M2 and degraded behavior."""
import asyncio
import copy
import json
from pathlib import Path
import hashlib
import pickle
import threading
import time

import pytest
from fastapi.testclient import TestClient

from sku_matching.serve import MATCH_PATH, RequestBoundary, Settings, create_app
from sku_matching.service_contracts import MAX_BODY_BYTES, MatchRequest, MatchResponse, canonical_digest, validate_response
from sku_matching.service_worker import Worker, WorkerFailure

ROOT = Path(__file__).resolve().parents[3]
FIXTURES = ROOT/"docs/ai/listing-allocation/ai03/matcher"
KEY = "test-internal-key-"+"x"*32


def payload():
    return json.loads((FIXTURES/"request-good.json").read_text(encoding="utf-8"))


@pytest.fixture(scope="module")
def degraded_client():
    with TestClient(create_app(Settings(api_key=KEY))) as client:
        yield client


def post(client, data):
    return client.post(MATCH_PATH, json=data, headers={"X-Matcher-Key": KEY})


def test_degraded_exact_rules_stable_and_typed_with_blocked_size(degraded_client):
    first = post(degraded_client, payload())
    assert first.status_code == 200
    data = validate_response(first.json(), MatchRequest.model_validate(payload()))
    assert data.status == "degraded" and data.high_enabled is False
    assert data.results[0].candidates[0].score_kind == "similarity_not_probability"
    assert data.results[0].candidates[0].method == "EXACT_SKU_RULES"
    assert data.results[0].blocked_candidates[0].candidate_id == "tmp-target-L"
    assert "SIZE_CONFLICT" in data.results[0].blocked_candidates[0].reason_codes
    assert post(degraded_client, payload()).json() == first.json()
    health = degraded_client.get("/ready")
    assert health.status_code == 200 and health.json()["ml_ready"] is False
    assert health.json()["model_load_count"] == 1 and health.json()["completed_requests"] >= 2


def test_no_candidates_distinguished_from_ai_unavailable(degraded_client):
    empty = payload(); empty["candidate_scopes"][0]["candidate_ids"] = []
    assert post(degraded_client, empty).json()["results"][0]["outcome"] == "NO_CANDIDATES"
    unmatched = payload(); unmatched["snapshots"][1]["features"]["sku"] = "ANOTHER-SKU"
    response = post(degraded_client, unmatched).json()
    assert response["results"][0]["outcome"] == "AI_UNAVAILABLE" and response["results"][0]["candidates"] == []


@pytest.mark.parametrize("attack", ["version", "empty_batch", "empty_snapshots", "batch_limit", "snapshot_limit", "top2", "top6", "integer_id", "integer_revision", "unknown_metadata", "pii_field", "token_field", "path_field", "url", "ftp_url", "relative_path", "email", "credential_text", "duplicate_snapshot", "duplicate_source", "unknown_candidate", "duplicate_candidate", "self", "verified_target", "verified_source", "generation", "wrong_connection", "wrong_channel", "to_core_external", "oversize_text", "leaked_id", "leaked_image_hash", "unknown_model_selection"])
def test_invalid_request_rejected_without_echo(degraded_client, attack):
    data = payload()
    if attack == "version": data["schema_version"] = "9"
    elif attack == "empty_batch": data["candidate_scopes"] = []
    elif attack == "empty_snapshots": data["snapshots"] = []
    elif attack == "batch_limit": data["candidate_scopes"] *= 17
    elif attack == "snapshot_limit": data["snapshots"] *= 86
    elif attack == "top2": data["top_k"] = 2
    elif attack == "top6": data["top_k"] = 6
    elif attack == "integer_id": data["snapshots"][0]["snapshot_id"] = 9007199254740993
    elif attack == "integer_revision": data["session_revision"] = 7
    elif attack == "unknown_metadata": data["snapshots"][0]["stock_write_permission"] = True
    elif attack == "pii_field": data["customer_email"] = "private@example.invalid"
    elif attack == "token_field": data["access_token"] = "secret-marker"
    elif attack == "path_field": data["snapshots"][0]["image"]["read_path"] = "C:/private/secret"
    elif attack == "url": data["snapshots"][0]["features"]["description"] = "https://example.invalid/private"
    elif attack == "ftp_url": data["snapshots"][0]["features"]["description"] = "ftp://example.invalid/private"
    elif attack == "relative_path": data["snapshots"][0]["features"]["description"] = "../private/secret"
    elif attack == "email": data["snapshots"][0]["features"]["description"] = "private@example.invalid"
    elif attack == "credential_text": data["snapshots"][0]["features"]["sku"] = "Bearer secret-marker"
    elif attack == "duplicate_snapshot": data["snapshots"].append(data["snapshots"][0])
    elif attack == "duplicate_source": data["candidate_scopes"] *= 2
    elif attack == "unknown_candidate": data["candidate_scopes"][0]["candidate_ids"] = ["outside"]
    elif attack == "duplicate_candidate": data["candidate_scopes"][0]["candidate_ids"] *= 2
    elif attack == "self": data["candidate_scopes"][0]["candidate_ids"] = ["tmp-source-M"]
    elif attack == "verified_target": data["verified_snapshot_ids"] = ["tmp-target-M"]
    elif attack == "verified_source": data["verified_snapshot_ids"] = ["tmp-source-M"]
    elif attack == "generation": data["snapshots"][1]["connection_generation"] = "99"
    elif attack == "wrong_connection": data["snapshots"][1]["connection_id"] = "outside"
    elif attack == "wrong_channel": data["snapshots"][1]["channel"] = "tiki"
    elif attack == "to_core_external": data["mode"] = "to_core"
    elif attack == "oversize_text": data["snapshots"][0]["features"]["title"] = "x"*257
    elif attack == "leaked_id": data["snapshots"][0]["features"]["sku"] = "prefix-tmp-target-M-suffix"
    elif attack == "leaked_image_hash":
        data["snapshots"][0]["image"]["content_sha256"] = 'a'*64
        data["snapshots"][0]["features"]["description"] = 'photo-'+('a'*64)
    else: data["model_id"] = "../../model.pkl"
    response = post(degraded_client, data)
    assert response.status_code == 422
    assert response.json()["error"]["manual_required"] is True
    assert not any(marker in response.text for marker in ("secret-marker", "private@example", "read_path", "stock_write_permission"))


@pytest.mark.parametrize("raw", [b'{"schema_version":"1.0.0","schema_version":"1.0.0"}', b'{"score":NaN}', b'{"score":Infinity}', b'{broken'])
def test_bad_json_rejected_without_echo(degraded_client, raw):
    response = degraded_client.post(MATCH_PATH, content=raw, headers={"X-Matcher-Key": KEY, "Content-Type": "application/json"})
    assert response.status_code == 422 and response.json()["error"]["code"] == "INVALID_JSON"


def test_auth_size_content_type_and_missing_auth_configuration(degraded_client):
    assert degraded_client.post(MATCH_PATH, json=payload()).status_code == 401
    assert degraded_client.post(MATCH_PATH, json=payload(), headers={"X-Matcher-Key": "wrong"}).status_code == 401
    assert degraded_client.post(MATCH_PATH, content=b"x"*(MAX_BODY_BYTES+1), headers={"X-Matcher-Key": KEY, "Content-Type": "application/json"}).status_code == 413
    assert degraded_client.post(MATCH_PATH, content=b"{}", headers={"X-Matcher-Key": KEY, "Content-Type": "text/plain"}).status_code == 415
    assert degraded_client.post(MATCH_PATH+"?token=private", json=payload(), headers={"X-Matcher-Key": KEY}).status_code == 400
    with TestClient(create_app(Settings())) as unavailable:
        assert unavailable.get("/ready").status_code == 503
        assert unavailable.post(MATCH_PATH, json=payload()).status_code == 503
        assert unavailable.app.state.worker.process is None
    assert degraded_client.get("/forecast").status_code == 404
    assert degraded_client.get("/docs").status_code == 404


def test_chunked_body_cap_and_body_deadline():
    async def exercise(slow=False):
        messages = []
        async def downstream(scope, receive, send): raise AssertionError("must stop before parsing")
        async def receive():
            if slow: await asyncio.sleep(.2)
            return {"type": "http.request", "body": b"x"*100000, "more_body": True}
        async def send(message): messages.append(message)
        scope = {"type": "http", "path": MATCH_PATH, "method": "POST", "headers": [(b"x-matcher-key", KEY.encode()), (b"content-type", b"application/json")]}
        await RequestBoundary(downstream, Settings(api_key=KEY, body_deadline=.05))(scope, receive, send)
        return messages[0]["status"]
    assert asyncio.run(exercise()) == 413
    assert asyncio.run(exercise(True)) == 408


@pytest.mark.parametrize("code,status", [("INFERENCE_TIMEOUT",504),("MEMORY_LIMIT_EXCEEDED",503),("MATCHER_BUSY",503)])
def test_worker_failures_map_to_typed_http_errors(code,status):
    class FailedWorker:
        def __init__(self,*args,**kwargs): pass
        async def start(self): pass
        async def close(self): pass
        async def submit(self,data): raise WorkerFailure(code,status)
    with TestClient(create_app(Settings(api_key=KEY),worker_factory=FailedWorker)) as client:
        response=post(client,payload())
        assert response.status_code==status
        assert response.json()=={'schema_version':'1.0.0','error':{'code':code,'retryable':True,'manual_required':True}}


def test_logs_contain_only_counts_and_timing(degraded_client,caplog):
    import logging
    with caplog.at_level(logging.INFO,logger='sku_matching.serve'):
        assert post(degraded_client,payload()).status_code==200
    assert 'sources=1' in caplog.text and 'elapsed_ms=' in caplog.text
    assert KEY not in caplog.text and 'DEMO-NAVY-M' not in caplog.text and 'tmp-source-M' not in caplog.text


@pytest.fixture(scope="module")
def actual_engine():
    from sku_matching.service_engine import Engine
    if not (ROOT/"apps/ai/data/sku_matching/pair-v1-calibrated-b").is_dir():
        pytest.skip("the frozen M2b model files are not in the repository")
    engine = Engine({"model_root": str(ROOT/"apps/ai/data/sku_matching/pair-v1-calibrated-b"),
                     "index_root": str(ROOT/"apps/ai/data/sku_matching/retrieval-v1-final-index-a"),
                     "text_model_root": str(ROOT/"apps/ai/data/sku_matching/models/minilm-e8f8c211226b")})
    assert engine.health()["ml_ready"] is True
    return engine


def test_actual_frozen_model_stable_no_network_no_writes(actual_engine, monkeypatch):
    import socket
    import builtins
    original_open = builtins.open
    def readonly(file, mode="r", *args, **kwargs):
        assert not any(flag in mode for flag in "wax+")
        return original_open(file, mode, *args, **kwargs)
    def forbidden(*args, **kwargs): raise AssertionError("inference must not connect to network")
    monkeypatch.setattr(socket.socket, "connect", forbidden)
    monkeypatch.setattr(builtins, "open", readonly)
    first = actual_engine.match(payload())
    assert actual_engine.match(payload()) == first
    assert first["status"] == "ok" and first["model_registry_sha256"].startswith("19f57df0")
    assert first["results"][0]["candidates"][0]["method"] == "M2b"
    assert first["high_enabled"] is False and first["results"][0]["requires_review"] is True


def test_image_error_continues_with_same_M2_probability(actual_engine):
    data = payload(); before = actual_engine.match(data)
    data["snapshots"][0]["image"]["state"] = "error"
    after = actual_engine.match(data)
    assert after["status"] == "ok"
    assert after["results"][0]["candidates"][0]["score"] == before["results"][0]["candidates"][0]["score"]
    assert "IMAGE_UNAVAILABLE_TEXT_ONLY" in after["results"][0]["candidates"][0]["reason_codes"]


def test_encoder_or_model_inference_error_exact_manual_fallback(actual_engine, monkeypatch):
    def fail(*args, **kwargs): raise RuntimeError("private-path-and-secret-must-not-leak")
    previous = {key:getattr(actual_engine,key) for key in ('model','lexical','encoder','status','reason')}
    try:
        monkeypatch.setattr(actual_engine.encoder, "encode", fail)
        result = actual_engine.match(payload())
        assert result["status"] == "degraded" and result["results"][0]["review_state"] == "MANUAL_REQUIRED"
        assert result["results"][0]["candidates"][0]["score_kind"] == "similarity_not_probability"
        assert "private-path" not in json.dumps(result)
        assert actual_engine.health()['ml_ready'] is False and actual_engine.health()['status']=='degraded'
        assert actual_engine.match(payload())['status']=='degraded'
    finally:
        for key,value in previous.items(): setattr(actual_engine,key,value)


def test_wrong_registry_hash_degrades_without_loading_any_model(tmp_path):
    from sku_matching.service_engine import Engine
    (tmp_path/"registry.json").write_text('{"bad":"registry"}')
    engine = Engine({"model_root": str(tmp_path), "index_root": str(tmp_path), "text_model_root": str(tmp_path)})
    result = engine.match(payload())
    assert engine.health()["ml_ready"] is False and result["status"] == "degraded"


@pytest.mark.parametrize("attack", ["candidate", "digest", "input_digest", "rank", "nan", "high", "score_kind", "model", "source"])
def test_malformed_worker_output_rejected(actual_engine, attack):
    request = MatchRequest.model_validate(payload()); response = actual_engine.match(payload())
    candidate = response["results"][0]["candidates"][0]
    if attack == "candidate": candidate["candidate_id"] = "outside"
    elif attack == "digest": candidate["candidate_snapshot_digest"] = "0"*64
    elif attack == "input_digest": response["input_digest"] = "0"*64
    elif attack == "rank": candidate["rank"] = 2
    elif attack == "nan": candidate["score"] = float('nan')
    elif attack == "high": response["high_enabled"] = True
    elif attack == "score_kind": candidate["score_kind"] = "similarity_not_probability"
    elif attack == "model": response["model_registry_sha256"] = "0"*64
    else: response["results"][0]["source_snapshot_id"] = "outside"
    with pytest.raises(ValueError): validate_response(response, request)


def synthetic_worker(pipe, config):
    health = {"status": "degraded", "ml_ready": False, "high_enabled": False, "model_load_count": 1, "completed_requests": 0}
    pipe.send({"health": health})
    while True:
        data = pipe.recv()
        if data.get("op") == "slow": time.sleep(1)
        if data.get("op") == "memory":
            allocation = bytearray(300*1024*1024)
            time.sleep(1)
        health["completed_requests"] += 1
        pipe.send({"health": health, "response": {"ok": True}})


def test_real_worker_timeout_termination_restart_and_admission():
    async def exercise():
        worker = Worker({}, deadline=.1, target=synthetic_worker, startup_deadline=15)
        await worker.start()
        first_pid = worker.process.pid
        pending = asyncio.create_task(worker.submit({"op": "slow"}))
        await asyncio.sleep(.02)
        with pytest.raises(WorkerFailure) as busy:
            await worker.submit({"op": "ok"})
        assert busy.value.code == "MATCHER_BUSY"
        with pytest.raises(WorkerFailure) as timeout:
            await pending
        assert timeout.value.code == "INFERENCE_TIMEOUT" and timeout.value.status == 504
        assert worker.process is None
        assert await worker.submit({"op": "ok"}) == {"ok": True}
        assert worker.process.pid != first_pid and worker.health["model_load_count"] == 1
        await worker.close()
    asyncio.run(exercise())


def test_cancelled_http_task_does_not_release_active_worker_admission():
    async def exercise():
        worker = Worker({}, deadline=.2, target=synthetic_worker, startup_deadline=15)
        await worker.start()
        pending = asyncio.create_task(worker.submit({"op": "slow"}))
        await asyncio.sleep(.02)
        pending.cancel()
        with pytest.raises(asyncio.CancelledError): await pending
        with pytest.raises(WorkerFailure) as busy: await worker.submit({"op": "ok"})
        assert busy.value.code == "MATCHER_BUSY"
        await asyncio.sleep(.3)
        assert not worker.gate.locked()
        assert await worker.submit({"op": "ok"}) == {"ok": True}
        await worker.close()
    asyncio.run(exercise())


def test_real_worker_memory_cap_terminates_process():
    async def exercise():
        worker = Worker({}, deadline=2, memory_mib=256, target=synthetic_worker, startup_deadline=15)
        await worker.start()
        assert worker.process is not None
        with pytest.raises(WorkerFailure) as failure: await worker.submit({"op": "memory"})
        assert failure.value.code == "MEMORY_LIMIT_EXCEEDED" and worker.process is None
        await worker.close()
    asyncio.run(exercise())


def test_online_feature_parity_reuses_all_38_offline_columns():
    import numpy as np
    from sku_matching.dataset import prepare_catalog, logical_hash
    from sku_matching.io import load_catalog
    from sku_matching.pair_features import PairFeatureBuilder, selected_pairs
    from sku_matching.retrieval_index import LexicalIndex
    from sku_matching.service_engine import OnlineFeatures
    fixtures = ROOT/"apps/ai/sku_matching/fixtures"
    catalog, assets, audit = load_catalog(fixtures/"catalog.json", images_root=fixtures/"images", source="synthetic")
    bundle = prepare_catalog(catalog, assets, audit); bundle["manifest"]["logical_sha256"] = logical_hash(bundle)
    index = LexicalIndex.fit(bundle)
    class Encoder:
        fingerprint = "fixture"; runtime_versions = {}
        def encode(self, texts):
            result = np.ones((len(texts),384),dtype=np.float32)
            return result/np.sqrt(384)
    offline = PairFeatureBuilder(bundle,index,Encoder())
    online = OnlineFeatures(offline.records,index,Encoder())
    pairs = [(p["left_id"],p["right_id"]) for p in selected_pairs(bundle,"train")]
    assert np.array_equal(offline.matrix(pairs),online.matrix(pairs))


def test_forecast_contract_still_runs_independently():
    from forecast.serve import app as forecast
    with TestClient(forecast) as client:
        assert client.get('/health').status_code == 200
        response = client.post('/forecast',json={'method':'naive','series':[{'sku':'fixture-naive','daily':[{'date':'2026-12-01','qty':2},{'date':'2026-12-02','qty':3}]}]})
        assert response.status_code == 200
    assert MATCH_PATH not in forecast.openapi()['paths']


def test_error_fixtures_match_typed_schema_and_openapi():
    from sku_matching.service_contracts import ErrorResponse
    for path in FIXTURES.glob('error-*.json'):
        envelope = json.loads(path.read_text())
        assert envelope['http_status'] >= 400
        assert ErrorResponse.model_validate(envelope['body']).error.manual_required is True
    contract, current = json.loads((FIXTURES/'openapi-v1.json').read_text()), create_app(Settings()).openapi()
    for document in (contract, current):  # Python 3.13 renamed the standard phrases of 413 and 422.
        for operation in document['paths'][MATCH_PATH].values():
            for status in ('413', '422'): operation['responses'][status].pop('description')
    assert contract == current


def r1_large_payload():
    """Valid 211566-byte JSON whose distinct strings also fill the IPC pipe."""
    data = payload()
    target = 211566
    def encode(): return json.dumps(data, ensure_ascii=False, separators=(',', ':')).encode('utf-8')
    while len(encode()) < target:
        index = len(data['snapshots'])
        record = copy.deepcopy(data['snapshots'][1])
        record['snapshot_id'] = f'r1-extra-{index}'
        record['snapshot_digest'] = hashlib.sha256(f'authored {index}'.encode()).hexdigest()
        prefix = f'Authored transport fixture row {index}: '
        record['features']['description'] = prefix+'z'*(1024-len(prefix))
        data['snapshots'].append(record)
    difference = len(encode())-target
    for record in reversed(data['snapshots'][3:]):
        remove = min(difference, len(record['features']['description']))
        if remove:
            record['features']['description'] = record['features']['description'][:-remove]
            difference -= remove
        if not difference: break
    parsed = MatchRequest.model_validate(data)
    assert len(encode()) == target < MAX_BODY_BYTES
    assert len(pickle.dumps(parsed.model_dump())) > 131072
    return data, encode()


def r1_no_receive_worker(pipe, config):
    from sku_matching.service_engine import Engine
    engine = Engine({'model_root':'','index_root':'','text_model_root':''})
    pipe.send({'health':engine.health()})
    if config.get('stall'):
        if config.get('grow_event') is not None:
            config['grow_event'].wait(10)
            allocation = bytearray(300*1024*1024)
        time.sleep(6)  # ready, but no recv: valid large sends hit backpressure
    while True:
        data = pipe.recv()
        pipe.send({'response':engine.match(data),'health':engine.health()})


def test_r1_http_large_send_timeout_cleanup_and_next_request_recovery(monkeypatch):
    data, raw = r1_large_payload()
    def factory(config, **limits):
        return Worker({'stall':True}, target=r1_no_receive_worker, **limits)
    with TestClient(create_app(Settings(api_key=KEY,deadline=2),worker_factory=factory)) as client:
        worker = client.app.state.worker
        old_pid, old_pipe = worker.process.pid, worker.pipe
        old_process, joined_exitcodes = worker.process, []
        original_close = old_process.close
        def checked_close():
            assert not old_process.is_alive() and old_process.exitcode is not None
            joined_exitcodes.append(old_process.exitcode)
            original_close()
        monkeypatch.setattr(old_process, 'close', checked_close)
        started = time.monotonic()
        response = client.post(MATCH_PATH,content=raw,headers={'X-Matcher-Key':KEY,'Content-Type':'application/json'})
        elapsed = time.monotonic()-started
        assert response.status_code == 504 and response.json()['error']['code'] == 'INFERENCE_TIMEOUT'
        assert 1.8 <= elapsed < 2.7, elapsed
        assert worker.process is None and worker.io_thread is None and old_pipe.closed
        assert not worker.gate.locked() and joined_exitcodes
        assert not [thread for thread in threading.enumerate() if thread.name == 'matcher-ipc']
        worker.config['stall'] = False
        recovery = post(client,payload())
        assert recovery.status_code == 200 and recovery.json()['status'] == 'degraded'
        assert worker.process.pid != old_pid and worker.io_thread is None and not worker.gate.locked()
        print('R1_METRIC '+json.dumps({'case':'http_send_backpressure','body_bytes':len(raw),'pickle_bytes':len(pickle.dumps(MatchRequest.model_validate(data).model_dump())),
                                     'deadline_seconds':2,'elapsed_seconds':elapsed,'http_status':response.status_code,'io_joined':True,'worker_reaped':True,'recovery_http_status':recovery.status_code}))


def test_r1_rss_watchdog_runs_while_send_is_blocked():
    import math
    import multiprocessing as mp
    async def exercise():
        grow = mp.get_context('spawn').Event()
        worker = Worker({'stall':True,'grow_event':grow}, deadline=5, target=r1_no_receive_worker)
        try:
            await worker.start()
            assert worker.process is not None
            worker.memory_mib = math.ceil(worker.peak_rss_mib)+64
            old_pipe = worker.pipe
            data, _ = r1_large_payload()
            started = time.monotonic()
            pending = asyncio.create_task(worker.submit(MatchRequest.model_validate(data).model_dump()))
            for _ in range(200):
                if worker.io_thread is not None: break
                await asyncio.sleep(.005)
            assert worker.io_thread is not None and worker.io_thread.is_alive()
            grow.set()
            with pytest.raises(WorkerFailure) as failure: await pending
            elapsed = time.monotonic()-started
            assert failure.value.code == 'MEMORY_LIMIT_EXCEEDED' and elapsed < 3
            assert worker.process is None and worker.io_thread is None and old_pipe.closed and not worker.gate.locked()
            print('R1_METRIC '+json.dumps({'case':'rss_during_send','elapsed_seconds':elapsed,'deadline_seconds':5,'rss_limit_mib':worker.memory_mib,'observed_peak_mib':worker.peak_rss_mib,'code':failure.value.code,'io_joined':True}))
        finally: await worker.close()
    asyncio.run(exercise())


def test_r1_cancelled_large_send_keeps_admission_until_io_cleanup():
    async def exercise():
        worker = Worker({'stall':True}, deadline=.3, target=r1_no_receive_worker)
        try:
            await worker.start()
            data, _ = r1_large_payload()
            pending = asyncio.create_task(worker.submit(MatchRequest.model_validate(data).model_dump()))
            for _ in range(200):
                if worker.io_thread is not None: break
                await asyncio.sleep(.005)
            assert worker.io_thread is not None and worker.io_thread.is_alive()
            pending.cancel()
            with pytest.raises(asyncio.CancelledError): await pending
            with pytest.raises(WorkerFailure) as busy: await worker.submit(payload())
            assert busy.value.code == 'MATCHER_BUSY'
            for _ in range(200):
                if not worker.gate.locked(): break
                await asyncio.sleep(.005)
            assert worker.process is None and worker.io_thread is None and not worker.gate.locked()
            worker.config['stall'] = False
            response = await worker.submit(payload())
            assert response['status'] == 'degraded'
            print('R1_METRIC '+json.dumps({'case':'cancelled_send','admission_held_until_cleanup':True,'io_joined':True,'recovery':'PASS'}))
        finally: await worker.close()
    asyncio.run(exercise())


@pytest.mark.parametrize('attack',['no_with_candidates','ai_with_candidates','candidates_empty','healthy_ai_unavailable','healthy_no_with_eligible',
                                  'degraded_no_with_eligible','ai_empty_scope','empty_review','fallback_review','contradictory_reason','missing_empty_reason'])
def test_r1_rejects_contradictory_outcomes(attack):
    request = MatchRequest.model_validate(payload())
    response = json.loads((FIXTURES/'response-good.json').read_text(encoding='utf-8'))
    if attack in {'degraded_no_with_eligible','fallback_review'}:
        response = json.loads((FIXTURES/'response-degraded.json').read_text(encoding='utf-8'))
    if attack in {'ai_empty_scope','empty_review','missing_empty_reason'}:
        request = MatchRequest.model_validate(json.loads((FIXTURES/'request-no-candidates.json').read_text(encoding='utf-8')))
        response = json.loads((FIXTURES/'response-no-candidates.json').read_text(encoding='utf-8'))
    result = response['results'][0]
    if attack == 'no_with_candidates': result['outcome'] = 'NO_CANDIDATES'
    elif attack == 'ai_with_candidates': result['outcome'] = 'AI_UNAVAILABLE'
    elif attack == 'candidates_empty': result['candidates'] = []
    elif attack == 'healthy_ai_unavailable': result.update(candidates=[],outcome='AI_UNAVAILABLE')
    elif attack in {'healthy_no_with_eligible','degraded_no_with_eligible'}: result.update(candidates=[],outcome='NO_CANDIDATES')
    elif attack == 'ai_empty_scope':
        response.update(status='degraded',model_version=None,model_registry_sha256=None)
        result['outcome'] = 'AI_UNAVAILABLE'
    elif attack in {'empty_review','fallback_review'}: result['review_state'] = 'REVIEW_REQUIRED'
    elif attack == 'contradictory_reason': result['reason_codes'] = ['ALL_CANDIDATES_BLOCKED']
    else: result['reason_codes'] = []
    with pytest.raises(ValueError): validate_response(response,request)


@pytest.mark.parametrize('response_file,request_file', [('response-good.json','request-good.json'),('response-degraded.json','request-good.json'),
                                                     ('response-no-candidates.json','request-no-candidates.json'),('response-missing-size.json','request-missing-size.json')])
def test_r1_valid_outcomes_and_historical_wire_controls(response_file,request_file):
    request = MatchRequest.model_validate(json.loads((FIXTURES/request_file).read_text(encoding='utf-8')))
    response = json.loads((FIXTURES/response_file).read_text(encoding='utf-8'))
    assert validate_response(response,request).high_enabled is False
