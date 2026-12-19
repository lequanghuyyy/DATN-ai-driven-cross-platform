"""Lossless grouping of repeated feature tuples, with training-only standardization."""
import os
from pathlib import Path
import math

import numpy as np

OUT = Path(__file__).resolve().parent
CACHE = OUT.parents[3] / "apps/ai/results/hm_all"
os.environ.setdefault("NUMBA_CACHE_DIR", str(CACHE / "jit"))
os.environ.setdefault("NUMBA_NUM_THREADS", "4")
from numba import njit, prange

COLUMNS = ["log_mean7", "log_mean28", "log_lag1", "log_lag7", "share_sold28", "log_periods",
           "dow1", "dow2", "dow3", "dow4", "dow5", "dow6"]


@njit(cache=True)
def features(q, t, f):
    n = min(t-f, 28)
    total = 0
    sold = 0
    recent = 0
    for i in range(t-n, t):
        y = int(q[i])
        total += y
        sold += y > 0
        if i >= t-7:
            recent += y
    return recent, total, int(q[t-1]), int(q[t-7]), sold, n, (t+3) % 7


@njit(cache=True)
def pack(a, b, c, d, e, n, wd):
    # Bases selected to hold exact integers. Fail instead of wrapping on larger data.
    assert a < 4096 and b < 8192 and c < 4096 and d < 4096
    return (((((b*4096 + a)*4096 + c)*4096 + d)*29 + e)*29 + n)*7 + wd


@njit(cache=True)
def unpack(k):
    wd, k = k % 7, k // 7
    n, k = k % 29, k // 29
    e, k = k % 29, k // 29
    d, k = k % 4096, k // 4096
    c, k = k % 4096, k // 4096
    return k % 4096, k // 4096, c, d, e, n, wd


@njit(cache=True)
def numbers(a, b, c, d, e, n, wd):
    return (math.log((a+0.5)/7), math.log((b+0.5)/n), math.log1p(c), math.log1p(d), e/n,
            math.log(n))


@njit(cache=True)
def compress(q, first, lo, hi, bits):
    cap = 1 << bits
    keys = np.zeros(cap, np.int64)
    counts = np.zeros(cap, np.int32)
    sums = np.zeros(cap, np.int32)
    hist = np.zeros(4096, np.int64)
    distinct = 0
    for j in range(len(first)):
        f = first[j]
        for t in range(max(lo, f+7), hi):
            k = pack(*features(q[j], t, f))
            # Open addressing. Equality compares the entire key, not its hash.
            pos = ((k * 6364136223846793005) >> (64-bits)) & (cap-1)
            while keys[pos] and keys[pos] != k:
                pos = (pos + 1) & (cap-1)
            if not keys[pos]:
                distinct += 1
                if distinct > cap*0.85:
                    raise ValueError("Increase hash capacity")
                keys[pos] = k
            y = q[j,t]
            counts[pos] += 1
            sums[pos] += y
            hist[y] += 1
    return keys, counts, sums, hist, distinct


@njit(cache=True)
def expand(keys, counts, sums, size):
    x = np.empty((size, 6), np.float64)
    v = np.empty((size, 3), np.int32)
    i = 0
    for j in range(len(keys)):
        if keys[j]:
            feat = unpack(keys[j])
            assert pack(*feat) == keys[j]
            vals = numbers(*feat)
            for k in range(6):
                x[i,k] = vals[k]
            v[i,0], v[i,1], v[i,2] = feat[6], counts[j], sums[j]
            i += 1
    assert i == size
    return x, v


def aggregate(q, first, lo, hi, train):
    keys, counts, sums, hist, size = compress(q, first, lo, hi, 23 if train else 21)
    assert hist.sum() == np.maximum(0, hi - np.maximum(lo, first+7)).sum()
    x, v = expand(keys, counts, sums, size)
    assert v[:,1].sum() == hist.sum() and v[:,2].sum() == hist @ np.arange(len(hist))
    return x, v, hist[:np.flatnonzero(hist)[-1]+1]


@njit(cache=True, parallel=True)
def loss_parts(theta, x, v, nb):
    # Coefficients for six standardized variables, six weekday effects and intercept.
    # Each row has weekday, multiplicity and sum of observed sales.
    parts = np.zeros((64, 15))
    la = theta[-1] if nb else 0.0
    r = math.exp(-la)
    for p in prange(64):
        z = parts[p]
        for i in range(len(x)*p//64, len(x)*(p+1)//64):
            wd, count, y = v[i,0], v[i,1], v[i,2]
            eta = theta[12]
            if wd:
                eta += theta[5+wd]
            for j in range(6):
                eta += theta[j]*x[i,j]
            if nb:
                h = eta + la
                if h > 0:
                    tmp = math.exp(-h)
                    ln = h + math.log1p(tmp)
                    d = (count*r - y*tmp)/(1+tmp)
                else:
                    tmp = math.exp(h)
                    ln = math.log1p(tmp)
                    d = (count*r*tmp-y)/(1+tmp)
                z[14] += (y+count*r)*ln - y*h
                z[13] += d - count*r*ln
            else:
                mu = math.exp(eta)
                z[14] += count*mu - y*eta
                d = count*mu - y
            for j in range(6):
                z[j] += d*x[i,j]
            if wd:
                z[5+wd] += d
            z[12] += d
    return parts.sum(axis=0)
