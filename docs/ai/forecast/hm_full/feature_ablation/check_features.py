"""Check product parity, grouping, eligibility and no lookahead before fitting wide models."""
from train_grid import BASE, COLUMNS, HERE, WORK, digest, folds, np, write
from extended import group, raw, build, panel
from datetime import date, timedelta
import features as prod


def check():
    assert COLUMNS[22] == prod.GBM_COLUMNS and COLUMNS[12] == prod.COLUMNS
    q,first = panel()
    base = date(2018,9,20)
    rng = np.random.default_rng(20261220)
    largest = np.unravel_index(q.argmax(),q.shape)
    cases = [(int(largest[0]), int(largest[1])+k) for k in range(1,29)
             if largest[1]+k < 734 and largest[1]+k >= first[largest[0]]+7]
    for n in range(7,29):
        ids = np.flatnonzero(first+n<734)
        for j in rng.choice(ids,100):
            cases.append((int(j), int(first[j]+n)))
    for j in rng.choice(np.flatnonzero(first+7 < 734),2200):
        cases.append((int(j),int(rng.integers(first[j]+7,734))))
    max_delta = 0.
    codes = []
    expected = []
    for j,t in cases:
        n = min(28,t-first[j])
        wd = (base+timedelta(days=t)).weekday()
        ref = prod.gbm_features(q[j,t-n:t],wd)
        x = np.array([ref[c] for c in COLUMNS[22]])
        y = np.empty(22)
        raw(q[j],t,first[j],y)
        max_delta = max(max_delta,float(np.max(np.abs(x-y))))
        # Change every observation on/after target, check all columns unchanged.
        edited = q[j].copy()
        edited[t:] = 3000
        z = np.empty(22)
        raw(edited,t,first[j],z)
        np.testing.assert_array_equal(y,z)
        codes.append(j*734+t)
        expected.append(x)
    assert max_delta < 1e-12, max_delta
    for fold in folds():
        m,sd = np.array(fold["mean"]),np.array(fold["scale"])
        x,y = build(q,first,np.array(codes,np.int32),m,sd)
        exp = np.array(expected)
        exp[:,:6] = (exp[:,:6]-m)/sd
        np.testing.assert_array_equal(x,exp.astype(np.float32))
        np.testing.assert_array_equal(y[:,:21],x[:,:21])
        np.testing.assert_array_equal(y[:,21:],x[:,21:22] == np.arange(1,7))
    # Independent exact tuple dictionary, including zero histories and repeated labels.
    subset = q[:500]
    cut = first[:500]
    lo,hi = 490,546
    inv = np.full((len(cut),hi-lo),-1,np.int32)
    loc,w,s,h = group(subset,cut,lo,hi,16,inv)
    ref = {}
    for j,f in enumerate(cut):
        for t in range(max(lo,f+7),hi):
            key = (t%7,subset[j,max(f,t-28):t].tobytes())
            index = ref.setdefault(key,len(ref))
            assert inv[j,t-lo] == index
    mask = inv >= 0
    assert len(loc) == len(ref)
    np.testing.assert_array_equal(w,np.bincount(inv[mask]))
    np.testing.assert_array_equal(s,np.bincount(inv[mask],weights=subset[:,lo:hi][mask]))
    np.testing.assert_array_equal(h,np.bincount(subset[:,lo:hi][mask],minlength=4096))
    result = dict(product_sha256=digest(BASE.parents[3]/"apps/ai/forecast/sku24h/features.py"),
                  checked_windows=len(cases),max_abs_delta=max_delta,lookahead_changes=0,
                  normalized_float32_mismatches=0,checked_groups=len(ref),group_rows=int(mask.sum()))
    print(result,flush=True)
    write(WORK/"parity.json",result)


if __name__ == "__main__":
    WORK.mkdir(parents=True,exist_ok=True)
    check()
