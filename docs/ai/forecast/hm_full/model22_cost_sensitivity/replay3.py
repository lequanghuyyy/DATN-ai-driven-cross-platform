"""Replay identical X22 predictors with k=3 in a private Go test overlay."""
from pathlib import Path
import sys,os,time,csv
from datetime import timedelta
HERE=Path(__file__).resolve().parent
BASE=HERE.parent
REF=BASE/"model22_significance"
sys.path[:0]=[str(REF),str(BASE/"cost_sensitivity")]
import paired_stock as ps
import replay_k3 as overlay
from inputs import np,digest,read,atomic,panel,SOURCE,backend,verify
WORK=ps.WORK.parent/"model22_cost_sensitivity"
WORK.mkdir(exist_ok=True,parents=True)
os.environ["NUMBA_CACHE_DIR"]=str(WORK/"jit")
overlay.WORK=WORK


def run():
    assert __debug__ and np.little_endian and overlay.COEFFICIENT==3
    hashes=read(REF/"checks.json")["sha256"]
    for name in ("daily_stock.csv","stock_periods.json","models.json","stock_checks.json","inputs.py","paired_stock.py"):
        assert hashes[name]==digest(REF/name)
    cfg=read(REF/"stock_checks.json")["config"]
    assert cfg==ps.WIDE["config"] and cfg["coefficient"]==20 and cfg["seed"]==ps.SEED
    assert cfg["delay_seconds"]==300 and not cfg["auto_transfer"] and cfg["backend"]==backend.REV
    overlay.build()
    assert backend.EXE.parent==WORK
    verify()
    predictors=ps.models()
    assert len(predictors)==12 and ps.POLICIES==("mean7","poisson22","nb22","lgb22","shared","private")
    q,first=panel()
    c=np.load(SOURCE/"channel1.npy",mmap_mode="r")
    key="".join(digest(f)[:10] for f in (Path(__file__),WORK/"bridge_test.go",REF/"models.json",REF/"paired_stock.py"))
    folder=WORK/key
    folder.mkdir(exist_ok=True)
    total=np.zeros((734,2,6,len(ps.FIELDS)),np.int64)
    ranges=[]
    start=time.monotonic()
    with backend.Bridge() as bridge:
        for j in range(0,len(q),6144):
            target=folder/f"{j}.npz"
            if not target.exists():
                sl=slice(j,j+6144)
                counts,bounds=ps.batch(q[sl],c[sl],first[sl],ps.SEED+j,predictors,bridge)
                tmp=target.with_suffix(".tmp.npz")
                np.savez(tmp,daily=counts,bounds=bounds)
                tmp.replace(target)
            with np.load(target) as f:
                total+=f["daily"]
                ranges.append(f["bounds"])
            print(min(j+6144,len(q)),int(total[:,:,0,0].sum()),round(time.monotonic()-start,1),flush=True)
    np.save(WORK/"ledger.npy",total)
    assert (total[:,:,0,0].sum(axis=1)==q.sum(axis=0)).all()
    assert (total>=0).all() and not total[:62,1].any()
    assert (total[:,:,:,0]==total[:,:,:,1:5].sum(axis=3)).all()
    assert (total[:,0,:4]==total[:,0,:1]).all()
    limits=np.stack([np.min(ranges,axis=0)[:,:,0],np.max(ranges,axis=0)[:,:,1]],axis=2)
    assert np.isfinite(limits).all() and (limits>0).all()
    with (HERE/"daily_k3.csv").open("w",encoding="utf8",newline="") as f:
        out=csv.writer(f)
        out.writerow(["date","eligible","policy",*ps.FIELDS,"gap_to_shared","switches"])
        for t,day in enumerate(total):
            for eligible,rows in enumerate(day):
                for k,row in enumerate(rows):
                    out.writerow([ps.START+timedelta(days=t),eligible,ps.POLICIES[k],*row,rows[4,1]-row[1],row[7]+row[8]])
    cfg["coefficient"]=3
    atomic(HERE/"replay_checks.json",dict(config=cfg,methods=ps.POLICIES,mu_ranges=limits.tolist(),
           ledger_sha256=digest(HERE/"daily_k3.csv"),overlay_sha256=digest(WORK/"bridge_test.go"),
           model_sha256=hashes["models.json"],k20_sha256=hashes["daily_stock.csv"]))
    print("Complete",total[:,:,0,0].sum())


if __name__=="__main__":
    run()
