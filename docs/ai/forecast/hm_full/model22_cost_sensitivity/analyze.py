"""Exact costs, all pairwise intersections and lower envelopes on r >= 0."""
import csv,json,hashlib,sys
from datetime import date,timedelta
from fractions import Fraction as F
from itertools import combinations
from pathlib import Path
import numpy as np

HERE=Path(__file__).resolve().parent
BASE=HERE.parent
REF=BASE/"model22_significance"
OLD=BASE/"cost_sensitivity"
sys.path.insert(0,str(OLD))
from sensitivity import envelope,ranking,read,RATIOS,LOSSES
METHODS=("mean7","poisson22","nb22","lgb22","shared","private")
FORMER=("mean7","poisson","nb2","lightgbm","shared","private")
GROUPS={"four":METHODS[:4],"six":METHODS}
K=(20,3)
LAST=("feb_apr","apr_jun","jun_jul","jul_sep")
FOLDS=tuple(f"period_{i+1:02}" for i in range(8))+LAST
WINDOWS=("all","eligible","last224","cold","early",*FOLDS)
START=date(2018,9,20)
FIELDS=("requested","fulfilled","oversold","blocked_with_stock","rejected_empty","private_days",
        "in_stock_days","to_private","to_shared","article_days","no_forecast","no_signal",
        "empty_hold","decisions","gap_to_shared","switches")
DAYS={20:REF/"daily_stock.csv",3:HERE/"daily_k3.csv"}


def digest(p):
    return hashlib.sha256(p.read_bytes()).hexdigest()


def save(name,data):
    (HERE/name).write_text(json.dumps(data,allow_nan=False,indent=2)+"\n",encoding="utf8")


def output(name,data):
    with (HERE/name).open("w",encoding="utf-8-sig",newline="") as f:
        w=csv.DictWriter(f,fieldnames=list(data[0]))
        w.writeheader()
        w.writerows(data)


def ledgers():
    report=read(HERE/"replay_checks.json")
    assert report["config"]==dict(read(REF/"stock_checks.json")["config"],coefficient=3)
    assert digest(DAYS[3])==report["ledger_sha256"]
    assert digest(DAYS[20])==report["k20_sha256"]==read(REF/"checks.json")["sha256"]["daily_stock.csv"]
    s={}
    for k,path in DAYS.items():
        x=np.zeros((734,2,6,len(FIELDS)),np.int64)
        seen=np.zeros(x.shape[:3],bool)
        with path.open(encoding="utf8",newline="") as src:
            for row in csv.DictReader(src):
                d=(date.fromisoformat(row["date"])-START).days
                pos=(d,int(row["eligible"]),METHODS.index(row["policy"]))
                assert 0<=d<734 and not seen[pos]
                seen[pos]=True
                x[pos]=[int(row[f]) for f in FIELDS]
        assert seen.all() and (x[:,:,:,:14]>=0).all() and not x[:62,1].any()
        assert (x[:,:,:,0]==x[:,:,:,1:5].sum(axis=3)).all()
        assert (x[:,:,:,14]==x[:,:,4:5,1]-x[:,:,:,1]).all()
        assert (x[:,:,:,15]==x[:,:,:,7]+x[:,:,:,8]).all()
        for j in (0,9):
            assert (x[:,:,:,j]==x[:,:,:1,j]).all()
        assert (x[:,:,:4,10:14].sum(axis=3)==x[:,:,:4,9]).all()
        assert (x[:,0,:4]==x[:,0,:1]).all()
        assert (x[:,:,0,0].sum(),x[:,1,0,0].sum(),x[510:,1,0,0].sum())==(31788324,27778995,8976149)
        assert x[510:,1,0,9].sum()==20859823 and x[:,:,0,14].sum()>=0
        s[k]=x
    np.testing.assert_array_equal(s[3][:,:,4:],s[20][:,:,4:])
    np.testing.assert_array_equal(s[3][:,0],s[20][:,0])
    return s


def periods(x):
    parts=dict(all=x.sum(axis=(0,1)),cold=x[:,0].sum(axis=0),eligible=x[:,1].sum(axis=0),
               early=x[62:510,1].sum(axis=0),last224=x[510:,1].sum(axis=0))
    for i,w in enumerate(FOLDS):
        parts[w]=x[62+56*i:118+56*i,1].sum(axis=0)
    assert np.array_equal(parts["eligible"],sum(parts[w] for w in FOLDS))
    return {w:{m:dict(zip(FIELDS,map(int,z))) for m,z in zip(METHODS,parts[w])} for w in WINDOWS}


def meeting(a,b):
    if a==0:
        return "all" if b==0 else "none"
    r=F(-b,a)
    return str(r) if r>=0 else "none"


def generate():
    assert __debug__
    data=ledgers()
    summaries={k:periods(data[k]) for k in K}
    prior={20:read(BASE/"stock_mode_go/results.json")["scenarios"]["cost"],
           3:read(OLD/"k3.json")["scenarios"]["cost"]}
    current=read(REF/"stock_periods.json")
    for w in WINDOWS:
        for m in METHODS:
            assert summaries[20][w][m]=={f:current[w][m][f] for f in FIELDS}
    for k in K:
        for w,p in prior[k].items():
            for m in ("mean7","shared","private"):
                assert summaries[k][w][m]=={f:p[m][f] for f in FIELDS}
    save("periods.json",summaries)
    grid,crossings,intervals,changes,versions=[],[],{},[],[]
    for k in K:
        intervals[k]={}
        for window,rows in summaries[k].items():
            intervals[k][window]={}
            n=rows["shared"]["requested"]
            for loss,field in LOSSES.items():
                keys=dict(k=k,window=window,loss=loss)
                lines={m:(v["oversold"],v[field]) for m,v in rows.items()}
                groups={g:{m:lines[m] for m in methods} for g,methods in GROUPS.items()}
                sol={g:envelope(t) for g,t in groups.items()}
                intervals[k][window][loss]=sol
                for a,b in combinations(METHODS,2):
                    tie=meeting(lines[b][0]-lines[a][0],lines[b][1]-lines[a][1])
                    flags={}
                    for g,sub in groups.items():
                        opt=sol[g]["optimal_closed"]
                        flag=a in opt and b in opt
                        if flag and tie not in ("none","all"):
                            flag=ranking(sub,F(tie))[1][a]==1
                        flags["optimal_"+g]=flag and tie!="none"
                    crossings.append(dict(**keys,left=a,right=b,r_exact=tie,**flags))
                for r in RATIOS:
                    scores,rank=ranking(lines,r)
                    r4=ranking(groups["four"],r)[1]
                    for m in sorted(METHODS,key=rank.get):
                        grid.append(dict(**keys,r=r,method=m,requests=n,oversold=lines[m][0],
                                         loss_units=lines[m][1],total=scores[m],per_1000=1000*scores[m]/n,
                                         rank_four=r4.get(m),rank_six=rank[m]))
                if k==3:
                    for m in METHODS:
                        old=summaries[20][window][m]
                        d={f:rows[m][f]-old[f] for f in ("oversold","blocked_with_stock","gap_to_shared","fulfilled","switches")}
                        a,b=d["oversold"],d[field]
                        diff={f"delta_at_{r}":a*r+b for r in RATIOS}
                        changes.append(dict(window=window,loss=loss,method=m,**d,**diff,
                                            tie_exact=meeting(a,b),lower_at_zero=3 if b<0 else 20 if b>0 else "tie"))
                if window in prior[k]:
                    for m,legacy in zip(METHODS[1:4],FORMER[1:4]):
                        orig=prior[k][window][legacy]
                        a=rows[m]["oversold"]-orig["oversold"]
                        b=rows[m][field]-orig[field]
                        versions.append(dict(**keys,method=m,old_method=legacy,old_oversold=orig["oversold"],
                            old_loss_units=orig[field],delta_oversold=a,delta_loss_units=b,
                            **{f"delta_at_{r}":a*r+b for r in RATIOS}))
    save("intervals.json",intervals)
    for name,rows in [("scores",grid),("crossings",crossings),("k3_minus_k20",changes),("new_minus_12",versions)]:
        output(name+".csv",rows)
        print(name,len(rows))
    print("Full counts",[(m,*[summaries[3]["all"][m][f] for f in ("oversold","gap_to_shared","blocked_with_stock")]) for m in METHODS])


if __name__=="__main__":
    generate()
