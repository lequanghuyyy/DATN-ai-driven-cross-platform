"""Closed-loop M5 quota simulation. Run from the research folder after prepare.py."""
import math
from pathlib import Path
import numpy as np
from scipy.special import roots_jacobi
from numba import njit

# name -> share model, forecast, action, threshold
# shares: 0 RW; 1 empirical; 2 add1; 3 add1/28d; 4 add0.5; 5 prefix; 6 exposure; 7 prefix integrated; 8 posterior integral; 9 add1/14d
# forecast 0 Mean7, 1 Poisson, 2 budget scale, 3 half ML, 4 double ML.
# action: 0 stay, 1 original target, 2 target hysteresis, 3 guarded proportional, 4 optimized.
policies={
 'stay':(0,0,0,0.), 'rw':(0,0,1,0.), 'rw_min2':(0,0,2,0.),'rw_gate':(0,0,3,.25),
 'opt_rw':(0,0,4,.25),'opt_raw':(1,0,4,.25),'recent28_opt':(3,0,4,.25),
 'mean_bayes':(2,0,4,.25),'ml_bayes':(2,1,4,.25),'mean_no_gate':(2,0,4,0.),
 'ml_no_gate':(2,1,4,0.),'bayes_prop':(2,0,1,0.),'mean_prop_gate':(2,0,3,.25),
 'mean_halfprior':(4,0,4,.25),'mean14':(9,0,4,.25),'mean_prefix':(5,0,4,.25),
 'mean_exposure':(6,0,4,.25),'mean_pp':(8,0,4,.25),'prefix_pp':(7,0,4,.25),
 'fixed_scale':(2,2,4,.25),'ml_half':(2,3,4,.25),'ml_double':(2,4,4,.25),
 'ml_exposure':(6,1,4,.25),'recent28':(3,0,1,0.), 'opt_rw_nogate':(0,0,4,0.)}
metrics=['demand','served','local_days','local_units','reviews','moves','moved_units','stale',
         'violations','deliveries','zero_channel_days','pred_abs_error','open_days']
def nodes():
    # Beta marginal of Dirichlet, 12-node Gauss-Jacobi integration
    table=np.zeros((117,117,12,2))
    for a in range(1,114):
        for b in range(3,117-a):
            x,w=roots_jacobi(12,b-1,a-1)
            table[a,b,:,0]=(x+1)/2
            table[a,b,:,1]=w/w.sum()
    return table

@njit(cache=True)
def forecast(history,day,weekday,coef,method,stock):
    last7=history[day-7:day].sum(axis=1)
    if method==0:
        return (last7.sum()+.5)/7
    if method==2:
        return float(stock)
    last28=history[max(0,day-28):day]
    v=coef[0]+coef[1]*math.log1p(last7[-1])+coef[2]*math.log1p(last7[0])
    v+=coef[3]*math.log1p(last7.mean())+coef[4]*math.log1p(last28.sum()/len(last28))
    v+=coef[5]*(last7>0).sum()/7+coef[6+weekday]
    return math.exp(v)*(.5 if method==3 else 2. if method==4 else 1.)

@njit(cache=True)
def shares(history,prefix,exposure,day,which):
    h=28 if which==0 or which==3 else 14 if which==9 else 7
    a=np.zeros(4)
    for j in range(4):
        total=0.
        observed=0.
        for t in range(max(0,day-h),day):
            if which==0:
                total+=history[t,j]*2.**(-(day-1-t)/7.)
            elif which==5 or which==7:
                total+=prefix[t,j]
            else:
                total+=history[t,j]
            observed+=exposure[t,j]
        if which==6:
            a[j]=(total+1)/(observed+1)
        else:
            a[j]=total+(0. if which==1 else .5 if which==0 or which==4 else 1.)
    if a.sum()==0:
        a[:]=1.
    return a

@njit(cache=True)
def apportion(a,budget):
    w=np.maximum(1,np.floor(a*(1000./a.sum())+.5).astype(np.int64))
    q=budget*w//w.sum()
    remainder=budget*w%w.sum()
    for _ in range(budget-q.sum()):
        j=np.argmax(remainder)
        q[j]+=1
        remainder[j]=-1
    return q

@njit(cache=True)
def decide(q,a,mu,action,gate,integrate,beta):
    if action==0 or q.max()<2:
        return -1,-1,0
    if action!=4:
        diff=apportion(a,q.sum())-q
        # Closest one-pair step toward target among eligible donors.
        for j in range(4):
            if q[j]<2 and diff[j]<0:
                diff[j]=0
        donor=np.argmin(diff)
        dest=np.argmax(diff)
        step=min(-diff[donor],diff[dest],q[donor]-1,2)
        if step<1 or (action==2 and step<2):
            return -1,-1,0
        if action<3:
            return donor,dest,step
    tails=np.zeros((4,20))
    s=a.sum()
    for j in range(4):
        ai=int(a[j])
        bi=int(s-a[j])
        for z in range(12 if integrate else 1):
            m=mu*(beta[ai,bi,z,0] if integrate else a[j]/s)
            w=beta[ai,bi,z,1] if integrate else 1.
            prob=math.exp(-m)
            cdf=0.
            for k in range(1,q[j]+3):
                cdf+=prob
                tails[j,k]+=w*max(0.,1.-cdf)
                prob*=m/k
    best=gate+1e-12
    src=-1
    dst=-1
    size=0
    for i in range(4):
        for j in range(4):
            if i==j or (action==3 and (i!=donor or j!=dest)):
                continue
            gain=0.
            for k in range(1,min(2,q[i]-1)+1):
                gain+=tails[j,q[j]+k]-tails[i,q[i]-k+1]
                if action==3 and k!=step:
                    continue
                if gain>best+1e-12 or (size>0 and abs(gain-best)<1e-12 and k<size):
                    best=gain
                    src,dst,size=i,j,k
    return src,dst,size

@njit(cache=True)
def replenish(q,cap,t):
    add=cap-q.sum()
    initial=add
    for j in range(4):
        k=(j+t//2)%4
        if add>0 and q[k]==0:
            q[k]+=1
            add-=1
    for j in range(add):
        q[(j+t//2)%4]+=1
    return initial
@njit(cache=True)
def simulate_one(counts,times,channels,start,cap,delay,coef,week,spec,beta,out):
    which,model,action=int(spec[0]),int(spec[1]),int(spec[2])
    hist=np.zeros((56,4),np.int64)
    prefix=np.zeros((56,4),np.int64)
    exposure=np.zeros((56,4))
    q=np.full(4,cap//4,np.int64)
    pos=2
    held=2
    physical=cap+pos+held
    for day in range(56):
        phase=0 if day<7 else 1 if day<14 else 2 if day<28 else 3 if day<35 else 4
        row=out[phase]
        if day and day%2==0:
            add=replenish(q,cap,day)
            physical+=add
            row[9]+=add
        units=start[day+1]-start[day]
        row[0]+=units
        size=0
        src=-1
        dst=-1
        if day>=7:
            a=shares(hist,prefix,exposure,day,which)
            mu=forecast(hist,day,week[day],coef,model,cap)
            src,dst,size=decide(q,a,mu,action,spec[3],which==7 or which==8,beta)
            row[11]+=abs(mu-units)
            row[12]+=1
        snapshot=q.copy()
        if size:
            row[4]+=1
        # Day starts with all nonempty listings available until depletion.
        exposure[day]=np.where(q>0,1.,0.)
        comparable=q.min()>0
        local_day=False
        missing=np.zeros(4,np.bool_)
        for part in range(2):
            if part==1 and size>0:
                if not np.array_equal(snapshot,q):
                    row[7]+=1
                else:
                    if q[src]<=size or src==dst:
                        row[8]+=1
                    if q[dst]==0:
                        exposure[day,dst]=1.-delay
                    q[src]-=size
                    q[dst]+=size
                    row[5]+=1
                    row[6]+=size
            for idx in range(start[day],start[day+1]):
                time=times[idx]
                if (part==0 and time>=delay) or (part==1 and time<delay):
                    continue
                j=channels[idx]
                if q[j]>0:
                    hist[day,j]+=1
                    if comparable:
                        prefix[day,j]+=1
                    physical-=1
                    q[j]-=1
                    row[1]+=1
                    if q[j]==0:
                        comparable=False
                        exposure[day,j]-=1-time
                else:
                    missing[j]=True
                    if q.sum()>0:
                        local_day=True
                        row[3]+=1
            if q.min()<0 or q.sum()!=physical-pos-held or physical<pos+held:
                row[8]+=1
        row[2]+=int(local_day)
        row[10]+=missing.sum()
        assert hist[day].sum()<=units and (exposure[day]>=-1e-9).all()

@njit(cache=True)
def repeat(counts,times,channels,start,coef,week,specs,beta):
    result=np.zeros((3,3,len(specs),len(counts),5,13))
    for i in range(len(counts)):
        for ci in range(3):
            for di in range(3):
                for k in range(len(specs)):
                    simulate_one(counts[i],times,channels,start[i],(4,8,16)[ci],(0.,2./24,6./24)[di],coef,week,specs[k],beta,result[ci,di,k,i])
    return result

def schedule(y,seed,shift):
    # The policy has no input with future timing or demand, only the replay environment reads these.
    rng=np.random.default_rng(seed)
    per_day=y.sum(axis=-1)
    ids=np.repeat(np.arange(per_day.size),per_day.ravel())
    idx=np.repeat(np.arange(y.size)%4,y.ravel())
    times=rng.random(len(idx))
    order=np.lexsort((times,ids))
    if shift:
        idx=(idx+(ids%56>=28))%4
    begin=np.r_[0,np.cumsum(per_day.ravel())]
    start=begin[(np.arange(len(y))*56)[:,None]+np.arange(57)]
    return times[order],idx[order],start

if __name__=='__main__':
    df=np.load('m5_panel.npz')
    counts=np.ascontiguousarray(df['demand'])
    beta=nodes()
    specs=np.array(list(policies.values()))
    for seed in range(4):
        for shift in (0,1):
            times,channels,start=schedule(counts,20261212+seed,shift)
            out=repeat(counts,times,channels,start,df['coef'],df['week'],specs,beta)
            assert (out[...,8]==0).all()
            assert (out[...,0].sum(axis=(-1,-2))==counts.sum()).all()
            assert (out[...,4]==out[...,5]+out[...,7]).all()
            assert (out[...,1]<=out[...,0]).all()
            assert (out[...,3]<=out[...,0]-out[...,1]).all()
            assert (out[...,5]<=out[...,6]).all()
            np.savez_compressed(f'cell_{seed}_{shift}.npz',raw=out,names=list(policies),metrics=metrics)
            print('completed',seed,shift,flush=True)
