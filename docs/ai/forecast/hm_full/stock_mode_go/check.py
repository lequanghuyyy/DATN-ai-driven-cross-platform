"""Scalar audit with a separate wire encoder, SciPy tails and explicit event ledgers."""
from datetime import date
import struct
from backend import Bridge
from replay import (batch, prepare_trees, build_lookup, SEED, panel, SOURCE, vintages,
                    NAMES, FIELDS, np, orders)
from scipy.stats import nbinom, poisson


def event_ledger(stock, q0, mode, times, channels):
    served = [0,0]
    quota = [q0, stock-q0]
    excess = blocked = empty = 0
    pending = [[],[]]
    for t, c in zip(times, channels):
        if mode:
            if served[c] >= quota[c]:
                if sum(served) < stock:
                    blocked += 1
                else:
                    empty += 1
                continue
        else:
            # Units already committed, apart from the other channel's unseen bookings.
            other = pending[1-c]
            visible = stock-len(pending[c])-sum(d+300 <= t for d in other)
            if visible <= 0:
                empty += 1
                continue
            pending[c].append(t)
            if sum(served) == stock:
                excess += 1
                continue
        served[c] += 1
    return served, excess, blocked, empty


def inputs(t, f, h, method, model, tree, alpha):
    w = h[max(f,t-28):t].sum(axis=1)
    wd = (date(2018,9,20).weekday()+t)%7
    avg = (w[-7:].sum()+.5)/7
    if method == 0:
        return avg, 0.
    x = np.array([np.log(avg),np.log((w.sum()+.5)/len(w)),np.log1p(float(w[-1])),
                  np.log1p(float(w[-7])),np.mean(w>0),np.log(len(w))])
    row = np.r_[(x-model["mean"])/model["scale"],np.arange(1,7)==wd]
    if method == 3:
        return tree[0].predict(row[None,:].astype(np.float32),num_threads=1)[0],alpha[3]
    ref = model[NAMES[method]]
    return np.exp(row @ ref["coef"]+ref["intercept"]),ref["dispersion"]


def scalar(q, c, first, seed, models, alpha, trees, cost, bridge):
    totals = np.zeros((6,len(NAMES),len(FIELDS)),np.int64)
    offsets, times, channels = orders(q,c,first,seed)
    for j, f in enumerate(first):
        for k in range(6):
            stock = reference = 4
            split = k == 5
            h = np.zeros((734,2),np.uint16)
            for t in range(f,734):
                if t>f and (t-f)%2 == 0:
                    sales = q[j,max(f,t-28):t]
                    target = max(2,(3*int(sales.sum())+len(sales)-1)//len(sales))
                    stock += max(0,target-reference)
                    reference = max(reference,target)
                v = (t-62)//56
                eligible = t >= 62 and t >= f+7
                segment = max(1,v-6) if eligible else 0
                before = split
                hist = h[max(f,t-28):t]
                reason = None
                need_quota = False
                q0 = 0
                mu = dispersion = 0.
                if k >= 4:
                    need_quota = k == 5 and stock > 0
                elif not eligible:
                    split,reason = False,10
                elif not hist.any():
                    split,reason = False,11
                elif stock == 0:
                    reason = 12
                else:
                    reason = 13
                    mu,dispersion = inputs(t,f,h,k,models[v],trees[v],alpha[v])
                    if not cost:
                        p = (nbinom.sf(stock-1,1/dispersion,1/(1+dispersion*mu))
                             if dispersion else poisson.sf(stock-1,mu))
                        split = p >= .01 if before else p > .10
                    need_quota = cost or split
                if need_quota:
                    quota_only = k == 5 or not cost
                    wire = struct.pack("<dd4H",mu,dispersion,stock,len(hist),int(before),int(quota_only))
                    wire += hist.astype("<u2").tobytes()
                    reply = bridge.predict(np.frombuffer(wire.ljust(136,b"\0"),"<u2").reshape(1,-1))
                    split = bool(reply[0])
                    q0 = max(0,int(reply[0])-1)
                n = int(q[j,t])
                pos = offsets[j,t]
                sent,over,blocked,empty = event_ledger(stock,q0,split,times[pos:pos+n],channels[pos:pos+n])
                count = sum(sent)
                h[t] = sent
                stat = totals[segment,k]
                stat[:10] += [n,count,over,blocked,empty,split and stock>0,stock>0,
                              split and not before,before and not split,1]
                if reason is not None:
                    stat[reason] += 1
                stock -= count
                reference = max(0,reference-n)
    return totals


def run():
    assert __debug__
    models = vintages()
    params,limits = build_lookup(models)
    trees,records = prepare_trees(models,limits)
    alpha = np.array([[0.,0.,m["nb2"]["dispersion"],r["fit"]["validation"]["alpha"]]
                      for m,r in zip(models,records)])
    q, first = panel()
    c = np.load(SOURCE/"channel1.npy",mmap_mode="r")
    ids = np.unique([np.argmin(first),np.argmax(q.sum(axis=1)),np.argmax(first==510),
                     np.argmax(first==723),np.argmax(first==734),np.argmax(q.max(axis=1))])
    # Noncontiguous sample gets the same deterministic test seed in both implementations.
    sample = q[ids], c[ids], first[ids], SEED
    with Bridge() as bridge:
        for cost in [True,False]:
            expected = scalar(*sample,models,alpha,trees,cost,bridge)
            actual = batch(*sample,params,alpha,limits,trees,cost,bridge)
            np.testing.assert_array_equal(expected,actual)
            print("Scalar comparison passed", "cost" if cost else "threshold", ids.tolist(),
                  "requests per policy",int(expected[:,0,0].sum()),flush=True)


if __name__ == "__main__":
    run()
