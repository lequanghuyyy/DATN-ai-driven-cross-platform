"""Separate held-out forecasting from the closed-loop stock counterfactual."""
import json
import math

from allocation import HERE, METHODS, np, njit, prange
from design import CACHE, features, numbers
from score import expect
from replay import params


@njit(cache=True,parallel=True)
def evaluate(x,y,first,coef):
    # score per-channel point forecasts, plus probability a purchased unit is on channel 1
    stats = np.zeros((128,2,6,5))
    weights = np.exp2(-np.arange(28)/7.)
    for p in prange(128):
        for j in range(len(x)*p//128,len(x)*(p+1)//128):
            f = first[j]
            for t in range(max(62,f+7),x.shape[1]):
                active = 0 if t<510 else 1
                seg = (t-62)//56
                r = stats[p,active]
                a,b = int(x[j,t]),int(y[j,t])
                r[5,0] += 1
                r[5,1] += a
                r[5,2] += b
                ft = features(x[j],t,f)
                gt = features(y[j],t,f)
                nums = numbers(*ft)
                nums2 = numbers(*gt)
                for m in range(5):
                    if m==0:
                        if a+b==0:
                            continue
                        u,v = .5,.5
                        for k in range(min(t-f,28)):
                            u += weights[k]*x[j,t-1-k]
                            v += weights[k]*y[j,t-1-k]
                    elif m==1:
                        u,v = (ft[0]+.5)/7.,(gt[0]+.5)/7.
                    elif m==4:
                        if a+b==0:
                            continue
                        u,v = float(ft[1]),float(gt[1])
                        if u+v==0:
                            u,v = 1.,1.
                    else:
                        u = expect(nums,ft[6],coef[seg,0,m-2])
                        v = expect(nums2,gt[6],coef[seg,1,m-2])
                    b1 = u/(u+v)
                    r[m,0] += a*(1-b1)**2+b*b1**2
                    if m>0 and m<4:
                        r[m,1] += abs(a-u)
                        r[m,2] += abs(b-v)
                        r[m,3] += u-a
                        r[m,4] += v-b
    return stats.sum(axis=0)


def summary(a):
    days = int(a[5,0])
    n1,n2 = map(int,a[5,1:3])
    info = dict(article_days=days,units=n1+n2,channel1=n1,channel2=n2)
    for m,name in enumerate(METHODS):
        row = dict(channel_brier=a[m,0]/(n1+n2))
        if 0<m<4:
            row.update(mae_ch1=a[m,1]/days,mae_ch2=a[m,2]/days,
                       wape_ch1=a[m,1]/n1,wape_ch2=a[m,2]/n2,
                       wape_both=(a[m,1]+a[m,2])/(n1+n2),
                       bias_ch1=a[m,3]/days,bias_ch2=a[m,4]/days)
        info[name] = row
    return info


def run():
    coef = params()
    x = np.load(CACHE/"channel1.npy",mmap_mode="r")
    y = np.load(CACHE/"channel2.npy",mmap_mode="r")
    f = np.load(CACHE/"meta.npz")["first"]
    a = evaluate(x,y,f,coef)
    results = {"eligible":summary(a.sum(axis=0)),"last224":summary(a[1])}
    assert results["eligible"]["units"]==27778995
    assert results["last224"]["units"]==8976149
    (HERE/"forecast_scores.json").write_text(json.dumps(results,indent=2,allow_nan=False)+"\n")
    print({m:results["eligible"][m]["channel_brier"] for m in METHODS})


if __name__=="__main__":
    run()
