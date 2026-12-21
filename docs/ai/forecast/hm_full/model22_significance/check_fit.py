"""Cross-check grouped objectives against individual original labels and product features."""
from inputs import (np,HERE,read,atomic,panel,vintages,COLUMNS,METHODS,PENALTIES,build,WORK)
from fit22 import objective
from scipy.stats import poisson,nbinom
import features as prod


def run():
    assert __debug__
    q,first=panel()
    rng=np.random.default_rng(19830921)
    folds=read(HERE/"models.json")["folds"]
    nobs=groups=0
    diff=grad_diff=gmax=0.
    tests=0
    for f,m in zip(vintages(),folds,strict=True):
        center,scale=np.array(m["center22"]),np.array(m["scale22"])
        hi=f["test_indices"][0]-28
        candidates=np.flatnonzero(first+7<hi)
        ids=rng.choice(candidates,512,replace=False)
        dates=rng.integers(first[ids]+7,hi)
        # Include repeated rows with different observed labels; group by exact X22 bytes.
        ids=np.repeat(ids,2)
        dates=np.repeat(dates,2)
        dates[1::2]=np.maximum(first[ids[1::2]]+7,dates[1::2]-7)
        labels=q[ids,dates].astype(int)
        assert labels.max()>0 and labels.min()==0
        x,_=build(q,first,ids*734+dates,np.array(f["mean"]),np.array(f["scale"]))
        reference=[]
        for j,t in zip(ids,dates):
            history=q[j,max(first[j],t-28):t]
            vals=prod.gbm_features(history,int((t+3)%7))
            v=np.array([vals[k] for k in COLUMNS])
            v[:6]=(v[:6]-f["mean"])/f["scale"]
            reference.append(v)
        np.testing.assert_array_equal(np.array(reference,np.float32),x)
        ux,ix,w=np.unique(x,axis=0,return_inverse=True,return_counts=True)
        s=np.bincount(ix,weights=labels).astype(np.int32)
        inputs=ux,w.astype(np.int32),s,np.bincount(labels)
        nobs+=len(x)
        groups+=len(w)
        z=(x-center)/scale
        for k,method in enumerate(METHODS[1:3]):
            a=m[method]
            assert [r["l2"] for r in a["search"]]==list(PENALTIES)
            assert abs(min(r["val_nll"] for r in a["search"])-a["val_nll"])<=1e-12
            for r in a["search"]:
                assert r["success"] and r["max_abs_grad"]<1e-5
                gmax=max(gmax,r["max_abs_grad"])
                t=np.r_[r["coef"],r["intercept"]]
                if k:
                    t=np.r_[t,np.log(r["dispersion"])]
                def direct(b):
                    mu=np.exp(z@b[:22]+b[22])
                    if k:
                        size=np.exp(-b[23])
                        ll=nbinom.logpmf(labels,size,size/(size+mu))
                    else:
                        ll=poisson.logpmf(labels,mu)
                    return -ll.mean()+.5*r["l2"]*(b[:22]@b[:22])
                val,g=objective(t,inputs,center,scale,r["l2"])
                diff=max(diff,abs(val-direct(t)))
                if a["l2"]==r["l2"]:
                    for j,step in enumerate(1e-5*np.eye(len(t))):
                        numerical=(direct(t+step)-direct(t-step))/2e-5
                        grad_diff=max(grad_diff,abs(g[j]-numerical))
                        tests+=1
    assert diff<1e-9 and grad_diff<1e-6 and groups<nobs and tests==564
    result=dict(product_rows=nobs,unique_within_fold=groups,objective_checks=120,
                worst_objective_error=diff,numerical_gradients=tests,max_gradient_error=grad_diff,
                max_training_gradient=gmax)
    print(result)
    atomic(HERE/"fit_checks.json",result)


if __name__=="__main__":
    run()
