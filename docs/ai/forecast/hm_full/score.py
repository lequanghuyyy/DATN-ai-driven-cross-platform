"""One-day-ahead evaluation on the complete eligible panel and the active subset."""
import math
import json

from design import CACHE, OUT, numbers, features, njit, prange, np

STOCKS = (1, 2, 3, 5, 10, 12)
METHODS = ("mean7", "poisson", "nb2", "plain7")
PANELS = ("all", "sold_in_previous_28d")


def parameters(fold):
    m = np.array(fold["mean"])
    sd = np.array(fold["scale"])
    coef = []
    for name in ("poisson", "nb2"):
        c = np.array(fold[name]["coef"])
        c[:6] /= sd
        coef.append(np.r_[c, fold[name]["intercept"]-c[:6] @ m])
    return np.array(coef), fold["nb2"]["dispersion"]


@njit(cache=True)
def expect(vals, wd, co):
    eta = co[12]
    for i in range(6):
        eta += co[i]*vals[i]
    if wd:
        eta += co[5+wd]
    return math.exp(eta)


@njit(cache=True)
def forecast(ft, coef):
    vals = numbers(*ft)
    return ((ft[0]+.5)/7., expect(vals, ft[6], coef[0]),
            expect(vals, ft[6], coef[1]), ft[0]/7.)


@njit(cache=True)
def scores(y, mu, dispersion, buf):
    # Start at P(0), advance the probability mass recurrence to P(11).
    positive_zero = int(mu == 0 and y > 0)
    if dispersion > 0.:
        r = 1./dispersion
        logdenom = math.log1p(mu*dispersion)
        mass = math.exp(-r*logdenom)
        nll = (math.lgamma(y+1) + math.lgamma(r)-math.lgamma(y+r)
               + (y+r)*logdenom - y*math.log(mu*dispersion))
        step = mu/(mu+r)
    else:
        mass = math.exp(-mu)
        r, step = 0., 0.
        nll = mu+math.lgamma(y+1)-y*math.log(mu) if mu else 0.
    total = 0.
    sidx = 0
    cdf = 0.
    for k in range(1,13):
        cdf += mass
        if k == STOCKS[sidx]:
            p = max(0., 1.-cdf)
            brier = (p-int(y >= k))**2
            total += brier
            buf[5+sidx] = brier
            buf[11+sidx] = p
            buf[17+sidx] = p > 0.10
            buf[23+sidx] = (p > 0.10) and (y >= k)
            sidx += 1
        if dispersion:
            mass *= ((r+k-1)*step)/k
        else:
            mass *= mu/k
    buf[0], buf[1], buf[2], buf[3], buf[4] = total/6, nll, abs(mu-y), mu, positive_zero


@njit(cache=True, parallel=True)
def evaluate(q, first, lo, hi, coef, dispersion):
    # One slice per parallel block to prevent lost updates.
    chunks = 128
    sums = np.zeros((chunks, 2, 4, 29))
    observed = np.zeros((chunks, 2, 10), np.int64)
    # Number of days and paired score totals for the product bootstrap.
    paired = np.zeros((len(first), 2, 13))
    for part in prange(chunks):
        buf = np.empty(29)
        for j in range(len(first)*part//chunks, len(first)*(part+1)//chunks):
            f = first[j]
            for t in range(max(lo,f+7),hi):
                y = int(q[j,t])
                ft = features(q[j],t,f)
                mus = forecast(ft, coef)
                subsets = 1+int(ft[1] > 0)
                for a in range(subsets):
                    o = observed[part,a]
                    o[0] += 1
                    o[1] += y
                    o[2] += y == 0
                    for i in range(6):
                        o[3+i] += y >= STOCKS[i]
                    o[9] += ft[0] == 0
                    paired[j,a,0] += 1
                for m in range(4):
                    scores(y, mus[m], dispersion if m == 2 else 0., buf)
                    for a in range(subsets):
                        for k in range(29):
                            sums[part,a,m,k] += buf[k]
                        for k in range(3):
                            paired[j,a,1+3*m+k] += buf[k]
    return sums.sum(axis=0), observed.sum(axis=0), paired


def bootstrap(rows, groups):
    # Resample entire product groups. Keep all dates and all articles of a group together.
    keep = rows[:,0] > 0
    unique, inv = np.unique(groups[keep], return_inverse=True)
    n = len(unique)
    diffs = [rows[keep,0]]
    names = []
    for m in [0,1,3]:
        for k, metric in enumerate(("brier","nll","mae")):
            if m == 3 and k == 1:
                continue
            diffs.append(rows[keep,7+k]-rows[keep,1+3*m+k])
            names.append("nb2_minus_"+METHODS[m]+"_"+metric)
    totals = np.column_stack([np.bincount(inv, weights=w) for w in diffs])
    dist = np.empty((2000,len(names)))
    rng = np.random.default_rng(20261213)
    for i in range(len(dist)):
        count = np.bincount(rng.integers(0,n,size=n), minlength=n)
        s = count @ totals
        dist[i,:] = s[1:]/s[0]
    return {"clusters":n, "draws":2000, "seed":20261213,
            "ci95":dict(zip(names,np.percentile(dist,[2.5,97.5],axis=0).T.tolist()))}


def summarize(sums, observed, paired, groups, ci):
    result = {}
    for a, panel in enumerate(PANELS):
        obs = observed[a]
        n, y = int(obs[0]), int(obs[1])
        assert n == paired[:,a,0].sum() and np.isfinite(sums[a]).all()
        out = dict(article_days=n, articles=int((paired[:,a,0]>0).sum()), units=y,
                   zero_fraction=float(obs[2]/n), empty_week_fraction=float(obs[9]/n))
        for m, name in enumerate(METHODS):
            z = sums[a,m]
            np.testing.assert_allclose(z[:3],paired[:,a,1+3*m:4+3*m].sum(axis=0),rtol=1e-7)
            assert m == 3 or not z[4]
            stats = dict(brier=z[0]/n, nll=None if z[4] else z[1]/n, mae=z[2]/n,
                         wape=z[2]/y, bias=(z[3]-y)/n, positive_sales_with_zero_mean=int(z[4]))
            stats["by_stock"] = {str(s):dict(brier=z[5+i]/n, actual=int(obs[3+i]),
                                             expected=z[11+i], split=int(z[17+i]), hits=int(z[23+i]))
                                 for i,s in enumerate(STOCKS)}
            out[name] = stats
        if ci:
            out["bootstrap"] = bootstrap(paired[:,a],groups)
        result[panel] = out
    return result


def run():
    q = np.load(CACHE/"q.npy",mmap_mode="r")
    meta = np.load(CACHE/"meta.npz")
    first, groups = meta["first"], meta["groups"]
    models = json.loads((OUT/"models.json").read_text())["folds"]
    assert len(models) == 4
    result = {"stocks":STOCKS, "folds":[]}
    total = None
    for fold in models:
        i = fold["fold"]
        parts = evaluate(q,first,*fold["test_indices"],*parameters(fold))
        assert parts[1][0,0] == fold["test"][2]
        score = summarize(*parts,groups,ci=(i==0))
        print(i, fold["test"], {m:score["all"][m]["brier"] for m in METHODS},flush=True)
        result["folds"].append(dict(fold=i,test=fold["test"],**score))
        if total is None:
            total = parts
        else:
            for acc, values in zip(total,parts):
                acc += values
    result["pooled"] = summarize(*total,groups,ci=True)
    (OUT/"results.json").write_text(json.dumps(result, indent=2, allow_nan=False)+"\n")


if __name__ == "__main__":
    from threadpoolctl import threadpool_limits
    with threadpool_limits(limits=1,user_api="blas"):
        run()
