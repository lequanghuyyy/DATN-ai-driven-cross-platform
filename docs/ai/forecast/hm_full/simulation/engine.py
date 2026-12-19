"""Daily mode choice, with a replay of unit events on two asynchronously updated channels."""
import math
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent))
from design import np, njit, prange, features, numbers
from score import expect

POLICIES = ("mean7", "poisson", "nb2", "shared", "private", "fixed")
FIELDS = ("requested","fulfilled","oversold","blocked_with_stock","rejected_empty",
          "private_days","in_stock_days","to_private","to_shared","transfers","article_days")
# Segments are exclusive. Segment 0 has no comparable forecast and 2..5 are prior test periods.
SEGMENTS = ("cold","early","feb_apr","apr_jun","jun_jul","jul_sep")
MAX_STOCK = 16384


@njit(cache=True)
def arrivals(n, n1, times, channels):
    # Sorted independent uniform arrival times via normalized exponential spacings.
    # Draw a random permutation of the observed channel labels, without replacement.
    total = 0.
    for i in range(n):
        total -= math.log(1.-np.random.random())
        times[i] = total
        c = 0 if np.random.random()*(n-i) < n1 else 1
        channels[i] = c
        if c==0:
            n1 -= 1
    scale = 43200./(total-math.log(1.-np.random.random()))
    for i in range(n):
        times[i] *= scale


@njit(cache=True)
def shared(stock, n, times, channels, lag, accepted):
    # Both listings expose S initially. Each sees own reservations immediately and
    # other-channel reservations after lag. Excess accepts are cancelled at day end.
    visible0 = stock
    visible1 = stock
    j = 0
    f0 = 0
    f1 = 0
    excess = 0
    for i in range(n):
        while j<i and times[j]+lag <= times[i]:
            if accepted[j]:
                if channels[j]==0:
                    visible1 -= 1
                else:
                    visible0 -= 1
            j += 1
        c = channels[i]
        accepted[i] = False
        if (visible0 if c==0 else visible1) <= 0:
            continue
        accepted[i] = True
        if c==0:
            visible0 -= 1
        else:
            visible1 -= 1
        if f0+f1 < stock:
            if c==0:
                f0 += 1
            else:
                f1 += 1
        else:
            excess += 1
    return f0, f1, excess, 0, 0


@njit(cache=True)
def private(stock, q0, n, times, channels, lag, keep):
    # Reserve a unit at the donor before exposing it at the destination.
    # In-flight stock remains physical stock but is not sellable on either channel.
    q1 = stock-q0
    f0 = 0
    f1 = 0
    blocked = 0
    moves = 0
    pending = -1
    due = 0.
    for i in range(n):
        if f0+f1 == stock:
            break
        if pending>=0 and due<=times[i]:
            if pending==0:
                q0 += 1
            else:
                q1 += 1
            pending = -1
        c = channels[i]
        if (q0 if c==0 else q1)==0:
            blocked += 1
            continue
        if c==0:
            q0 -= 1
            f0 += 1
        else:
            q1 -= 1
            f1 += 1
        if pending < 0 and (q0 if c==0 else q1)==0 and (q1 if c==0 else q0)>keep:
            if c==0:
                q1 -= 1
            else:
                q0 -= 1
            pending = c
            due = times[i]+lag
            moves += 1
    return f0, f1, 0, blocked, moves


@njit(cache=True)
def channel_quota(hist, one, t, first, stock, weights):
    a, b = .5, .5
    for k in range(min(t-first,28)):
        a += weights[k]*one[t-1-k]
        b += weights[k]*(hist[t-1-k]-one[t-1-k])
    # Largest remainder split. If there are two units or more, reserve at least one per channel.
    base = 1 if stock>=2 else 0
    return base+int(math.floor(.5+(stock-2*base)*a/(a+b)))


@njit(cache=True)
def decide(policy, was_private, stock, hist, t, first, params, thresholds):
    if policy==3:
        return False
    if policy==4:
        return True
    if stock==0:
        return was_private
    if policy==5:
        return stock<=3 or (was_private and stock<6)
    if t<62 or t<first+7:
        return False
    vintage = (t-62)//56
    ft = features(hist,t,first)
    if policy==0:
        mu = (ft[0]+.5)/7.
    else:
        mu = expect(numbers(*ft), ft[6], params[vintage,policy-1])
    # Invert the monotone survival function once for every possible stock.
    # Smaller mean than the 1% boundary reopens. Larger than the 10% boundary splits.
    family = vintage+1 if policy==2 else 0
    if was_private:
        return mu >= thresholds[family,0,stock]
    return mu > thresholds[family,1,stock]


@njit(cache=True)
def replay_one(q, c1, first, params, thresholds, lag, cover, keep, seed, weights, out, common_start):
    np.random.seed(seed)
    policies = out.shape[1]
    days = len(q)
    stock = np.full(policies,4,np.int32)
    split = np.zeros(policies,np.bool_)
    split[4] = not common_start
    hist = np.zeros((policies,days),np.int32)
    one = np.zeros((policies,days),np.int32)
    capacity = int(q.max())+1
    times = np.empty(capacity)
    channels = np.empty(capacity,np.int8)
    accepted = np.empty(capacity,np.bool_)
    reference = 4
    trailing = 0
    for t in range(first,days):
        n = int(q[t])
        # One common inbound plan from a reference ledger, before any current-day event.
        if t>first and (t-first)%2==0:
            count = min(28,t-first)
            target = max(2, (cover*trailing+count-1)//count)
            add = max(0,target-reference)
            reference += add
            for k in range(policies):
                stock[k] += add
        if n:
            arrivals(n,int(c1[t]),times,channels)
        segment = 0 if (t<62 or t<first+7) else (1 if t<510 else 2+(t-510)//56)
        for k in range(policies):
            stat = out[segment,k]
            s = stock[k]
            if s>MAX_STOCK or s<reference:
                return 1
            if common_start and (segment==0 or s==0):
                mode = split[k]
            else:
                mode = decide(k,split[k],s,hist[k],t,first,params,thresholds)
            if mode != split[k]:
                stat[7 if mode else 8] += 1
            split[k] = mode
            stat[5] += int(mode and s>0)
            stat[6] += int(s>0)
            stat[10] += 1
            if not n:
                continue
            f0, f1, extra, lost, moves = 0,0,0,0,0
            if s>0:
                if mode:
                    quota = channel_quota(hist[k],one[k],t,first,s,weights)
                    f0,f1,extra,lost,moves = private(s,quota,n,times,channels,lag,keep)
                else:
                    f0,f1,extra,lost,moves = shared(s,n,times,channels,lag,accepted)
            served = f0+f1
            if served > s or served+extra+lost > n or f0>c1[t] or f1>n-c1[t]:
                return 2
            if (mode and extra) or (not mode and served!=min(s,n)):
                return 3
            hist[k,t],one[k,t] = served,f0
            stock[k] -= served
            stat[0] += n
            stat[1] += served
            stat[2] += extra
            stat[3] += lost
            stat[4] += n-served-extra-lost
            stat[9] += moves
        reference = max(0,reference-n)
        trailing += n
        if t-first>=28:
            trailing -= int(q[t-28])
    for k in range(policies):
        # With identical inbound stock, cumulative net shortfall equals excess end stock.
        if out[:,3,1].sum()-out[:,k,1].sum()!=stock[k]-reference:
            return 4
    return 0


@njit(cache=True, parallel=True)
def run_batch(q, c1, first, params, thresholds, lag, cover, keep, seed, offset, common_start):
    result = np.zeros((len(first),6,6,11),np.int32)
    err = np.zeros(len(first),np.int32)
    weights = np.exp2(-np.arange(28)/7.)
    for j in prange(len(first)):
        if first[j]<q.shape[1]:
            err[j] = replay_one(q[j],c1[j],first[j],params,thresholds,lag,cover,keep,
                                seed+offset+j,weights,result[j],common_start)
    return result,err
