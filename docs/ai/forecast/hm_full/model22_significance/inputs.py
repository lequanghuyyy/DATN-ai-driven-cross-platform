"""Reconstruct the grouping and compare every row with the X22 used by LightGBM."""
from pathlib import Path
import os,sys,time
HERE = Path(__file__).resolve().parent
BASE = HERE.parent
sys.path[:0] = [str(BASE/"feature_stock_mode"),str(BASE/"model_significance")]
import simulate_features as sim
from prepare_models import np,grid,backend,verify,read,write,panel,digest,vintages,checked,SOURCE
WORK = sim.WORK.parent/"model22_significance"
WORK.mkdir(exist_ok=True,parents=True)
backend.WORK,backend.EXE = WORK,WORK/"paired.test.exe"
os.environ["NUMBA_CACHE_DIR"] = str(WORK/"jit")
from extended import build,group,raw,njit
from train import PENALTIES
WIDTH = 22
COLUMNS = grid.COLUMNS[22]
METHODS = ("mean7","poisson22","nb22","lgb22")
OLD = BASE/"model_significance"
WIDE = read(BASE/"feature_stock_mode/results.json")


def source(f):
    i = f["fold"]
    return WORK.parent/("feature_ablation" if i<4 else "feature_stock_mode")/f"rows-{i}-22"


def data(f,name):
    p = source(f)/name
    x = np.load(p.with_suffix(".npy"),mmap_mode="r")
    with np.load(p.with_suffix(".npz")) as m:
        w,y,h = m["count"],m["sales"],m["hist"]
    assert x.shape==(len(w),22) and x.dtype==np.float32
    assert w.min()>0 and w.sum()==h.sum()==f[name][2] and y.sum()==h@np.arange(len(h))
    return x,w,y,h


def atomic(path,record):
    tmp=path.with_suffix(".tmp")
    write(tmp,record)
    tmp.replace(path)


def check(f):
    i = f["fold"]
    q,first = panel()
    rec = checked(f,22)
    assert rec==WIDE["models"][11-i]["models"]["22"]
    assert WIDE["columns"]["22"]==COLUMNS and len(COLUMNS)==22 and COLUMNS[-1]=="weekday"
    assert read(source(f)/"ready.json")==f["train"]
    assert read(source(f)/"groups.json")==rec["groups"]
    lo=f["test_indices"][0]
    result = dict(fold=i,sha256_lgb22=rec["model_sha256"],groups=rec["groups"])
    for name,a,b,bits in (("train",0,lo-28,24),("validation",lo-28,lo,21)):
        loc,w,y,h = group(q,first,a,b,bits)
        x,weights,totals,hist = data(f,name)
        assert np.array_equal(w,weights) and np.array_equal(y,totals) and np.array_equal(h,hist)
        assert len(loc)==len(x)==rec["groups"][name]["groups"]
        del w,y,h,weights,totals
        center,scale = np.array(f["mean"]),np.array(f["scale"])
        for j in range(0,len(x),65536):
            sl = slice(j,j+65536)
            built,_ = build(q,first,loc[sl],center,scale)
            assert np.array_equal(built,x[sl]) and np.isfinite(built).all()
        result[name]=dict(rows=int(hist.sum()),zeros=int(hist[0]),units=int(hist@np.arange(len(hist))),
                          matrix=digest(source(f)/(name+".npy")),metadata=digest(source(f)/(name+".npz")))
        del loc,x
    return result


if __name__=="__main__":
    assert __debug__
    verify()
    records = []
    t=time.monotonic()
    for f in vintages():
        records.append(check(f))
        atomic(HERE/"inputs.json",records)
        print("Verified X22",f["fold"],f["train"][2],round(time.monotonic()-t,1),flush=True)
