"""Input for the replay with the shop counter (docs/ai/stock-mode/counter/PROTOCOL.md).

    python prepare_counter.py <daily_article_channel.parquet> <output directory>

Rebuilds the same 8,505-SKU panel as prepare.py straight from H&M's daily sales per article and sales channel, so it
does not need the arrays in apps/ai/results. The output stays local: H&M's data may not be redistributed.
"""
from hashlib import sha256
from pathlib import Path
import json
import sys

import numpy as np
import pandas as pd

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "apps/ai"))
MODEL = ROOT / "apps/ai/models/sku24h_lgbm_hm.txt"
MODEL_SHA = "730fc26c9c1357ed34653c1a870802236ccae3e551b0830ac37f9b4507c23e10"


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


def panel(path):
    d = pd.read_parquet(path)
    end = pd.Timestamp("2020-09-22")
    d["day"] = (pd.to_datetime(d.t_dat) - end).dt.days + 139
    d = d[d.day.between(0, 139)]
    ids = np.sort(d.article_id.unique())
    row = pd.Series(np.arange(len(ids)), index=ids)
    y = np.zeros((len(ids), 140, 2), np.int64)
    np.add.at(y, (row[d.article_id].to_numpy(), d.day.to_numpy(), d.sales_channel_id.to_numpy().astype(int) - 1), d.units.to_numpy())
    first = y[:, :56]
    keep = (first.sum((1, 2)) / 56 >= .2) & (first[:, :, 0].sum(1) >= 3) & (first[:, :, 1].sum(1) >= 3)
    ids, y = ids[keep].astype(np.int64), y[keep, -112:]
    groups = ids // 1000
    # The published evaluation's panel, to the unit.
    assert len(ids) == 8505 and len(set(groups)) == 4637
    assert y[:, -56:].sum((0, 1)).tolist() == [320214, 511523]
    assert (y[:, -56:].sum((1, 2)) == 0).sum() == 274 and y.sum(2).max() < 65536
    return ids, groups, y


def main():
    source, out = Path(sys.argv[1]), Path(sys.argv[2])
    out.mkdir(parents=True, exist_ok=True)
    from forecast.sku24h.features import GBM_COLUMNS, gbm_features
    from forecast.sku24h.lgbm import LgbmModel
    assert sha256(MODEL.read_bytes()).hexdigest() == MODEL_SHA
    model = LgbmModel.load(MODEL)
    save = lambda name, v: (out / name).write_text(json.dumps(v, separators=(",", ":"), allow_nan=False), encoding="utf8")
    save("forest.json", [flatten(t) for t in model.booster.dump_model()["tree_info"]])
    ids, groups, y = panel(source)
    data = {}
    for i, g, days in zip(ids, groups, y):
        data.setdefault(int(g), []).append(dict(ID=int(i), Y=days.tolist()))
    order = sorted(data, key=lambda g: sha256(f"octoflow-v1-{g}".encode()).digest())
    save("panel.json", [dict(Group=g, Items=data[g]) for g in order])
    rng = np.random.default_rng(20261227)
    # The model sees totals and online-only histories in this replay, so both are checked.
    windows = np.vstack((y[:700, :28].sum(2), y[:700, :28, 1], rng.poisson(rng.uniform(.1, 65, (600, 1)), (600, 28))))
    mu = model.predict([[gbm_features(w, i % 7)[k] for k in GBM_COLUMNS] for i, w in enumerate(windows)])
    save("reference.json", [dict(X=w.tolist(), Weekday=i % 7, Mu=float(mu[i])) for i, w in enumerate(windows)])
    print("panel", len(ids), "SKU,", len(order), "groups ->", out)


if __name__ == "__main__":
    main()
