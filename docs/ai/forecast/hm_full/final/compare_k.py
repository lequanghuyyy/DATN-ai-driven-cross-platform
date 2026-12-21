"""Exploratory paired comparisons of LightGBM k=5 vs 50, conditional on simulated paths."""
import csv
import hashlib
import json
from datetime import date, timedelta
from pathlib import Path

import numpy as np

HERE = Path(__file__).resolve().parent
DATA = HERE.parent/"model22_k_search"
KS = (1, 2, 3, 5, 10, 15, 20, 30, 50)
RATIOS = (3, 30)


def run():
    assert __debug__
    path = DATA/"daily_eligible.csv"
    hashes = json.loads((DATA/"checks.json").read_text())["sha256"]
    assert hashlib.sha256(path.read_bytes()).hexdigest() == hashes[path.name]
    raw = np.full((672, len(KS), 4), -1, dtype=np.int64)
    with path.open(encoding="utf-8-sig", newline="") as f:
        for row in csv.DictReader(f):
            if row["method"] != "lgb22":
                continue
            t = (date.fromisoformat(row["date"]) - date(2018, 11, 21)).days
            k = KS.index(int(row["k"]))
            assert 0 <= t < 672 and raw[t,k,0] == -1
            raw[t,k] = [int(row[field]) for field in
                        ("requested", "oversold", "gap_to_shared", "fulfilled")]
    assert (raw[:,:,0] > 0).all() and (raw[:,:,0] == raw[:,0:1,0]).all()
    common = raw[:,:,2] + raw[:,:,3]
    assert (common == common[:,0:1]).all()
    train, test = raw[:448], raw[448:]
    assert train[:,0,0].sum() == 18802846 and test[:,0,0].sum() == 8976149
    saved = {}
    for key, x in (("validation", train), ("evaluation", test)):
        stats = x.sum(0)
        saved[key] = {k:dict(oversold=int(s[1]), gap=int(s[2]), fulfilled=int(s[3]),
                             score={r:int(s[1]*r+s[2]) for r in RATIOS})
                      for k,s in zip(KS, stats)}
    selected = {r:min(KS, key=lambda k:(saved["validation"][k]["score"][r],k!=3,k))
                for r in RATIOS}
    assert selected == {3:5, 30:50}
    paired = test[:, KS.index(5)] - test[:, KS.index(50)]
    diffs = paired[:,1:2]*np.array(RATIOS) + paired[:,2:3]
    assert (paired[:,3] == -paired[:,2]).all()
    obs = diffs.sum(0)
    rows = []
    for length in (14, 7, 28):
        rng = np.random.default_rng([19830921, len(test), length])
        starts = rng.integers(len(test),size=(49999,len(test)//length))
        blocks = sum(np.roll(diffs,-j,axis=0) for j in range(length))
        boot = blocks[starts].sum(1)
        raw_p = (1+np.count_nonzero(abs(boot-obs)>=abs(obs), axis=0))/50000
        # Holm for just these two additional contrasts at this block length.
        adj = np.minimum(1,np.maximum(2*raw_p.min(),raw_p))
        ci = np.quantile(boot,[.025,.975],axis=0)
        for i,r in enumerate(RATIOS):
            rows.append(dict(block=length,r=r,delta_5_minus_50=int(obs[i]),
                             ci95=ci[:,i].tolist(),p=float(raw_p[i]),holm=float(adj[i])))
    print(rows)
    out = dict(exploratory=True, selected=selected, sha256=hashes[path.name], **saved,
               hypotheses_per_length=2, replicates=49999, comparisons=rows)
    (HERE/"k_decision.json").write_bytes((json.dumps(out,indent=2)+"\n").encode())


if __name__ == "__main__":
    run()
