"""Paired uncertainty of differences on a common stream of product clusters."""
import json
from threadpoolctl import threadpool_limits
from allocation import HERE, np, METHODS
from replay import PAIRED, WINDOWS
from design import CACHE

DRAWS = 2000
SEED = 20261213


def paired_estimate(values,groups):
    use = values[:,0,0]>0
    products,inv = np.unique(groups[use],return_inverse=True)
    a = values[use].astype(np.int64)
    cols = [a[:,0,0]]
    titles = []
    for m,b in [(1,0),(2,0),(3,0),(4,0),(2,1),(3,1),(3,2),(1,4),(2,4),(3,4)]:
        for j,field in enumerate(PAIRED[1:],1):
            titles.append((METHODS[m]+"_minus_"+METHODS[b],field))
            cols.append(a[:,m,j]-a[:,b,j])
    x = np.column_stack([np.bincount(inv,weights=c) for c in cols])
    point = x.sum(axis=0)
    count = len(products)
    rng = np.random.default_rng(SEED)
    draws = np.empty((DRAWS,len(titles)))
    # Sample whole product codes, not individual dates or articles.
    for i in range(0,DRAWS,16):
        w = np.empty((16,count),np.float64)
        for j in range(16):
            w[j] = np.bincount(rng.integers(0,count,size=count),minlength=count)
        totals = w @ x
        draws[i:i+16] = totals[:,1:]*1000/totals[:,:1]
    ci = np.percentile(draws,[2.5,97.5],axis=0)
    out = {}
    for i,(pair,metric) in enumerate(titles):
        delta = point[i+1]
        out.setdefault(pair,{})[metric] = dict(units=int(delta),per_1000=1000.*delta/point[0],
                                                ci95_per_1000=ci[:,i].tolist())
    return dict(product_clusters=count,units=int(point[0]),differences=out)


def run():
    a = np.load(CACHE/"paired_channel.npy",mmap_mode="r")
    groups = np.load(CACHE/"meta.npz")["groups"]
    ref = json.loads((HERE/"replay.json").read_text())["base"]["periods"]
    result = dict(draws=DRAWS,seed=SEED)
    for i,window in enumerate(WINDOWS):
        for m,method in enumerate(METHODS):
            assert a[:,i,m].sum(axis=0).tolist()==[ref[window][method][k] for k in PAIRED]
        result[window] = paired_estimate(a[:,i],groups)
        print(window,result[window]["product_clusters"],flush=True)
    (HERE/"paired.json").write_text(json.dumps(result,indent=2,allow_nan=False)+"\n")


if __name__=="__main__":
    with threadpool_limits(limits=1,user_api="blas"):
        run()
