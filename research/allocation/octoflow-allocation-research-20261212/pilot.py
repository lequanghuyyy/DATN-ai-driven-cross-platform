"""Offline feasibility probe, not a production model. Run with py pilot.py [sales_daily.csv]."""
from pathlib import Path
import sys, json, hashlib
import numpy as np
import pandas as pd
from scipy.special import gammainc

OUT = Path(__file__).resolve().parent
CSV = Path(sys.argv[1]) if len(sys.argv)>1 else OUT.parents[1] / "hm-demo" / "daily_units.csv"
DAYS, SEEDS = 84, 20
START = 3  # 12 sellable units, same daily reset for every policy
GATE = 0.25  # illustrative hurdle in expected extra units per reviewed transfer
POLICIES = ["equal","recency_one_pair","fixed_total_12","static_sku28","daily_mean7"]
SCENARIOS = ["uniform","persistent","switch"]
sales = pd.read_csv(CSV,parse_dates=["date"])
assert not sales.duplicated(["date","sku"]).any()
panel = sales.pivot(index="date",columns="sku",values="qty").asfreq("D").fillna(0).astype(int)
data = panel.iloc[-DAYS-7:].to_numpy()
n = data.shape[1]
totals = data[7:]
static_sku28 = (panel.iloc[-DAYS-28:-DAYS].to_numpy().sum(axis=0)+0.5)/28
forecasts = (np.lib.stride_tricks.sliding_window_view(data[:-1],7,axis=0).sum(axis=-1)+0.5)/7
assert forecasts.shape==totals.shape
def best_move(p,forecast):
    # Only a single donor-receiver pair, 1 or 2 units, minimum one per channel.
    # At equal initial stocks, the best source/receiver are extreme shares.
    lo,hi = p.argmin(axis=-1),p.argmax(axis=-1)
    a,b = forecast*p.min(axis=-1),forecast*p.max(axis=-1)
    g1 = gammainc(4,b)-gammainc(3,a)
    g2 = g1 + gammainc(5,b)-gammainc(2,a)
    m = np.where(np.maximum(g1,g2)>GATE,1+(g2>g1).astype(int),0)
    return lo,hi,m
def recency_target(history):
    score=np.full(history[0].shape,0.5,dtype=float)
    for age,x in enumerate(reversed(history[-28:])):
        score+=x*2**(-age/7)
    w=np.maximum(1,np.floor(score/score.sum(axis=-1,keepdims=True)*1000+0.5).astype(int))
    q,rem=np.divmod(12*w,w.sum(axis=-1,keepdims=True))
    rank=np.argsort(np.argsort(-rem,axis=-1,kind="stable"),axis=-1,kind="stable")
    target=q+(rank<(12-q.sum(axis=-1,keepdims=True)))
    # Adapt the full target to the same one-pair, two-unit maximum.
    move=np.minimum(np.minimum(3-target.min(axis=-1),target.max(axis=-1)-3),2)
    return target.argmin(axis=-1),target.argmax(axis=-1),move
def simulate(scenario):
    rng=np.random.default_rng(12062026)
    shape=(SEEDS,n)
    s,i=np.indices(shape)
    # Each SKU gets an independently shuffled allocation of latent probabilities.
    priors=np.array([.55,.25,.15,.05])[rng.random((*shape,4)).argsort(axis=-1)]
    if scenario=="uniform": priors.fill(.25)
    records={}
    for policy in POLICIES:
        records[policy]={"served":np.zeros(SEEDS,int),"moves":np.zeros(SEEDS,int),"units_moved":np.zeros(SEEDS,int),"history":[]}
    for day,y in enumerate(totals):
        if scenario=="switch" and day==DAYS//2:
            priors=np.roll(priors,1,axis=-1)
        # All policies see identical latent requests. No access to today's counts at decision time.
        sku_idx=np.repeat(np.arange(n),y)
        u=rng.random((SEEDS,len(sku_idx)))
        labels=(u[:,:,None]>np.cumsum(priors,axis=-1)[:,sku_idx,:3]).sum(axis=-1)
        requests=np.zeros((*shape,4),int)
        np.add.at(requests,(np.arange(SEEDS)[:,None],sku_idx[None,:],labels),1)
        assert np.all(requests.sum(axis=-1)==y)
        seq=np.arange(len(sku_idx))-(np.cumsum(y)-y)[sku_idx]
        trace=np.zeros((*shape,int(y.max()),4),np.int8)
        trace[np.arange(SEEDS)[:,None],sku_idx,seq,labels]=1
        cumulative=trace.cumsum(axis=2)
        for name,r in records.items():
            q=np.full((*shape,4),START,int)
            h=r["history"]
            if name=="recency_one_pair" and h:
                donor,dest,move=recency_target(h)
            elif name in ("daily_mean7","fixed_total_12","static_sku28"):
                counts=1+sum(h[-7:],np.zeros_like(q))
                p=counts/counts.sum(axis=-1,keepdims=True)
                mu={"daily_mean7":forecasts[day],"fixed_total_12":12,"static_sku28":static_sku28}[name]
                donor,dest,move=best_move(p,mu)
            else:
                donor=dest=move=np.zeros(shape,int)
            if day==0: assert not move.any()
            q[s,i,donor]-=move
            q[s,i,dest]+=move
            assert (q>=1).all() and (q.sum(axis=-1)==12).all()
            observed=np.minimum(requests,q)
            r["served"]+=observed.sum(axis=(1,2))
            r["moves"]+=(move>0).sum(axis=1)
            r["units_moved"]+=move.sum(axis=1)
            if name=="recency_one_pair":
                h.append(observed)
            elif name in ("daily_mean7","fixed_total_12","static_sku28"):
                # Use only the segment in which all channels were simultaneously available,
                # up to and including the sale exhausting the first channel.
                hit=(cumulative>=q[:,:,None,:]).any(axis=-1)
                end=np.where(hit.any(axis=-1),hit.argmax(axis=-1),cumulative.shape[2]-1)
                h.append(cumulative[s,i,end])
    result={}
    for name,r in records.items():
        result[name]={k:float(r[k].mean()) for k in ("served","moves","units_moved")}
        result[name]["fill_pct"]=100*result[name]["served"]/int(totals.sum())
        result[name]["per_seed"]={k:r[k].tolist() for k in ("served","moves","units_moved")}
    for b in POLICIES[:-1]:
        diff=records["daily_mean7"]["served"]-records[b]["served"]
        result["daily_mean7_minus_"+b]=dict(mean=float(diff.mean()),wins=int((diff>0).sum()),ties=int((diff==0).sum()),losses=int((diff<0).sum()))
    return result
report=dict(source=CSV.name,sha256=hashlib.sha256(CSV.read_bytes()).hexdigest(),skus=n,dates=[str(panel.index[-DAYS].date()),str(panel.index[-1].date())],days=DAYS,replicates=SEEDS,total_units=int(totals.sum()),nonzero_sku_days=int((totals>0).sum()),seed=12062026,
    assumptions=["Preselected historical catalog; missing SKU days counted as zero sales. Sales used as demand proxy.",
    "One fixed H&M total series per SKU, per-day simulated unit channel labels. Uniform or shuffled 55/25/15/5%, with optional day-43 rotation.",
    "Mean7=(past 7 H&M sales total+0.5)/7. Past external aggregates treated as observable, even if simulated quotas would censor them.",
    "Shares estimated from last 7 simulated days until first channel depletion each day, adding 1 to each channel. Plug-in Poisson risk. Fixed total 12 is an ablation. Static SKU baseline uses 28 days preceding evaluation with smoothing +0.5 on the sum.",
    "Daily replenishment/reset to 3 each. One transfer max, leaving 1 each. Expected gain hurdle 0.25 applies only to the three probabilistic policies. Recency target adapted to one pair.",
    "Immediate approvals, no API lags, no cancelled orders or customer substitution. No model training, no actual marketplace traces."],
    results={sc:simulate(sc) for sc in SCENARIOS})
(OUT/"pilot.json").write_text(json.dumps(report,indent=2),encoding="utf-8")
for name,rows in report["results"].items():
    print(name)
    for p,row in rows.items():print(p,{k:round(v,3) for k,v in row.items() if k!="per_seed"})
print({k:v for k,v in report.items() if k not in ("results","assumptions")})
