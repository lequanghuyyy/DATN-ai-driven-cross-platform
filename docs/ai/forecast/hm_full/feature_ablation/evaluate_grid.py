"""Evaluate every article-day, preserving histories, weekday and each observed label."""
import csv
import platform
from importlib.metadata import version
from train_grid import BASE, HERE, WORK, COLUMNS, fit, folds, np, path, digest, read, write
from extended import build, group, panel
from score import STOCKS, scores, njit
from scipy.stats import nbinom, poisson
import lightgbm as lgb

WIDTHS = (7,12,22,27)
PANELS = ("all","sold_in_previous_28d")
MEASURES = ("mae","wape","brier","nll")
PAIRS = ((7,12),(22,27),(7,22),(12,27))


@njit(cache=True)
def accumulate(q,lo,inverse,mu,alpha,active):
    sums = np.zeros((2,5))
    buf = np.empty(29)
    for j in range(len(q)):
        for day in range(inverse.shape[1]):
            i = inverse[j,day]
            if i < 0:
                continue
            y = int(q[j,lo+day])
            scores(y,mu[i],alpha,buf)
            row = sums[int(active[i])]
            row[0] += 1
            row[1] += y
            row[2] += buf[2]
            row[3] += buf[0]
            row[4] += buf[1]
    sums[0] += sums[1]
    return sums


def direct(mu,alpha,labels,idx,active):
    # Independent SciPy tails per distinct prediction input; labels scored individually.
    sums = np.zeros((2,5))
    dist = nbinom(1/alpha,1/(1+alpha*mu)) if alpha else poisson(mu)
    tails = [dist.sf(s-1) for s in STOCKS]
    for start in range(0,len(idx),100000):
        sl = slice(start,start+100000)
        y = labels[sl].astype(float)
        keys = idx[sl]
        pred = mu[keys]
        brier = sum((tail[keys]-(y >= s))**2 for tail,s in zip(tails,STOCKS))/len(STOCKS)
        nll = -nbinom.logpmf(y,1/alpha,1/(1+alpha*pred)) if alpha else -poisson.logpmf(y,pred)
        a = np.column_stack((np.ones(len(y)),y,np.abs(y-pred),brier,nll))
        sums[0] += a.sum(axis=0)
        sums[1] += a[active[keys]].sum(axis=0)
    return sums


def stats(t):
    n,units,ae,bs,nll = t
    return dict(article_days=int(n),units=int(units),mae=float(ae/n),wape=float(ae/units),
                brier=float(bs/n),nll=float(nll/n))


def predict(q,first,loc,fold,models):
    mean,scale = np.array(fold["mean"]),np.array(fold["scale"])
    means = np.empty((4,len(loc)))
    active = np.empty(len(loc),bool)
    for start in range(0,len(loc),65536):
        sl = slice(start,start+65536)
        x,y = build(q,first,loc[sl],mean,scale)
        # After normalization a zero share need not equal zero. Use the actual window.
        active[sl] = x[:,4] > np.float32(-mean[4]/scale[4])
        small = np.column_stack((x[:,:6],x[:,21]))
        dummy = np.column_stack((x[:,:6],y[:,21:]))
        for i,data in enumerate((small,dummy,x,y)):
            means[i,sl] = models[i].predict(data,num_threads=4)
    assert (means > 0).all() and np.isfinite(means).all()
    return means,active


def score_fold(fold,prior):
    q,first = panel()
    lo,hi = fold["test_indices"]
    inv = np.full((len(q),hi-lo),-1,np.int32)
    loc,w,s,hist = group(q,first,lo,hi,22,inv)
    assert hist.sum() == w.sum() == fold["test"][2]
    assert s.sum() == prior["all"]["units"]
    del w,s
    mask = inv >= 0
    assert np.array_equal(mask, np.arange(lo,hi)[None,:] >= first[:,None]+7)
    labels = q[:,lo:hi][mask]
    idx = inv[mask]
    del mask
    info,models = {},[]
    for width in WIDTHS:
        target = path(fold,width)
        record = read(target.with_suffix(".json"))
        assert digest(target) == record["model_sha256"]
        model = lgb.Booster(model_file=str(target))
        assert model.feature_name() == COLUMNS[width]
        assert model.current_iteration() == record["best_iteration"]
        info[str(width)] = record
        models.append(model)
    assert info["12"]["model_sha256"] == prior["fit"]["model_sha256"]
    assert info["7"]["groups"] == info["12"]["groups"]
    assert info["22"]["groups"] == info["27"]["groups"]
    for key in ("train","validation"):
        assert info["12"]["groups"][key]["units"] == info["22"]["groups"][key]["units"]
    means,active = predict(q,first,loc,fold,models)
    totals = np.zeros((4,2,5))
    worst = 0.
    for i,width in enumerate(WIDTHS):
        alpha = info[str(width)]["validation"]["alpha"]
        totals[i] = accumulate(q,lo,inv,means[i],alpha,active)
        independent = direct(means[i],alpha,labels,idx,active)
        for j in range(2):
            a,b = stats(totals[i,j]),stats(independent[j])
            worst = max(worst,max(abs(a[k]-b[k]) for k in MEASURES))
    assert worst < 1e-9, worst
    print(fold["test"],"SciPy max error",worst,flush=True)
    return totals,dict(split=prior["split"],models=info,max_abs_scipy_error=worst)


def summarize(totals,prior):
    rows = {}
    for j,label in enumerate(PANELS):
        table = {str(w):stats(totals[i,j]) for i,w in enumerate(WIDTHS)}
        for row in table.values():
            assert row["article_days"] == prior[label]["article_days"]
            assert row["units"] == prior[label]["units"]
        for k in MEASURES:
            assert abs(table["12"][k]-prior[label]["lightgbm"][k]) < 1e-9
        rows[label] = table
    return rows


def run():
    assert __debug__
    previous = read(BASE/"lightgbm_walk/comparison.json")
    result = dict(python=platform.python_version(),libraries={k:version(k) for k in previous["libraries"]},
                  columns=COLUMNS, params=fit.PARAMS,max_rounds=fit.ROUNDS,patience=fit.PATIENCE,
                  matrix_sha256=previous["matrix_sha256"],stocks=STOCKS,
                  feature_checks=read(WORK/"parity.json"),folds=[])
    total = np.zeros((4,2,5))
    for fold,prior in zip(folds(),previous["folds"],strict=True):
        assert fold["test"] == prior["split"]["test"]
        sums,record = score_fold(fold,prior)
        total += sums
        record.update(summarize(sums,prior))
        result["folds"].append(record)
        write(WORK/f"score-{fold['fold']}.json",record)
        print(record["all"],flush=True)
    result["pooled"] = summarize(total,previous["pooled"])
    write(HERE/"results.json",result)
    print("Pooled",result["pooled"],flush=True)
    with (HERE/"scores.csv").open("w",encoding="utf-8-sig",newline="") as file, \
         (HERE/"effects.csv").open("w",encoding="utf-8-sig",newline="") as diff:
        out, changes = csv.writer(file),csv.writer(diff)
        out.writerow(["period","panel","columns","article_days","units",*MEASURES])
        changes.writerow(["period","panel","from_columns","to_columns","measure","delta","relative_pct"])
        for i,period in enumerate(result["folds"]+[result["pooled"]]):
            name = str(i+1) if i<4 else "pooled"
            for label in PANELS:
                group_rows = period[label]
                for w,row in group_rows.items():
                    out.writerow([name,label,w,*row.values()])
                for a,b in PAIRS:
                    for k in MEASURES:
                        ref = group_rows[str(a)][k]
                        delta = group_rows[str(b)][k]-ref
                        changes.writerow([name,label,a,b,k,delta,100*delta/ref])


if __name__ == "__main__":
    run()
