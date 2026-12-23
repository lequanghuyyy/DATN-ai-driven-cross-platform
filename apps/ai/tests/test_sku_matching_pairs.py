"""M2 contracts, anti-leakage, disjoint calibration, safe persistence and policy."""
import copy
import hashlib
import json
from pathlib import Path
from types import SimpleNamespace
import uuid

import numpy as np
import pytest

from sku_matching.artifacts import save_bundle
from sku_matching.dataset import logical_hash, prepare_catalog
from sku_matching.io import DatasetError, load_catalog
from sku_matching.pair_calibration import decision, fit_sigmoid, pair_metrics, select_policy, validation_roles, wilson
from sku_matching.pair_cli import main, phase_masks
from sku_matching.pair_features import FEATURE_NAMES, FEATURE_SCHEMA, PairFeatureBuilder, pair_xy, selected_pairs, validate_matrix
from sku_matching.pair_models import PairModel, TrustedRegistry, fit_models, save_registry, sha_file
from sku_matching.retrieval_contract import CandidateScope, content_hash
from sku_matching.retrieval_index import LexicalIndex
from sku_matching.retrieval import Retriever
from sku_matching.retrieval_evaluation import dataset_scope, metric_summary
from sku_matching.pair_queries import rerank

FIXTURES = Path(__file__).resolve().parents[1]/'sku_matching/fixtures'


@pytest.fixture(scope='module')
def data():
    products,assets,audit=load_catalog(FIXTURES/'catalog.json',images_root=FIXTURES/'images',source='synthetic')
    bundle=prepare_catalog(products,assets,audit)
    bundle['manifest']['logical_sha256']=logical_hash(bundle)
    index=LexicalIndex.fit(bundle)
    builder=PairFeatureBuilder(bundle,index,None)
    pairs=selected_pairs(bundle,'train')
    x,y=pair_xy(builder,pairs)
    return bundle,index,builder,x,y


@pytest.fixture(scope='module')
def models(data):
    return fit_models(data[3],data[4])[0]


def test_feature_schema_numeric_symmetric_and_no_metadata_columns(data):
    bundle,index,builder,x,y=data
    assert x.dtype==np.float64 and x.shape[1]==len(FEATURE_NAMES)==38 and np.isfinite(x).all()
    assert not {'label','listing_id','family_id','variant_id','sales','path','image_refs'} & set(FEATURE_NAMES)
    pair=selected_pairs(bundle,'train')[0]
    a=builder.pair(pair['left_id'],pair['right_id'])
    assert np.array_equal(a,builder.pair(pair['right_id'],pair['left_id']))
    a[:]=0
    assert not np.array_equal(a,builder.pair(pair['right_id'],pair['left_id']))


def test_training_excludes_uncertain_and_preserves_unweighted_evaluation_counts(data):
    bundle,_,_,x,y=data
    pairs=selected_pairs(bundle,'train')
    assert len(pairs)==len(x)==len(y) and all(row['fit_eligible'] and row['label']!='uncertain' for row in pairs)
    assert len(pairs)<sum(row['split']=='train' for row in bundle['pairs'])
    assert set(y)=={0,1}


@pytest.mark.parametrize('attack',['nan','inf','float32','missing_column','reordered_columns'])
@pytest.mark.parametrize('name',['M2a','M2b'])
def test_bad_features_fail_before_model_prediction(data,models,attack,name):
    matrix=data[3][:3].copy();columns=FEATURE_NAMES
    if attack=='nan':matrix[0,0]=np.nan
    elif attack=='inf':matrix[0,0]=np.inf
    elif attack=='float32':matrix=matrix.astype(np.float32)
    elif attack=='missing_column':matrix=matrix[:,:-1]
    else:columns=FEATURE_NAMES[::-1]
    with pytest.raises(DatasetError):models[name].predict(matrix,columns)


@pytest.mark.parametrize('labels',[[],[0,0,0],[1,1,1],[0,1,2]])
def test_one_class_empty_or_nonbinary_training_rejected(data,labels):
    matrix=np.tile(data[3][0],(len(labels),1))
    with pytest.raises(DatasetError,match='two nonempty classes'):fit_models(matrix,np.asarray(labels))


def test_native_save_reload_matches_both_estimators(data,models,tmp_path):
    out=tmp_path/'models'
    digest=save_registry(out,models,{'fixture':'synthetic-smoke'},frozen=True)
    registry=TrustedRegistry(out,digest,require_frozen=True)
    for name in models:
        before=models[name].predict(data[3])
        after=registry.load(name).predict(data[3])
        assert np.max(np.abs(before-after))<=1e-12
    assert not list(out.rglob('*.pkl')) and not list(out.rglob('*.joblib'))


@pytest.mark.parametrize('attack',['bad_external_hash','model_tamper','schema_tamper','registry_tamper','unfrozen'])
def test_untrusted_or_changed_artifact_rejected(models,tmp_path,attack):
    out=tmp_path/'models';digest=save_registry(out,models,{},frozen=False)
    if attack=='bad_external_hash':digest='0'*64
    elif attack=='model_tamper':(out/'M2a/state.json').write_text('{}',encoding='utf-8')
    elif attack=='schema_tamper':(out/'feature-schema.json').write_text('{}',encoding='utf-8')
    elif attack=='registry_tamper':(out/'registry.json').write_text('{}',encoding='utf-8')
    with pytest.raises(DatasetError):
        registry=TrustedRegistry(out,digest,require_frozen=attack=='unfrozen')
        registry.load('M2a')


@pytest.mark.parametrize('name',['../M2a','M2b/other','M3','C:/models'])
def test_model_registry_never_accepts_client_path(models,tmp_path,name):
    out=tmp_path/'models';digest=save_registry(out,models,{})
    with pytest.raises(DatasetError,match='unregistered model ID/path'):TrustedRegistry(out,digest).load(name)


def test_logistic_nan_state_and_bad_native_probability_fail(data):
    state={'coef':[0.]*len(FEATURE_NAMES),'intercept':float('nan')}
    with pytest.raises(DatasetError,match='logistic state'):PairModel('M2a',state).predict(data[3][:1])
    booster=SimpleNamespace(num_feature=lambda:len(FEATURE_NAMES),feature_name=lambda:FEATURE_NAMES,predict=lambda matrix,**kw:np.full(len(matrix),np.nan))
    with pytest.raises(DatasetError,match='model probability'):PairModel('M2b',{},booster).predict(data[3][:1])


def test_private_ids_rejected_before_encoding_or_feature_extraction(data):
    altered=copy.deepcopy(data[0])
    altered['listings'][0]['features']['description']='prefix-'+altered['truth'][0]['family_id']+'-suffix'
    with pytest.raises(DatasetError,match='identity leaked'):PairFeatureBuilder(altered,data[1],None)


def test_heldout_text_does_not_change_train_pair_features(data):
    bundle,index,builder,x,y=data
    changed=copy.deepcopy(bundle)
    heldout={row['listing_id'] for row in changed['truth'] if row['split']!='train'}
    for row in changed['listings']:
        if row['listing_id'] in heldout:row['features']['description']+=' ΨΨΨ unseen-validation-only'
    changed['manifest']['logical_sha256']=logical_hash(changed)
    other=PairFeatureBuilder(changed,LexicalIndex.fit(changed),None)
    other_x,_=pair_xy(other,selected_pairs(changed,'train'))
    assert np.allclose(x,other_x,rtol=0,atol=1e-12)


def test_relabel_routing_ids_does_not_change_numeric_pair_values(data):
    bundle,index,builder,_,_=data
    changed=copy.deepcopy(bundle)
    mapping={row['listing_id']:str(uuid.uuid5(uuid.NAMESPACE_URL,row['listing_id']+'routing-only')) for row in changed['listings']}
    for rows in (changed['listings'],changed['truth']):
        for row in rows:row['listing_id']=mapping[row['listing_id']]
    for row in changed['pairs']:
        row['left_id'],row['right_id']=mapping[row['left_id']],mapping[row['right_id']]
    changed['manifest']['logical_sha256']=logical_hash(changed)
    other=PairFeatureBuilder(changed,LexicalIndex.fit(changed),None)
    for pair in selected_pairs(bundle,'train')[:10]:
        a,b=pair['left_id'],pair['right_id']
        assert np.allclose(builder.pair(a,b),other.pair(mapping[a],mapping[b]),rtol=0,atol=1e-12)


def test_validation_roles_keep_connected_images_whole():
    bundle={'truth':[{'listing_id':str(i),'family_id':'family-'+str(i),'split':'validation'} for i in range(3)],
            'listings':[{'listing_id':str(i),'image_refs':[str(i)]} for i in range(3)],
            'assets':[{'asset_id':'0','byte_sha256':'a','pixel_sha256':'shared-a'}, {'asset_id':'1','byte_sha256':'shared-b','pixel_sha256':'shared-a'}, {'asset_id':'2','byte_sha256':'shared-b','pixel_sha256':'c'}]}
    roles=validation_roles(bundle)
    assert roles['components']==1 and len(roles['calibration'])==3 and not roles['selection']


def test_calibration_selection_require_both_pair_endpoints(data):
    bundle=data[0]
    roles=validation_roles(bundle)
    pairs=selected_pairs(bundle,'validation')
    masks=phase_masks(bundle,pairs,roles)
    assert not (masks['calibration'] & masks['selection']).any()
    truth={row['listing_id']:row for row in bundle['truth']}
    for role,mask in masks.items():
        assert all(all(truth[row[key]]['family_id'] in roles[role] for key in ('left_id','right_id')) for row,keep in zip(pairs,mask) if keep)
    empty=phase_masks(bundle,[],roles)
    assert empty['calibration'].dtype==bool and len(empty['selection'])==0


def test_sigmoid_fit_and_insufficient_calibration_controls():
    p=np.linspace(.01,.99,200);y=(p>.5).astype(int)
    calibration=fit_sigmoid(p,y,5)
    assert calibration['method']=='sigmoid' and np.isfinite([calibration['a'],calibration['b']]).all()
    assert fit_sigmoid(p[:20],y[:20],1)['status']=='INSUFFICIENT_CALIBRATION_DATA'


@pytest.mark.parametrize('function',[fit_sigmoid,pair_metrics])
def test_nan_scores_are_not_calibrated_or_reported(function):
    with pytest.raises(DatasetError):
        if function is fit_sigmoid:function(np.array([np.nan]),np.array([0]),1)
        else:function(np.array([np.nan]),np.array([0]))


def policy_rows(count=300):
    rows=[{'score':.999,'margin':.3,'correct':True,'family_id':'independent-'+str(i),'known_query':True,'answerable':True} for i in range(count)]
    rows.extend({'score':.01,'margin':.01,'correct':False,'family_id':'no-match-'+str(i),'known_query':True,'answerable':False} for i in range(55))
    return rows


def test_high_disabled_for_unverified_labels_small_groups_and_sparse_no_match():
    unverified=select_policy(policy_rows(),False)
    assert not unverified['high_enabled']
    assert unverified['high_statistics']['precision'] is None and unverified['high_statistics']['query_wilson_95']==[None,None]
    small=policy_rows(5)[:5]
    policy=select_policy(small,True)
    assert not policy['high_enabled'] and 'INSUFFICIENT_NO_MATCH_QUERIES' in policy['reasons']
    assert 'HIGH_PRECISION_FAMILY_CI_NOT_ESTABLISHED' in policy['reasons']


def test_positive_high_control_still_needs_trusted_gate_and_seller_confirmation():
    policy=select_policy(policy_rows(),True)
    assert policy['high_enabled'] and wilson(300,300)[0]>.98
    assert decision(.999,.5,{'hard_conflict':True,'eligible':False},policy)=='BLOCKED'
    assert decision(.999,.5,{'hard_conflict':False,'eligible':False},policy)=='REVIEW_REQUIRED'
    assert decision(.999,.5,{'hard_conflict':False,'eligible':True},policy)=='HIGH_PROPOSAL_REQUIRES_SELLER_CONFIRMATION'
    with pytest.raises(DatasetError):decision(np.nan,.5,{'hard_conflict':False,'eligible':True},policy)


def test_reliability_and_confidence_interval_math():
    values=pair_metrics(np.array([.1,.9,.8,.2]),np.array([0,1,1,0]))
    assert values['samples']==4 and values['brier']==pytest.approx(.025)
    assert values['roc_auc']==1 and sum(row['count'] for row in values['reliability_bins'])==4
    assert wilson(0,0)==[None,None] and wilson(0,3)[0]==pytest.approx(0)


def test_ranking_has_no_oracle_dependency_on_truth_sidecar(data,models):
    bundle,index,builder,_,_=data
    scope=dataset_scope(bundle,'validation','base','cross_channel')
    baseline=Retriever(scope,index).retrieve_all()
    truth={row['listing_id']:row for row in bundle['truth']}
    first=rerank(scope,baseline,builder,models,'cross_channel',truth,'base')
    changed=copy.deepcopy(truth)
    for value in changed.values():
        value['family_id']='arbitrary-family'
        value['variant_id']='arbitrary-identity'
    second=rerank(scope,baseline,builder,models,'cross_channel',changed,'base')
    for name in models:assert first[name]['predictions']==second[name]['predictions']


def test_m2_cannot_restore_a_hard_blocked_candidate_from_baseline(data,models):
    bundle,index,builder,_,_=data
    original=dataset_scope(bundle,'validation','base','cross_channel')
    query=original.queries[0];target=original.candidates_for(query)[0]
    document=copy.deepcopy(original.document)
    next(row for row in document['records'] if row['listing_id']==target)['features']['pack']=2
    scope=CandidateScope(document)
    baseline=Retriever(scope,index).retrieve_all()
    source=next(row for row in baseline if row['query_id']==query)
    assert target not in source['candidate_pool_ids']
    source['candidate_pool_ids'].append(target)
    truth={row['listing_id']:row for row in bundle['truth']}
    with pytest.raises(DatasetError,match='independently blocked'):
        rerank(scope,baseline,builder,models,'cross_channel',truth,'base')


def test_cli_fixture_train_calibrate_freeze_reload(data,tmp_path):
    dataset=tmp_path/'dataset';save_bundle(copy.deepcopy(data[0]),dataset)
    index=tmp_path/'index';data[1].save(index)
    common=['--dataset',str(dataset),'--index',str(index)]
    trained=tmp_path/'trained'
    assert main(['train',*common,'--out',str(trained)])==0
    digest=sha_file(trained/'registry.json')
    final=tmp_path/'frozen'
    assert main(['calibrate',*common,'--artifact',str(trained),'--trusted-registry-sha',digest,'--out',str(final)])==0
    registry=TrustedRegistry(final,sha_file(final/'registry.json'),require_frozen=True)
    for name in ('M2a','M2b'):
        assert not registry.load(name).policy['high_enabled']
    assert json.loads((final/'calibration-report.json').read_text())['test_evaluation']=='NOT_RUN'
    bundle=data[0];truth={row['listing_id']:row for row in bundle['truth']}
    predictions=[];metrics={}
    for mode in ('cross_channel','to_core_proxy'):
        for cohort in sorted({row['cohort'] for row in bundle['truth'] if row['split']=='validation'}):
            scope=dataset_scope(bundle,'validation',cohort,mode)
            rows=Retriever(scope,data[1]).retrieve_all()
            protocol=mode+'/'+cohort
            metrics[protocol]=metric_summary(scope,rows,truth)
            predictions.extend(dict(protocol=protocol,**row) for row in rows)
    predfile=tmp_path/'baseline.jsonl'
    predfile.write_text(''.join(json.dumps(row)+'\n' for row in predictions),encoding='utf-8')
    baseline_report=tmp_path/'baseline-report.json'
    baseline_report.write_text(json.dumps({'version':'1.0.0','inputs':{'dataset_logical_sha256':bundle['manifest']['logical_sha256']},'training':{'index_sha256':data[1].fingerprint},'repeatability':{'predictions_file_sha256':sha_file(predfile)},'validation':{'protocols':metrics}}),encoding='utf-8')
    evaluated=tmp_path/'evaluated'
    args=['evaluate',*common,'--artifact',str(final),'--trusted-registry-sha',sha_file(final/'registry.json'),'--baseline-report',str(baseline_report),'--baseline-predictions',str(predfile)]
    assert main([*args,'--out',str(evaluated)])==0
    report=json.loads((evaluated/'evaluation-report.json').read_text())
    assert report['high_enabled']=={'M2a':False,'M2b':False}
    assert report['full_validation_is_descriptive_includes_calibration_rows']
    with pytest.raises(SystemExit) as stopped:
        main([*args,'--out',str(tmp_path/'blocked-test'),'--split','test'])
    assert stopped.value.code==2 and not (tmp_path/'blocked-test').exists()
