"""Daily six-policy ledger using stock_mode_go, with two new X22 branches."""
import time,csv,math
from datetime import date,timedelta
from inputs import (sim,raw,njit,vintages,verify,backend,WORK,HERE,OLD,BASE,read,atomic,digest,
                    WIDE,np,COLUMNS,SOURCE,panel,METHODS)
from replay import morning,orders,settle,FIELDS,SEGMENTS,SEED
from export import metrics,PERIODS
from prepare_models import resolve,checked
import lightgbm as lgb

START=date(2018,9,20)
POLICIES=(*METHODS,"shared","private")


def models():
    records=read(HERE/"models.json")["folds"]
    assert len(records)==12
    out=[]
    for i,(f,m) in enumerate(zip(vintages(),records,strict=True)):
        assert all(m[k]==f[k] for k in ("fold","train","validation","test","mean","scale","test_indices"))
        assert m["columns"]==COLUMNS
        rec=checked(f,22)
        assert rec==WIDE["models"][i]["models"]["22"]
        tree=lgb.Booster(model_file=str(resolve(f,22)))
        assert tree.feature_name()==COLUMNS and tree.current_iteration()==rec["best_iteration"]
        coeff=np.empty((2,23))
        for k,key in enumerate(METHODS[1:3]):
            coeff[k,:22]=np.array(m[key]["coef"])/m["scale22"]
            coeff[k,22]=m[key]["intercept"]-coeff[k,:22]@m["center22"]
        alpha=np.array([0.,0.,m["nb22"]["dispersion"],rec["validation"]["alpha"]])
        out.append((tree,np.array(f["mean"]),np.array(f["scale"]),alpha,coeff))
    return out


@njit(cache=True)
def regress(values,beta):
    eta=beta[22]
    for k in range(22):
        eta+=beta[k]*np.float32(values[k])
    return math.exp(eta)


@njit(cache=True)
def encode(t, first, stock, split, hist, one, center, scale, alpha, buf, floats,
           index, total, coeff, x22):
    # Keep all Go requests for each policy contiguous so predictions can be
    # filled in one batch. Only fulfilled histories, never current-day demand.
    offsets = np.zeros(6,np.int32)
    used = 0
    values = np.empty(22)
    for k in (0,1,2,3,5):
        offsets[min(k,4)] = used
        start = used
        for j,f in enumerate(first):
            if t < f:
                continue
            days = min(28,t-f)
            s,prev = stock[j,k],split[j,k]
            segment = 0 if t < 62 or days < 7 else (1 if t < 510 else 2+(t-510)//56)
            stat = total[segment,k]
            if k == 5:
                if not s:
                    index[j,k] = -2
                    continue
                floats[used,1] = 0.
            else:
                if not segment:
                    stat[10] += 1
                    continue
                if not hist[j,k,t-days:t].any():
                    stat[11] += 1
                    continue
                if not s:
                    stat[12] += 1
                    if prev:
                        index[j,k] = -2
                    continue
                stat[13] += 1
                if k==0:
                    floats[used,0]=(hist[j,k,t-7:t].sum()+.5)/7
                else:
                    raw(hist[j,k],t,f,values)
                    for col in range(6):
                        values[col]=(values[col]-center[col])/scale[col]
                    if k==3:
                        x22[used-start] = values
                    else:
                        floats[used,0]=regress(values,coeff[k-1])
                floats[used,1] = alpha[k]
            index[j,k] = used
            buf[used,8],buf[used,9] = s,days
            buf[used,10],buf[used,11] = prev,k == 5
            for i in range(days):
                day = t-days+i
                a = one[j,k,day]
                buf[used,12+2*i] = a
                buf[used,13+2*i] = hist[j,k,day]-a
            used += 1
    offsets[5] = used
    return offsets


def batch(q,c,first,seed,models,bridge):
    n = len(first)
    events = orders(q,c,first,seed)
    shape = (n,6)
    stock = np.full(shape,4,np.int32)
    split = np.zeros(shape,bool)
    split[:,5] = True
    hist = np.zeros((*shape,q.shape[1]),np.uint16)
    one = np.zeros_like(hist)
    reference = np.full(n,4,np.int32)
    trailing = np.zeros(n,np.int32)
    accepted = np.empty(int(q.max())+1,bool)
    index = np.empty(shape,np.int32)
    buf = np.zeros((5*n,68),"<u2")
    floats = buf.view("<f8")
    x22 = np.empty((n,22),np.float32)
    bounds = np.zeros((12,4,2))
    bounds[:,:,0] = np.inf
    counts = np.zeros((734,2,6,len(FIELDS)),np.int64)
    # Preserve the old ledger's segment indices and keep the first eight vintages separate.
    total = np.zeros((13,6,len(FIELDS)),np.int64)
    daily = np.zeros((len(SEGMENTS),6,len(FIELDS)),np.int64)
    for t in range(int(first.min()),q.shape[1]):
        # Original shared replenishment plan. Ignore its old tree lookup key.
        morning(t,first,stock,reference,trailing,hist)
        v=max(0,(t-62)//56)
        tree,center,scale,alpha,coeff = models[v]
        index.fill(-1)
        daily.fill(0)
        offsets = encode(t,first,stock,split,hist,one,center,scale,alpha,buf,floats,
                         index,daily,coeff,x22)
        a,b = offsets[3:5]
        if b>a:
            floats[a:b,0] = tree.predict(x22[:b-a],num_threads=4)
        for k in range(4):
            a,b = offsets[k:k+2]
            if b>a:
                mu=floats[a:b,0]
                assert np.isfinite(mu).all() and mu.min()>0
                bounds[v,k,0]=min(bounds[v,k,0],mu.min())
                bounds[v,k,1]=max(bounds[v,k,1],mu.max())
        floats[offsets[4]:offsets[5],0] = 0.
        replies = bridge.predict(buf[:offsets[5]])
        settle(t,q,c,first,events,stock,split,reference,trailing,hist,one,index,replies,daily,accepted)
        counts[t,0]=daily[0]
        counts[t,1]=daily[1:].sum(axis=0)
        total[0] += daily[0]
        if t >= 62:
            total[1+(t-62)//56] += daily[1:].sum(axis=0)
    served = hist.sum(axis=2,dtype=np.int64)
    np.testing.assert_array_equal(served[:,4:5]-served,stock-reference[:,None])
    np.testing.assert_array_equal(served.sum(axis=0),total[:,:,1].sum(axis=0))
    assert np.all(stock >= 0) and total[0,0,0]+total[1:,0,0].sum() == q.sum()
    return counts,bounds



def check_daily(ledger):
    path=OLD/"daily_stock.csv"
    assert digest(path)==read(OLD/"checks.json")["sha256"][path.name]
    matched=0
    with path.open(encoding="utf8",newline="") as f:
        for row in csv.DictReader(f):
            t=(date.fromisoformat(row["date"])-START).days
            e=int(row["eligible"])
            day=ledger[t,e]
            assert (day[:,0]==int(row["requested"])).all() and (day[:,9]==int(row["article_days"])).all()
            if row["policy"] in POLICIES:
                r=day[POLICIES.index(row["policy"])]
                assert [int(row[k]) for k in FIELDS]==r.tolist()
                assert int(row["gap_to_shared"])==day[4,1]-r[1]
                assert int(row["switches"])==r[7]+r[8]
                matched+=1
    assert matched==734*2*4 and (ledger[:,0,:4]==ledger[:,0,:1]).all()
    assert (ledger[:,:,:,0]==ledger[:,:,:,1:5].sum(axis=3)).all()
    assert (ledger>=0).all() and not ledger[:62,1].any()
    blocks=ledger[62:,1].reshape(12,56,6,-1).sum(axis=1)
    segments=np.stack([ledger[:,0].sum(axis=0),blocks[:8].sum(axis=0),*blocks[8:]])
    periods={w:segments[sl].sum(axis=0) for w,sl in PERIODS.items()}
    periods.update({label:blocks[i] for i,label in enumerate(sim.EARLY)})
    ref=read(OLD/"stock_periods.json")
    result={}
    for label,v in periods.items():
        rows=dict(zip(POLICIES,metrics(v).values(),strict=True))
        for key in ("mean7","lgb22","shared","private"):
            assert rows[key]==ref[label][key]
        result[label]=rows
    assert result["all"]["shared"]["requested"]==31788324
    assert result["last224"]["shared"]["requested"]==8976149
    atomic(HERE/"stock_periods.json",result)
    with (HERE/"daily_stock.csv").open("w",encoding="utf8",newline="") as f:
        out=csv.writer(f)
        out.writerow(["date","eligible","policy",*FIELDS,"gap_to_shared","switches"])
        for t,day in enumerate(ledger):
            for eligible,rows in enumerate(day):
                for k,row in enumerate(rows):
                    out.writerow([START+timedelta(days=t),eligible,POLICIES[k],*row,rows[4,1]-row[1],row[7]+row[8]])


def run():
    assert __debug__ and np.little_endian
    backend.build()
    verify()
    cfg=WIDE["config"]
    assert cfg["seed"]==SEED and cfg["coefficient"]==20 and cfg["delay_seconds"]==300
    assert cfg["backend"]==backend.REV and not cfg["auto_transfer"] and cfg["push_p95_seconds"]==0
    q,first=panel()
    c=np.load(SOURCE/"channel1.npy",mmap_mode="r")
    predictors=models()
    folder=WORK/(digest(HERE/"models.json")[:16]+digest(Path(__file__))[:12])
    folder.mkdir(exist_ok=True)
    total=np.zeros((734,2,6,len(FIELDS)),np.int64)
    ranges=[]
    start=time.monotonic()
    with backend.Bridge() as bridge:
        for j in range(0,len(q),6144):
            target=folder/f"{j}.npz"
            if not target.exists():
                sl=slice(j,j+6144)
                counts,bounds=batch(q[sl],c[sl],first[sl],SEED+j,predictors,bridge)
                tmp=target.with_suffix(".tmp.npz")
                np.savez(tmp,daily=counts,bounds=bounds)
                tmp.replace(target)
            with np.load(target) as f:
                total+=f["daily"]
                ranges.append(f["bounds"])
            print(min(j+6144,len(q)),int(total[:,:,0,0].sum()),round(time.monotonic()-start,1),flush=True)
    assert (total[:,:,0,0].sum(axis=1)==q.sum(axis=0)).all()
    np.save(WORK/"ledger.npy",total)
    check_daily(total)
    limits=np.stack([np.min(ranges,axis=0)[:,:,0],np.max(ranges,axis=0)[:,:,1]],axis=2)
    assert np.isfinite(limits).all() and (limits>0).all()
    atomic(HERE/"stock_checks.json",dict(config=cfg,methods=METHODS,mu_ranges=limits.tolist(),
           control_policy_day_strata_matched=734*2*4,windows_matched=17,
           ledger_sha256=digest(HERE/"daily_stock.csv"),plan_sha256=digest(HERE/"PLAN.md")))
    print("Reconciled daily stock and all 17 periods",limits[:,:,1].max(axis=0))


if __name__=="__main__":
    from pathlib import Path
    run()
