"""Independent per-article replay using product columns, a separate wire encoder and event ledger."""
import csv
from datetime import date
import struct
from simulate_features import (HERE, WORK, WIDTHS, NAMES, FIELDS, REF, SOURCE, grid, batch, EARLY, digest,
                               backend, load_models, orders, panel, np, read, summary, write, SEED)
from stock_mode_go.check import event_ledger
import features as prod


def scalar(q,c,first,seed,models,bridge):
    times_ix,times,channels = orders(q,c,first,seed)
    totals = np.zeros((13,6,len(FIELDS)),np.int64)
    for j,f in enumerate(first):
        for k in range(6):
            s = reference = 4
            split = k == 5
            delivered = np.zeros((734,2),np.uint16)
            for t in range(f,734):
                if t > f and (t-f)%2 == 0:
                    history = q[j,max(f,t-28):t]
                    target = max(2,(3*int(history.sum())+len(history)-1)//len(history))
                    s += max(0,target-reference)
                    reference = max(reference,target)
                v = (t-62)//56
                segment = v+1 if t>=62 and t>=f+7 else 0
                hist = delivered[max(f,t-28):t]
                stat = totals[segment,k]
                before = split
                q0 = 0
                if k == 4:
                    split = False
                elif k < 4 and not segment:
                    split = False
                    stat[10] += 1
                elif k < 4 and not hist.any():
                    split = False
                    stat[11] += 1
                elif s == 0:
                    if k < 4:
                        stat[12] += 1
                else:
                    mu = alpha = 0.
                    if k < 4:
                        trees,mean,sd,alphas = models[v]
                        wd = (date(2018,9,20).weekday()+t)%7
                        values = prod.gbm_features(hist.sum(axis=1),wd)
                        values.update({key:float(wd==d) for d,key in enumerate(prod.DOW,1)})
                        x = np.array([values[key] for key in grid.COLUMNS[WIDTHS[k]]])
                        x[:6] = (x[:6]-mean)/sd
                        mu = trees[k].predict(x[None,:].astype(np.float32),num_threads=1)[0]
                        alpha = alphas[k]
                        stat[13] += 1
                    wire = struct.pack("<dd4H",mu,alpha,s,len(hist),int(before),int(k==5))
                    wire += hist.astype("<u2").tobytes()
                    reply = int(bridge.predict(np.frombuffer(wire.ljust(136,b"\0"),"<u2").reshape(1,-1))[0])
                    split = bool(reply)
                    q0 = max(0,reply-1)
                n = int(q[j,t])
                offset = times_ix[j,t]
                sl = slice(offset,offset+n)
                served,over,lost,empty = event_ledger(s,q0,split,times[sl],channels[sl])
                done = sum(served)
                stat[:10] += [n,done,over,lost,empty,split and s>0,s>0,
                              split and not before,before and not split,1]
                delivered[t] = served
                s -= done
                reference = max(0,reference-n)
    return totals


def test_replay():
    models,records = load_models()
    q,first = panel()
    c = np.load(SOURCE/"channel1.npy",mmap_mode="r")
    ids = np.unique([np.argmin(first),np.argmax(q.sum(axis=1)),np.argmax(first==510),
                     np.argmax(first==723),np.argmax(first==734),np.argmax(q.max(axis=1))])
    check = np.zeros((13,6,len(FIELDS)),np.int64)
    with backend.Bridge() as bridge:
        for j in ids:
            sl = slice(j,j+1)
            args = q[sl],c[sl],first[sl],SEED+int(j),models,bridge
            expected = scalar(*args)
            actual = batch(*args)
            np.testing.assert_array_equal(expected,actual)
            check += actual
    return records,dict(article_indices=ids.tolist(),requests_per_policy=int(check[:,0,0].sum()),
                        all_scalar_counters_match=True)


def csv_table(name, rows):
    p = HERE/name
    with p.open("w",newline="",encoding="utf-8-sig") as out:
        writer = csv.DictWriter(out,fieldnames=list(rows[0]))
        writer.writeheader()
        writer.writerows(rows)
    with p.open(encoding="utf-8-sig",newline="") as src:
        assert list(csv.DictReader(src)) == [{k:str(v) for k,v in row.items()} for row in rows]


def export():
    assert __debug__
    records,checks = test_replay()
    report = read(HERE/"results.json")
    assert report["models"] == records
    raw = np.load(WORK/"counts.npy")
    tables = summary(raw)
    assert tables == report["periods"]
    rows,deltas = [],[]
    for label,table in tables.items():
        for method,values in table.items():
            rows.append(dict(period=label,policy=method,**values))
        for old,new in (("12","7"),("12","22"),("12","27"),("22","27"),("7","22")):
            d = {key:table[new][key]-table[old][key] for key in (
                "oversold","blocked_with_stock","fulfilled","gap_to_shared","switches",
                "to_shared","to_private","private_days","rejected_empty")}
            assert d["fulfilled"] == -d["gap_to_shared"]
            assert d["fulfilled"]+d["oversold"]+d["blocked_with_stock"]+d["rejected_empty"] == 0
            deltas.append(dict(period=label,baseline=old,alternative=new,**d))
    for m in NAMES:
        for key in (*FIELDS,"gap_to_shared","switches"):
            for label,parts in (("all",("cold","eligible")),("eligible",("early","last224")),
                                ("early",EARLY),("last224",("feb_apr","apr_jun","jun_jul","jul_sep"))):
                assert tables[label][m][key] == sum(tables[w][m][key] for w in parts)
    csv_table("comparison.csv",rows)
    csv_table("differences.csv",deltas)
    for ix,label in enumerate((*EARLY,"feb_apr","apr_jun","jun_jul","jul_sep")):
        reference = tables[label]["shared"]
        assert reference["article_days"] == records[ix]["test"][2]
        assert tables[label]["12"]["requested"] == reference["requested"]
    files = ("prepare_models.py","simulate_features.py","audit.py","results.json",
             "comparison.csv","differences.csv","../stock_mode_go/bridge_test.go",
             "../stock_mode_go/replay.py","../stock_mode_go/results.json",
             "../feature_ablation/extended.py","../feature_ablation/results.json")
    checks["sha256"] = {name:digest(HERE/name) for name in files}
    checks.update(backend=backend.REV, golden_cases=REF["golden_cases"],
                  service_parity_cases=REF["service_parity_cases"], model_hashes_verified=48,
                  reference_matches=["12","shared","private"], windows_checked=list(tables),
                  previous_windows=list(REF["scenarios"]["cost"]),
                  totals_reconciled=True, comparison_rows=len(rows), difference_rows=len(deltas))
    write(HERE/"checks.json",checks)
    print({k:v for k,v in checks.items() if k!="sha256"},flush=True)


if __name__ == "__main__":
    export()
