"""Only evaluate a previously locked choice, including the continuous carry-in."""
import sys
from choose import (GRID,NAMES,METRICS,WORK,START,HERE,REF,COST,timedelta,read,digest,
                    reconcile,table,save,progress,np)
sys.path.insert(0,str(REF))
import inference as inf

WAVES=[f"period_{i:02d}" for i in range(1,9)]+["feb_apr","apr_jun","jun_jul","jul_sep"]


def metrics(row):
    return dict(zip(METRICS,row.tolist(),strict=True))


def ledger(x):
    assert (x[:,0]==x[:,0,:1,:1]).all()
    cold=[]
    eligible=[]
    for d in range(734):
        day=str(START+timedelta(days=d))
        cold.append(dict(date=day,**metrics(x[d,0,0,0])))
        if d>=62:
            for m,name in enumerate(NAMES):
                for i,k in enumerate(GRID):
                    eligible.append(dict(date=day,method=name,k=k,**metrics(x[d,1,m,i])))
    table("daily_cold.csv",cold)
    table("daily_eligible.csv",eligible)


def periods(x,lock):
    values=dict(all=x.sum((0,1)),cold=x[:,0].sum(0),eligible=x[:,1].sum(0),
                early=x[62:510,1].sum(0),last224=x[510:,1].sum(0))
    for i,key in enumerate(WAVES):
        values[key]=x[62+i*56:118+i*56,1].sum(0)
    old={3:read(COST/"periods.json")["3"],20:read(REF/"stock_periods.json")}
    for label,n in zip(("all","cold","eligible","early","last224"),
                       (31788324,4009329,27778995,18802846,8976149)):
        assert (values[label][...,0]==n).all()
    assert (values["last224"][...,9]==20859823).all()
    assert (values["early"][...,16].T==[[r[m] for m in NAMES] for r in lock["scores"]]).all()
    out=[]
    comparisons=[]
    for key,array in values.items():
        for m,name in enumerate(NAMES):
            for j,k in enumerate(GRID):
                r=metrics(array[m,j])
                if k in old:
                    for field in METRICS[:-1]:
                        assert r[field]==old[k][key][name][field],(key,name,field,k)
                out.append(dict(period=key,method=name,k=k,**r,per_1000=r["score"]*1000/r["requested"]))
            for variant,k in (("selected",lock["individual"][name]),("common",lock["common"]),
                              ("base3",3),("base20",20)):
                row=array[m,GRID.index(k)]
                comparisons.append(dict(period=key,method=name,variant=variant,k=k,**metrics(row),
                    delta_vs_3=int(row[-1]-array[m,GRID.index(3),-1]),
                    delta_vs_20=int(row[-1]-array[m,GRID.index(20),-1])))
    table("periods.csv",out)
    save(HERE/"periods.json",out)
    table("comparison.csv",comparisons)


def tests(x,lock):
    assert (inf.B,inf.SEED,inf.LENGTHS)==(49999,19830921,(14,7,28))
    rows=[]
    series=[]
    totals=x.sum(0)
    for m,name in enumerate(NAMES):
        k=lock["individual"][name]
        for b in (3,20):
            a0,b0=GRID.index(k),GRID.index(b)
            delta=totals[m,a0]-totals[m,b0]
            rows.append(dict(method=name,k=k,baseline=b,identical=k==b,
                             score=int(totals[m,a0,-1]),base_score=int(totals[m,b0,-1]),
                             **{"delta_"+s:int(delta[METRICS.index(s)]) for s in
                                ("score","oversold","gap_to_shared","blocked_with_stock","fulfilled","switches")}))
            series.append(x[:,m,a0,-1]-x[:,m,b0,-1])
    daily=np.array(series).T
    assert daily.shape==(224,8)
    result=[]
    for length in inf.LENGTHS:
        rep=inf.block_sums(daily,length,inf.draws(224,length))
        raw=[inf.pvalue(rep[:,i],r["delta_score"]) for i,r in enumerate(rows)]
        adj=inf.holm(raw)
        for i,r in enumerate(rows):
            lo,hi=np.quantile(rep[:,i],[.025,.975])
            if r["identical"]:
                assert raw[i]==adj[i]==1 and lo==hi==r["delta_score"]==0
            result.append(dict(block=length,**r,lo=float(lo),hi=float(hi),p=raw[i],
                               holm=float(adj[i]),reject=bool(adj[i]<=.05)))
    table("tests.csv",result)
    save(HERE/"tests.json",dict(selection=lock,B=inf.B,seed=inf.SEED,contrasts=result))
    for r in result[:8]:
        print(r["method"],r["k"],r["baseline"],r["delta_score"],r["lo"],r["hi"],r["p"],r["holm"])


if __name__=="__main__":
    assert __debug__
    lock=read(HERE/"locked.json")
    check=read(HERE/"replay_checks.json")
    assert lock["plan_sha256"]==check["plan_sha256"]==digest(HERE/"PLAN.md")
    assert lock["selection_code_sha256"]==digest(HERE/"choose.py")
    assert lock["validation_sha256"]==check["validation_sha256"]==digest(WORK/"validation.npy")
    assert digest(WORK/"continuous.npy")==check["full_sha256"]
    a=np.load(WORK/"continuous.npy")
    assert a.shape==(734,2,4,9,14) and np.array_equal(a[62:510,1],np.load(WORK/"validation.npy"))
    x=reconcile(a,False)
    periods(x,lock)
    ledger(x)
    tests(x[510:,1],lock)
    progress("evaluated")
