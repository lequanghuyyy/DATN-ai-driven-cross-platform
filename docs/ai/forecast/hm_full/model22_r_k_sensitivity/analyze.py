"""Exact validation choices, signed cost differences and paired daily inference."""
from pathlib import Path
from fractions import Fraction as F
from itertools import combinations
import csv,hashlib,json,sys
import numpy as np

HERE=Path(__file__).resolve().parent
SRC=HERE.parent/"model22_k_search"
REF=HERE.parent/"model22_significance"
sys.path[:0]=[str(SRC),str(REF)]
import audit as original
import inference as boot

M=("mean7","poisson22","nb22","lgb22")
K=(1,2,3,5,10,15,20,30,50)
R=tuple(map(F,(0,.25,.5,.75,1,1.5,2,2.5,3,4,5,6,10,15,20,30,50,100)))
FIXED=(30,30,15,5)
PLAN="c4f6ea7df5198e9256f58bf635836193222800e12bb4d335a6f94971bcaca221"


def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def write(name,rows):
    with (HERE/name).open("w",encoding="utf-8-sig",newline="") as f:
        w=csv.DictWriter(f,fieldnames=list(rows[0]))
        w.writeheader()
        w.writerows(rows)


def inputs():
    checks=original.load("checks.json")
    assert checks["verified"] and sha(HERE/"PLAN.md")==PLAN
    for name,h in checks["sha256"].items():
        assert sha(SRC/name)==h,name
    assert sha(REF/"inference.py")==checks["source_files"]["model22_significance/inference.py"]
    data,fields=original.ledger()
    lock=original.aggregate(data,fields)
    assert tuple(lock["individual"][m] for m in M)==FIXED
    assert M==tuple(original.MODELS) and K==tuple(original.K)
    pair=data[..., [fields.index("oversold"),fields.index("gap_to_shared")]]
    return pair[62:510,1].sum(0),dict(last224=pair[510:,1],all=pair.sum(1))


def cost(line,r):
    return int(line[0])*r+int(line[1])


def ties(lines,r):
    scores=[cost(line,r) for line in lines]
    low=min(scores)
    return [k for k,s in zip(K,scores) if s==low]


def choose(train,scheme,r):
    if scheme=="A":
        return FIXED
    return tuple(min(ties(lines,r),key=lambda k:(k!=3,k)) for lines in train)


def crossing(a,b):
    slope=int(a[0])-int(b[0])
    if slope:
        return F(int(b[1])-int(a[1]),slope)


def points(train):
    bounds={F(0)}
    for lines in train:
        for i,j in combinations(range(len(K)),2):
            r=crossing(lines[i],lines[j])
            if r is not None and r>=0 and K[i] in ties(lines,r):
                bounds.add(r)
    return bounds


def cells(bounds):
    ordered=sorted(bounds)
    for left,right in zip(ordered,ordered[1:]+[None]):
        yield left,left,left
        yield left,right,(left+right)/2 if right is not None else left+1


def span(lo,hi,lc,hc):
    if lo==hi:
        return "{"+str(lo)+"}"
    return ("[" if lc else "(")+str(lo)+", "+("inf" if hi is None else str(hi))+("]" if hc else ")")


def lines_for(totals,ks):
    return [totals[i,K.index(k)] for i,k in enumerate(ks)]


def intervals(train,window,scheme,totals):
    bounds={F(0)} if scheme=="A" else points(train)
    for left,right,r in cells(bounds.copy()):
        lines=lines_for(totals,choose(train,scheme,r))
        root=crossing(lines[3],lines[0])
        if root is not None and left<root and (right is None or root<right):
            bounds.add(root)
    parts=[]
    compressed=[]
    for left,right,r in cells(bounds):
        ks=choose(train,scheme,r)
        lines=lines_for(totals,ks)
        a,b=(lines[3]-lines[0]).tolist()
        delta=a*r+b
        win="lgb22" if delta<0 else "mean7" if delta>0 else "tie"
        single=left==right
        row=dict(window=window,scheme=scheme,domain=span(left,right,single,single),
                 left=str(left),right="inf" if right is None else str(right),point=single,
                 **dict(zip(M,ks)),delta_oversold=a,delta_gap=b,winner=win)
        for i,m in enumerate(M):
            row["optimal_"+m]="|".join(map(str,ties(train[i],r))) if scheme=="B" else str(ks[i])
        parts.append(row)
        if compressed and compressed[-1][0]==win:
            compressed[-1][2]=right
            compressed[-1][4]=single
        else:
            compressed.append([win,left,right,single,single])
    summary=[dict(window=window,scheme=scheme,winner=w,domain=span(l,h,lc,hc),
                  left=str(l),right="inf" if h is None else str(h),left_closed=lc,right_closed=hc)
             for w,l,h,lc,hc in compressed]
    return parts,summary


def grid(train,window,daily):
    rows=[]
    deltas=[]
    totals=daily.sum(0)
    for scheme in ("A","B"):
        for r in R:
            ks=choose(train,scheme,r)
            lines=lines_for(totals,ks)
            row=dict(window=window,scheme=scheme,r=float(r))
            for m,k,line in zip(M,ks,lines):
                row["k_"+m]=k
                row["score_"+m]=float(cost(line,r))
                row["over_"+m],row["gap_"+m]=line.tolist()
            a,b=(lines[3]-lines[0]).tolist()
            row.update(delta_oversold=a,delta_gap=b,delta=float(a*r+b))
            rows.append(row)
            diff=daily[:,3,K.index(ks[3])]-daily[:,0,K.index(ks[0])]
            # Multiples of 1/4 are exact in binary, including score ties.
            deltas.append(diff[:,0]*float(r)+diff[:,1])
    x=np.column_stack(deltas)
    assert np.array_equal(x.sum(0),[row["delta"] for row in rows])
    return rows,x


def tests(rows,x):
    assert (boot.B,boot.SEED,boot.LENGTHS)==(49999,19830921,(14,7,28))
    out=[]
    for block in boot.LENGTHS:
        sims=boot.block_sums(x,block,boot.draws(len(x),block))
        raw=[boot.pvalue(sims[:,i],row["delta"]) for i,row in enumerate(rows)]
        adjusted=boot.holm(raw)
        for j,row in enumerate(rows):
            lo,hi=np.quantile(sims[:,j],[.025,.975])
            out.append(dict(window=row["window"],block=block,scheme=row["scheme"],r=row["r"],
                   k_mean7=row["k_mean7"],k_lgb22=row["k_lgb22"],delta=row["delta"],
                   lo=float(lo),hi=float(hi),p=raw[j],holm=float(adjusted[j]),reject=bool(adjusted[j]<=.05)))
        print(rows[0]["window"],block,"min Holm",min(adjusted),"rejections",int((adjusted<=.05).sum()))
    return out


def main():
    assert __debug__
    train,windows=inputs()
    assert choose(train,"B",F(3))==FIXED
    results=dict(plan_sha256=PLAN,source_checks_sha256=sha(SRC/"checks.json"),
                 seed=boot.SEED,replicates=boot.B,grid=[],segments=[],intervals=[],tests=[])
    for window,daily in windows.items():
        for scheme in ("A","B"):
            sections,merged=intervals(train,window,scheme,daily.sum(0))
            results["segments"].extend(sections)
            results["intervals"].extend(merged)
        rows,x=grid(train,window,daily)
        results["grid"].extend(rows)
        results["tests"].extend(tests(rows,x))
    for name in ("grid","segments","intervals","tests"):
        write(name+".csv",results[name])
    (HERE/"results.json").write_text(json.dumps(results,indent=2,allow_nan=False)+"\n",encoding="utf8")


if __name__=="__main__":
    main()
