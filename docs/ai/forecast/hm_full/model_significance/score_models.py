"""Re-score the three fixed baselines and reconcile with the frozen LightGBM-22 daily series."""
from replay_models import (HERE,BASE,OLD,START,METHODS,WIDE,np,read,write,digest,panel,archive,
                           csv,date,timedelta,vintages)
from score import parameters,forecast,scores,features,njit,STOCKS,PANELS
from experiment import WORK as WALK
import lightgbm as lgb


@njit(cache=True)
def by_day(q,first,lo,hi,coef,alpha):
    # Use the original 128 article partitions as an additional exact-order check.
    ordered = np.zeros((128,2,3,5))
    daily = np.zeros((hi-lo,2,3,5))
    buf = np.empty(29)
    for part in range(128):
        for j in range(len(q)*part//128,len(q)*(part+1)//128):
            for t in range(max(lo,first[j]+7),hi):
                y = int(q[j,t])
                ft = features(q[j],t,first[j])
                mus = forecast(ft,coef)
                assert mus[0]==(ft[0]+.5)/7
                for m in range(3):
                    scores(y,mus[m],alpha if m==2 else 0.,buf)
                    for p in range(1+int(ft[1]>0)):
                        for k,z in enumerate((1.,float(y),buf[2],buf[0],buf[1])):
                            daily[t-lo,p,m,k] += z
                            ordered[part,p,m,k] += z
    return daily,ordered.sum(axis=0)


def wide_models():
    grid = read(BASE/"feature_ablation/results.json")
    assert len(grid["columns"]["22"])==22 and grid["columns"]["22"]==WIDE["columns"]["22"]
    hashes = []
    for i,fold in enumerate(WIDE["models"]):
        v = fold["fold"]
        rec = fold["models"]["22"]
        if v<4:
            assert rec==grid["folds"][3-v]["models"]["22"]
        folder = "feature_ablation" if v<4 else "feature_stock_mode"
        path = WALK.parent/folder/f"f{v}-22.txt"
        assert digest(path)==rec["model_sha256"] and read(path.with_suffix(".json"))==rec
        tree = lgb.Booster(model_file=str(path))
        assert tree.feature_name()==grid["columns"]["22"] and tree.num_feature()==22
        assert tree.current_iteration()==rec["best_iteration"] and v==11-i
        hashes.append(dict(fold=v,sha256=digest(path),alpha=rec["validation"]["alpha"]))
    assert len(hashes)==12
    return hashes,grid


def verify(sums,old,wide,exact=False):
    worst = 0.
    for p,group in enumerate(PANELS):
        for k,row in enumerate(sums[p]):
            n,y,err,bs,nll = row
            ref = old[group] if k<3 else wide[group]["22"]
            assert (n,y)==(ref["article_days"],ref["units"])
            values = ref[METHODS[k]] if k<3 else ref
            for metric,z in zip(("mae","wape","brier","nll"),(err/n,err/y,bs/n,nll/n)):
                if exact:
                    assert z==values[metric],(metric,k,z,values[metric])
                worst = max(worst,abs(float(z)-values[metric]))
    assert worst<1e-9
    return worst


def main():
    assert __debug__
    q,first = panel()
    hashes,grid = wide_models()
    prior = read(BASE/"results.json")
    assert list(STOCKS)==prior["stocks"]==grid["stocks"]
    assert grid["matrix_sha256"]==WIDE["config"]["matrix_sha256"]
    data = np.full((224,2,4,5),np.nan)
    with archive("forecast").open(encoding="utf8",newline="") as src:
        for row in csv.DictReader(src):
            if row["policy"]!="22":
                continue
            d = (date.fromisoformat(row["date"])-START).days-510
            p = PANELS.index(row["panel"])
            assert 0<=d<224 and np.isnan(data[d,p,3,0])
            data[d,p,3] = [float(row[name]) for name in
                          ("article_days","units","absolute_error","brier_sum","nll_sum")]
    errors = []
    pooled = np.zeros((2,3,5))
    for f,old in zip(reversed(vintages()[8:]),prior["folds"],strict=True):
        i=f["fold"]
        lo,hi=f["test_indices"]
        assert f["test"]==old["test"]==grid["folds"][3-i]["split"]["test"]
        part = data[lo-510:hi-510]
        part[:,:,:3],ordered = by_day(q,first,lo,hi,*parameters(f))
        assert (part[:,:,:,:2]==part[:,:,3:,:2]).all()
        verify(ordered,old,None,True)
        pooled += ordered
        error = verify(part.sum(axis=0),old,grid["folds"][3-i])
        errors.append(error)
        print("Matched",f["test"],error,flush=True)
    verify(pooled,prior["pooled"],None,True)
    errors.append(verify(data.sum(axis=0),prior["pooled"],grid["pooled"]))
    assert np.isfinite(data).all()
    with (HERE/"daily_forecast.csv").open("w",encoding="utf8",newline="") as f:
        out = csv.writer(f)
        out.writerow(["date","panel","policy","article_days","units","absolute_error","brier_sum","nll_sum"])
        for d,day in enumerate(data):
            for p,group in enumerate(PANELS):
                for k,method in enumerate(METHODS):
                    row = day[p,k]
                    out.writerow([START+timedelta(days=510+d),group,method,int(row[0]),int(row[1]),*row[2:]])
    write(HERE/"forecast_checks.json",dict(original_baseline_order_exact=True,
          daily_max_score_errors=errors,lightgbm22=hashes,ref_22_daily=digest(archive("forecast")),
          ledger_sha256=digest(HERE/"daily_forecast.csv"),plan_sha256=digest(HERE/"PLAN.md"),
          old_models_sha256=digest(BASE/"models.json"),early_models_sha256=digest(BASE/"simulation/earlier_models.json")))


if __name__=="__main__":
    main()
