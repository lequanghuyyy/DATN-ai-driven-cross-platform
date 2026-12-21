"""Day-level losses on every target. The frozen Mean7 and LGB22 are checked daily."""
from inputs import np,njit,panel,read,atomic,BASE,HERE,OLD,digest,vintages,group,build,METHODS
from paired_stock import csv,date,timedelta,START,models,regress
from score import scores,STOCKS,PANELS
from scipy.stats import poisson,nbinom


@njit(cache=True)
def evaluate(q,lo,inv,mu,alpha,active):
    result=np.zeros((56,2,4,5))
    buf=np.empty(29)
    for j in range(len(q)):
        for d in range(56):
            pos=inv[j,d]
            if pos<0:
                continue
            t=lo+d
            y=int(q[j,t])
            for k in range(4):
                pred=mu[pos,k] if k else (q[j,t-7:t].sum()+.5)/7
                scores(y,pred,alpha[k],buf)
                for p in range(1+int(active[pos])):
                    for m,a in enumerate((1.,float(y),buf[2],buf[0],buf[1])):
                        result[d,p,k,m]+=a
    return result


@njit(cache=True)
def reg_predict(x,coeff):
    out=np.empty((len(x),2))
    for j in range(len(x)):
        for k in range(2):
            out[j,k]=regress(x[j],coeff[k])
    return out


def check_tails(mu,alpha):
    # Include both ends of every observed prediction range and the largest count.
    worst=0.
    for a in mu:
        dist=nbinom(1/alpha,1/(1+alpha*a)) if alpha else poisson(a)
        for y in (0,1,7,100,4095):
            buf=np.empty(29)
            scores(y,a,alpha,buf)
            tails=dist.sf(np.array(STOCKS)-1)
            worst=max(worst,abs(buf[1]+dist.logpmf(y)),float(np.max(np.abs(tails-buf[11:17]))))
            assert np.isfinite(buf[:17]).all()
    assert worst<1e-8
    return worst


def main():
    assert __debug__
    q,first=panel()
    predictors=models()
    result=np.zeros((224,2,4,5))
    ranges=[]
    worst=0.
    for f,model in zip(vintages()[8:],predictors[8:],strict=True):
        tree,mean,scale,alpha,coeff=model
        lo,hi=f["test_indices"]
        inv=np.full((len(q),56),-1,np.int32)
        loc,w,s,h=group(q,first,lo,hi,22,inv)
        assert np.array_equal(inv>=0,np.arange(lo,hi)[None,:]>=first[:,None]+7)
        assert w.sum()==h.sum()==f["test"][2]
        active=np.empty(len(loc),bool)
        mu=np.empty((len(loc),4))
        for start in range(0,len(loc),65536):
            sl=slice(start,start+65536)
            x,_=build(q,first,loc[sl],mean,scale)
            active[sl]=x[:,4]>np.float32(-mean[4]/scale[4])
            mu[sl,0]=np.exp(x[:,0].astype(float)*scale[0]+mean[0])
            mu[sl,1:3]=reg_predict(x,coeff)
            mu[sl,3]=tree.predict(x,num_threads=4)
        assert np.isfinite(mu).all() and (mu>0).all()
        limits=np.stack([mu.min(axis=0),mu.max(axis=0)],axis=1)
        limits[0]=(np.rint(limits[0]*7-.5)+.5)/7
        for k in range(4):
            worst=max(worst,check_tails(limits[k],alpha[k]))
        ranges.append(limits.tolist())
        part=evaluate(q,lo,inv,mu,alpha,active)
        assert np.isfinite(part).all() and (part[:,:,:,:2]==part[:,:,:1,:2]).all()
        assert part[:,0,0,0].sum()==f["test"][2] and part[:,0,0,1].sum()==s.sum()
        result[lo-510:hi-510]=part
        print(f["test"],limits[:,1],flush=True)
    assert (result[:,0,0,:2].sum(axis=0)==[20859823,8976149]).all()
    ref=OLD/"daily_forecast.csv"
    assert digest(ref)==read(OLD/"checks.json")["sha256"][ref.name]
    err=0.
    with ref.open(encoding="utf8",newline="") as src:
        for r in csv.DictReader(src):
            d=(date.fromisoformat(r["date"])-START).days-510
            row=result[d,PANELS.index(r["panel"])]
            assert (row[:,0]==int(r["article_days"])).all() and (row[:,1]==int(r["units"])).all()
            if r["policy"] in METHODS:
                z=row[METHODS.index(r["policy"])]
                old=np.array([float(r[k]) for k in ("absolute_error","brier_sum","nll_sum")])
                err=max(err,float(np.max(abs(old-z[2:]))/z[0]))
                np.testing.assert_allclose(old,z[2:],atol=1e-8,rtol=1e-10)
    with (HERE/"daily_forecast.csv").open("w",encoding="utf8",newline="") as f:
        out=csv.writer(f)
        out.writerow(["date","panel","policy","article_days","units","absolute_error","brier_sum","nll_sum"])
        for d,day in enumerate(result):
            for p,label in enumerate(PANELS):
                for k,method in enumerate(METHODS):
                    z=day[p,k]
                    out.writerow([START+timedelta(days=510+d),label,method,int(z[0]),int(z[1]),*z[2:]])
    summary={}
    for j,label in enumerate(("feb_apr","apr_jun","jun_jul","jul_sep","pooled")):
        z=(result if j==4 else result[j*56:j*56+56]).sum(axis=0)
        summary[label]={}
        for p,subset in enumerate(PANELS):
            summary[label][subset]={}
            for method,(n,y,ae,bri,nll) in zip(METHODS,z[p]):
                summary[label][subset][method]=dict(article_days=int(n),units=int(y),mae=ae/n,
                                                    wape=ae/y,brier=bri/n,nll=nll/n)
    atomic(HERE/"forecast_periods.json",summary)
    atomic(HERE/"forecast_checks.json",dict(methods=METHODS,mu_ranges=ranges,scipy_extreme_max_error=worst,
          fixed_daily_max_mean_error=err,ledger_sha256=digest(HERE/"daily_forecast.csv"),
          plan_sha256=digest(HERE/"PLAN.md")))
    print("Verified",err,worst)


if __name__=="__main__":
    main()
