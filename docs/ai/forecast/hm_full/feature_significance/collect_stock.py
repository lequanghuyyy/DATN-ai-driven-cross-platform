"""Run the original simulator, observing its daily ledger after settlement."""
import csv
import os
from datetime import date, timedelta
from pathlib import Path
import sys
import time

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent
sys.path.insert(0,str(ROOT/"feature_stock_mode"))
import simulate_features as sim
from prepare_models import np, backend, digest, read, write, SOURCE, panel, verify

WORK = sim.WORK.parent/"feature_significance"
WORK.mkdir(exist_ok=True,parents=True)
backend.WORK = WORK
backend.EXE = WORK/"daily.test.exe"
os.environ["NUMBA_CACHE_DIR"] = str(WORK/"jit")
STOCK = read(ROOT/"feature_stock_mode/results.json")
START = date(2018,9,20)


def observe(q,c,first,seed,models,bridge):
    ledger = np.zeros((734,2,6,len(sim.FIELDS)),np.int64)
    settle = sim.settle

    def record(t,*args):
        settle(t,*args)
        day = args[-2]
        ledger[t,0] = day[0]
        ledger[t,1] = day[1:].sum(axis=0)

    sim.settle = record
    try:
        original = sim.batch(q,c,first,seed,models,bridge)
    finally:
        sim.settle = settle
    assert np.array_equal(rollup(ledger),original)
    return ledger


def rollup(x):
    assert not x[:62,1].any()
    return np.concatenate((x[:,0].sum(axis=0,keepdims=True),
                           x[62:,1].reshape(12,56,6,-1).sum(axis=1)))


def main():
    assert __debug__ and np.little_endian
    backend.build()
    verify()
    models,info = sim.load_models()
    assert info == STOCK["models"]
    assert STOCK["config"] == {k:v for k,v in sim.REF.items() if k not in ("scenarios","models")}
    assert sim.SEED == STOCK["config"]["seed"] == 19830921
    q,first = panel()
    c = np.load(SOURCE/"channel1.npy",mmap_mode="r")
    key = digest(Path(__file__))[:12]+digest(ROOT/"feature_stock_mode/results.json")[:12]
    folder = WORK/key
    folder.mkdir(exist_ok=True)
    ledger = np.zeros((734,2,6,len(sim.FIELDS)),np.int64)
    start = time.monotonic()
    with backend.Bridge() as bridge:
        for j in range(0,len(q),sim.STEP):
            target = folder/f"{j}.npy"
            if not target.exists():
                sl = slice(j,j+sim.STEP)
                part = observe(q[sl],c[sl],first[sl],sim.SEED+j,models,bridge)
                tmp = target.with_suffix(".tmp.npy")
                np.save(tmp,part)
                tmp.replace(target)
            ledger += np.load(target)
            print(min(j+sim.STEP,len(q)),int(ledger[:,:,0,0].sum()),round(time.monotonic()-start,1),flush=True)
    assert sim.summary(rollup(ledger)) == STOCK["periods"]
    assert (ledger[:,:,:,0] == ledger[:,:,:,1:5].sum(axis=3)).all()
    assert (ledger[:,:,:,0] == ledger[:,:,:1,0]).all()
    assert (ledger[:,:,0,0].sum(axis=1)==q.sum(axis=0)).all()
    assert (ledger[:,0,:4] == ledger[:,0,:1]).all()
    with (HERE/"daily_stock.csv").open("w",newline="",encoding="utf8") as f:
        out = csv.writer(f)
        out.writerow(["date","eligible","policy",*sim.FIELDS,"gap_to_shared","switches"])
        for t,day in enumerate(ledger):
            for eligible,rows in enumerate(day):
                for k,row in enumerate(rows):
                    out.writerow([START+timedelta(days=t),eligible,sim.NAMES[k],*row,
                                  rows[4,1]-row[1],row[7]+row[8]])
    write(HERE/"stock_checks.json",dict(config=STOCK["config"],models_matched=48,
          old_windows_matched=list(STOCK["periods"]),requests=int(ledger[:,:,0,0].sum()),
          article_days_last224=int(ledger[510:,1,0,9].sum()),ledger_sha256=digest(HERE/"daily_stock.csv"),
          plan_sha256=digest(HERE/"PLAN.md"),reference_sha256=digest(ROOT/"feature_stock_mode/results.json")))
    print("Stock complete, all windows identical.",flush=True)


if __name__=="__main__":
    main()
