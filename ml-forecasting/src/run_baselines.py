"""Dự báo của baseline (MA91, SES, TSB) cho mọi dataset/fold. alpha SES và (alpha, beta) TSB chọn trên VALIDATION của fold đó."""
from __future__ import annotations

import json
import sys

import numpy as np

from baselines import ses_levels, tsb_levels
from exp_common import JOBS, ROOT, H, load, metrics, save_pred, split, table_for


def run(ds, fold, train_stride):
    data = load(ds)
    sp = split(data.D, fold, train_stride)
    origins = sp["train"] + sp["val"] + sp["test"] + sp["refit"]
    tab = table_for(data, origins, f"f{fold}")
    va = tab[tab.t.isin(sp["val"])].reset_index(drop=True)
    te = tab[tab.t.isin(sp["test"])].reset_index(drop=True)

    def lvl(df, fn):
        return fn[df.t.to_numpy(), df.sku_idx.to_numpy()] * H

    best_a = min((0.02, 0.05, 0.1, 0.2), key=lambda a: metrics(va.y, lvl(va, ses_levels(data.Q, data.first, a)))["wape"])
    cand = [(al, be) for al in (0.05, 0.1, 0.2) for be in (0.02, 0.05, 0.1)]
    best_t = min(cand, key=lambda ab: metrics(va.y, lvl(va, tsb_levels(data.Q, data.first, *ab)))["wape"])
    ses = ses_levels(data.Q, data.first, best_a)
    tsb = tsb_levels(data.Q, data.first, *best_t)
    for part, name in ((va, "val"), (te, "test")):
        part["f_ma91"] = part["s91"] / 13.0
        part["f_ses"] = lvl(part, ses)
        part["f_tsb"] = lvl(part, tsb)
        save_pred(f"base_{name}", ds, fold, part, ["y", "s91", "f_ma91", "f_ses", "f_tsb"])
    info = {"ses_alpha": best_a, "tsb": best_t, "val": {k: metrics(va.y, va[k]) for k in ("f_ma91", "f_ses", "f_tsb")},
            "test": {k: metrics(te.y, te[k]) for k in ("f_ma91", "f_ses", "f_tsb")}, "rows": [len(va), len(te)]}
    (ROOT / "results").mkdir(exist_ok=True)
    (ROOT / f"results/v2_base_{ds}_f{fold}.json").write_text(json.dumps(info, indent=2))
    print(ds, fold, "alpha", best_a, "tsb", best_t, "rows", info["rows"])
    for k, v in info["test"].items():
        print("  test", k, {a: round(b, 3) for a, b in v.items() if a != "n"})


if __name__ == "__main__":
    for ds, fold, stride in JOBS:
        run(ds, fold, stride)
