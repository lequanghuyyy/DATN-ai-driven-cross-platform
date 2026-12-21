"""Run new fits sequentially. Model and progress files live only in ignored storage."""
from pathlib import Path
import gc
import os
import subprocess
import sys
import time

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent/"lightgbm_walk"))
from experiment import BASE, WORK as WALK, digest, folds, np, read, verify, write
import fit

WORK = WALK.parent / "feature_ablation"
os.environ["NUMBA_CACHE_DIR"] = str(WORK/"jit")
sys.path.insert(0, str(BASE.parents[3]/"apps/ai/forecast/sku24h"))
BASIC = read(BASE/"models.json")["columns"][:6]
EXTRA = ["log_lag2","log_lag3","log_lag4","log_lag5","log_lag6","log_mean14","log_same_wd",
         "log_std7","log_std28","log_max7","log_max28","nz7","days_since_sale","trend","log_ewm"]
WEEK = ["weekday"]
DOW = [f"dow{i}" for i in range(1,7)]
COLUMNS = {7:BASIC+WEEK, 12:BASIC+DOW, 22:BASIC+EXTRA+WEEK, 27:BASIC+EXTRA+DOW}


def path(fold, width):
    return WORK / f"f{fold['fold']}-{width}.txt"


def prepared(fold, width):
    return WORK / f"rows-{fold['fold']}-{width}"


def make_basic(fold):
    base = prepared(fold, 12)
    base.mkdir(exist_ok=True)
    fit.WORK = base
    fit.prepare(fold)
    for key in ("train","validation"):
        old = np.load(base/(key+".npy"), mmap_mode="r")
        x = np.lib.format.open_memmap(base/(key+"7.npy"),mode="w+",dtype="float32",shape=(len(old),7))
        for start in range(0,len(old),100000):
            sl = slice(start,start+100000)
            x[sl,:6] = old[sl,:6]
            x[sl,6] = old[sl,6:] @ np.arange(1,7,dtype=np.float32)
        del x,old
    write(base/"ready.json",fold["train"])


def fit_one(fold, width):
    import lightgbm as lgb
    from scipy.special import gammaln
    base = prepared(fold, 12 if width < 20 else 22)
    assert read(base/"ready.json") == fold["train"]
    params = fit.PARAMS.copy()

    def matrix(key):
        suffix = "" if width in (12,22) else str(width)
        return np.load(base/(key+suffix+".npy"), mmap_mode="r")

    def dataset(key, ref=None):
        x = matrix(key)
        assert x.shape[1] == width
        with np.load(base/(key+".npz")) as meta:
            w = meta["count"]
            assert w.sum() == fold[key][2] and len(w) == len(x)
            data = lgb.Dataset(x, label=meta["sales"]/w, weight=w, reference=ref,
                               feature_name=COLUMNS[width], params=params).construct()
        return data

    tr = dataset("train")
    va = dataset("validation",tr)
    print("Datasets ready",tr.num_data(),va.num_data(),flush=True)
    history = {}
    model = lgb.train(params,tr,num_boost_round=fit.ROUNDS,valid_sets=[va],
                      callbacks=[lgb.early_stopping(fit.PATIENCE), lgb.log_evaluation(40),
                                 lgb.record_evaluation(history)])
    curves = history["valid_0"]["poisson"]
    assert model.best_iteration == int(np.argmin(curves))+1
    del tr,va
    gc.collect()
    target = path(fold,width)
    model.save_model(str(target))
    mu = model.predict(matrix("validation"),num_threads=4)
    with np.load(base/"validation.npz") as val:
        calibration = fit.calibrate(mu,val)
        h = val["hist"]
        np.testing.assert_allclose(min(curves)+h @ gammaln(np.arange(len(h))+1)/h.sum(),
                                   calibration["poisson_nll"],atol=1e-7,rtol=0)
    result = dict(fold=fold["fold"],width=width,groups=read(base/"groups.json"),
                  best_iteration=model.best_iteration,iterations_run=len(curves),
                  validation=calibration,model_sha256=digest(target))
    print(result,flush=True)
    write(target.with_suffix(".json"),result)


def run(family):
    assert __debug__
    WORK.mkdir(parents=True,exist_ok=True)
    verify()
    import features as prod
    assert prod.COLUMNS == COLUMNS[12] and prod.GBM_COLUMNS == COLUMNS[22]
    widths = (12,7) if family == "basic" else (22,27)
    for i, fold in enumerate(folds()):
        start = time.monotonic()
        base = prepared(fold,widths[0])
        for width in widths:
            p = path(fold,width)
            if p.exists() and p.with_suffix(".json").exists():
                assert digest(p) == read(p.with_suffix(".json"))["model_sha256"]
                print("Completed earlier",p.name,flush=True)
                continue
            print("Starting",p.name,fold["test"],flush=True)
            for task in ([family,"fit"] if not (base/"ready.json").exists() else ["fit"]):
                subprocess.run([sys.executable,"-B","-u",__file__,task,str(i),str(width)],check=True)
            print("Fold elapsed",round(time.monotonic()-start,1),"s",flush=True)


if __name__ == "__main__":
    stage = sys.argv[1]
    if len(sys.argv) == 2:
        assert stage in ("basic","wide")
        run(stage)
    else:
        f = folds()[int(sys.argv[2])]
        if stage == "fit":
            fit_one(f,int(sys.argv[3]))
        elif stage == "basic":
            make_basic(f)
        elif stage == "wide":
            from extended import prepare
            prepare(f)
