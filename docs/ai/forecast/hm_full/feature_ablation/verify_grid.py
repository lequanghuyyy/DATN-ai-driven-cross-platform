"""Audit full prepared inputs, exact baseline replay and all published metrics."""
import csv
from train_grid import HERE, BASE, WORK, COLUMNS, read, folds, np, path, prepared, digest, write, fit
from evaluate_grid import WIDTHS, PANELS, MEASURES, PAIRS


def signatures(fold, key):
    # Compare multiplicities and label sums at each weekday and all six float32 base
    # feature values, including zero days. Read the large training files in chunks.
    signatures = []
    for cols in (12,22):
        base = prepared(fold,cols)
        x = np.load(base/(key+".npy"),mmap_mode="r")
        suffix = "7" if cols == 12 else "27"
        z = np.load(base/(key+suffix+".npy"),mmap_mode="r")
        with np.load(base/(key+".npz")) as meta:
            count,sales,hist = meta["count"],meta["sales"],meta["hist"]
        assert count.sum() == hist.sum() == fold[key][2]
        assert sales.sum() == hist @ np.arange(len(hist))
        assert len(x) == len(z) == len(count)
        # Modular additive fingerprints over the six columns and weekday jointly.
        sig = np.zeros((7,2,2),np.uint64)
        for start in range(0,len(x),65536):
            sl = slice(start,start+65536)
            a,b = x[sl],z[sl]
            dummy,wd = (a[:,6:],b[:,6]) if cols == 12 else (b[:,21:],a[:,21])
            n = 6 if cols == 12 else 21
            assert np.isfinite(a).all() and np.isfinite(b).all()
            assert np.array_equal(a[:,:n],b[:,:n])
            assert np.array_equal(dummy, wd[:,None] == np.arange(1,7))
            assert np.isin(wd,np.arange(7)).all()
            day = wd.astype(np.int64)
            h = np.full(len(a),1469598103934665603,np.uint64)
            for j in range(6):
                h = (h ^ a[:,j].view(np.uint32))*np.uint64(1099511628211)
            for i,v in enumerate((count[sl],sales[sl])):
                u = v.astype(np.uint64)
                np.add.at(sig[:,i,0],day,u)
                np.add.at(sig[:,i,1],day,h*u)
        signatures.append((sig,np.trim_zeros(hist,trim="b")))
        del x,z,a,b,dummy,wd,count,sales
    for a,b in zip(*signatures):
        np.testing.assert_array_equal(a,b)


def check():
    assert __debug__
    r = read(HERE/"results.json")
    old = read(BASE/"lightgbm_walk/comparison.json")
    assert r["params"] == old["params"] == fit.PARAMS
    assert r["columns"] == {str(w):v for w,v in COLUMNS.items()}
    assert r["matrix_sha256"] == old["matrix_sha256"]
    max_error = 0.
    for f,record,prior in zip(folds(),r["folds"],old["folds"],strict=True):
        for key in ("train","validation"):
            signatures(f,key)
        assert record["split"] == prior["split"]
        for width in WIDTHS:
            info = record["models"][str(width)]
            assert info["model_sha256"] == digest(path(f,width))
            assert 1 <= info["best_iteration"] <= info["iterations_run"] <= fit.ROUNDS
        assert record["models"]["12"] == dict(prior["fit"],width=12)
        for panel in PANELS:
            for metric in MEASURES:
                err = abs(record[panel]["12"][metric]-prior[panel]["lightgbm"][metric])
                max_error = max(err,max_error)
        print("Verified fold",f["fold"],flush=True)
    assert max_error < 1e-9
    for panel in PANELS:
        for width in map(str,WIDTHS):
            p = r["pooled"][panel][width]
            parts = [fold[panel][width] for fold in r["folds"]]
            for k in ("units","article_days"):
                assert sum(row[k] for row in parts) == p[k]
            for k in MEASURES:
                w = "units" if k == "wape" else "article_days"
                expected = sum(row[k]*row[w] for row in parts)/p[w]
                assert abs(expected-p[k]) < 1e-12
    with (HERE/"scores.csv").open(encoding="utf-8-sig") as f:
        rows = list(csv.DictReader(f))
    with (HERE/"effects.csv").open(encoding="utf-8-sig") as f:
        pairs = list(csv.DictReader(f))
    assert len(rows)==40 and len(pairs)==160
    for row in rows+pairs:
        data = r["pooled"] if row["period"]=="pooled" else r["folds"][int(row["period"])-1]
        values = data[row["panel"]]
        if "columns" in row:
            assert all(float(row[k]) == v for k,v in values[row["columns"]].items())
        else:
            a,b = row["from_columns"],row["to_columns"]
            assert (int(a),int(b)) in PAIRS
            x,y = values[a][row["measure"]],values[b][row["measure"]]
            assert float(row["delta"]) == y-x and abs(float(row["relative_pct"])-100*(y/x-1)) < 1e-10
    checks = dict(models=16,original_model_hash_matches=4,max_prior_metric_error=max_error,
                  max_abs_scipy_error=max(row["max_abs_scipy_error"] for row in r["folds"]),
                  base_fingerprints_and_label_histograms_match=True,weighted_pooling=True,
                  csv_rows=len(rows),effect_rows=len(pairs),**r["feature_checks"])
    write(HERE/"checks.json",checks)
    print(checks,flush=True)


if __name__ == "__main__":
    check()
