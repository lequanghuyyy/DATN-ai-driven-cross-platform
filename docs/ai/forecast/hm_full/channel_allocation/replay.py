"""Run the common-stock-plan counterfactual on channel-conditioned forecasts."""
import csv
import json
import sys
import time
from allocation import HERE, METHODS, FIELDS, SEGMENTS, run_batch, np
from fit_channels import load_data
from design import CACHE, OUT, COLUMNS
from score import parameters

SEED = 19830921
# Difference from base is one parameter at a time. All allow last-unit moves.
SCENARIOS = {
    "base": (300,3,SEED), "instant": (0,3,SEED), "one_min": (60,3,SEED),
    "thirty_min": (1800,3,SEED), "lean": (300,2,SEED), "ample": (300,5,SEED),
    "seed_b": (300,3,10293847), "seed_c": (300,3,45673098)
}
PAIRED = ("requested","fulfilled","blocked_with_stock","transfers","morning_shifts","morning_units")
WINDOWS = ("all","eligible","last224")


def params():
    meta = json.loads((HERE/"channel_models.json").read_text())
    assert meta["columns"] == COLUMNS
    models = meta["channels"]
    coef = np.empty((12,2,2,13))
    for j in range(2):
        fits = models[str(j+1)]
        assert len(fits)==12
        for v,m in enumerate(fits):
            assert m["test_indices"]==[62+56*v,118+56*v]
            assert m["train"][1]<m["validation"][0]<=m["validation"][1]<m["test"][0]
            coef[v,j],_ = parameters(m)
    assert np.isfinite(coef).all()
    return coef


def summarize(a):
    rows = {}
    for k,name in enumerate(METHODS):
        d = dict(zip(FIELDS, map(int,a[k])))
        assert d["requested"]==sum(d[f] for f in FIELDS[1:5])==a[0,0]
        assert d["fulfilled"]==d["fulfilled_ch1"]+d["fulfilled_ch2"]
        assert d["blocked_with_stock"]==d["blocked_ch1"]+d["blocked_ch2"]
        assert d["oversold"]==0 and d["pooled_fulfilled"]==a[0,13]
        d["gap_to_pool"] = d["pooled_fulfilled"]-d["fulfilled"]
        d["fulfilled_per_1000"] = 1000*d["fulfilled"]/d["requested"]
        d["blocked_per_1000"] = 1000*d["blocked_with_stock"]/d["requested"]
        d["delta_fulfilled_vs_weighted28"] = d["fulfilled"]-int(a[0,1])
        d["delta_blocked_vs_weighted28"] = d["blocked_with_stock"]-int(a[0,3])
        d["delta_transfers_vs_weighted28"] = d["transfers"]-int(a[0,5])
        rows[name] = d
    return rows


def run_case(name,q,c,first,coef):
    lag,cover,seed = SCENARIOS[name]
    start = time.time()
    total = np.zeros((6,5,len(FIELDS)),np.int64)
    if name=="base":
        raw = np.lib.format.open_memmap(CACHE/"paired_channel.npy",mode="w+",dtype=np.int32,
                                       shape=(len(q),3,5,len(PAIRED)))
    for j in range(0,len(q),2048):
        sl = slice(j,j+2048)
        x,err = run_batch(q[sl],c[sl],first[sl],coef,lag,cover,seed,j)
        if err.any():
            raise ValueError(("Conservation failed",j+np.flatnonzero(err)[0],err.max()))
        total += x.sum(axis=0)
        if name=="base":
            for i in range(3):
                raw[sl,i] = x[:,i:].sum(axis=1)[:,:,[FIELDS.index(f) for f in PAIRED]]
    if name=="base":
        raw.flush()
    periods = {k:summarize(total[i]) for i,k in enumerate(SEGMENTS)}
    for i,k in enumerate(WINDOWS):
        periods[k] = summarize(total[i:].sum(axis=0))
    assert periods["all"]["mean7"]["requested"]==31788324
    assert periods["last224"]["nb2"]["requested"]==8976149
    assert periods["last224"]["nb2"]["article_days"]==20859823
    assert all(x==periods["cold"]["weighted28"] for x in periods["cold"].values())
    if name=="base":
        old = json.loads((OUT/"simulation/replay.json").read_text())["move_last"]["periods"]
        for k,rows in periods.items():
            for f in ("requested","fulfilled","blocked_with_stock","rejected_empty","transfers","oversold"):
                assert rows["weighted28"][f]==old[k]["private"][f],(k,f,rows["weighted28"][f],old[k]["private"][f])
            assert rows["weighted28"]["pooled_fulfilled"]==old[k]["shared"]["fulfilled"]
    print("Finished",name,round(time.time()-start,1),"s",flush=True)
    for m,r in periods["all"].items():
        print(m, r["fulfilled"],r["blocked_with_stock"],r["transfers"],r["morning_shifts"],r["gap_to_pool"],flush=True)
    return dict(lag_seconds=lag,cover_days=cover,seed=seed,periods=periods)


def run(names):
    coef = params()
    q,c,meta = load_data()
    first = meta["first"]
    file = HERE/"replay.json"
    result = json.loads(file.read_text()) if names and file.exists() else {}
    for name in (names or SCENARIOS):
        result[name] = run_case(name,q,c,first,coef)
        file.write_text(json.dumps(result,indent=2,allow_nan=False)+"\n")
    with (HERE/"comparison.csv").open("w",newline="",encoding="utf-8-sig") as stream:
        w = csv.writer(stream)
        w.writerow(["scenario","window","method",*result[next(iter(result))]["periods"]["all"]["weighted28"]])
        for case,values in result.items():
            for window,methods in values["periods"].items():
                for method,d in methods.items():
                    w.writerow([case,window,method,*d.values()])


if __name__=="__main__":
    run(sys.argv[1:])
