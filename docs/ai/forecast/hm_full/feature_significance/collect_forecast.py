"""Recompute each eligible loss with the frozen boosters in feature_ablation."""
from collect_stock import HERE, ROOT, START, np, csv, timedelta, panel, read, write, digest, sim
from evaluate_grid import group, predict, scores, stats, njit, PANELS, MEASURES, STOCKS
from train_grid import folds


@njit(cache=True)
def aggregate(q,lo,inv,mu,alpha,active):
    out = np.zeros((56,2,5))
    ordered = np.zeros((2,5))
    buf = np.empty(29)
    for j in range(len(q)):
        for d in range(56):
            idx = inv[j,d]
            if idx < 0:
                continue
            t = lo+d
            y = int(q[j,t])
            scores(y,mu[idx],alpha,buf)
            k = int(active[idx])
            for m,val in enumerate((1.,float(y),buf[2],buf[0],buf[1])):
                out[d,k,m] += val
                ordered[k,m] += val
    ordered[0] += ordered[1]
    out[:,0] += out[:,1]
    return out,ordered


def verify_sums(sums,ordered,old):
    worst = 0.
    for k,w in enumerate(sim.WIDTHS):
        for p,name in enumerate(PANELS):
            target = old[name][str(w)]
            assert stats(ordered[k,p]) == target
            current = stats(sums[k,p])
            for field in ("units","article_days"):
                assert current[field] == target[field]
            worst = max(worst,max(abs(current[f]-target[f]) for f in MEASURES))
    assert worst < 1e-9
    return worst


def main():
    assert __debug__
    previous = read(ROOT/"feature_ablation/results.json")
    assert tuple(previous["stocks"]) == STOCKS
    q,first = panel()
    models,records = sim.load_models()
    totals = np.zeros((4,2,5))
    daily = np.zeros((224,4,2,5))
    errors = []
    for i,fold in enumerate(folds()):
        lo,hi = fold["test_indices"]
        assert (lo,hi)==(510+56*i,566+56*i)
        ref = previous["folds"][i]
        assert records[8+i]["models"] == ref["models"]
        inv = np.full((len(q),56),-1,np.int32)
        locations,w,s,hist = group(q,first,lo,hi,22,inv)
        assert hist.sum()==w.sum()==fold["test"][2]
        assert np.array_equal(inv>=0,np.arange(lo,hi)[None,:]>=first[:,None]+7)
        trees,_,_,alpha = models[8+i]
        mu,active = predict(q,first,locations,fold,trees)
        part = daily[56*i:56*(i+1)]
        ordered = np.zeros_like(totals)
        for k in range(4):
            part[:,k],ordered[k] = aggregate(q,lo,inv,mu[k],alpha[k],active)
        errors.append(verify_sums(part.sum(axis=0),ordered,ref))
        totals += ordered
        for d,t in enumerate(range(lo,hi)):
            mask = (first+7<=t) & q[:,t-28:t].any(axis=1)
            assert part[d,0,1,0]==mask.sum() and part[d,0,1,1]==q[mask,t].sum()
        print("Exact ordered match",fold["test"],errors[-1],flush=True)
    assert np.array_equal(daily[:,0,0,:2].sum(axis=0),[20859823,8976149])
    errors.append(verify_sums(daily.sum(axis=0),totals,previous["pooled"]))
    with (HERE/"daily_forecast.csv").open("w",encoding="utf8",newline="") as f:
        out = csv.writer(f)
        out.writerow(["date","panel","policy","article_days","units","absolute_error","brier_sum","nll_sum"])
        for d,day in enumerate(daily):
            for p,name in enumerate(PANELS):
                for k,policy in enumerate(sim.WIDTHS):
                    row = day[k,p]
                    out.writerow([START+timedelta(days=510+d),name,policy,int(row[0]),int(row[1]),*row[2:]])
    write(HERE/"forecast_checks.json",dict(original_order_exact=True,
          daily_max_score_errors=errors,models_matched=16,active_mask_verified=True,
          ledger_sha256=digest(HERE/"daily_forecast.csv"),plan_sha256=digest(HERE/"PLAN.md"),
          reference_sha256=digest(ROOT/"feature_ablation/results.json")))


if __name__=="__main__":
    main()
