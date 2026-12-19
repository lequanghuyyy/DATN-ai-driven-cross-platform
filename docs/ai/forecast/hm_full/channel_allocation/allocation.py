"""Proportional morning allocation and last-unit-safe transfer on two private channels."""
import math
import sys

from fit_channels import HERE
from design import np, njit, prange, features, numbers
from score import expect
sys.path.insert(0,str(HERE.parent/"simulation"))
from engine import arrivals

METHODS = ("weighted28","mean7","poisson","nb2","plain28")
FIELDS = ("requested","fulfilled","oversold","blocked_with_stock","rejected_empty",
          "transfers","morning_shifts","morning_units","fulfilled_ch1","fulfilled_ch2",
          "blocked_in_transit","blocked_opened_with_one","article_days","pooled_fulfilled",
          "blocked_ch1","blocked_ch2","single_stock_days","single_issued_ch1")
SEGMENTS = ("cold","early","feb_apr","apr_jun","jun_jul","jul_sep")


@njit(cache=True)
def quota(method, day, first, s, h0, h1, coef, weights):
    if s<1:
        return 0
    if s==2:
        return 1
    # All learnable policies get exactly the old weighted baseline during cold start.
    if day<62 or day<first+7 or method==0:
        a,b = .5,.5
        for k in range(min(day-first,28)):
            a += weights[k]*h0[day-k-1]
            b += weights[k]*h1[day-k-1]
    elif method==4:
        a,b = 0.,0.
        for i in range(max(first,day-28),day):
            a += h0[i]
            b += h1[i]
        if a+b==0.:
            a,b = 1.,1.
    elif method==1:
        a,b = .5,.5
        for i in range(day-7,day):
            a += h0[i]
            b += h1[i]
        a /= 7.
        b /= 7.
    else:
        vintage = (day-62)//56
        ft0 = features(h0,day,first)
        ft1 = features(h1,day,first)
        a = expect(numbers(*ft0),ft0[6],coef[vintage,0,method-2])
        b = expect(numbers(*ft1),ft1[6],coef[vintage,1,method-2])
    # Largest remainder, ties to channel 1. Give both channels one when possible.
    base = 1 if s>=2 else 0
    return base+int(math.floor(.5+(s-2*base)*a/(a+b)))


@njit(cache=True)
def serve(s, allocated, n, times, channels, lag):
    # Same reservations as simulation.engine.private(..., keep=0), also track end
    # quotas, channel-specific denials and whether a transfer was outstanding.
    q0,q1 = allocated,s-allocated
    f0,f1,b0,b1 = 0,0,0,0
    moves,pending,waiting = 0,-1,0
    due = 0.
    for i in range(n):
        if f0+f1==s:
            break
        if pending>=0 and due<=times[i]:
            if pending==0:
                q0 += 1
            else:
                q1 += 1
            pending = -1
        c = channels[i]
        if (q0 if c==0 else q1)==0:
            b0 += int(c==0)
            b1 += int(c==1)
            waiting += int(pending>=0)
            continue
        if c==0:
            q0 -= 1
            f0 += 1
        else:
            q1 -= 1
            f1 += 1
        if pending<0 and (q0 if c==0 else q1)==0 and (q1 if c==0 else q0)>0:
            if c==0:
                q1 -= 1
            else:
                q0 -= 1
            pending = c
            due = times[i]+lag
            moves += 1
    # All outstanding last transfers complete before the next morning.
    return f0,f1,b0,b1,moves,waiting,q0+int(pending==0),q1+int(pending==1)


@njit(cache=True)
def article(q, c1, first, coef, weights, lag, cover, seed, out):
    np.random.seed(seed)
    methods = out.shape[1]
    stock = np.full(methods,4,np.int32)
    end0 = np.zeros(methods,np.int32)
    h0 = np.zeros((methods,len(q)),np.int32)
    h1 = np.zeros((methods,len(q)),np.int32)
    times = np.empty(int(q.max())+1)
    channels = np.empty(len(times),np.int8)
    reference = 4
    trailing = 0
    for t in range(first,len(q)):
        add = 0
        if t>first and (t-first)%2==0:
            count = min(28,t-first)
            target = max(2,(cover*trailing+count-1)//count)
            add = max(0,target-reference)
            reference += add
        seg = 0 if t<62 or t<first+7 else (1 if t<510 else 2+(t-510)//56)
        n = int(q[t])
        if n:
            arrivals(n,int(c1[t]),times,channels)
        for k in range(methods):
            z = out[seg,k]
            s = stock[k]+add
            if s<reference:
                return 1
            a = quota(k,t,first,s,h0[k],h1[k],coef,weights)
            if not 0<=a<=s or (s>=2 and (a==0 or a==s)):
                return 2
            # Minimum quantity to move between *old* channel balances. New incoming
            # supply can go wherever needed at no transfer cost.
            if t>first:
                move = max(0,end0[k]-a,a-end0[k]-add)
                z[6] += int(move>0)
                z[7] += move
            z[12] += 1
            z[16] += int(s==1)
            z[17] += int(s==1 and a==1)
            stock[k],end0[k] = s,a
            if n==0:
                continue
            f0,f1,b0,b1,moves,wait,remaining0,remaining1 = serve(s,a,n,times,channels,lag)
            served = f0+f1
            if min(remaining0,remaining1)<0 or remaining0+remaining1+served!=s:
                return 3
            if f0+b0>c1[t] or f1+b1>n-c1[t] or (served<s and served+b0+b1!=n):
                return 4
            stock[k] = s-served
            end0[k] = remaining0
            h0[k,t],h1[k,t] = f0,f1
            z[0] += n
            z[1] += served
            # No oversell is possible with disjoint quotas and atomic single-unit moves.
            z[2] += max(0,served-s)
            z[3] += b0+b1
            z[4] += n-served-b0-b1
            z[5] += moves
            z[8] += f0
            z[9] += f1
            z[10] += wait
            z[11] += (b0+b1)*int(s==1)
            z[13] += min(reference,n)
            z[14] += b0
            z[15] += b1
        reference = max(0,reference-n)
        trailing += n
        if t-first>=28:
            trailing -= int(q[t-28])
    for k in range(methods):
        if out[:,k,13].sum()-out[:,k,1].sum()!=stock[k]-reference:
            return 5
    return 0


@njit(cache=True,parallel=True)
def run_batch(q,c1,first,coef,lag,cover,seed,offset):
    out = np.zeros((len(first),6,5,18),np.int32)
    err = np.zeros(len(first),np.int32)
    weights = np.exp2(-np.arange(28)/7.)
    for j in prange(len(first)):
        if first[j]<q.shape[1]:
            err[j] = article(q[j],c1[j],first[j],coef,weights,lag,cover,seed+offset+j,out[j])
    return out,err
