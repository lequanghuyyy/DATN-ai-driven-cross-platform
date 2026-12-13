"""Scope, leakage, exact/ranking baselines, independent gates and honest metrics."""
import copy
import json
import subprocess
import sys
from pathlib import Path
from types import SimpleNamespace

import numpy as np
import pytest

from sku_matching.dataset import prepare_catalog
from sku_matching.io import DatasetError, load_catalog
from sku_matching.retrieval import Retriever, checked_gate
from sku_matching.retrieval_contract import CandidateScope, CONFIG, content_hash, feature_text, rule_snapshot
from sku_matching.retrieval_evaluation import dataset_scope, metric_summary
from sku_matching.retrieval_index import EncoderUnavailable, LexicalIndex, OnnxEncoder

FIXTURES = Path(__file__).resolve().parents[1] / "sku_matching/fixtures"


@pytest.fixture(scope="module")
def bundle():
    catalog, assets, audit = load_catalog(FIXTURES / "catalog.json", images_root=FIXTURES / "images", source="synthetic")
    return prepare_catalog(catalog, assets, audit)


@pytest.fixture(scope="module")
def index(bundle):
    return LexicalIndex.fit(bundle)


def document():
    return json.loads((FIXTURES / "retrieval-scope-v1.json").read_text(encoding="utf-8"))


def simple_document():
    data = document()
    data["records"] = data["records"][:2]
    data["allowed_ids"] = [row["listing_id"] for row in data["records"]]
    data["candidate_ids"] = ["target-a"]
    return data


@pytest.mark.parametrize("field", ["shop_id", "session_id", "session_revision", "connection_id"])
def test_scope_rejects_nested_wrong_boundary(field):
    data = document()
    data["records"][1][field] = "outside"
    with pytest.raises(DatasetError, match="crosses|connection"):
        CandidateScope(data)


@pytest.mark.parametrize("attack", ["outside_candidate", "outside_query", "duplicate_allowlist", "duplicate_record", "missing_record", "truth", "feature_truth", "source_id", "wrong_core", "bad_attribute_meta", "feature_scalar"])
def test_invalid_scope_or_answer_projection_rejected(attack):
    data = document()
    if attack == "outside_candidate":
        data["candidate_ids"].append("not-allowed")
    elif attack == "outside_query":
        data["query_ids"].append("not-allowed")
    elif attack == "duplicate_allowlist":
        data["allowed_ids"].append("query-a")
    elif attack == "duplicate_record":
        data["records"].append(copy.deepcopy(data["records"][0]))
    elif attack == "missing_record":
        data["records"].pop()
    elif attack == "truth":
        data["truth"] = {}
    elif attack == "feature_truth":
        data["records"][0]["features"]["family_id"] = "answer"
    elif attack == "source_id":
        data["records"][0]["features"]["description"] += " prefix-target-a-suffix"
    elif attack == "wrong_core":
        data["records"][1]["channel"] = "shopify"
    elif attack == "bad_attribute_meta":
        data["records"][1]["attribute_sources"]["color"]["verified"] = "true"
    else:
        data["records"][1]["features"]["pack"] = True
    with pytest.raises(DatasetError):
        CandidateScope(data)


def test_scope_excludes_self_same_channel_and_all_expanded_verified_ids():
    data = document()
    data["mode"] = "cross_channel"
    data["candidate_ids"] += ["query-a"]
    data["verified_ids"] = ["target-a", "target-c"]
    data["records"][2]["channel"] = "woocommerce"
    scope = CandidateScope(data)
    assert scope.candidates_for("query-a") == ["target-d"]
    data["verified_ids"].append("query-a")
    scope = CandidateScope(data)
    assert not scope.queries
    with pytest.raises(DatasetError, match="verified"):
        scope.candidates_for("query-a")


@pytest.mark.parametrize("attack,reason", [("size", "SIZE_CONFLICT"), ("model", "MODEL_CONFLICT"), ("color", "COLOR_CONFLICT"), ("pack", "COMBO_UNSUPPORTED")])
def test_exact_sku_and_cosine_cannot_bypass_independent_hard_gate(index, attack, reason):
    data = simple_document()
    data["records"][1]["features"][attack] = {"size": "EU39", "model": "Trail-9+", "color": "black", "pack": 2}[attack]
    engine = Retriever(CandidateScope(data), index, ConstantEncoder())
    result = engine.retrieve("query-a")
    assert not any(result[stage][method] for stage in ("end_to_end", "common_pool") for method in result[stage])
    assert reason in result["blocked_candidates"][0]["gate"]["reason_codes"]
    assert not result["automatic_approval"]


@pytest.mark.parametrize("sku", ["raw-code", " RAW-Code", "RAW-Code "])
def test_b0_preserves_raw_sku_case_and_whitespace(index, sku):
    data = simple_document()
    data["records"][1]["features"]["sku"] = sku
    result = Retriever(CandidateScope(data), index).retrieve("query-a")
    assert not result["end_to_end"]["B0"]
    assert result["end_to_end"]["B1"]  # unique valid GTIN, separate evidence


@pytest.mark.parametrize('sku',[None,'','   '])
def test_missing_codes_do_not_generate_exact_candidates(index,sku):
    data=simple_document()
    for record in data['records']:
        record['features'].update(sku=sku,gtin=None)
    result=Retriever(CandidateScope(data),index).retrieve('query-a')
    assert not result['end_to_end']['B0'] and not result['end_to_end']['B1']
    assert result['end_to_end']['B2'][0]['decision']=='REVIEW_REQUIRED'


def test_b1_uniqueness_is_over_full_allowed_pool_not_after_conflict_filter(index):
    data = document()
    result = Retriever(CandidateScope(data), index).retrieve("query-a")
    assert result["end_to_end"]["B0"][0]["candidate_id"] == "target-a"
    assert not result["end_to_end"]["B1"]  # another identical SKU exists, even though it is blocked
    control = Retriever(CandidateScope(simple_document()), index).retrieve("query-a")
    assert control["end_to_end"]["B1"][0]["candidate_id"] == "target-a"


@pytest.mark.parametrize('title,reason', [('White trainer','REQUIRED_SIZE_MISSING'),('White trainer EU40','SIZE_UNVERIFIED')])
def test_missing_size_and_unverified_evidence_remain_manual(index,title,reason):
    data = simple_document()
    data["records"][0]["features"].update(size=None, size_state="missing",title=title)
    for record in data["records"]:
        record["attribute_sources"] = {}
    result = Retriever(CandidateScope(data), index).retrieve("query-a")
    assert result["end_to_end"]["B1"][0]["decision"] == "REVIEW_REQUIRED"
    assert reason in result["candidate_details"]["target-a"]["gate"]["reason_codes"]


def test_empty_channel_and_empty_catalog(index):
    data = simple_document()
    data["candidate_ids"] = []
    result = Retriever(CandidateScope(data), index).retrieve("query-a")
    assert result["allowed_candidates"] == 0 and not result["candidate_pool_ids"]
    for key in ("allowed_ids", "query_ids", "candidate_ids", "records"):
        data[key] = []
    assert Retriever(CandidateScope(data), index).retrieve_all() == []


class ConstantEncoder:
    def encode(self, texts):
        return np.ones((len(texts), 3), dtype=np.float32) / np.sqrt(3)


def test_bilingual_fixture_m1_route_and_missing_model_fallback_are_explicit(index):
    scope = CandidateScope(simple_document())
    result = Retriever(scope, index, ConstantEncoder()).retrieve("query-a")
    assert result["end_to_end"]["M1"][0]["candidate_id"] == "target-a"
    missing = Retriever(scope, index, OnnxEncoder(None)).retrieve("query-a")
    assert missing["fallback"] == "EXACT_LEXICAL_MANUAL_ONLY"
    assert missing["model_status"] == "MODEL_NOT_CONFIGURED" and not missing["end_to_end"]["M1"]
    truth = {"query-a": {"variant_id": "same"}, "target-a": {"variant_id": "same"}}
    metrics = metric_summary(scope, [missing], truth)["stages"]["end_to_end"]["M1"]
    assert metrics["status"] == "NOT_RUN_MODEL_UNAVAILABLE" and metrics["recall_at"] is None and metrics["no_known_match"] is None


def test_ties_stable_across_input_order_and_input_not_mutated(index):
    data = simple_document()
    extra = copy.deepcopy(data["records"][1])
    extra["listing_id"] = "target-0"
    data["records"].append(extra)
    data["allowed_ids"].append("target-0")
    data["candidate_ids"].append("target-0")
    before = copy.deepcopy(data)
    first = Retriever(CandidateScope(data), index, ConstantEncoder()).retrieve("query-a")
    assert data == before
    data["records"].reverse()
    data["candidate_ids"].reverse()
    second = Retriever(CandidateScope(data), index, ConstantEncoder()).retrieve("query-a")
    assert first["end_to_end"] == second["end_to_end"]
    assert [row["candidate_id"] for row in first["end_to_end"]["M1"]] == ["target-0", "target-a"]


def test_train_only_vocabulary_and_idf_heldout_text_cannot_change_fit(bundle, index):
    altered = copy.deepcopy(bundle)
    heldout = {row["listing_id"] for row in altered["truth"] if row["split"] != "train"}
    for row in altered["listings"]:
        if row["listing_id"] in heldout:
            row["features"]["description"] += " ☃☃☃ heldout-only-lexicon"
    other = LexicalIndex.fit(altered)
    assert other.state["fit_text_sha256"] == index.state["fit_text_sha256"]
    assert other.state["vocabulary"] == index.state["vocabulary"] and other.state["idf"] == index.state["idf"]
    assert "☃☃☃" not in index.state["vocabulary"]


def test_projection_excludes_routing_metadata_and_sku():
    record = simple_document()["records"][0]
    value = feature_text(record["features"])
    for private in (record["listing_id"], record["shop_id"], record["session_id"], record["features"]["sku"]):
        assert private not in value


def test_direct_fit_checks_leakage_before_learning(bundle):
    altered = copy.deepcopy(bundle)
    altered["listings"][0]["features"]["title"] = 'hidden-' + altered["truth"][0]["family_id"] + '-answer'
    with pytest.raises(DatasetError, match="identity leaked"):
        LexicalIndex.fit(altered)


def test_lexical_save_reload_and_integrity_policy(index, tmp_path):
    out = tmp_path / "index"
    index.save(out)
    reloaded = LexicalIndex.load(out, index.state["dataset_logical_sha256"])
    assert np.allclose(index.transform(['Áo thun white']).toarray(), reloaded.transform(['Áo thun white']).toarray())
    with pytest.raises(DatasetError, match="dataset hash"):
        LexicalIndex.load(out, 'wrong')
    saved = json.loads((out / 'lexical.json').read_text(encoding='utf-8'))
    saved['state']['fit_split'] = 'validation'
    saved['sha256'] = content_hash(saved['state'])
    (out / 'lexical.json').write_text(json.dumps(saved), encoding='utf-8')
    with pytest.raises(DatasetError, match="fit policy"):
        LexicalIndex.load(out)


def test_no_oracle_insertion_and_common_pool_ranking_denominator(index):
    data = simple_document()
    query = data['records'][0]
    query['features'].update(title=None, model=None, category=None, sku=None, gtin=None)
    records = [query]
    for i in range(25):
        row = copy.deepcopy(data['records'][1])
        row['listing_id'] = f'target-{i:02d}'
        row['features'] = copy.deepcopy(query['features'])
        records.append(row)
    data.update(records=records, allowed_ids=[r['listing_id'] for r in records], candidate_ids=[r['listing_id'] for r in records[1:]])
    scope = CandidateScope(data)
    result = Retriever(scope, index, ConstantEncoder()).retrieve('query-a')
    assert len(result['candidate_pool_ids']) == CONFIG['route_k'] == 20
    assert 'target-24' not in result['candidate_pool_ids']
    truth = {key: {'variant_id': 'gold' if key in {'query-a','target-24'} else key} for key in scope.records}
    metrics = metric_summary(scope, [result], truth)
    assert metrics['stages']['end_to_end']['B2']['recall_at']['20']['hits'] == 0
    assert metrics['stages']['common_pool']['M1']['conditional_on_gold_in_union']['answerable_queries'] == 0
    changed = copy.deepcopy(truth)
    changed['target-00']['variant_id'] = 'gold'
    metric_summary(scope, [result], changed)
    assert Retriever(scope, index, ConstantEncoder()).retrieve('query-a') == result


@pytest.mark.parametrize('candidate_identity,wrong,unresolved', [('other',1,0),(None,0,1)])
def test_no_match_false_suggestions_do_not_turn_uncertain_into_negative(index,candidate_identity,wrong,unresolved):
    scope = CandidateScope(simple_document())
    result = Retriever(scope,index).retrieve('query-a')
    truth = {'query-a':{'variant_id':'query'},'target-a':{'variant_id':candidate_identity}}
    metric = metric_summary(scope,[result],truth)['stages']['end_to_end']['B0']['no_known_match']
    assert metric['queries']==1 and metric['certified_wrong_top1']==wrong and metric['unresolved_top1']==unresolved


def test_metric_rejects_candidate_outside_fixed_pool(index):
    scope = CandidateScope(simple_document())
    result = Retriever(scope,index).retrieve('query-a')
    result['end_to_end']['B0'][0]['candidate_id']='outside'
    with pytest.raises(DatasetError,match='outside union'):
        metric_summary(scope,[result],{'query-a':{'variant_id':'a'},'target-a':{'variant_id':'a'}})


def test_gate_cache_binds_raw_evidence_and_returns_independent_copies():
    data=simple_document()
    a,b=[rule_snapshot(row) for row in data['records']]
    original=checked_gate(a,b)
    original['reason_codes'].append('POISON')
    assert 'POISON' not in checked_gate(b,a)['reason_codes']
    b['attributes'][3]['raw']='EU39'
    assert 'SIZE_CONFLICT' in checked_gate(a,b)['reason_codes']


class FakeSession:
    def __init__(self): self.calls=0
    def get_inputs(self): return [SimpleNamespace(name=key) for key in ('input_ids','attention_mask','token_type_ids')]
    def run(self,output,inputs):
        self.calls+=1
        n,length=inputs['input_ids'].shape
        return [np.tile(np.arange(1,385,dtype=np.float32),(n,length,1))]


def fake_local_encoder(tmp_path):
    encoder=object.__new__(OnnxEncoder)
    encoder.status='READY';encoder.fingerprint='synthetic-test-model';encoder.cache_dir=tmp_path
    encoder.runtime_versions={'fixture':'test-only'}
    encoder.encode_seconds=0.;encoder.cache_hits=encoder.cache_rebuilds=0
    encoder.session=FakeSession()
    encoder.tokenizer=SimpleNamespace(encode_batch=lambda texts:[SimpleNamespace(ids=[1,2],attention_mask=[1,1],type_ids=[0,0]) for value in texts])
    return encoder


def test_embedding_cache_content_model_version_and_corruption(tmp_path,monkeypatch):
    encoder=fake_local_encoder(tmp_path)
    first=encoder.encode(['white shoes'])
    assert np.array_equal(first,encoder.encode(['white shoes'])) and encoder.cache_hits==1 and encoder.session.calls==1
    encoder.encode(['other text']);assert encoder.session.calls==2
    encoder.fingerprint='other-model';encoder.encode(['white shoes']);assert encoder.session.calls==3
    monkeypatch.setattr('sku_matching.retrieval_index.PROJECTION_VERSION','test-version-change')
    encoder.encode(['white shoes']);assert encoder.session.calls==4
    for file in tmp_path.glob('*.npz'): file.write_bytes(b'corrupt')
    encoder.encode(['white shoes']);assert encoder.cache_rebuilds==1 and encoder.session.calls==5


def test_bad_pinned_model_is_explicit_fallback(tmp_path):
    path=tmp_path/'onnx/model_quint8_avx2.onnx'
    path.parent.mkdir();path.write_bytes(b'not-the-model')
    assert OnnxEncoder(tmp_path).status=='MODEL_HASH_MISMATCH'


def test_runtime_encoder_failure_preserves_explicit_manual_fallback(index,tmp_path):
    encoder=fake_local_encoder(tmp_path)
    def fail(*args):
        raise RuntimeError('fixture provider failure')
    encoder.session.run=fail
    result=Retriever(CandidateScope(simple_document()),index,encoder).retrieve('query-a')
    assert encoder.status==result['model_status']=='MODEL_INFERENCE_ERROR'
    assert result['fallback']=='EXACT_LEXICAL_MANUAL_ONLY' and not result['end_to_end']['M1']
    assert result['end_to_end']['B1'] and not result['automatic_approval']


@pytest.mark.parametrize('k',[0,101,1.5,True])
def test_invalid_top_k_rejected(index,k):
    with pytest.raises(DatasetError,match='K must'):
        Retriever(CandidateScope(simple_document()),index).retrieve('query-a',k)


def test_dataset_view_does_not_use_answer_identity_for_candidate_pool(bundle):
    first=dataset_scope(bundle,'validation','base','cross_channel')
    changed=copy.deepcopy(bundle)
    for row in changed['truth']:
        row['variant_id']='arbitrary-relabel'
        row['family_id']='different-family'
    second=dataset_scope(changed,'validation','base','cross_channel')
    assert first.document==second.document
    proxy=dataset_scope(bundle,'validation','base','to_core_proxy')
    assert all(proxy.records[key]['channel']=='core' for key in proxy.document['candidate_ids'])
    assert all(not record['attribute_sources'] for record in proxy.records.values())


def test_retrieve_cli_repeatable_without_model_and_test_split_guard(index,tmp_path):
    index.save(tmp_path/'index')
    scopefile=tmp_path/'scope.json';scopefile.write_text(json.dumps(simple_document()),encoding='utf-8')
    hashes=[]
    for suffix in ('a','b'):
        out=tmp_path/suffix
        result=subprocess.run([sys.executable,'-m','sku_matching.retrieval_cli','retrieve','--input',str(scopefile),'--index',str(tmp_path/'index'),'--out',str(out)],capture_output=True,encoding='utf-8',check=True)
        report=json.loads(result.stdout)
        assert report['model']['status']=='MODEL_NOT_CONFIGURED'
        hashes.append(report['predictions_logical_sha256'])
    assert hashes[0]==hashes[1]
    result=subprocess.run([sys.executable,'-m','sku_matching.retrieval_cli','evaluate','--dataset','missing','--index',str(tmp_path/'index'),'--split','test','--out',str(tmp_path/'blocked')],capture_output=True,encoding='utf-8')
    assert result.returncode==2 and 'held-out test requires' in result.stderr and not (tmp_path/'blocked').exists()
