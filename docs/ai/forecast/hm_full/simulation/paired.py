"""Paired bootstrap by product_code, conditional on the main replay and its fixed fitted models."""
import json

from engine import np, POLICIES, FIELDS, HERE
from design import CACHE
from threadpoolctl import threadpool_limits

DRAWS, SEED = 2000, 20261213


def estimate(a,groups):
    # A cluster includes all colors and all days for that product.
    included = a[:,0,0] > 0
    keys, inv = np.unique(groups[included], return_inverse=True)
    vals = a[included].astype(np.int64)
    cols = [vals[:,0,0]]
    titles = []
    for first, second in [(2,0),(2,1),(1,0)]:
        for k in [2,3,1]:
            titles.append(POLICIES[first]+"_minus_"+POLICIES[second]+"_"+FIELDS[k])
            cols.append(vals[:,first,k]-vals[:,second,k])
    x = np.column_stack([np.bincount(inv,weights=s) for s in cols])
    point = x.sum(axis=0)
    rng = np.random.default_rng(SEED)
    draws = np.empty((DRAWS,len(titles)))
    for i in range(DRAWS):
        pick = np.bincount(rng.integers(0,len(keys),size=len(keys)),minlength=len(keys))
        totals = pick @ x
        draws[i] = 1000.*totals[1:]/totals[0]
    ci = np.percentile(draws,[2.5,97.5],axis=0)
    return dict(product_clusters=len(keys),requests=int(point[0]),
                comparisons={key:dict(units=int(point[i+1]),per_1000=1000.*point[i+1]/point[0],
                                      ci95_per_1000=ci[:,i].tolist()) for i,key in enumerate(titles)})


def run():
    raw = np.load(CACHE/"paired_replay.npy",mmap_mode="r")
    groups = np.load(CACHE/"meta.npz")["groups"]
    base = json.loads((HERE/"replay.json").read_text())["base"]["periods"]
    intervals = dict(draws=DRAWS, seed=SEED)
    for i,period in enumerate(("all","eligible","last224")):
        for k,method in enumerate(POLICIES):
            assert raw[:,i,k,:].sum(axis=0).tolist()==[base[period][method][name] for name in FIELDS[:4]]
        intervals[period] = estimate(raw[:,i],groups)
        print(period,intervals[period]["product_clusters"],flush=True)
    (HERE/"paired.json").write_text(json.dumps(intervals,indent=2,allow_nan=False)+"\n")


if __name__=="__main__":
    with threadpool_limits(limits=1,user_api="blas"):
        run()
