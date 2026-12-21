"""Independent scalar LightGBM decisions and checks on both full result tables."""
import csv
from datetime import date
from extend import HERE, CACHE, SOURCE, np, panel, read, vintages
from run import (SEED, FIELDS, SEGMENTS, NAMES, build_lookup, prepare_trees,
                 batch, summarize, nbinom, poisson)
from engine import channel_quota, private, shared
from daily import orders, quota_weights, TREE


def scalar(q, c, first, seed, keep, trees, records):
    # Keep the event and quota primitives but independently build each 12-column
    # vector, apply the SciPy tail rule directly and advance the stock ledger.
    offsets, times, channels = orders(q, c, first, seed)
    weights = quota_weights()
    counts = np.zeros((len(SEGMENTS), len(FIELDS)), np.int64)
    for j, f in enumerate(first):
        stock = ref = 4
        mode = False
        history = np.zeros(q.shape[1], np.int32)
        one = np.zeros_like(history)
        for t in range(f, len(history)):
            if t > f and (t-f) % 2 == 0:
                target = max(2, int(np.ceil(3*q[j, max(f, t-28):t].mean()-1e-10)))
                stock += max(0, target-ref)
                ref = max(target, ref)
            old = mode
            segment = 0
            if t >= 62 and t >= f+7:
                v = (t-62)//56
                segment = max(1, v-6)
                if stock:
                    w = history[max(f, t-28):t]
                    x = np.array([np.log((w[-7:].sum()+.5)/7), np.log((w.sum()+.5)/len(w)),
                                  np.log1p(float(w[-1])), np.log1p(float(w[-7])),
                                  np.mean(w > 0), np.log(len(w))])
                    wd = (date(2018, 9, 20).weekday()+t) % 7
                    model, center, scale, _ = trees[v]
                    row = np.r_[(x-center)/scale, np.arange(1, 7) == wd].astype(np.float32)
                    mu = model.predict(row[None, :], num_threads=1)[0]
                    alpha = records[v]["fit"]["validation"]["alpha"]
                    tail = (nbinom.sf(stock-1, 1/alpha, 1/(1+alpha*mu)) if alpha
                            else poisson.sf(stock-1, mu))
                    mode = tail >= .01 if old else tail > .10
            n = int(q[j, t])
            a = offsets[j, t]
            ev = times[a:a+n], channels[a:a+n]
            f0 = f1 = extra = lost = moves = 0
            if n and stock:
                if mode:
                    quota = channel_quota(history, one, t, f, stock, weights)
                    f0, f1, extra, lost, moves = private(stock, quota, n, *ev, 300, keep)
                else:
                    f0, f1, extra, lost, moves = shared(stock, n, *ev, 300, np.empty(n, bool))
            done = f0+f1
            counts[segment] += [n, done, extra, lost, n-done-extra-lost, mode and stock > 0,
                                stock > 0, mode and not old, old and not mode, moves, 1]
            history[t], one[t] = done, f0
            stock -= done
            ref = max(0, ref-n)
    return counts


def run():
    assert __debug__
    report = read(HERE/"results.json")
    models = vintages()
    params, limits = build_lookup(models)
    trees, records = prepare_trees(models, limits)
    assert records == report["vintages"]
    q, first = panel()
    c = np.load(SOURCE/"channel1.npy", mmap_mode="r")
    expected = []
    for name, keep in (("move_last", 0), ("base", 1)):
        rows = summarize(np.load(CACHE/(name+".npy")), name)
        assert rows == report["scenarios"][name]["periods"]
        for label, methods in rows.items():
            for method in NAMES:
                expected.append([name, label, method, *map(str, methods[method].values())])
        # Include early, busy and newly introduced articles, always using the original IDs for seeding.
        for j in (int(np.argmin(first)), int(np.argmax(q.sum(axis=1))), int(np.argmax(first == 510))):
            sl = slice(j, j+3)
            inputs = q[sl], c[sl], first[sl], SEED+j, keep
            actual = batch(*inputs, params, limits, trees)[:, TREE]
            np.testing.assert_array_equal(actual, scalar(*inputs, trees, records))
        print(name, "scalar replay and baseline counters verified.", flush=True)
    with (HERE/"comparison.csv").open(encoding="utf-8-sig", newline="") as file:
        reader = csv.reader(file)
        assert next(reader) == ["scenario", "window", "method", *FIELDS, "gap_to_pooled_fulfilled"]
        assert list(reader) == expected
    print("Verified", len(expected), "CSV rows.")


if __name__ == "__main__":
    run()
