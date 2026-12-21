"""Paired circular moving-block inference. Requires only NumPy and the two ledgers."""
import csv
import hashlib
import json
from datetime import date, timedelta
from itertools import combinations
from pathlib import Path
import numpy as np

HERE = Path(__file__).resolve().parent
B, SEED, LEVEL = 49999, 19830921, .05
LENGTHS = (14,7,28)
METHODS = ("mean7","poisson22","nb22","lgb22")
PAIRS = list(combinations(range(4),2))
FORECAST = ("absolute_error","brier_sum","nll_sum")
STOCK = ("oversold","blocked_with_stock","gap_to_shared","switches")
PANELS = ("all","sold_in_previous_28d")
ORIGIN = date(2018,9,20)


def digest(p):
    return hashlib.sha256(p.read_bytes()).hexdigest()


def read(name):
    return json.loads((HERE/name).read_text(encoding="utf8"))


def ledgers():
    data = []
    for name in ("forecast","stock"):
        checks = read(name+"_checks.json")
        path = HERE/f"daily_{name}.csv"
        assert checks["plan_sha256"] == digest(HERE/"PLAN.md")
        assert checks["ledger_sha256"] == digest(path)
        fc = name == "forecast"
        fields = ("article_days","units",*FORECAST) if fc else ("requested","article_days",*STOCK)
        panels = PANELS if fc else ("0","1")
        methods = METHODS if fc else (*METHODS,"shared","private")
        n = 224 if fc else 734
        x = np.full((n,2,len(methods),len(fields)),np.nan)
        with path.open(encoding="utf8",newline="") as f:
            for row in csv.DictReader(f):
                d = (date.fromisoformat(row["date"])-ORIGIN).days-(734-n)
                p = panels.index(row["panel" if fc else "eligible"])
                k = methods.index(row["policy"])
                assert 0 <= d < n and np.isnan(x[d,p,k,0])
                x[d,p,k] = [float(row[s]) for s in fields]
        assert np.isfinite(x).all() and (x[:,:,:,:2]==x[:,:,:1,:2]).all()
        data.append(x)
    f,s = data
    assert (f[:,0,0,:2]==s[510:,1,0,1::-1]).all()
    assert (f[:,0,0,:2].sum(axis=0)==[20859823,8976149]).all()
    assert s[:,:,0,0].sum()==31788324
    assert (s[:62,1]==0).all() and (s[:,0,:4]==s[:,0,:1]).all()
    assert (s[:,:,:4]==np.rint(s[:,:,:4])).all()
    return dict(main=(f[:,0],s[:,:,:4].sum(axis=1)),secondary=(f[:,1],s[510:,1,:4]))


def holm(p):
    values = np.asarray(p,float)
    order = values.argsort(kind="stable")
    adj = np.empty_like(values)
    adj[order] = np.minimum(1,np.maximum.accumulate(values[order]*np.arange(len(p),0,-1)))
    return adj


def draws(n,length,b=B):
    rng = np.random.Generator(np.random.PCG64(np.random.SeedSequence([SEED,n,length])))
    return rng.integers(n,size=(b,(n+length-1)//length))


def block_sums(x,length,starts):
    # Prefix sums yield circular block totals without allocating B x days x columns.
    n = len(x)
    full,rem = divmod(n,length)
    assert starts.shape[1]==full+int(rem>0)
    prefix = np.vstack((np.zeros((1,x.shape[1])),np.cumsum(np.concatenate((x,x[:length])),axis=0)))
    block = prefix[length:length+n]-prefix[:n]
    tail = prefix[rem:rem+n]-prefix[:n]
    out = np.empty((len(starts),x.shape[1]))
    for i in range(0,len(out),512):
        sl = slice(i,i+512)
        out[sl] = block[starts[sl,:full]].sum(axis=1)
        if rem:
            out[sl] += tail[starts[sl,-1]]
    return out


def pvalue(rep,obs):
    return (1+int(np.count_nonzero(np.abs(rep-obs)>=abs(obs))))/(len(rep)+1)


def estimates(panel,name,series,length):
    fc = name=="forecast"
    n = len(series)
    raw = series[:,:,2:]
    # Subtract before accumulating. Both models use the same denominators.
    differences = np.column_stack([raw[:,b]-raw[:,a] for a,b in PAIRS])
    x = np.column_stack((series[:,0,:2],differences))
    total = x.sum(axis=0)
    baseline = raw.sum(axis=0)
    reps = block_sums(x,length,draws(n,length))
    assert (reps[:,:2]>0).all()
    fields = FORECAST if fc else STOCK
    for idx,(a,b) in enumerate(PAIRS):
        for k,field in enumerate(fields):
            j = 2+idx*len(fields)+k
            obs,rep = total[j],reps[:,j]
            p = pvalue(rep,obs)
            scales = {"absolute_error":[("mae",0,1),("wape_pp",1,100)],
                      "brier_sum":[("brier",0,1)],"nll_sum":[("nll",0,1)]}
            for metric,den,mult in scales.get(field,[(field,None,1)]):
                rate = mult/total[den] if fc else 1
                effects = mult*rep/reps[:,den] if fc else rep
                low,high = np.quantile(effects,[.025,.975],method="linear")
                assert np.isclose(baseline[b,k]-baseline[a,k],obs,atol=1e-7,rtol=1e-12)
                yield dict(family=panel,experiment=name,block=length,days=n,
                           from_method=METHODS[a],to_method=METHODS[b],metric=metric,
                           test_id=f"{name}_{METHODS[a]}_{METHODS[b]}_{field}",
                           from_value=baseline[a,k]*rate,to_value=baseline[b,k]*rate,
                           delta=obs*rate,low95=low,high95=high,
                           lower_method=METHODS[b] if obs<0 else METHODS[a] if obs>0 else "tie",
                           delta_per_million_requests=None if fc else 1e6*obs/total[0],
                           numerator_delta=obs,p_raw=p)


def compute():
    data = ledgers()
    rows = []
    for panel,(forecast,stock) in data.items():
        for length in LENGTHS:
            tmp = list(estimates(panel,"forecast",forecast,length))
            tmp.extend(estimates(panel,"stock",stock,length))
            unique = {r["test_id"]:r["p_raw"] for r in tmp}
            assert len(unique)==42 and len(tmp)==48
            adjusted = dict(zip(unique,holm(list(unique.values()))))
            for r in tmp:
                r["p_holm"] = adjusted[r["test_id"]]
                r["reject"] = bool(r["p_holm"]<=LEVEL)
            rows.extend(tmp)
    for r in rows:
        siblings = [x for x in rows if (x["family"],x["metric"],x["test_id"]) ==
                     (r["family"],r["metric"],r["test_id"])]
        assert len(siblings)==3 and all(s["delta"]==r["delta"] for s in siblings)
        r["robust"] = all(s["reject"] for s in siblings)
    return rows


def main():
    assert __debug__
    rows = compute()
    out = dict(replicates=B,seed=SEED,level=LEVEL,blocks=LENGTHS,main_block=14,
               methods=METHODS,tests_per_family=42,numpy=np.__version__,plan_sha256=digest(HERE/"PLAN.md"),rows=rows)
    (HERE/"results.json").write_text(json.dumps(out,indent=2,allow_nan=False)+"\n",encoding="utf8")
    with (HERE/"comparisons.csv").open("w",encoding="utf-8-sig",newline="") as f:
        writer = csv.DictWriter(f,fieldnames=list(rows[0]))
        writer.writeheader()
        writer.writerows(rows)
    for panel in ("main","secondary"):
        for length in LENGTHS:
            group = [r for r in rows if r["family"]==panel and r["block"]==length and r["metric"]!="wape_pp"]
            print(panel,length,"rejected",sum(r["reject"] for r in group),"robust",sum(r["robust"] for r in group))


if __name__=="__main__":
    main()
