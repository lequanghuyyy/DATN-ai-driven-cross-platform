"""Daily batches so the native LightGBM predictor sees each branch's past deliveries."""
from extend import np
from engine import (njit, prange, arrivals, private, shared, channel_quota, decide,
                    features, MAX_STOCK, FIELDS, SEGMENTS)
from design import pack
from compare import matrix

# The first five indices must retain engine.decide's order.
NAMES = ("mean7", "poisson", "nb2", "shared", "private", "lightgbm", "private_after_warmup")
TREE = 5


@njit(cache=True)
def orders(q, c, first, seed):
    # Generate per article, in the original order, then read slices by day.
    offsets = np.zeros(q.shape, np.int32)
    times = np.empty(int(q.sum()), np.float64)
    channels = np.empty(len(times), np.int8)
    pos = 0
    for j, f in enumerate(first):
        np.random.seed(seed+j)
        for t in range(f, q.shape[1]):
            n = int(q[j, t])
            if n:
                offsets[j, t] = pos
                arrivals(n, int(c[j, t]), times[pos:pos+n], channels[pos:pos+n])
                pos += n
    assert pos == len(times)
    return offsets, times, channels


@njit(cache=True)
def begin_day(t, first, stock, reference, trailing, hist):
    keys = np.zeros(len(first), np.int64)
    for j, f in enumerate(first):
        age = t-f
        if age < 0:
            continue
        if age > 0 and age % 2 == 0:
            days = min(age, 28)
            target = max(2, (3*trailing[j]+days-1)//days)
            inbound = max(0, target-reference[j])
            reference[j] += inbound
            for k in range(stock.shape[1]):
                stock[j, k] += inbound
        if t >= 62 and age >= 7 and stock[j, TREE] > 0:
            keys[j] = pack(*features(hist[j, TREE], t, f))
    return keys


@njit(cache=True, parallel=True)
def end_day(t, q, c, first, events, stock, split, reference, trailing, hist, one,
            params, limits, mu, tree_limits, weights, keep, totals, errors):
    offsets, times, channels = events
    for part in prange(len(totals)):
        accepted = np.empty(4096, np.bool_)
        for j in range(part*len(q)//len(totals), (part+1)*len(q)//len(totals)):
            f = first[j]
            if t < f:
                continue
            n = int(q[j, t])
            a = offsets[j, t]
            segment = 0 if t < 62 or t < f+7 else (1 if t < 510 else 2+(t-510)//56)
            for k in range(stock.shape[1]):
                stat = totals[part, segment, k]
                s = stock[j, k]
                if s < reference[j] or s > MAX_STOCK:
                    errors[part] = 1
                    continue
                was = split[j, k]
                if k == TREE:
                    mode = was
                    if segment and s:
                        if mu[j] <= 0:
                            errors[part] = 2
                        mode = mu[j] >= tree_limits[0, s] if was else mu[j] > tree_limits[1, s]
                elif k == 6:
                    mode = True if segment and s else was
                else:
                    mode = decide(k, was, s, hist[j, k], t, f, params, limits)
                if was != mode:
                    stat[7 if mode else 8] += 1
                split[j, k] = mode
                stat[5] += int(mode and s > 0)
                stat[6] += int(s > 0)
                stat[10] += 1
                if n == 0:
                    continue
                f0, f1, extra, lost, moves = 0, 0, 0, 0, 0
                if s:
                    if mode:
                        quota = channel_quota(hist[j, k], one[j, k], t, f, s, weights)
                        f0, f1, extra, lost, moves = private(
                            s, quota, n, times[a:a+n], channels[a:a+n], 300, keep)
                    else:
                        f0, f1, extra, lost, moves = shared(
                            s, n, times[a:a+n], channels[a:a+n], 300, accepted)
                served = f0+f1
                if (served > s or served+extra+lost > n or f0 > c[j, t] or f1 > n-c[j, t]
                        or (mode and extra) or (not mode and (lost or served != min(s, n)))):
                    errors[part] = 3
                hist[j, k, t], one[j, k, t] = served, f0
                stock[j, k] -= served
                stat[0] += n
                stat[1] += served
                stat[2] += extra
                stat[3] += lost
                stat[4] += n-served-extra-lost
                stat[9] += moves
            reference[j] = max(0, reference[j]-n)
            trailing[j] += n
            if t-f >= 28:
                trailing[j] -= int(q[j, t-28])
            if stock[j, 3] != reference[j]:
                errors[part] = 4


@njit(cache=True)
def quota_weights():
    return np.exp2(-np.arange(28)/7.)


def batch(q, c, first, seed, keep, params, limits, trees):
    n = len(first)
    shape = (n, len(NAMES))
    events = orders(q, c, first, seed)
    stock = np.full(shape, 4, np.int32)
    reference = np.full(n, 4, np.int32)
    trailing = np.zeros(n, np.int32)
    split = np.zeros(shape, bool)
    split[:, 4] = True
    hist = np.zeros((*shape, q.shape[1]), np.uint16)
    one = np.zeros_like(hist)
    weights = quota_weights()
    totals = np.zeros((16, len(SEGMENTS), len(NAMES), len(FIELDS)), np.int64)
    errors = np.zeros(len(totals), np.int32)
    mu = np.zeros(n)
    for t in range(int(first.min()), q.shape[1]):
        keys = begin_day(t, first, stock, reference, trailing, hist)
        booster, mean, scale, boundary = trees[max(0, (t-62)//56)]
        mu.fill(0)
        ix = np.flatnonzero(keys)
        if len(ix):
            unique, inv = np.unique(keys[ix], return_inverse=True)
            pred = booster.predict(matrix(unique, mean, scale), num_threads=4)
            assert np.isfinite(pred).all() and (pred > 0).all()
            mu[ix] = pred[inv]
        end_day(t, q, c, first, events, stock, split, reference, trailing, hist, one,
                params, limits, mu, boundary, weights, keep, totals, errors)
        if errors.any():
            raise RuntimeError((t, errors))
    served = hist.sum(axis=2, dtype=np.int64)
    np.testing.assert_array_equal(served[:, 3:4]-served, stock-reference[:, None])
    return totals.sum(axis=0)
