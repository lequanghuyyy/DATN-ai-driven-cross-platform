"""Lossless grouping of complete histories. The hash only chooses a starting slot."""
import math
from train_grid import prepared, np, write
from experiment import panel
from design import njit, features, numbers

EWM = 2.**(-np.arange(28)/7.)


@njit(cache=True)
def equal_history(q, first, j, t, n, code):
    other, day = divmod(code, q.shape[1])
    if day % 7 != t % 7 or min(day-first[other],28) != n:
        return False
    for i in range(1,n+1):
        if q[j,t-i] != q[other,day-i]:
            return False
    return True


@njit(cache=True)
def group(q, first, lo, hi, bits, inverse=None):
    size = 1 << bits
    slots = np.zeros(size,np.int32)
    # Each group keeps the location of its first occurrence, count and label sum.
    locations = np.empty(size,np.int32)
    count = np.zeros(size,np.int32)
    sales = np.zeros(size,np.int32)
    hist = np.zeros(4096,np.int64)
    used = 0
    for j,f in enumerate(first):
        for t in range(max(f+7,lo),hi):
            n = min(t-f,28)
            h = n*7+t%7
            for day in range(t-n,t):
                h = (h ^ int(q[j,day])) * 1099511628211
            slot = ((h*6364136223846793005) >> (64-bits)) & (size-1)
            while slots[slot]:
                i = slots[slot]-1
                if equal_history(q,first,j,t,n,locations[i]):
                    break
                slot = (slot+1) & (size-1)
            if not slots[slot]:
                i = used
                locations[i] = j*q.shape[1]+t
                used += 1
                assert used < .85*size
                slots[slot] = used
            if inverse is not None:
                inverse[j,t-lo] = i
            y = q[j,t]
            count[i] += 1
            sales[i] += y
            hist[y] += 1
    return locations[:used], count[:used], sales[:used], hist


@njit(cache=True)
def raw(history, t, first, out):
    ft = features(history,t,first)
    base = numbers(*ft)
    for i in range(6):
        out[i] = base[i]
    n = ft[5]
    sq7, sq28, s14, same, peak7, peak28, nz, age = 0., 0., 0, 0, 0, 0, 0, n
    ew, ws = 0., 0.
    for k in range(1,n+1):
        y = float(history[t-k])
        if 2 <= k <= 6:
            out[4+k] = math.log1p(y)
        if y > 0 and age == n:
            age = k-1
        if k <= 7:
            peak7 = max(peak7,y)
            sq7 += y*y
            nz += y > 0
        if k <= 14:
            s14 += y
        if k%7 == 0:
            same += y
        peak28 = max(peak28,y)
        sq28 += y*y
        ew += EWM[k-1]*y
        ws += EWM[k-1]
    out[11] = math.log((s14+.5)/min(n,14))
    out[12] = math.log((same+.5)/(n//7))
    out[13] = math.log1p(math.sqrt(max(0.,sq7/7-(ft[0]/7)**2)))
    out[14] = math.log1p(math.sqrt(max(0.,sq28/n-(ft[1]/n)**2)))
    out[15], out[16] = math.log1p(peak7), math.log1p(peak28)
    out[17], out[18] = nz, age
    out[19] = base[0]-math.log((s14-ft[0]+.5)/7) if n >= 14 else 0.
    out[20] = math.log((ew+.5)/ws)
    out[21] = ft[6]


@njit(cache=True)
def build(q,first,locations,center,scale):
    x = np.empty((len(locations),22),np.float32)
    y = np.empty((len(locations),27),np.float32)
    buf = np.empty(22)
    for i,code in enumerate(locations):
        j,t = divmod(code,q.shape[1])
        raw(q[j],t,first[j],buf)
        for k in range(6):
            buf[k] = (buf[k]-center[k])/scale[k]
        for k in range(21):
            x[i,k] = buf[k]
            y[i,k] = x[i,k]
        x[i,21] = buf[21]
        for k in range(1,7):
            y[i,20+k] = buf[21] == k
    return x,y


def prepare(fold):
    base = prepared(fold,22)
    base.mkdir(exist_ok=True)
    q,first = panel()
    center, scale = np.array(fold["mean"]),np.array(fold["scale"])
    lo = fold["test_indices"][0]
    stats = {}
    for key,a,b,bits in (("train",0,lo-28,24),("validation",lo-28,lo,21)):
        loc,w,s,hist = group(q,first,a,b,bits)
        assert hist.sum() == w.sum() == fold[key][2] and w.min() > 0
        assert hist @ np.arange(len(hist)) == s.sum()
        stats[key] = dict(rows=int(w.sum()),groups=len(w),units=int(s.sum()))
        print(key,stats[key],flush=True)
        np.savez(base/(key+".npz"),count=w,sales=s,hist=hist)
        del w,s
        x = np.lib.format.open_memmap(base/(key+".npy"),mode="w+",dtype=np.float32,
                                     shape=(len(loc),22))
        y = np.lib.format.open_memmap(base/(key+"27.npy"),mode="w+",dtype=np.float32,
                                     shape=(len(loc),27))
        for start in range(0,len(loc),65536):
            sl = slice(start,start+65536)
            x[sl],y[sl] = build(q,first,loc[sl],center,scale)
        del x,y,loc
    write(base/"groups.json",stats)
    write(base/"ready.json",fold["train"])
