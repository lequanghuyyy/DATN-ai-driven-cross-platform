"""Independent reconciliation from CSV, exact interval sweep and direct day resampling."""
from analyze import (HERE,BASE,REF,OLD,START,read,digest,save,DAYS,METHODS,FORMER,FIELDS,FOLDS,LOSSES,
                     RATIOS,WINDOWS,K,GROUPS,np,csv,F,combinations)
from datetime import date


def rows(name):
    with (HERE/name).open(encoding="utf-8-sig",newline="") as f:
        return list(csv.DictReader(f))


def independent():
    periods=read(HERE/"periods.json")
    x=np.zeros((734,2,6,3),np.int64)
    for idx,(k,path) in enumerate(DAYS.items()):
        data={w:{m:[0]*len(FIELDS) for m in METHODS} for w in WINDOWS}
        with path.open(encoding="utf8",newline="") as f:
            for r in csv.DictReader(f):
                d=(date.fromisoformat(r["date"])-START).days
                m=r["policy"]
                keys=["all","cold"] if r["eligible"]=="0" else [
                        "all","eligible","early" if d<510 else "last224",FOLDS[(d-62)//56]]
                for w in keys:
                    data[w][m]=[v+int(r[key]) for v,key in zip(data[w][m],FIELDS)]
                x[d,idx,METHODS.index(m)]+=[int(r[f]) for f in ("oversold","fulfilled","blocked_with_stock")]
        for w in WINDOWS:
            for m in METHODS:
                assert data[w][m]==[periods[str(k)][w][m][key] for key in FIELDS]
    n=x[:,0,4,1].copy()
    with DAYS[20].open(encoding="utf8",newline="") as f:
        n.fill(0)
        for r in csv.DictReader(f):
            if r["policy"]=="shared":
                n[(date.fromisoformat(r["date"])-START).days]+=int(r["requested"])
    assert n.sum()==31788324
    return x,n


def cost(p,m,loss,r):
    z=p[m]
    return r*z["oversold"]+(p["shared"]["fulfilled"]-z["fulfilled"] if loss=="net" else z["blocked_with_stock"])


def verify_curves():
    periods=read(HERE/"periods.json")
    bounds=read(HERE/"intervals.json")
    scores=rows("scores.csv")
    cross=rows("crossings.csv")
    assert len(scores)==2*17*2*12*6 and len(cross)==2*17*2*15
    for z in scores:
        p=periods[z["k"]][z["window"]]
        s={m:cost(p,m,z["loss"],int(z["r"])) for m in METHODS}
        val=s[z["method"]]
        assert val==int(z["total"]) and abs(float(z["per_1000"])-val*1000/p["shared"]["requested"])<1e-9
        for g,methods in GROUPS.items():
            if z["method"] in methods:
                assert sorted(s[m] for m in methods).index(val)+1==int(z["rank_"+g])
    tested=0
    for k,data in periods.items():
        for w,p in data.items():
            for loss in LOSSES:
                pts={F(0)}
                pairs=[z for z in cross if (z["k"],z["window"],z["loss"])==(k,w,loss)]
                assert len(pairs)==15
                for z in pairs:
                    a,b=z["left"],z["right"]
                    diff=lambda t:cost(p,b,loss,t)-cost(p,a,loss,t)
                    y=diff(0)
                    slope=diff(1)-y
                    if z["r_exact"]=="all":
                        assert y==slope==0
                    elif z["r_exact"]=="none":
                        assert y!=0 and y*slope>=0
                    else:
                        r=F(z["r_exact"])
                        assert r>=0 and diff(r)==0
                        pts.add(r)
                        for g,methods in GROUPS.items():
                            optimal=a in methods and b in methods and cost(p,a,loss,r)==min(cost(p,m,loss,r) for m in methods)
                            assert optimal==(z["optimal_"+g]=="True")
                points=sorted(pts)
                for r in points+[(a+b)/2 for a,b in zip(points,points[1:])]+[points[-1]+1]:
                    for g,methods in GROUPS.items():
                        v={m:cost(p,m,loss,r) for m in methods}
                        expected={m for m in v if v[m]==min(v.values())}
                        actual={m for m,(a,b) in bounds[k][w][loss][g]["optimal_closed"].items()
                                if F(a)<=r and (b is None or F(b)>=r)}
                        assert expected==actual
                        tested+=1
    for z in rows("k3_minus_k20.csv"):
        def diff(t):
            return sum(sign*cost(periods[k][z["window"]],z["method"],z["loss"],t)
                       for sign,k in [(1,"3"),(-1,"20")])
        assert all(diff(r)==int(z[f"delta_at_{r}"]) for r in RATIOS)
        t=z["tie_exact"]
        if t=="all":
            assert diff(0)==diff(1)==0
        elif t=="none":
            assert diff(0)!=0 and (diff(1)-diff(0))*diff(0)>=0
        else:
            assert F(t)>=0 and diff(F(t))==0
    old={"20":read(BASE/"stock_mode_go/results.json")["scenarios"]["cost"],
         "3":read(OLD/"k3.json")["scenarios"]["cost"]}
    for z in rows("new_minus_12.csv"):
        k,w,m=z["k"],z["window"],z["method"]
        for r in RATIOS:
            change=cost(periods[k][w],m,z["loss"],r)-cost(old[k][w],FORMER[METHODS.index(m)],z["loss"],r)
            assert change==int(z[f"delta_at_{r}"])
    return tested


def test_boot(x,n):
    results=read(HERE/"tests.json")
    assert results["plan_sha256"]==digest(HERE/"PLAN.md")
    assert rows("tests.csv")==[{k:str(v) for k,v in r.items()} for r in results["rows"]]
    worst=0.
    for length in (14,7,28):
        sample=[row for row in results["rows"] if row["block"]==length]
        assert len(sample)==64 and len({row["id"] for row in sample})==64
        rng=np.random.default_rng([19830921,734,length])
        sums=np.empty((49999,2,6,3))
        counts=np.empty(49999)
        for j in range(0,49999,512):
            size=min(512,49999-j)
            starts=rng.integers(734,size=(size,-(-734//length)))
            days=(starts[:,:,None]+np.arange(length)).reshape(size,-1)[:,:734]%734
            frequencies=np.bincount((days+734*np.arange(size)[:,None]).ravel(),minlength=size*734).reshape(size,734)
            sums[j:j+size]=(frequencies@x.reshape(734,-1)).reshape(size,2,6,3)
            counts[j:j+size]=frequencies@n
        running=0.
        specs=set()
        for rank,z in enumerate(sorted(sample,key=lambda z:z["p_raw"])):
            def score(arr,prefix):
                idx=K.index(z[prefix+"_k"])
                method=METHODS.index(z[prefix+"_model"])
                a=arr[...,idx,method,:]
                return z["r"]*a[...,0]+(arr[...,idx,4,1]-a[...,1] if z["loss"]=="net" else a[...,2])
            spec=tuple(z[f] for f in ("loss","r","from_k","to_k","from_model","to_model"))
            specs.add(spec)
            diff=score(sums,"to")-score(sums,"from")
            obs=score(x.sum(axis=0),"to")-score(x.sum(axis=0),"from")
            assert obs==z["delta"]==z["to_total"]-z["from_total"]
            assert abs(obs*1000/n.sum()-z["per_1000"])<1e-10
            null=diff-obs
            extreme=np.count_nonzero(null<=-abs(obs))+np.count_nonzero(null>=abs(obs)) if obs else len(diff)
            p=(1+extreme)/50000
            assert p==z["p_raw"]
            running=min(1,max(running,(64-rank)*p))
            assert running==z["p_holm"] and (running<=.05)==z["reject"]
            for series,suffix in ((diff,""),(1000*diff/counts,"_per_1000")):
                ci=np.percentile(series,[2.5,97.5])
                worst=max(worst,max(abs(ci-[z["low95"+suffix],z["high95"+suffix]])))
        assert len(specs)==64
    assert worst<1e-7
    return float(worst)


if __name__=="__main__":
    assert __debug__
    x,n=independent()
    count=verify_curves()
    error=test_boot(x,n)
    files=sorted(p for p in HERE.iterdir() if p.is_file() and p.name not in ("README.md","checks.json"))
    checks=dict(requests=int(n.sum()),all_17_windows=True,controls_daily_strata=2936,
                legacy_mean7_windows_per_k=9,score_rows=4896,exact_envelope_checks=count,tests_checked=192,
                p_and_holm_exact=True,ci_max_abs_error=error,sha256={p.name:digest(p) for p in files})
    save("checks.json",checks)
    print("Verified",count,"interval probes and 192 tests. Max CI difference",error)
