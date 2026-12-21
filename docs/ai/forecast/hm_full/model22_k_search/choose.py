"""Lock model-specific and shared k using eligible days in waves 1--8 only."""
from pathlib import Path
from datetime import date,timedelta,datetime,timezone
import numpy as np
import hashlib,json,csv

HERE=Path(__file__).resolve().parent
BASE=HERE.parent
REF=BASE/"model22_significance"
COST=BASE/"model22_cost_sensitivity"
WORK=BASE.parents[3]/"apps/ai/results/hm_all/model22_k_search"
GRID=(1,2,3,5,10,15,20,30,50)
NAMES=("mean7","poisson22","nb22","lgb22")
START=date(2018,9,20)
CUTOFF=START+timedelta(days=510)
FIELDS=("requested","fulfilled","oversold","blocked_with_stock","rejected_empty","private_days",
        "in_stock_days","to_private","to_shared","article_days","no_forecast","no_signal",
        "empty_hold","decisions")
METRICS=(*FIELDS,"gap_to_shared","switches","score")


def read(p):
    return json.loads(p.read_text(encoding="utf8"))


def digest(p):
    return hashlib.sha256(p.read_bytes()).hexdigest()


def save(p,data):
    tmp=p.with_suffix(".tmp")
    tmp.write_text(json.dumps(data,indent=2,allow_nan=False)+"\n",encoding="utf8")
    tmp.replace(p)


def table(name,rows):
    with (HERE/name).open("w",encoding="utf-8-sig",newline="") as f:
        out=csv.DictWriter(f,fieldnames=list(rows[0]))
        out.writeheader()
        out.writerows(rows)


def progress(stage):
    prior=read(HERE/"progress.json")
    save(HERE/"progress.json",dict(prior,stage=stage,updated_utc=datetime.now(timezone.utc).isoformat()))


def archived(k,validation):
    path=(REF/"daily_stock.csv" if k==20 else COST/"daily_k3.csv")
    assert digest(path)==read(path.parent/"checks.json")["sha256"][path.name]
    size=(448,1) if validation else (734,2)
    a=np.full((*size,6,len(FIELDS)),-1,np.int64)
    with path.open(encoding="utf8",newline="") as f:
        for row in csv.DictReader(f):
            d=date.fromisoformat(row["date"])
            if validation and d>=CUTOFF:
                break
            e=int(row["eligible"])
            if validation and (not e or d<START+timedelta(days=62)):
                continue
            j=(d-START).days
            i=(*((j-62,0) if validation else (j,e)),(*NAMES,"shared","private").index(row["policy"]))
            assert a[i][0]==-1
            a[i]=[int(row[h]) for h in FIELDS]
    assert (a>=0).all()
    return a[:,0] if validation else a


def reconcile(counts,validation):
    reference=None
    for k in (3,20):
        old=archived(k,validation)
        pos=GRID.index(k)
        np.testing.assert_array_equal(counts[...,pos,:],old[...,:4,:])
        # Use the original ledgers rather than the recomputed comparator values.
        counts[...,pos,:]=old[...,:4,:]
        if reference is not None:
            np.testing.assert_array_equal(old[...,4:,:],reference)
        reference=old[...,4:,:]
    for j in (0,9):
        assert (counts[...,j]==reference[...,0,j][...,None,None]).all()
    gap=reference[...,0,1][...,None,None]-counts[...,1]
    score=3*counts[...,2]+gap
    switches=counts[...,7]+counts[...,8]
    return np.concatenate((counts,gap[...,None],switches[...,None],score[...,None]),axis=-1)


def best(values):
    return int(min(GRID,key=lambda k:(int(values[GRID.index(k)]),k!=3,k)))


def main():
    assert __debug__ and str(CUTOFF)=="2020-02-12"
    check=read(HERE/"replay_checks.json")
    assert check["plan_sha256"]==digest(HERE/"PLAN.md") and tuple(check["grid"])==GRID
    path=WORK/"validation.npy"
    assert digest(path)==check["validation_sha256"]
    values=reconcile(np.load(path),True)
    assert values.shape==(448,4,9,17)
    n=int(values[:,0,0,0].sum())
    assert n==18802846
    scores=values[...,16].sum(axis=0)
    total=scores.sum(axis=0)
    rows=[dict(k=k,**{m:int(scores[i,j]) for i,m in enumerate(NAMES)},sum_four=int(total[j]))
          for j,k in enumerate(GRID)]
    table("validation.csv",rows)
    lock=dict(validation=["2018-11-21","2020-02-11"],requests=n,ratio=3,scores=rows,
              individual={m:best(scores[i]) for i,m in enumerate(NAMES)},common=best(total),
              validation_sha256=digest(path),plan_sha256=digest(HERE/"PLAN.md"),
              selection_code_sha256=digest(Path(__file__)))
    dest=HERE/"locked.json"
    if dest.exists():
        assert lock==read(dest)
    else:
        save(dest,lock)
    progress("selection_locked")
    print("Locked using waves 1-8",lock["individual"],lock["common"],flush=True)


if __name__=="__main__":
    main()
