"""Replay the exact cost arm. The old 12-column arm is a checksum only."""
import csv
from datetime import date,timedelta
import os
from pathlib import Path
import sys
import time

HERE = Path(__file__).resolve().parent
BASE = HERE.parent
sys.path.insert(0,str(BASE/"stock_mode_go"))
import backend
WORK = backend.WORK.parent/"model_significance"
WORK.mkdir(exist_ok=True,parents=True)
backend.WORK,backend.EXE = WORK,WORK/"models.test.exe"
import replay as go
from extend import digest,read,write,np,vintages,panel,SOURCE
from export import metrics,PERIODS
os.environ["NUMBA_CACHE_DIR"] = str(WORK/"jit")
START = date(2018,9,20)
OLD = BASE/"feature_significance"
REF = read(BASE/"stock_mode_go/results.json")
WIDE = read(BASE/"feature_stock_mode/results.json")
METHODS = ("mean7","poisson","nb2","lgb22")
FIELDS = (*go.FIELDS,"gap_to_shared","switches")


def archive(kind):
    file = OLD/("daily_"+kind+".csv")
    checks = read(OLD/(kind+"_checks.json"))
    assert digest(file)==checks["ledger_sha256"]==read(OLD/"checks.json")["sha256"][file.name]
    path = BASE/("feature_stock_mode" if kind=="stock" else "feature_ablation")/"results.json"
    assert digest(path)==checks["reference_sha256"]
    return file


def observe(q,c,first,seed,params,alpha,limits,trees,bridge):
    daily = np.zeros((734,2,6,len(go.FIELDS)),np.int64)
    prior = np.zeros((2,6,len(go.FIELDS)),np.int64)
    original = go.settle

    def record(t,*args):
        original(t,*args)
        total = args[-2]
        current = np.stack([total[0],total[1:].sum(axis=0)])
        daily[t] = current-prior
        prior[:] = current

    go.settle = record
    try:
        result = go.batch(q,c,first,seed,params,alpha,limits,trees,True,bridge)
    finally:
        go.settle = original
    assert np.array_equal(segments(daily),result)
    return daily


def segments(ledger):
    assert not ledger[:62,1].any()
    return np.stack([ledger[:,0].sum(axis=0),ledger[62:510,1].sum(axis=0),
                     *ledger[510:,1].reshape(4,56,6,-1).sum(axis=1)])


def join(ledger):
    old = segments(ledger)
    for window,sl in PERIODS.items():
        assert metrics(old[sl].sum(axis=0))==REF["scenarios"]["cost"][window]
    assert (ledger>=0).all()
    assert (ledger[:,:,:,0]==ledger[:,:,:,1:5].sum(axis=3)).all()
    assert (ledger[:,:,:,0]==ledger[:,:,:1,0]).all()
    # Columns 3,4,5 here are replaced by the archived 22, shared, private rows.
    # Both controls must match on all 734 x 2 day/eligibility strata.
    other = np.full((734,2,3,len(FIELDS)),-1,np.int64)
    with archive("stock").open(encoding="utf8",newline="") as f:
        for r in csv.DictReader(f):
            if r["policy"] not in ("22","shared","private"):
                continue
            d = (date.fromisoformat(r["date"])-START).days
            pos = d,int(r["eligible"]),("22","shared","private").index(r["policy"])
            assert other[pos][0]==-1
            other[pos] = [int(r[k]) for k in FIELDS]
    assert (other[:,:,:,0]>=0).all()
    n = len(go.FIELDS)
    np.testing.assert_array_equal(other[:,:,1:,:n],ledger[:,:,4:])
    np.testing.assert_array_equal(other[:,:,0,0],ledger[:,:,0,0])
    np.testing.assert_array_equal(other[:,:,0,9],ledger[:,:,0,9])
    assert (other[:,:,:,n] == other[:,:,1:2,1]-other[:,:,:,1]).all()
    assert (other[:,:,:,n+1] == other[:,:,:,7]+other[:,:,:,8]).all()
    ledger[:,:,3] = other[:,:,0,:n]
    assert (ledger[:,0,:4]==ledger[:,0,:1]).all()
    assert (ledger[:,:,:,0]==ledger[:,:,:,1:5].sum(axis=3)).all()
    by_period = segments(ledger)
    windows = {w:by_period[sl].sum(axis=0) for w,sl in PERIODS.items()}
    windows.update({f"period_{j+1:02}":ledger[62+j*56:118+j*56,1].sum(axis=0) for j in range(8)})
    summary = {}
    for name,t in windows.items():
        rows = metrics(t)
        rows["lgb22"] = rows.pop("lightgbm")
        for key in ("shared","private","lgb22"):
            assert rows[key]==WIDE["periods"][name]["22" if key=="lgb22" else key]
        summary[name] = rows
    write(HERE/"stock_periods.json",summary)
    with (HERE/"daily_stock.csv").open("w",encoding="utf8",newline="") as f:
        out = csv.writer(f)
        out.writerow(["date","eligible","policy",*FIELDS])
        for t,day in enumerate(ledger):
            for eligible,rows in enumerate(day):
                for k,method in enumerate((*METHODS,"shared","private")):
                    row = rows[k]
                    out.writerow([START+timedelta(days=t),eligible,method,*row,rows[4,1]-row[1],row[7]+row[8]])


def main():
    assert __debug__ and np.little_endian
    backend.build()
    go.verify_inputs()
    config = WIDE["config"]
    assert config=={k:v for k,v in REF.items() if k not in ("scenarios","models")}
    assert config["seed"]==go.SEED and config["backend"]==backend.REV
    assert config["auto_transfer"] is False and config["coefficient"]==20 and config["delay_seconds"]==300
    models = vintages()
    params,limits = go.build_lookup(models)
    trees,records = go.prepare_trees(models,limits)
    assert records==read(BASE/"simulation_four/results.json")["vintages"]
    alpha = np.array([[0.,0.,m["nb2"]["dispersion"],r["fit"]["validation"]["alpha"]]
                      for m,r in zip(models,records)])
    q,first = panel()
    c = np.load(SOURCE/"channel1.npy",mmap_mode="r")
    folder = WORK/(digest(Path(__file__))[:16]+digest(BASE/"stock_mode_go/results.json")[:12])
    folder.mkdir(exist_ok=True)
    ledger = np.zeros((734,2,6,len(go.FIELDS)),np.int64)
    start = time.monotonic()
    with backend.Bridge() as bridge:
        for j in range(0,len(q),6144):
            target = folder/f"{j}.npy"
            if not target.exists():
                sl = slice(j,j+6144)
                part = observe(q[sl],c[sl],first[sl],go.SEED+j,params,alpha,limits,trees,bridge)
                tmp = target.with_suffix(".tmp.npy")
                np.save(tmp,part)
                tmp.replace(target)
            ledger += np.load(target)
            print(min(j+6144,len(q)),int(ledger[:,:,0,0].sum()),round(time.monotonic()-start,1),flush=True)
    assert (ledger[:,:,0,0].sum(axis=1)==q.sum(axis=0)).all()
    np.save(WORK/"before_join.npy",ledger)
    join(ledger)
    write(HERE/"stock_checks.json",dict(config=config,matched_go_windows=list(PERIODS),
          matched_feature_windows=list(WIDE["periods"]),matched_control_days=734,
          ref_22_daily=digest(archive("stock")),requests=int(ledger[:,:,0,0].sum()),
          ledger_sha256=digest(HERE/"daily_stock.csv"),plan_sha256=digest(HERE/"PLAN.md")))
    print("Stock controls and all historical totals matched.",flush=True)


if __name__=="__main__":
    main()
