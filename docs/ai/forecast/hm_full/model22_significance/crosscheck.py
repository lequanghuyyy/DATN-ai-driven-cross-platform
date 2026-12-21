"""Compare observed prediction extrema with Go/SciPy and write descriptive 12-to-22 deltas."""
import csv,json,subprocess
from inputs import HERE,OLD,WORK,backend,read,digest,atomic,WIDE,np
from paired_forecast import check_tails
from scipy.stats import poisson,nbinom

TEST = r'''package ai
import ("testing"; "math")
func TestResearchRange(t *testing.T) {
    for _,v := range [][3]float64{
CASES
    } {
        m,a,s:=v[0],v[1],int64(v[2])
        x:=AdviseStockMode(StockModeInput{Stock:s, Mu:m, Alpha:a,
            Weights:[]float64{.35,.65}, DelaySecs:300, Coefficient:20, AutoTransfer:false})
        for _,y:= range []float64{x.Gap,x.SellOutChance,x.ExpectedSold,x.ExpectedLost,x.ExpectedOversold} {
            if math.IsNaN(y)||math.IsInf(y,0) {t.Fatal(v)}
        }
        if x.Quota[0]+x.Quota[1]!=s || x.ExpectedSold < -1e-8 || x.ExpectedSold > float64(s)+1e-8 {t.Fatal(v)}
        t.Logf("CHECK %.17g %.17g",x.SellOutChance,x.ExpectedSold)
    }
}
'''


def check_go():
    values=[]
    refs=[]
    fits=read(HERE/"models.json")["folds"]
    worst=0.
    for kind in ("forecast","stock"):
        series=read(HERE/(kind+"_checks.json"))["mu_ranges"]
        for j,rows in enumerate(series,12-len(series)):
            alphas=[0.,0.,fits[j]["nb22"]["dispersion"],WIDE["models"][j]["models"]["22"]["validation"]["alpha"]]
            for limits,a in zip(rows,alphas):
                worst=max(worst,check_tails(limits,a))
                for mu in limits:
                    dist=nbinom(1/a,1/(1+a*mu)) if a else poisson(mu)
                    for s in sorted(set([1,2,12,max(1,round(mu)),16384])):
                        values.append("        {"+f"{mu},{a},{s}"+"},")
                        y=np.arange(s)
                        refs.append([dist.sf(s-1),y@dist.pmf(y)+s*dist.sf(s-1)])
    src=WORK/"range_test.go"
    src.write_text(TEST.replace("CASES","\n".join(values)),encoding="utf8")
    overlay=WORK/"range_overlay.json"
    overlay.write_text(json.dumps({"Replace":{str(backend.AI/"hm_range_test.go"):str(src)}}),encoding="utf8")
    result=subprocess.run(["go","test","-mod=readonly","-p","2","-overlay",str(overlay),"-count=1","-v",
                           "-run","^TestResearchRange$","./internal/modules/ai"],cwd=backend.API,
                          capture_output=True,text=True)
    if result.returncode:
        raise RuntimeError(result.stderr+result.stdout[-1200:])
    z=np.array([[float(s) for s in line.split("CHECK ")[1].split()] for line in result.stdout.splitlines() if "CHECK " in line])
    assert z.shape==(len(refs),2)
    discrepancy=np.abs(z-refs).max(axis=0)
    out=dict(cases=len(refs),all_finite=True,scipy_score_max_error=worst,
             go_vs_scipy_max_tail_error=discrepancy[0],go_vs_scipy_max_expected_sold_error=discrepancy[1])
    atomic(HERE/"extremes.json",out)
    print(out)


def compare():
    old=read(OLD/"checks.json")["sha256"]
    for name in ("daily_forecast.csv","stock_periods.json"):
        assert digest(OLD/name)==old[name]
    stock=read(HERE/"stock_periods.json")
    previous=read(OLD/"stock_periods.json")
    forecast=read(HERE/"forecast_periods.json")
    panels=("all","sold_in_previous_28d")
    names=("mean7","poisson","nb2","lgb22")
    old_x=np.zeros((224,2,4,5))
    with (OLD/"daily_forecast.csv").open(encoding="utf8",newline="") as file:
        for i,row in enumerate(csv.DictReader(file)):
            old_x[i//8,panels.index(row["panel"]),names.index(row["policy"])]=[
                float(row[k]) for k in ("article_days","units","absolute_error","brier_sum","nll_sum")]
    rows=[]
    for before,after in zip(names,("mean7","poisson22","nb22","lgb22")):
        for j,(period,p) in enumerate(forecast.items()):
            v=(old_x if period=="pooled" else old_x[j*56:j*56+56]).sum(axis=0)
            for i,label in enumerate(panels):
                n,y,ae,bs,ll=v[i,names.index(before)]
                now=p[label][after]
                assert n==now["article_days"] and y==now["units"]
                for k,old_val in zip(("mae","wape","brier","nll"),(ae/n,ae/y,bs/n,ll/n)):
                    scale=100 if k=="wape" else 1
                    if before==after:
                        assert abs(old_val-now[k])<1e-9
                    else:
                        rows.append(("forecast",label,period,before,after,"wape_pp" if k=="wape" else k,
                                     old_val*scale,now[k]*scale,(now[k]-old_val)*scale))
        for period,p in stock.items():
            if before==after:
                assert previous[period][before]==p[after]
                continue
            for k in ("oversold","blocked_with_stock","gap_to_shared","fulfilled","switches"):
                old_val=previous[period][before][k]
                rows.append(("stock","both_channels",period,before,after,k,old_val,p[after][k],p[after][k]-old_val))
    with (HERE/"change_12_to_22.csv").open("w",encoding="utf-8-sig",newline="") as file:
        out=csv.writer(file)
        out.writerow(["experiment","panel","period","from_method","to_method","metric","previous","new","delta"])
        out.writerows(rows)
    assert len(rows)==250


if __name__=="__main__":
    assert __debug__
    compare()
    check_go()
