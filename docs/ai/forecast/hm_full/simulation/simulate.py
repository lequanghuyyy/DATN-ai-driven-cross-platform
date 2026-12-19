"""Run replays on the full catalog. External data and per-article results stay in the ignored cache."""
import csv
import json
import sys
import time

from engine import HERE, FIELDS, POLICIES, SEGMENTS, MAX_STOCK, run_batch, np
from design import CACHE, OUT
from score import parameters
from download import digest
from scipy.special import gammaincinv, betaincinv

SEED = 19830921
# Lag (seconds), coverage target (days), donor reserve, random arrival seed.
SCENARIOS = {
    "base": (300,3,1,SEED),
    "instant": (0,3,1,SEED),
    "one_min": (60,3,1,SEED),
    "thirty_min": (1800,3,1,SEED),
    "lean": (300,2,1,SEED),
    "ample": (300,5,1,SEED),
    "move_last": (300,3,0,SEED),
    "seed_b": (300,3,1,10293847),
    "seed_c": (300,3,1,45673098),
    "matched": (300,3,1,SEED),
    "matched_move_last": (300,3,0,SEED),
}


def load_models():
    previous = json.loads((OUT/"models.json").read_text())
    extension = json.loads((HERE/"earlier_models.json").read_text())
    assert previous["matrix_sha256"] == extension["matrix_sha256"]
    vintages = sorted(previous["folds"]+extension["folds"],key=lambda f:-f["fold"])
    assert len(vintages)==12
    for i,f in enumerate(vintages):
        assert f["test_indices"] == [62+i*56,118+i*56]
        assert f["train"][1]<f["validation"][0]<=f["validation"][1]<f["test"][0]
    return vintages, extension


def build_lookup(vintages):
    s = np.arange(1,MAX_STOCK+1,dtype=float)
    params = np.empty((12,2,13))
    limits = np.zeros((13,2,MAX_STOCK+1))
    for i,p in enumerate((.01,.10)):
        limits[0,i,1:] = gammaincinv(s,p)
    for v, model in enumerate(vintages):
        params[v], dispersion = parameters(model)
        r = 1./dispersion
        for i,p in enumerate((.01,.10)):
            z = betaincinv(s,r,p)
            limits[v+1,i,1:] = r*z/(1-z)
    assert np.isfinite(limits).all() and np.all(np.diff(limits,axis=2)>0)
    return params, limits


def summarize(s):
    rows = {}
    for k,name in enumerate(POLICIES):
        d = dict(zip(FIELDS,map(int,s[k])))
        assert d["requested"] == sum(d[f] for f in FIELDS[1:5]) == s[0,0]
        d["gap_to_pooled_fulfilled"] = int(s[3,1]-s[k,1])
        for f in FIELDS[1:5]:
            d[f+"_per_1000"] = d[f]*1000/d["requested"]
        d["private_in_stock_fraction"] = d["private_days"]/d["in_stock_days"]
        rows[name] = d
    assert not rows["shared"]["blocked_with_stock"]
    return rows


def run_scenario(name, q, c, first, params, limits):
    lag,cover,keep,seed = SCENARIOS[name]
    start = time.time()
    total = np.zeros((6,6,11),np.int64)
    if name=="base":
        # Keep per-article totals for paired uncertainty estimates.
        raw = np.lib.format.open_memmap(CACHE/"paired_replay.npy",mode="w+",dtype=np.int32,
                                       shape=(len(q),3,6,4))
    for j in range(0,len(q),4096):
        sl = slice(j,j+4096)
        x, err = run_batch(q[sl],c[sl],first[sl],params,limits,lag,cover,keep,seed,j,
                           name.startswith("matched"))
        if np.any(err):
            raise RuntimeError((j+np.flatnonzero(err)[0],err.max()))
        total += x.sum(axis=0)
        if name=="base":
            for r,b in enumerate((0,1,2)):
                raw[sl,r] = x[:,b:,:,:4].sum(axis=1)
    if name=="base":
        raw.flush()
    summary = {label:summarize(total[i]) for i,label in enumerate(SEGMENTS)}
    for i,label in enumerate(("all","eligible","last224")):
        summary[label] = summarize(total[i:].sum(axis=0))
    assert summary["all"]["shared"]["requested"] == 31788324
    assert summary["last224"]["shared"]["requested"] == 8976149
    assert summary["last224"]["shared"]["article_days"] == 20859823
    assert summary["eligible"]["private"]["oversold"] == 0
    if not name.startswith("matched"):
        assert not summary["all"]["private"]["oversold"]
    if not lag:
        assert not any(row["oversold"] for row in summary["all"].values())
    print(name, round(time.time()-start,1), "s", flush=True)
    for m,r in summary["all"].items():
        print(m, r["oversold"], r["blocked_with_stock"],r["gap_to_pooled_fulfilled"],flush=True)
    return dict(lag_seconds=lag,cover_days=cover,keep=keep,seed=seed,periods=summary)


def run(names):
    vintages, checks = load_models()
    assert digest(CACHE/"q.npy")==checks["matrix_sha256"]
    assert digest(CACHE/"channel1.npy")==checks["channel1_sha256"]
    q = np.load(CACHE/"q.npy",mmap_mode="r")
    c = np.load(CACHE/"channel1.npy",mmap_mode="r")
    first = np.load(CACHE/"meta.npz")["first"]
    params, limits = build_lookup(vintages)
    file = HERE/"replay.json"
    result = json.loads(file.read_text()) if file.exists() and names else {}
    for name in (names or SCENARIOS):
        result[name] = run_scenario(name,q,c,first,params,limits)
        file.write_text(json.dumps(result,indent=2,allow_nan=False)+"\n")
    with (HERE/"comparison.csv").open("w",newline="",encoding="utf-8-sig") as out:
        writer = csv.writer(out)
        writer.writerow(["scenario","window","method",*result[next(iter(result))]["periods"]["all"]["poisson"]])
        for case,r in result.items():
            for period,rows in r["periods"].items():
                for method,values in rows.items():
                    writer.writerow([case,period,method,*values.values()])


if __name__=="__main__":
    run(sys.argv[1:])
