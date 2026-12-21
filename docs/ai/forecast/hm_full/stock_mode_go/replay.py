"""Replay observed channels; submit all cost decisions to the Go backend in daily batches."""
import time
from backend import HERE, WORK, Bridge
from extend import BASE, SOURCE, np, panel, read, verify_inputs, vintages
from run import prepare_trees, build_lookup, SEED
from daily import orders, matrix
from engine import shared, MAX_STOCK, SEGMENTS
from design import features, numbers, pack, njit
from score import expect

NAMES = ("mean7", "poisson", "nb2", "lightgbm", "shared", "private")
FIELDS = ("requested","fulfilled","oversold","blocked_with_stock","rejected_empty",
          "private_days","in_stock_days","to_private","to_shared","article_days",
          "no_forecast","no_signal","empty_hold","decisions")


@njit(cache=True)
def morning(t, first, stock, reference, trailing, hist):
    keys = np.zeros(len(first), np.int64)
    for j, f in enumerate(first):
        age = t-f
        if age < 0:
            continue
        if age and age % 2 == 0:
            days = min(age, 28)
            target = max(2, (3*trailing[j]+days-1)//days)
            inbound = max(0, target-reference[j])
            reference[j] += inbound
            for k in range(6):
                stock[j,k] += inbound
        if t >= 62 and age >= 7 and stock[j,3]:
            ft = features(hist[j,3], t, f)
            if ft[1]:
                keys[j] = pack(*ft)
    return keys


@njit(cache=True)
def requests(t, first, stock, split, hist, one, params, alpha, limits, tree_limits,
             pred, cost, buf, floats, index, total):
    used = 0
    v = (t-62)//56
    for j, f in enumerate(first):
        if t < f:
            continue
        days = min(28, t-f)
        segment = 0 if t < 62 or days < 7 else (1 if t < 510 else 2+(t-510)//56)
        for k in range(6):
            s, prev = stock[j,k], split[j,k]
            stat = total[segment,k]
            index[j,k] = -1  # shared
            mu, dispersion = 0., 0.
            if k == 4:
                continue
            if k == 5:
                if not s:
                    index[j,k] = -2  # keep split, zero quota
                    continue
            else:
                # Fixed listing IDs. Mirror buildStockModeAdvice's ordered guards.
                if not segment:
                    stat[10] += 1
                    continue
                ft = features(hist[j,k], t, f)
                if ft[1] == 0:
                    stat[11] += 1
                    continue
                if not s:
                    stat[12] += 1
                    if prev:
                        index[j,k] = -2
                    continue
                stat[13] += 1
                if k == 0:
                    mu = (ft[0]+.5)/7
                elif k == 3:
                    mu = pred[j]
                else:
                    mu = expect(numbers(*ft), ft[6], params[v,k-1])
                dispersion = alpha[v,k]
                assert mu > 0 and np.isfinite(mu) and dispersion >= 0
                if not cost:
                    # Hold all other inputs fixed, replace only the switching rule.
                    family = v+1 if k == 2 else 0
                    level = 0 if prev else 1
                    limit = tree_limits[level,s] if k == 3 else limits[family,level,s]
                    if not (mu >= limit if prev else mu > limit):
                        continue
            index[j,k] = used
            floats[used,0], floats[used,1] = mu, dispersion
            buf[used,8], buf[used,9] = s, days
            buf[used,10], buf[used,11] = prev, (not cost or k == 5)
            for i in range(days):
                day = t-days+i
                a = one[j,k,day]
                buf[used,12+2*i] = a
                buf[used,13+2*i] = hist[j,k,day]-a
            used += 1
    return used


@njit(cache=True)
def settle(t, q, c, first, events, stock, split, reference, trailing, hist, one,
           index, replies, total, accepted):
    offsets, times, channels = events
    for j, f in enumerate(first):
        if t < f:
            continue
        n = int(q[j,t])
        start = offsets[j,t]
        segment = 0 if t < 62 or t < f+7 else (1 if t < 510 else 2+(t-510)//56)
        for k in range(6):
            stat = total[segment,k]
            s = stock[j,k]
            assert reference[j] <= s <= MAX_STOCK
            ix = index[j,k]
            result = int(replies[ix]) if ix >= 0 else int(ix == -2)
            mode = result > 0
            assert k != 5 or mode
            if mode != split[j,k]:
                stat[7 if mode else 8] += 1
            split[j,k] = mode
            stat[5] += int(mode and s > 0)
            stat[6] += int(s > 0)
            stat[9] += 1
            if not n:
                continue
            a, b, extra, lost = 0, 0, 0, 0
            if mode:
                # No transfers. An unserved request is blocked only until *both* quotas empty.
                quota = result-1
                assert 0 <= quota <= s
                for i in range(start, start+n):
                    if a+b == s:
                        break
                    if channels[i] == 0 and a < quota:
                        a += 1
                    elif channels[i] == 1 and b < s-quota:
                        b += 1
                    else:
                        lost += 1
                assert a == min(quota, int(c[j,t])) and b == min(s-quota, n-int(c[j,t]))
            elif s:
                a,b,extra,_,_ = shared(s,n,times[start:start+n],channels[start:start+n],300,accepted)
            served = a+b
            assert served <= s and served+extra+lost <= n and a <= c[j,t] and b <= n-c[j,t]
            assert (mode and not extra) or (not mode and not lost and served == min(s,n))
            hist[j,k,t], one[j,k,t] = served,a
            stock[j,k] -= served
            stat[0] += n
            stat[1] += served
            stat[2] += extra
            stat[3] += lost
            stat[4] += n-served-extra-lost
        reference[j] = max(0,reference[j]-n)
        trailing[j] += n
        if t-f >= 28:
            trailing[j] -= int(q[j,t-28])
        assert stock[j,4] == reference[j]


def batch(q, c, first, seed, params, alpha, limits, trees, cost, bridge):
    n = len(first)
    shape = n, len(NAMES)
    events = orders(q, c, first, seed)
    stock = np.full(shape, 4, np.int32)
    reference = np.full(n, 4, np.int32)
    trailing = np.zeros(n, np.int32)
    split = np.zeros(shape, bool)
    split[:,5] = True
    hist = np.zeros((*shape,q.shape[1]), np.uint16)
    one = np.zeros_like(hist)
    total = np.zeros((len(SEGMENTS),len(NAMES),len(FIELDS)), np.int64)
    pred = np.zeros(n)
    index = np.zeros(shape,np.int32)
    buf = np.zeros((5*n,68),"<u2")
    accepted = np.empty(int(q.max())+1,bool)
    for t in range(int(first.min()), q.shape[1]):
        keys = morning(t, first, stock, reference, trailing, hist)
        booster, mean, scale, tree_limits = trees[max(0,(t-62)//56)]
        pred.fill(0)
        ix = np.flatnonzero(keys)
        if len(ix):
            unique, inv = np.unique(keys[ix], return_inverse=True)
            pred[ix] = booster.predict(matrix(unique,mean,scale),num_threads=4)[inv]
        used = requests(t, first, stock, split, hist, one, params, alpha, limits, tree_limits,
                        pred, cost, buf, buf.view("<f8"), index, total)
        replies = bridge.predict(buf[:used])
        settle(t, q, c, first, events, stock, split, reference, trailing, hist, one,
               index, replies, total, accepted)
    served = hist.sum(axis=2,dtype=np.int64)
    np.testing.assert_array_equal(served[:,4:5]-served,stock-reference[:,None])
    return total


def run():
    assert __debug__ and np.little_endian
    verify_inputs()
    models = vintages()
    params, limits = build_lookup(models)
    trees, records = prepare_trees(models, limits)
    assert records == read(BASE/"simulation_four/results.json")["vintages"]
    alpha = np.array([[0.,0.,m["nb2"]["dispersion"],r["fit"]["validation"]["alpha"]]
                      for m,r in zip(models,records)])
    q, first = panel()
    c = np.load(SOURCE/"channel1.npy",mmap_mode="r")
    with Bridge() as bridge:
        for name in ("cost", "threshold"):
            start = time.monotonic()
            total = np.zeros((len(SEGMENTS),len(NAMES),len(FIELDS)),np.int64)
            for j in range(0,len(q),6144):
                sl = slice(j,j+6144)
                total += batch(q[sl],c[sl],first[sl],SEED+j,params,alpha,limits,trees,
                               name=="cost",bridge)
                print(name,min(j+6144,len(q)),round(time.monotonic()-start,1),"s",flush=True)
            np.save(WORK/(name+".npy"),total)
            print(total.sum(axis=0),flush=True)


if __name__ == "__main__":
    run()
