import csv
import json
import pytest
from study25 import prepare, rq1, grade, FIELDS, csv_write
from study25_rq2 import analyze, precision_bootstrap
@pytest.fixture
def kit(tmp_path):
    prepare(tmp_path)
    return tmp_path
def read(path):
    with path.open(encoding="utf-8",newline="") as f:return list(csv.DictReader(f))
def test_packets_equivalent_blind_and_reproducible(kit):
    m=json.loads((kit/"kit-manifest.json").read_text(encoding="utf-8"));assert m["equivalence"]["A"]==m["equivalence"]["B"]
    a=json.loads((kit/"packet-A.json").read_text(encoding="utf-8"));b=json.loads((kit/"packet-B.json").read_text(encoding="utf-8"));assert len(a["listings"])==33
    assert not {r["listing_id"] for r in a["listings"]}&{r["listing_id"] for r in b["listings"]}
    assert all("case" not in r and r["synthetic"] for r in a["listings"])
    with pytest.raises(ValueError):prepare(kit)
    second=kit/"second";prepare(second);assert (second/"kit-manifest.json").read_bytes()==(kit/"kit-manifest.json").read_bytes()
def test_grade_stops_only_at_correct(kit):
    rows=[r for r in read(kit/"facilitator-key.csv") if r["packet"]=="A"]
    csv_write(kit/"answers.csv",list(rows[0]),rows);assert grade(kit/"facilitator-key.csv",kit/"answers.csv","A")["correct_verified"]
    rows[0]["action"]="create";csv_write(kit/"answers.csv",list(rows[0]),rows);assert grade(kit/"facilitator-key.csv",kit/"answers.csv","A")["remaining_errors"]==1
    rows.append(rows[0]);csv_write(kit/"answers.csv",list(rows[0]),rows)
    with pytest.raises(ValueError):grade(kit/"facilitator-key.csv",kit/"answers.csv","A")
def test_empty_humans_not_run(kit):assert rq1(kit/"observations-template.csv")["status"]=="NOT_RUN"
def test_paired_exclusions_and_completion_denominator(kit):
    r=rq1(kit/"synthetic-observations.csv");assert r["human_participants"]==0 and r["paired_participants"]==4
    assert r["excluded_pairs"]=={"missing_condition":1,"zero_manual_denominator":1}
    assert r["completion"]["ai03"]["rate"]==5/6
    assert r["metrics_paired_complete"]["manual/active_s"]["n"]==4
    assert r["paired_active_savings_percent"]["median"]==pytest.approx(100*30/110)
    assert r["paired_active_minutes_saved"]["median"]==.5
@pytest.mark.parametrize("kind",["duplicate","mixed_source","bad_wait","wrong_assignment","wrong_order","incorrect_complete","missing_time"])
def test_invalid_or_missing_measurement(kit,kind):
    rows=read(kit/"synthetic-observations.csv")[:2]
    if kind=="duplicate":rows.append(rows[0])
    if kind=="mixed_source":rows[0]["data_kind"]="human"
    if kind=="bad_wait":rows[0]["network_wait_s"]="NaN"
    if kind=="wrong_assignment":rows[0]["packet"]="B"
    if kind=="wrong_order":rows[1]["start_utc"]=rows[0]["start_utc"]
    if kind=="incorrect_complete":rows[0]["remaining_errors"]="1"
    if kind=="missing_time":rows[0]["start_utc"]=""
    csv_write(kit/"input.csv",FIELDS,rows)
    if kind=="missing_time":assert rq1(kit/"input.csv")["excluded_pairs"]=={"missing_timing":1}
    else:
        with pytest.raises(ValueError):rq1(kit/"input.csv")
def test_rq2_frozen_input_rejected_before_read(tmp_path):
    f=tmp_path/"bad";f.write_text("{}")
    with pytest.raises(ValueError,match="anchor"):analyze(tmp_path,f,f,f,f,2)

@pytest.mark.parametrize("kind",["pii_id","false_human"])
def test_anonymous_source_labels(kit,kind):
    rows=read(kit/"synthetic-observations.csv")[:2]
    if kind=="pii_id": rows[0]["participant_id"]="Nguyen"
    else:
        for r in rows:r["data_kind"]="human"
    csv_write(kit/"input.csv",FIELDS,rows)
    with pytest.raises(ValueError):rq1(kit/"input.csv")

def test_missing_sku_is_verification_not_committable_match(kit):
    packet=json.loads((kit/"packet-A.json").read_text(encoding="utf-8"))
    key={r["listing_id"]:r for r in read(kit/"facilitator-key.csv") if r["packet"]=="A"}
    for r in packet["listings"]:
        if not r["sku"]:assert key[r["listing_id"]]["action"] in {"verify","reconcile"}


def test_r1_failed_attempt_metrics_preserved_without_savings(kit):
    rows=read(kit/"synthetic-observations.csv")[:5]
    rows[1].update(status="timeout",remaining_errors="2",correct_verified="false",clicks="22",corrections="4")
    rows[3].update(status="timeout",remaining_errors="7",correct_verified="false",clicks="37",corrections="8")
    rows[4].update(status="aborted",remaining_errors="9",correct_verified="false",clicks="9",corrections="3",start_utc="",end_utc="",network_wait_s="")
    csv_write(kit/"failed.csv",FIELDS,rows);r=rq1(kit/"failed.csv")
    assert r["attempt_outcomes"]["manual"]=={"complete":1,"timeout":1,"aborted":1}
    assert r["attempt_outcomes"]["ai03"]=={"complete":1,"timeout":1,"aborted":0}
    all_=r["metrics_all_attempts"]
    assert all_["manual/remaining_errors"]["n"]==3 and all_["manual/remaining_errors"]["median"]==7
    assert all_["ai03/remaining_errors"]["n"]==2 and all_["ai03/remaining_errors"]["median"]==1
    assert all_["manual/active_s"]["n"]==2
    assert all_["manual/clicks"]["n"]==3
    assert all_["manual/corrections"]["median"]==3
    assert r["metrics_correct_attempts"]["manual/remaining_errors"]["n"]==1
    assert r["paired_participants"]==0 and r["paired_active_savings_percent"]["median"] is None
    assert r["excluded_pairs"]=={"incomplete_pair":2,"missing_condition":1}

@pytest.mark.parametrize("components",[0,1])
def test_r2_insufficient_components_never_bootstrap(components,monkeypatch):
    def forbidden(*a,**kw):raise AssertionError("RNG must not run below2 components")
    monkeypatch.setattr("study25_rq2.random.Random",forbidden)
    e={"M2b":[("f","f",True)] if components else [],"M3b":[("f","f",False)] if components else []}
    r=precision_bootstrap(e)
    assert r["components"]==components and r["valid_bootstrap_samples"]==0
    assert r["paired_family_image_component_95"]==[None,None]
    assert r["ci_reason"]=="INSUFFICIENT_COMPONENTS"


def test_r2_sufficient_components_reproducible():
    edges={"M2b":[("a","a",True),("b","b",False)],"M3b":[("a","a",True),("b","b",True)]}
    a=precision_bootstrap(edges,100);b=precision_bootstrap(edges,100)
    assert a==b and a["ci_status"]=="ESTIMATED" and a["valid_bootstrap_samples"]==100
    assert all(x is not None for x in a["paired_family_image_component_95"])


def test_r2_two_components_but_unresolved():
    r=precision_bootstrap({"M2b":[("a","b",None)],"M3b":[("a","b",None)]},10)
    assert r["components"]==2 and r["ci_reason"]=="NO_RESOLVED_BOOTSTRAP_SAMPLES"
    assert r["paired_family_image_component_95"]==[None,None]


def test_r1_aborted_pair_with_missing_timing_keeps_actions(kit):
    rows=read(kit/"synthetic-observations.csv")[4:6]
    rows[0].update(status="aborted",remaining_errors="9",correct_verified="false",start_utc="",end_utc="",network_wait_s="")
    csv_write(kit/"aborted-pair.csv",FIELDS,rows);r=rq1(kit/"aborted-pair.csv")
    assert r["metrics_all_attempts"]["manual/remaining_errors"]["median"]==9
    assert r["metrics_all_attempts"]["manual/clicks"]["n"]==1
    assert r["metrics_all_attempts"]["manual/active_s"]["n"]==0
    assert r["metrics_all_attempts"]["manual/active_s"]["median"] is None
    assert r["paired_participants"]==0 and r["excluded_pairs"]=={"missing_timing":1}
