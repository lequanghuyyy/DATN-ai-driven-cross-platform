"""Independent quota, order, baseline, channel-model and result checks."""
import csv
import json
from datetime import date,timedelta

from allocation import HERE, FIELDS, METHODS, np, serve, quota
from design import CACHE, OUT
from engine import private
from replay import params, SCENARIOS


def event_examples():
    rng = np.random.default_rng(20261213)
    # Compare the instrumented event code with the previous private-stock simulator.
    for _ in range(2000):
        s,n = map(int,rng.integers(0,80,size=2))
        a = int(rng.integers(0,s+1))
        ts = np.sort(rng.uniform(0.,43200.,size=n))
        ch = rng.integers(0,2,size=n,dtype=np.int8)
        lag = int(rng.choice([0,60,300,1800]))
        f0,f1,b0,b1,m,w,r0,r1 = serve(s,a,n,ts,ch,lag)
        assert private(s,a,n,ts,ch,lag,0)==(f0,f1,0,b0+b1,m)
        assert f0+f1+r0+r1==s and min(r0,r1)>=0 and w<=b0+b1
    ts = np.array([30.,120.,450.])
    ch = np.zeros(3,np.int8)
    assert serve(2,1,3,ts,ch,300)==(2,0,1,0,1,1,0,0)
    assert serve(1,0,3,ts,ch,300)==(0,0,3,0,0,0,0,1)


def from_history(m,h,t):
    raw = np.array([np.log((h[-7:].sum()+.5)/7),np.log((h.sum()+.5)/len(h)),
                    np.log1p(h[-1]),np.log1p(h[-7]),np.mean(h>0),np.log(len(h))])
    day = (date(2018,9,20)+timedelta(days=t)).weekday()
    return np.r_[(raw-m["mean"])/m["scale"],np.arange(1,7)==day]


def check_quota():
    model = json.loads((HERE/"channel_models.json").read_text())["channels"]
    coef = params()
    rng = np.random.default_rng(20261213)
    weights = 2.**(-np.arange(28)/7.)
    for sample in range(1500):
        t = int(rng.integers(62,734))
        f = max(0,t-int(rng.integers(7,45)))
        s = int(rng.integers(0,80))
        history = rng.integers(0,20,size=(2,734),dtype=np.int32)
        h = history[:,max(t-28,f):t].astype(float)
        v = (t-62)//56
        means = np.empty((5,2))
        means[0] = .5+h[:,::-1] @ weights[:h.shape[1]]
        means[1] = (.5+h[:,-7:].sum(axis=1))/7
        means[4] = h.sum(axis=1)
        for j in (0,1):
            fold = model[str(j+1)][v]
            raw = from_history(fold,h[j],t)
            for k,name in enumerate(("poisson","nb2")):
                fit = fold[name]
                assert fit["l2"]==min(fit["search"],key=lambda r:r["val_nll"])["l2"]
                means[2+k,j] = np.exp(raw @ fit["coef"]+fit["intercept"])
        for k in range(5):
            actual = quota(k,t,f,s,history[0],history[1],coef,weights)
            base = int(s>=2)
            want = base+(s-2*base)*means[k,0]/means[k].sum()
            assert abs(actual-want)<=.50000001
            # Future sales and today's orders must not change an opening allocation.
            history[:,t:] += 100
            assert actual == quota(k,t,f,s,history[0],history[1],coef,weights)


def check_output():
    results = json.loads((HERE/"replay.json").read_text())
    assert set(results)==set(SCENARIOS)
    for variant,result in results.items():
        windows = result["periods"]
        for key,row in windows["all"].items():
            assert row["requested"]==31788324
            assert row["gap_to_pool"]>=0 and row["oversold"]==0
            assert row["morning_units"]>=row["morning_shifts"]
            assert row["blocked_in_transit"]<=row["blocked_with_stock"]
            assert row["blocked_opened_with_one"]<=row["blocked_with_stock"]
            if not result["lag_seconds"]:
                assert not row["blocked_in_transit"]
            for field in FIELDS:
                assert row[field]==windows["cold"][key][field]+windows["eligible"][key][field]
    with (HERE/"comparison.csv").open(encoding="utf-8-sig") as f:
        lines = list(csv.DictReader(f))
    assert len(lines)==len(SCENARIOS)*9*len(METHODS)
    for r in lines:
        x = results[r["scenario"]]["periods"][r["window"]][r["method"]]
        assert all(float(r[k])==v for k,v in x.items())
    old = json.loads((OUT/"simulation/replay.json").read_text())["move_last"]["periods"]["all"]["private"]
    new = results["base"]["periods"]["all"]["weighted28"]
    for field in ("fulfilled","oversold","blocked_with_stock","transfers","rejected_empty"):
        assert new[field]==old[field]
    return len(lines)


def by_article():
    raw = np.load(CACHE/"paired_channel.npy",mmap_mode="r")
    active = raw[:,0,0,0]>0
    assert active.sum()==104547
    out = {}
    for k in range(1,len(METHODS)):
        diff = raw[active,0,k,1].astype(np.int64)-raw[active,0,0,1]
        out[METHODS[k]] = dict(more=int((diff>0).sum()),unchanged=int((diff==0).sum()),
                               fewer=int((diff<0).sum()),gains=int(diff[diff>0].sum()),
                               losses=int(-diff[diff<0].sum()),net=int(diff.sum()))
    return out


if __name__=="__main__":
    event_examples()
    check_quota()
    report = dict(sample_event_streams=2000,checked_quota_decisions=7500,matched_previous_baseline=True,
                  checked_csv_rows=check_output(),fulfilled_vs_weighted28=by_article())
    print(report)
    (HERE/"checks.json").write_text(json.dumps(report,indent=2)+"\n")

