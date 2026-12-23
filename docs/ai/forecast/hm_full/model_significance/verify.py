"""Independent bootstrap via explicit day indices and counts; Holm via step-down."""
from inference import (HERE, read, digest, ledgers, LENGTHS, METHODS, SEED, B, LEVEL, STOCK,
                       holm, block_sums, pvalue, np, json, csv)


def weighted(series,length):
    n = len(series)
    rng = np.random.default_rng([SEED,n,length])
    data = series.reshape(n,-1)
    result = np.empty((B,data.shape[1]))
    for j in range(0,B,512):
        m = min(B-j,512)
        starts = rng.integers(0,n,(m,(n+length-1)//length))
        indices = (starts[:,:,None]+np.arange(length)).reshape(m,-1)[:,:n]%n
        counts = np.bincount((indices+n*np.arange(m)[:,None]).ravel(),minlength=m*n)
        weights = counts.reshape(m,n)
        assert (weights.sum(axis=1)==n).all()
        result[j:j+m] = weights @ data
    return result.reshape(B,*series.shape[1:])


def unit():
    np.testing.assert_allclose(holm([.04,.001,.01,.7,.04]),[.12,.005,.04,.7,.12])
    assert pvalue(np.array([0,1,2,3,4]),2)==.5
    assert pvalue(np.zeros(5),0)==1.
    assert pvalue(np.full(5,2),2)==1/6
    x = np.arange(5)[:,None]
    starts = np.array([[4,2],[3,4]])
    np.testing.assert_array_equal(block_sums(x,3,starts),[[4+0+1+2+3],[3+4+0+4+0]])


def verify():
    unit()
    data = ledgers()
    totals = read("stock_periods.json")
    for family,(forecast,stock) in data.items():
        for k,method in enumerate(METHODS):
            ref = totals["all" if family=="main" else "last224"][method]
            assert list(stock[:,k,2:].sum(axis=0))==[ref[s] for s in STOCK]
            assert (forecast[:,k,:2]==forecast[:,0,:2]).all()
    rows = read("results.json")["rows"]
    assert len(rows)==288
    with (HERE/"comparisons.csv").open(encoding="utf-8-sig",newline="") as f:
        assert list(csv.DictReader(f)) == [{k:"" if v is None else str(v) for k,v in r.items()} for r in rows]
    worst = 0.
    n_checked = 0
    for family,(forecast,stock) in data.items():
        for length in LENGTHS:
            subset = [r for r in rows if r["family"]==family and r["block"]==length]
            single = [r for r in subset if r["metric"]!="wape_pp"]
            assert len(set(r["test_id"] for r in single))==len(single)==42
            ordered = sorted(single,key=lambda r:r["p_raw"])
            threshold = 0.
            for i,r in enumerate(ordered):
                threshold = min(1,max(threshold,(42-i)*r["p_raw"]))
                assert abs(threshold-r["p_holm"])<1e-14 and (threshold<=LEVEL)==r["reject"]
            for kind,x in (("forecast",forecast),("stock",stock)):
                fc = kind=="forecast"
                full = x.sum(axis=0)
                rep = weighted(x,length)
                for r in subset:
                    if r["experiment"]!=kind:
                        continue
                    a,b = (METHODS.index(r[f+"_method"]) for f in ("from","to"))
                    metric = r["metric"]
                    if fc:
                        k = {"mae":2,"wape_pp":2,"brier":3,"nll":4}[metric]
                        den = int(metric=="wape_pp")
                        mult = 100 if den else 1
                        effect = (rep[:,b,k]/rep[:,b,den]-rep[:,a,k]/rep[:,a,den])*mult
                        if den:
                            mae = next(s for s in single if s["test_id"]==r["test_id"])
                            assert all(r[z]==mae[z] for z in ("p_raw","p_holm","reject","robust"))
                    else:
                        k = STOCK.index(metric)+2
                        effect = rep[:,b,k]-rep[:,a,k]
                    obs = full[b,k]-full[a,k]
                    null = rep[:,b,k]-rep[:,a,k]-obs
                    count = int((null>=abs(obs)).sum()+(null<=-abs(obs)).sum()) if obs else B
                    assert (count+1)/(B+1)==r["p_raw"],r
                    err = max(abs(np.percentile(effect,[2.5,97.5])-[r["low95"],r["high95"]]))
                    assert err<1e-9
                    worst = max(worst,float(err))
                    n_checked+=1
    assert n_checked==len(rows) and {x["from_method"] for x in rows}==set(METHODS[:-1])
    files = sorted(p for p in HERE.iterdir() if p.suffix in (".py",".csv",".json",".md")
                   and p.name not in ("checks.json","README.md"))
    checks = dict(rows=n_checked,exact_p_matches=True,holm_matches=True,ci_max_error=worst,
                  bootstrap="explicit circular indices and frequency matrix",replicates=B,
                  family_size=42,main_and_secondary_separate=True,
                  sha256={p.name:digest(p) for p in files})
    (HERE/"checks.json").write_text(json.dumps(checks,indent=2)+"\n",encoding="utf8")
    print(n_checked,"rows verified. Max CI difference",worst)


if __name__=="__main__":
    verify()
