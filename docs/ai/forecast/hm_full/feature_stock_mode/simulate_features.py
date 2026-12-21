"""Replay four LightGBM policies and two controls with the original Go cost rule."""
import hashlib
import json
import time
from prepare_models import (WORK, HERE, BASE, WIDTHS, PREVIOUS, REF, SOURCE, backend, grid,
                            np, checked, resolve, verify, vintages, panel, digest, write, read)
from replay import morning, settle, orders, FIELDS, SEGMENTS, SEED
from extended import raw, njit
from run import PERIODS
from export import metrics
import lightgbm as lgb

NAMES = ("7","12","22","27","shared","private")
STEP = 6144
EARLY = tuple(f"period_{j:02d}" for j in range(1,9))


def load_models():
    models,records = [],[]
    for f in vintages():
        trees,info = [],{}
        for w in WIDTHS:
            record = checked(f,w)
            tree = lgb.Booster(model_file=str(resolve(f,w)))
            assert tree.feature_name() == grid.COLUMNS[w]
            assert tree.current_iteration() == record["best_iteration"]
            assert tree.params["objective"] == "poisson"
            trees.append(tree)
            info[str(w)] = record
        for key in ("train","validation"):
            assert info["7"]["groups"][key] == info["12"]["groups"][key]
            assert info["22"]["groups"][key] == info["27"]["groups"][key]
            assert info["7"]["groups"][key]["units"] == info["22"]["groups"][key]["units"]
        alphas = np.array([info[str(w)]["validation"]["alpha"] for w in WIDTHS])
        assert np.isfinite(alphas).all() and (alphas >= 0).all()
        models.append((trees,np.array(f["mean"]),np.array(f["scale"]),alphas))
        records.append(dict(fold=f["fold"],train=f["train"],validation=f["validation"],
                            test=f["test"],models=info))
    return models,records


@njit(cache=True)
def encode(t, first, stock, split, hist, one, center, scale, alpha, buf, floats,
           index, total, x7, x12, x22, x27):
    # Keep all Go requests for each feature set contiguous so predictions can be
    # filled in one batch. Only fulfilled histories, never current-day demand.
    offsets = np.zeros(6,np.int32)
    used = 0
    values = np.empty(22)
    for k in (0,1,2,3,5):
        offsets[min(k,4)] = used
        start = used
        for j,f in enumerate(first):
            if t < f:
                continue
            days = min(28,t-f)
            s,prev = stock[j,k],split[j,k]
            segment = 0 if t < 62 or days < 7 else (1 if t < 510 else 2+(t-510)//56)
            stat = total[segment,k]
            if k == 5:
                if not s:
                    index[j,k] = -2
                    continue
                floats[used,1] = 0.
            else:
                if not segment:
                    stat[10] += 1
                    continue
                if not hist[j,k,t-days:t].any():
                    stat[11] += 1
                    continue
                if not s:
                    stat[12] += 1
                    if prev:
                        index[j,k] = -2
                    continue
                stat[13] += 1
                raw(hist[j,k],t,f,values)
                for col in range(6):
                    values[col] = (values[col]-center[col])/scale[col]
                r = used-start
                if k == 0:
                    x7[r,:6] = values[:6]
                    x7[r,6] = values[21]
                elif k == 1:
                    x12[r,:6] = values[:6]
                    for i in range(1,7):
                        x12[r,5+i] = values[21] == i
                elif k == 2:
                    x22[r] = values
                else:
                    x27[r,:21] = values[:21]
                    for i in range(1,7):
                        x27[r,20+i] = values[21] == i
                floats[used,1] = alpha[k]
            index[j,k] = used
            buf[used,8],buf[used,9] = s,days
            buf[used,10],buf[used,11] = prev,k == 5
            for i in range(days):
                day = t-days+i
                a = one[j,k,day]
                buf[used,12+2*i] = a
                buf[used,13+2*i] = hist[j,k,day]-a
            used += 1
    offsets[5] = used
    return offsets


def batch(q,c,first,seed,models,bridge):
    n = len(first)
    events = orders(q,c,first,seed)
    shape = (n,6)
    stock = np.full(shape,4,np.int32)
    split = np.zeros(shape,bool)
    split[:,5] = True
    hist = np.zeros((*shape,q.shape[1]),np.uint16)
    one = np.zeros_like(hist)
    reference = np.full(n,4,np.int32)
    trailing = np.zeros(n,np.int32)
    accepted = np.empty(int(q.max())+1,bool)
    index = np.empty(shape,np.int32)
    buf = np.zeros((5*n,68),"<u2")
    floats = buf.view("<f8")
    inputs = [np.empty((n,w),np.float32) for w in WIDTHS]
    # Preserve the old ledger's segment indices and keep the first eight vintages separate.
    total = np.zeros((13,6,len(FIELDS)),np.int64)
    daily = np.zeros((len(SEGMENTS),6,len(FIELDS)),np.int64)
    for t in range(int(first.min()),q.shape[1]):
        # Original shared replenishment plan. Ignore its old tree lookup key.
        morning(t,first,stock,reference,trailing,hist)
        trees,center,scale,alpha = models[max(0,(t-62)//56)]
        index.fill(-1)
        daily.fill(0)
        offsets = encode(t,first,stock,split,hist,one,center,scale,alpha,buf,floats,
                         index,daily,*inputs)
        for k,tree in enumerate(trees):
            a,b = offsets[k:k+2]
            if b > a:
                mu = tree.predict(inputs[k][:b-a],num_threads=4)
                assert np.isfinite(mu).all() and (mu > 0).all()
                floats[a:b,0] = mu
        floats[offsets[4]:offsets[5],0] = 0.
        replies = bridge.predict(buf[:offsets[5]])
        settle(t,q,c,first,events,stock,split,reference,trailing,hist,one,index,replies,daily,accepted)
        total[0] += daily[0]
        if t >= 62:
            total[1+(t-62)//56] += daily[1:].sum(axis=0)
    served = hist.sum(axis=2,dtype=np.int64)
    np.testing.assert_array_equal(served[:,4:5]-served,stock-reference[:,None])
    np.testing.assert_array_equal(served.sum(axis=0),total[:,:,1].sum(axis=0))
    assert np.all(stock >= 0) and total[0,0,0]+total[1:,0,0].sum() == q.sum()
    return total


def summary(raw_counts):
    tables = {}
    assert raw_counts.shape == (13,6,len(FIELDS)) and (raw_counts>=0).all()
    total = np.concatenate([raw_counts[:1],raw_counts[1:9].sum(axis=0,keepdims=True),raw_counts[9:]])
    for window,sl in PERIODS.items():
        # metrics uses positional indices 4 and 5 for controls. Rename the first four.
        rows = dict(zip(NAMES,metrics(total[sl].sum(axis=0)).values(),strict=True))
        old = REF["scenarios"]["cost"][window]
        for method,previous in (("12","lightgbm"),("shared","shared"),("private","private")):
            assert rows[method] == old[previous], (window,method,rows[method],old[previous])
        for name,r in rows.items():
            if name not in ("shared","private") and window == "cold":
                assert r == rows["12"]
            if window == "all":
                assert 0 <= r["to_private"]-r["to_shared"] <= 104547
                assert r["gap_to_shared"] >= 0
            if name not in ("shared","private") and window in ("last224","eligible"):
                assert r["no_forecast"] == 0
        tables[window] = rows
    for i,label in enumerate(EARLY,1):
        tables[label] = dict(zip(NAMES,metrics(raw_counts[i]).values(),strict=True))
    for i,f in enumerate(vintages(),1):
        assert (raw_counts[i,:,9] == f["test"][2]).all()
        assert (raw_counts[i,:4,10] == 0).all()
    for window,n in (("all",31788324),("eligible",27778995),("last224",8976149)):
        assert tables[window]["shared"]["requested"] == n
    assert tables["last224"]["shared"]["article_days"] == 20859823
    return tables


def run():
    assert __debug__ and np.little_endian
    backend.build()
    verify()
    models,records = load_models()
    cfg = {k:v for k,v in REF.items() if k not in ("scenarios","models")}
    assert cfg["seed"] == SEED and cfg["coefficient"] == 20 and cfg["delay_seconds"] == 300
    assert cfg["auto_transfer"] is False and cfg["push_p95_seconds"] == 0
    q,first = panel()
    c = np.load(SOURCE/"channel1.npy",mmap_mode="r")
    total = np.zeros((13,6,len(FIELDS)),np.int64)
    inputs = (HERE/"simulate_features.py",HERE/"prepare_models.py",
              BASE/"stock_mode_go/bridge_test.go",BASE/"stock_mode_go/replay.py",
              BASE/"simulation_four/daily.py",BASE/"simulation/engine.py",BASE/"feature_ablation/extended.py")
    key = hashlib.sha256(json.dumps([cfg,records,[digest(p) for p in inputs]],sort_keys=True).encode()).hexdigest()
    folder = WORK/key[:16]
    folder.mkdir(exist_ok=True)
    start = time.monotonic()
    with backend.Bridge() as bridge:
        for j in range(0,len(q),STEP):
            target = folder/f"{j}.npy"
            if not target.exists():
                sl = slice(j,j+STEP)
                partial = batch(q[sl],c[sl],first[sl],SEED+j,models,bridge)
                tmp = target.with_suffix(".tmp.npy")
                np.save(tmp,partial)
                tmp.replace(target)
            total += np.load(target)
            print(min(j+STEP,len(q)),round(time.monotonic()-start,1),"seconds",flush=True)
    np.save(WORK/"counts.npy",total)
    tables = summary(total)
    write(HERE/"results.json",dict(config=cfg,columns=PREVIOUS["columns"],
          train_params=grid.fit.PARAMS,models=records,periods=tables,checkpoint_key=key))
    print(tables["all"],flush=True)


if __name__ == "__main__":
    run()
