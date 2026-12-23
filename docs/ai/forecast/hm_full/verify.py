"""Independent checks with dense features and SciPy distributions on the last split."""
import csv
import json

import numpy as np
from scipy.special import digamma
from scipy.stats import poisson, nbinom
from threadpoolctl import threadpool_limits

from design import OUT, CACHE
from train import fit_fold
from score import STOCKS, METHODS, evaluate, summarize, parameters


def dense(q, first, lo, hi, model):
    # Build each day from prefix sums. Do not call the grouped feature functions.
    j, t = np.where(np.arange(lo,hi)[None,:] >= first[:,None]+7)
    t += lo
    n = np.minimum(t-first[j],28)
    y = q[j,t].astype(float)
    prefix = np.zeros((len(q), q.shape[1]+1), dtype=np.int32)
    prefix[:,1:] = np.cumsum(q,axis=1,dtype=np.int32)
    s = prefix[j,t] - prefix[j,t-7]
    b = prefix[j,t] - prefix[j,t-n]
    prefix[:,1:] = np.cumsum(q>0,axis=1,dtype=np.int32)
    sold = prefix[j,t]-prefix[j,t-n]
    x = np.empty((len(j),13))
    x[:,0] = np.log((s+.5)/7)
    x[:,1] = np.log((b+.5)/n)
    x[:,2] = np.log1p(q[j,t-1].astype(float))
    x[:,3] = np.log1p(q[j,t-7].astype(float))
    x[:,4] = sold/n
    x[:,5] = np.log(n)
    x[:,:6] -= model["mean"]
    x[:,:6] /= model["scale"]
    for d in range(1,7):
        x[:,5+d] = (t+3)%7==d
    x[:,12] = 1
    return x, y, s


def check_main(q, first, model, result):
    lo, hi = model["test_indices"]
    gradients = np.zeros((2,14))
    moments = np.zeros((2,6))
    counts = [0,0,0]
    metrics = np.zeros((4,10))
    val_nll = np.zeros(2)
    for phase,(left,right) in enumerate([(7,lo-28),(lo-28,lo),(lo,hi)]):
        for j in range(0, len(q), 256 if phase==0 else 2500):
            sl = slice(j,j+(256 if phase==0 else 2500))
            x, y, s = dense(q[sl],first[sl],left,right,model)
            counts[phase] += len(y)
            if phase==0:
                moments[0] += x[:,:6].sum(axis=0)
                moments[1] += (x[:,:6]**2).sum(axis=0)
            for i, name in enumerate(METHODS):
                if name in ("plain7","mean7"):
                    if phase!=2:
                        continue
                    mu = (s+(.5 if name=="mean7" else 0))/7.
                    dist = poisson(mu)
                else:
                    coef = np.r_[model[name]["coef"],model[name]["intercept"]]
                    mu = np.exp(x @ coef)
                    alpha = model[name]["dispersion"]
                    if phase==0:
                        delta = (mu-y)/(1+alpha*mu)
                        gradients[i-1,:13] += x.T @ delta
                        if alpha>0:
                            r = 1/alpha
                            gradients[i-1,13] += np.sum(delta+r*(digamma(y+r)-digamma(r)-np.log1p(mu/r)))
                        continue
                    dist = poisson(mu) if alpha==0 else nbinom(1/alpha,1/(1+alpha*mu))
                    if phase==1:
                        val_nll[i-1] -= dist.logpmf(y).sum()
                        continue
                z = metrics[i]
                if name!="plain7":
                    z[0] -= dist.logpmf(y).sum()
                z[1] += np.abs(mu-y).sum()
                z[2] += (mu-y).sum()
                z[3] += ((mu==0)&(y>0)).sum()
                for k, level in enumerate(STOCKS):
                    z[4+k] += np.square(dist.sf(level-1)-(y>=level)).sum()
        print("independent count",phase,counts[phase],flush=True)
    assert counts == [model[k][2] for k in ("train","validation","test")]
    np.testing.assert_allclose(moments/counts[0],np.array([[0.]*6,[1.]*6]),atol=1e-9)
    for i,name in enumerate(("poisson","nb2")):
        m = model[name]
        gradients[i] /= counts[0]
        gradients[i,:12] += m["l2"]*np.array(m["coef"])
        np.testing.assert_allclose(gradients[i],0,atol=1e-5)
        np.testing.assert_allclose(val_nll[i]/counts[1],min(a["val_nll"] for a in m["search"]),rtol=0,atol=1e-10)
    for i,name in enumerate(METHODS):
        row = result[name]
        z = metrics[i]/counts[2]
        assert int(metrics[i,3]) == row["positive_sales_with_zero_mean"]
        actual = [z[0],z[1],z[2],z[4:].mean(),*z[4:]]
        target = [row["nll"] or 0,row["mae"],row["bias"],row["brier"],
                  *[row["by_stock"][str(s)]["brier"] for s in STOCKS]]
        np.testing.assert_allclose(actual,target,rtol=0,atol=1e-10)
    return dict(checked_rows=counts, max_abs_gradient=np.abs(gradients).max(axis=1).tolist(),
                metrics_tolerance=1e-10)


def check_previous(q, meta):
    base = OUT.parents[3] / "octoflow_hm_products/octoflow_hm_products"
    with next(base.rglob("san_pham.csv")).open(encoding="utf-8-sig") as f:
        codes = {r["sku_bien_the"]:int(r["ma_article_H&M"]) for r in csv.DictReader(f)}
    with (base/"du_lieu_ban_hang/sales_daily.csv").open(encoding="utf-8-sig") as f:
        ids = sorted({codes[r["sku"]] for r in csv.DictReader(f)})
    assert len(ids)==183
    ix = np.searchsorted(meta["ids"],ids)
    q, first = q[ix], meta["first"][ix]
    model = fit_fold(q,first,0)
    parts = evaluate(q,first,*model["test_indices"],*parameters(model))
    got = summarize(*parts,meta["groups"][ix],False)["all"]
    ref = json.loads((OUT.parent/"nb2_hm183/results.json").read_text())["folds"][0]["metrics"]
    differences = {}
    for name in METHODS:
        other = ref[name] if name!="plain7" else ref["sensitivity"]["plain7_mu_poisson"]
        differences[name] = max(abs(got[name][k]-other[k]) for k in ("mae","nll","brier","wape")
                                if other[k] is not None)
        assert differences[name]<1e-5, differences
    return differences


if __name__ == "__main__":
    with threadpool_limits(limits=1,user_api="blas"):
        q = np.load(CACHE/"q.npy",mmap_mode="r")
        meta = np.load(CACHE/"meta.npz")
        report = {}
        if (OUT.parent/"nb2_hm183/results.json").exists() and (OUT.parents[3]/"octoflow_hm_products").exists():
            report["previous_max_score_difference"] = check_previous(q,meta)
            print(report,flush=True)
        main = json.loads((OUT/"models.json").read_text())["folds"][0]
        result = json.loads((OUT/"results.json").read_text())["folds"][0]["all"]
        report["independent"] = check_main(q,meta["first"],main,result)
        print(report)
        (OUT/"checks.json").write_text(json.dumps(report,indent=2)+"\n")

