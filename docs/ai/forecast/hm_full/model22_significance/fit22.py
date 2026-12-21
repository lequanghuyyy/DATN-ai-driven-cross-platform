"""Weighted full Poisson and NB2 likelihoods on the locked float32 X22 matrices."""
import math,time
from inputs import (np,njit,WORK,HERE,read,atomic,vintages,COLUMNS,PENALTIES,data,source,digest)
from numba import prange
from scipy.optimize import minimize
from scipy.special import gammaln,digamma
from threadpoolctl import threadpool_limits


@njit(cache=True,parallel=True,fastmath={"contract","reassoc"})
def moments(x,w):
    z = np.zeros((128,2,22))
    for k in prange(128):
        for i in range(len(w)*k//128,len(w)*(k+1)//128):
            v = float(w[i])
            for j in range(22):
                a = np.float64(x[i,j])
                z[k,0,j] += v*a
                z[k,1,j] += v*a*a
    v = z.sum(axis=0)/w.sum()
    return v[0],np.sqrt(v[1]-v[0]**2)


@njit(cache=True,parallel=True,fastmath={"contract","reassoc"})
def parts(x,w,y,beta,nb):
    out = np.zeros((128,25))
    la = beta[-1] if nb else 0.
    r = math.exp(-la)
    for p in prange(128):
        z=out[p]
        for i in range(len(x)*p//128,len(x)*(p+1)//128):
            eta=beta[22]
            for j in range(22):
                eta += beta[j]*x[i,j]
            if nb:
                h=eta+la
                if h>0:
                    u=math.exp(-h)
                    ln=h+math.log1p(u)
                    d=(w[i]*r-y[i]*u)/(1+u)
                else:
                    u=math.exp(h)
                    ln=math.log1p(u)
                    d=(w[i]*r*u-y[i])/(1+u)
                z[24] += (y[i]+w[i]*r)*ln-y[i]*h
                z[23] += d-w[i]*r*ln
            else:
                v=w[i]*math.exp(eta)
                d=v-y[i]
                z[24] += v-y[i]*eta
            z[22] += d
            for j in range(22):
                z[j] += d*x[i,j]
    return out.sum(axis=0)


def objective(theta,inputs,center,scale,l2):
    x,w,y,hist=inputs
    nb=len(theta)==24
    beta=theta.copy()
    beta[:22]/=scale
    beta[22]-=center@beta[:22]
    z=parts(x,w,y,beta,nb)
    ys=np.arange(len(hist))
    z[24]+=gammaln(ys+1)@hist
    if nb:
        r=math.exp(-theta[23])
        z[24]-=(gammaln(ys+r)-gammaln(r))@hist
        z[23]+=r*((digamma(ys+r)-digamma(r))@hist)
    z/=hist.sum()
    z[:22]=(z[:22]-center*z[22])/scale+l2*theta[:22]
    z[24]+=0.5*l2*(theta[:22]@theta[:22])
    return z[24],z[:len(theta)].copy()


def solve(tr,va,center,scale,seed,nb,prev,start):
    name="nb22" if nb else "poisson22"
    path=[]
    guesses=[]
    best=None
    inverse=np.eye(len(seed))
    for ix,penalty in enumerate(PENALTIES):
        if prev is not None:
            seed,inverse=prev[name][ix]
        elif ix:
            # Transport the preceding BFGS metric to the next ridge penalty.
            h=np.linalg.inv(inverse)
            h[np.arange(22),np.arange(22)]+=penalty-PENALTIES[ix-1]
            inverse=np.linalg.inv(h)
        inverse=(inverse+inverse.T)*.5
        args=(tr,center,scale,penalty)
        res=minimize(objective,seed,args=args,jac=True,method="BFGS",
                     options={"gtol":2e-7,"maxiter":250,"hess_inv0":inverse})
        if not res.success or (nb and not -12<=res.x[-1]<=5):
            res=minimize(objective,res.x,args=args,jac=True,method="L-BFGS-B",
                         bounds=[(None,None)]*23+([(-12,5)] if nb else []),
                         options={"maxiter":1000,"ftol":1e-14,"gtol":1e-8,"maxls":50})
            inverse=np.eye(len(seed))
        else:
            inverse=res.hess_inv
        seed=res.x.copy()
        guesses.append((seed,inverse))
        grad=float(np.max(np.abs(res.jac)))
        assert res.success and grad<1e-5 and np.isfinite(res.fun),(res.message,grad,res.fun)
        val=float(objective(seed,va,center,scale,0.)[0])
        assert np.isfinite(val)
        fit=dict(l2=penalty,coef=seed[:22].tolist(),intercept=float(seed[22]),
                 dispersion=float(np.exp(seed[23])) if nb else 0.)
        path.append(dict(**fit,success=bool(res.success),nfev=int(res.nfev),iterations=int(res.nit),
                         max_abs_grad=grad,penalized_train_nll=float(res.fun),val_nll=val))
        if best is None or val<best["val_nll"]-1e-12:
            best=dict(**fit,val_nll=val)
        print(name,penalty,res.nfev,"val",round(val,9),"grad",format(grad,".2g"),round(time.monotonic()-start,1),flush=True)
    return dict(**best,search=path),guesses


def run():
    start=time.monotonic()
    models=[]
    previous=None
    for f in vintages():
        i=f["fold"]
        target=WORK/f"fit-{i}.json"
        state=WORK/f"state-{i}.npz"
        if target.exists() and state.exists():
            record=read(target)
            assert record["train"]==f["train"] and record["columns"]==COLUMNS
            with np.load(state) as z:
                previous={m:list(zip(z[m+"x"],z[m+"h"])) for m in ("poisson22","nb22")}
        else:
            print("Start",i,f["train"],flush=True)
            while not (HERE/"inputs.json").exists() or len(read(HERE/"inputs.json"))<=11-i:
                time.sleep(4)
            audit=read(HERE/"inputs.json")[11-i]
            assert audit["fold"]==i
            tr,va=data(f,"train"),data(f,"validation")
            center,scale=moments(tr[0],tr[1])
            assert (scale>0).all()
            seed=np.zeros(23)
            seed[0]=f["scale"][0]*scale[0]
            seed[22]=f["mean"][0]+f["scale"][0]*center[0]
            p,pg=solve(tr,va,center,scale,seed,False,previous,start)
            seed=np.r_[p["coef"],p["intercept"],np.log(.5)]
            b,bg=solve(tr,va,center,scale,seed,True,previous,start)
            record={k:f[k] for k in ("fold","train","validation","test","test_indices","mean","scale")}
            record.update(columns=COLUMNS,center22=center.tolist(),scale22=scale.tolist(),poisson22=p,nb22=b)
            previous=dict(poisson22=pg,nb22=bg)
            np.savez(state,**{m+suffix:np.array([v[k] for v in pairs]) for m,pairs in previous.items()
                               for k,suffix in enumerate(("x","h"))})
            atomic(target,record)
            del tr,va
        models.append(record)
        atomic(HERE/"models.json",dict(link="log",penalties=PENALTIES,columns=COLUMNS,folds=models))
        print("Saved",i,record["poisson22"]["l2"],record["nb22"]["l2"],record["nb22"]["dispersion"],flush=True)


if __name__=="__main__":
    assert __debug__
    with threadpool_limits(limits=1,user_api="blas"):
        run()
