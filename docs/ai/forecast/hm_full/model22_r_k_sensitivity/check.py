"""Independent checks using all line intersections and explicit circular indices."""
from fractions import Fraction as Q
from itertools import combinations,product
from pathlib import Path
import csv,hashlib,json
import numpy as np

P=Path(__file__).resolve().parent
S=P.parent/"model22_k_search"
M=("mean7","poisson22","nb22","lgb22")
priority=(3,1,2,5,10,15,20,30,50)
grid=[0,.25,.5,.75,1,1.5,2,2.5,3,4,5,6,10,15,20,30,50,100]


def read(path):
    with path.open(encoding="utf-8-sig",newline="") as f:
        yield from csv.DictReader(f)


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def covers(row,r):
    closed=row.get("point")
    a=Q(row["left"])
    b=row["right"]
    return (r>a or (r==a and row.get("left_closed",closed))) and (
        b=="inf" or r<Q(b) or (r==Q(b) and row.get("right_closed",closed)))


def one(rows,r):
    found=[v for v in rows if covers(v,r)]
    assert len(found)==1
    return found[0]


def geometry(results):
    lines={(row["period"],row["method"],int(row["k"])):(int(row["oversold"]),int(row["gap_to_shared"]))
           for row in read(S/"periods.csv")}
    def score(w,m,k,r):
        a,b=lines[w,m,k]
        return a*r+b
    def best(m,r):
        scores=[score("early",m,k,r) for k in priority]
        return [k for k,v in zip(priority,scores) if v==min(scores)]
    fixed={m:best(m,3)[0] for m in M}
    assert fixed==json.loads((S/"locked.json").read_text())["individual"]
    counts={}
    for w,scheme in product(("all","last224"),"AB"):
        def subset(name):
            return [row for row in results[name] if row["window"]==w and row["scheme"]==scheme]
        bounds={Q(0)}
        def add(x,y):
            if x[0]!=y[0]:
                t=Q(y[1]-x[1],x[0]-y[0])
                if t>=0:
                    bounds.add(t)
        for m in M:
            for k,h in combinations(priority,2):
                add(lines["early",m,k],lines["early",m,h])
        for k,h in product(priority,repeat=2):
            add(lines[w,"mean7",k],lines[w,"lgb22",h])
        segments,intervals=subset("segments"),subset("intervals")
        for rec in segments+intervals:
            assert Q(rec["left"]) in bounds and (rec["right"]=="inf" or Q(rec["right"]) in bounds)
        ordered=sorted(bounds)
        probes=bounds|{(a+b)/2 for a,b in zip(ordered,ordered[1:])}|{ordered[-1]+1}
        counts[w+"_"+scheme]=len(probes)
        for r in probes:
            cell=one(segments,r)
            for m in M:
                choices=best(m,r) if scheme=="B" else [fixed[m]]
                assert cell[m]==choices[0]
                assert sorted(choices)==list(map(int,cell["optimal_"+m].split("|")))
            diff=score(w,"lgb22",cell["lgb22"],r)-score(w,"mean7",cell["mean7"],r)
            assert diff==cell["delta_oversold"]*r+cell["delta_gap"]
            assert one(intervals,r)["winner"]==cell["winner"]==("mean7" if diff>0 else "lgb22" if diff<0 else "tie")
        for r,row in zip(grid,subset("grid"),strict=True):
            assert r==row["r"]
            for m in M:
                k=one(segments,Q(r))[m]
                assert k==row["k_"+m] and score(w,m,k,r)==row["score_"+m]
                assert lines[w,m,k]==(row["over_"+m],row["gap_"+m])
            assert row["delta"]==row["score_lgb22"]-row["score_mean7"]
    return counts


def infer(results):
    days=[v["date"] for v in read(S/"daily_cold.csv")]
    positions={d:i for i,d in enumerate(days)}
    assert len(positions)==734 and days[510]=="2020-02-12"
    raw={(model,k):np.zeros((734,2),np.int64) for model in ("mean7","lgb22") for k in priority}
    for v in read(S/"daily_eligible.csv"):
        key=v["method"],int(v["k"])
        if key in raw:
            raw[key][positions[v["date"]]]=[int(v["oversold"]),int(v["fulfilled"])]
    # Cold observations are identical in every branch. Direct differences use
    # fulfilled with a minus sign, so both cold and the shared control cancel.
    for window,n in (("last224",224),("all",734)):
        items=[v for v in results["grid"] if v["window"]==window]
        columns=[]
        for row in items:
            y=raw["lgb22",row["k_lgb22"]]-raw["mean7",row["k_mean7"]]
            x=y[-n:,0]*row["r"]-y[-n:,1]
            assert x.sum()==row["delta"]
            columns.append(x)
        daily=np.column_stack(columns)
        for length in (14,7,28):
            tests=[v for v in results["tests"] if v["window"]==window and v["block"]==length]
            assert len(tests)==len(items)==36
            rng=np.random.default_rng([19830921,n,length])
            reps=np.empty((49999,36))
            for start in range(0,49999,512):
                dest=reps[start:start+512]
                size=len(dest)
                starts=rng.integers(n,size=(size,(n+length-1)//length))
                days=(starts[:,:,None]+np.arange(length)).reshape(size,-1)[:,:n]%n
                offsets=(days+np.arange(size)[:,None]*n).ravel()
                weights=np.bincount(offsets,minlength=n*size).reshape(size,n)
                assert np.all(weights.sum(1)==n)
                dest[:]=weights@daily
            p=[]
            for i,(v,t) in enumerate(zip(items,tests)):
                assert all(v[f]==t[f] for f in ("scheme","r","k_mean7","k_lgb22","delta"))
                observed=v["delta"]
                a,b=sorted((0,2*observed))
                both=(reps[:,i]<=a)|(reps[:,i]>=b)
                p.append((int(both.sum())+1)/50000)
                assert p[i]==t["p"]
                ordered=np.sort(reps[:,i])
                ci=[np.interp(k*49998/40,np.arange(49999),ordered) for k in (1,39)]
                assert np.allclose(ci,[t["lo"],t["hi"]],rtol=0,atol=1e-8)
            for t in tests:
                adj=min(1,max(q*sum(z>=q for z in p) for q in p if q<=t["p"]))
                assert abs(t["holm"]-adj)<1e-12 and t["reject"]==(adj<=.05)
            print(window,length,"matched all 36")


if __name__=="__main__":
    assert __debug__
    results=json.loads((P/"results.json").read_text())
    assert digest(P/"PLAN.md")==results["plan_sha256"]
    assert digest(S/"checks.json")==results["source_checks_sha256"]
    for key in ("intervals","segments","grid","tests"):
        for row,obj in zip(read(P/(key+".csv")),results[key],strict=True):
            assert row=={f:str(v) for f,v in obj.items()}
    probes=geometry(results)
    infer(results)
    checks=dict(verified=True,probes=probes,grid_rows=72,tests_verified=216,draws_each=49999,
        sha256={p.name:digest(p) for p in sorted(P.iterdir()) if p.is_file() and p.name!="checks.json"})
    (P/"checks.json").write_text(json.dumps(checks,indent=2)+"\n",encoding="utf8")
    print(probes)
