"""Rebuild aggregates and all resampling tests directly from the delivered CSVs."""
import csv,json,hashlib
from pathlib import Path
from datetime import date,timedelta
import numpy as np

ROOT=Path(__file__).resolve().parent
REF=ROOT.parent/"model22_significance"
COST=ROOT.parent/"model22_cost_sensitivity"
K=[1,2,3,5,10,15,20,30,50]
MODELS=["mean7","poisson22","nb22","lgb22"]
DAYS=[(date(2018,9,20)+timedelta(days=i)).isoformat() for i in range(734)]
PERIODS=[f"period_{i:02d}" for i in range(1,9)]+["feb_apr","apr_jun","jun_jul","jul_sep"]


def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def rows(name):
    with (ROOT/name).open(encoding="utf-8-sig",newline="") as stream:
        yield from csv.DictReader(stream)


def load(name):
    return json.loads((ROOT/name).read_text(encoding="utf8"))


def ledger():
    a,b=REF/"daily_stock.csv",COST/"daily_k3.csv"
    controls={}
    old={}
    for path,k in ((a,20),(b,3)):
        assert load(path.parent/"checks.json")["sha256"][path.name]==sha(path)
        for row in rows(path):
            d,e,m=row.pop("date"),int(row.pop("eligible")),row.pop("policy")
            if m in MODELS:
                old[d,e,m,k]={key:int(v) for key,v in row.items()}
            elif k==3:
                assert controls[d,e,m]==row
            else:
                controls[d,e,m]=row
    assert len(old)==734*2*4*2 and len(controls)==734*2*2
    cold=list(rows("daily_cold.csv"))
    fields=list(cold[0])[1:]
    assert [r["date"] for r in cold]==DAYS
    days={day:i for i,day in enumerate(DAYS)}
    data=np.zeros((734,2,4,9,len(fields)),np.int64)
    seen=set()
    for name,e in (("daily_cold.csv",0),("daily_eligible.csv",1)):
        for row in rows(name):
            d=row.pop("date")
            i=days[d]
            if e:
                m,k=row.pop("method"),int(row.pop("k"))
                assert i>=62 and (d,m,k) not in seen
                seen.add((d,m,k))
                dest=data[i,e,MODELS.index(m),K.index(k)]
            else:
                dest=data[i,e]
            v={key:int(val) for key,val in row.items()}
            assert set(v)==set(fields)
            dest[...]=[v[key] for key in fields]
            ctrl=controls[d,e,"shared"]
            for key in ("requested","article_days"):
                assert v[key]==int(ctrl[key])
            assert v["requested"]==sum(v[h] for h in ("oversold","rejected_empty","blocked_with_stock","fulfilled"))
            assert v["article_days"]==sum(v[h] for h in ("decisions","empty_hold","no_forecast","no_signal"))
            assert v["switches"]==v["to_private"]+v["to_shared"]
            assert v["gap_to_shared"]==int(ctrl["fulfilled"])-v["fulfilled"]
            assert v["score"]==v["gap_to_shared"]+3*v["oversold"]
    assert len(seen)==672*36
    for (d,e,m,k),v in old.items():
        vec=data[days[d],e,MODELS.index(m),K.index(k)]
        assert all(vec[fields.index(key)]==val for key,val in v.items())
    assert np.all(data[...,fields.index("gap_to_shared")].sum(axis=1).cumsum(axis=0)>=0)
    assert np.all(data[...,fields.index("requested")].sum(axis=(0,1))==31788324)
    return data,fields


def aggregate(data,fields):
    windows={"cold":data[:,0],"early":data[62:510,1],"eligible":data[:,1],
             "last224":data[510:,1],"all":data.sum(1)}
    for j,key in enumerate(PERIODS):
        windows[key]=data[62:,1].reshape(12,56,4,9,len(fields))[j]
    values={key:a.sum(0) for key,a in windows.items()}
    assert np.all(values["early"]+values["last224"]==values["eligible"])
    assert np.all(values["all"]==values["eligible"]+values["cold"])
    for key,n in (("early",18802846),("last224",8976149)):
        assert np.all(values[key][...,fields.index("requested")]==n)
    assert np.all(values["last224"][...,fields.index("article_days")]==20859823)
    lookup={}
    periods=load("periods.json")
    for row,jrow in zip(rows("periods.csv"),periods,strict=True):
        key,m,k=row["period"],row["method"],int(row["k"])
        assert all(str(jrow[h])==v for h,v in row.items())
        v=values[key][MODELS.index(m),K.index(k)]
        assert [int(row[f]) for f in fields]==v.tolist()
        assert abs(float(row["per_1000"])-1000*int(row["score"])/int(row["requested"]))<1e-12
        lookup[key,m,k]=int(row["score"])
    assert len(lookup)==17*36
    lock=load("locked.json")
    assert sha(ROOT/"PLAN.md")==lock["plan_sha256"]==load("replay_checks.json")["plan_sha256"]
    assert lock["selection_code_sha256"]==sha(ROOT/"choose.py")
    ordered=[3]+[k for k in K if k!=3]
    for k,r,s in zip(K,rows("validation.csv"),lock["scores"],strict=True):
        assert {key:int(v) for key,v in r.items()}==s
        assert s["k"]==k and all(s[m]==lookup["early",m,k] for m in MODELS)
        assert s["sum_four"]==sum(s[m] for m in MODELS)
    for m in MODELS+["sum_four"]:
        scores=[lock["scores"][K.index(k)][m] for k in ordered]
        selected=lock["common"] if m=="sum_four" else lock["individual"][m]
        assert selected==ordered[scores.index(min(scores))]
    count=0
    for row in rows("comparison.csv"):
        key,m,k=row["period"],row["method"],int(row["k"])
        assert k==dict(selected=lock["individual"][m],common=lock["common"],base3=3,base20=20)[row["variant"]]
        assert all(int(row[h])==values[key][MODELS.index(m),K.index(k),j] for j,h in enumerate(fields))
        for b in (3,20):
            assert int(row["delta_vs_"+str(b)])==lookup[key,m,k]-lookup[key,m,b]
        count+=1
    assert count==17*4*4
    return lock


def inference(data,fields,lock):
    result=load("tests.json")
    assert result["selection"]==lock and (result["B"],result["seed"])==(49999,19830921)
    for row,stored in zip(rows("tests.csv"),result["contrasts"],strict=True):
        assert {key:str(v) for key,v in stored.items()}==row
    assert len(result["contrasts"])==24
    for length in (7,14,28):
        tests=[r for r in result["contrasts"] if r["block"]==length]
        assert {(r["method"],r["baseline"]) for r in tests}=={(m,b) for m in MODELS for b in (3,20)}
        deltas=[]
        for r in tests:
            m,k,b=r["method"],r["k"],r["baseline"]
            assert k==lock["individual"][m] and r["identical"]==(k==b)
            x=data[510:,1,MODELS.index(m)]
            delta=x[:,K.index(k)]-x[:,K.index(b)]
            for h in fields:
                if "delta_"+h in r:
                    assert r["delta_"+h]==delta[:,fields.index(h)].sum()
            assert r["score"]==x[:,K.index(k),fields.index("score")].sum()
            assert r["base_score"]==x[:,K.index(b),fields.index("score")].sum()
            deltas.append(delta[:,fields.index("score")])
        x=np.column_stack(deltas)
        gen=np.random.default_rng([19830921,224,length])
        reps=np.empty((49999,8),np.int64)
        # Explicit calendar indices and frequencies, no prefix sums or library Holm.
        for j in range(0,len(reps),256):
            target=reps[j:j+256]
            starts=gen.integers(0,224,(len(target),224//length,1))
            days=(starts+np.arange(length))%224
            counts=np.zeros((len(target),224),np.int64)
            np.add.at(counts,(np.arange(len(target))[:,None],days.reshape(-1,224)),1)
            assert (counts.sum(axis=1)==224).all()
            target[:]=counts@x
        p=[]
        for i,r in enumerate(tests):
            obs=int(x[:,i].sum())
            sorted_rep=np.sort(reps[:,i])
            assert np.allclose(np.interp(np.array([.025,.975])*49998,np.arange(49999),sorted_rep),
                               [r["lo"],r["hi"]],rtol=0,atol=1e-9)
            left,right=obs-abs(obs),obs+abs(obs)
            v=(1+int(((sorted_rep<=left)|(sorted_rep>=right)).sum()))/50000
            assert v==r["p"]
            p.append(v)
        for i,r in enumerate(tests):
            correction=max(q*sum(t>=q for t in p) for q in p if q<=p[i])
            assert abs(min(1,correction)-r["holm"])<1e-12 and (correction<=.05)==r["reject"]


if __name__=="__main__":
    assert __debug__
    data,fields=ledger()
    lock=aggregate(data,fields)
    inference(data,fields,lock)
    paths=[p for p in ROOT.iterdir() if p.suffix in (".py",".csv",".json") and
           p.name not in ("checks.json","progress.json")]+[ROOT/"PLAN.md"]
    audit=dict(verified=True,days=734,branches=36,requests_each=31788324,
               compared_policy_days_by_eligibility=734*2*4*2,period_rows=612,
               circular_replicates_per_length=49999,bootstrap_contrasts_verified=24,
               source_files={str(p.relative_to(ROOT.parent)).replace(chr(92),"/"):sha(p)
                  for p in (REF/"daily_stock.csv",REF/"inference.py",COST/"daily_k3.csv",
                            REF/"paired_stock.py",ROOT.parent/"stock_mode_go/bridge_test.go")},
               sha256={p.name:sha(p) for p in sorted(paths)})
    (ROOT/"checks.json").write_text(json.dumps(audit,indent=2)+"\n",encoding="utf8")
    from choose import progress
    progress("verified")
    print("Verified all periods, comparison arms and 24 bootstrap results.")
