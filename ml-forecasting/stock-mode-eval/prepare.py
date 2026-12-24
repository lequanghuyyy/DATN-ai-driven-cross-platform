"""Freeze input and generate independent reference cases. Run from repo root."""
from pathlib import Path
from hashlib import sha256
import json
import sys

import numpy as np

ROOT = Path(__file__).resolve().parents[2]
AI = ROOT / "apps/ai"
HM = AI / "results/hm_all"
OUT = HM / "stock-eval-v1"
MODEL = AI / "models/sku24h_lgbm_hm.txt"
sys.path[:0] = [str(AI), str(ROOT / "ml-forecasting/ai02")]


def save(path, data):
    path.write_text(json.dumps(data, separators=(",", ":"), allow_nan=False), encoding="utf8")


def flatten(tree):
    rows = []

    def visit(t):
        i = len(rows)
        rows.append(None)
        if "leaf_value" in t:
            rows[i] = dict(Feature=-1, Value=t["leaf_value"])
        else:
            assert t["decision_type"] == "<=" and t["missing_type"] != "Zero"
            rows[i] = dict(Feature=t["split_feature"], Value=t["threshold"],
                           Left=visit(t["left_child"]), Right=visit(t["right_child"]))
        return i

    visit(tree["tree_structure"])
    return rows


def event_checks(rng):
    from may_ai02 import day_engine
    cases = []
    for i in range(1200):
        n = int(rng.integers(1, 55))
        mode, delay = i % 3, [0, 30, 300, 3600][(i // 3) % 4]
        down = int(rng.integers(-1, 2))
        stock = int(rng.integers(1, 20))
        a = int(rng.integers(0, stock + 1))
        v = np.array([a, stock-a] if mode else [stock]*2, np.int64)
        w = rng.dirichlet([2, 2])
        times = np.sort(rng.random(n) * 18000)
        ch = rng.integers(0, 2, n, dtype=np.int64)
        st = np.zeros(12, np.int64)
        st[:3] = stock, stock, int(mode > 0)
        pp = np.zeros(17)
        pp[1] = int(mode == 2)
        day_engine(times, ch, np.arange(n, dtype=np.int64), n, st, v.copy(), v.copy(), v.copy(),
                   np.empty(2), np.zeros(2, bool), np.empty(2048),
                   *[np.empty(2048, np.int64) for _ in range(4)], w, 2, delay/2, delay/2, pp,
                   down >= 0, down, 3600., 14400., 0., 0., 0.)
        cases.append(dict(Mode=mode, Delay=delay, Down=down, Stock=stock, V=v.tolist(), W=w.tolist(),
                          Times=times.tolist(), Channels=ch.tolist(), Want=st[3:10].tolist()))
    return cases


def main():
    from forecast.sku24h.features import gbm_features, GBM_COLUMNS
    from forecast.sku24h.lgbm import LgbmModel
    OUT.mkdir(exist_ok=True)
    model = LgbmModel.load(MODEL)
    assert sha256(MODEL.read_bytes()).hexdigest() == "730fc26c9c1357ed34653c1a870802236ccae3e551b0830ac37f9b4507c23e10"
    trees = [flatten(t) for t in model.booster.dump_model()["tree_info"]]
    assert len(trees) == 240
    save(OUT / "forest.json", trees)
    q, a, b = [np.load(HM / (k + ".npy"), mmap_mode="r") for k in ("q", "channel1", "channel2")]
    z = np.load(HM / "meta.npz")
    sl = slice(-140, -84)
    mask = (q[:, sl].sum(1)/56 >= .2) & (a[:, sl].sum(1) >= 3) & (b[:, sl].sum(1) >= 3)
    ids, groups = z["ids"][mask], z["groups"][mask]
    panel = np.stack((a[mask, -112:], b[mask, -112:]), axis=-1)
    assert np.array_equal(panel.sum(2), q[mask, -112:])
    assert panel.sum(2).max() < 65536
    assert len(ids) == 8505 and len(set(groups)) == 4637
    assert panel[:, -56:].sum((0, 1)).tolist() == [320214, 511523]
    assert (panel[:, -56:].sum((1, 2)) == 0).sum() == 274
    data = {}
    for sku, group, y in zip(ids, groups, panel):
        data.setdefault(int(group), []).append(dict(ID=int(sku), Y=y.tolist()))
    ordered = sorted(data, key=lambda g: sha256(f"octoflow-v1-{g}".encode()).digest())
    save(OUT / "panel.json", [dict(Group=g, Items=data[g]) for g in ordered])
    rng = np.random.default_rng(20261224)
    windows = np.vstack((panel[:1024, :28].sum(2), rng.poisson(rng.uniform(.1, 65, (1024, 1)), (1024, 28))))
    x = [[f[k] for k in GBM_COLUMNS] for i, row in enumerate(windows)
         for f in [gbm_features(row, i % 7)]]
    mu = model.predict(x)
    save(OUT / "reference.json", [dict(X=row.tolist(), Weekday=i % 7, Mu=float(mu[i]))
                                  for i, row in enumerate(windows)])
    save(OUT / "events.json", event_checks(rng))
    print("Prepared panel, forest, Python references in", OUT)


if __name__ == "__main__":
    main()
