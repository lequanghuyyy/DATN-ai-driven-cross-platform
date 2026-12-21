"""Lock 24 existing boosters, then extend 7/22/27 columns over eight prior folds."""
import os
from pathlib import Path
import subprocess
import sys

HERE = Path(__file__).resolve().parent
BASE = HERE.parent
sys.path[:0] = [str(BASE/p) for p in ("feature_ablation","stock_mode_go","simulation_four")]
import backend
import train_grid as grid
from extend import SOURCE, panel, np, digest, read, write, vintages, verify_inputs, model_path

OLD = grid.WORK
WORK = OLD.parent/"feature_stock_mode"
grid.WORK = WORK
backend.WORK = WORK
backend.EXE = WORK/"features.test.exe"
os.environ["NUMBA_CACHE_DIR"] = str(WORK/"jit")
WIDTHS = (7,12,22,27)
REF = read(BASE/"stock_mode_go/results.json")
PREVIOUS = read(BASE/"feature_ablation/results.json")


def resolve(fold, width):
    i = fold["fold"]
    if i < 4:
        return OLD/f"f{i}-{width}.txt"
    if width == 12:
        return model_path(fold)
    return grid.path(fold,width)


def checked(fold,width):
    i = fold["fold"]
    p = resolve(fold,width)
    record = read(p.with_suffix(".json"))
    assert record["model_sha256"] == digest(p)
    assert record["fold"] == i and record.get("width",12) == width
    for key in ("train","validation"):
        assert record["groups"][key]["rows"] == fold[key][2]
    if i < 4:
        assert record == PREVIOUS["folds"][3-i]["models"][str(width)]
    if width == 12:
        ref = REF["models"][11-i]
        assert (i,record["model_sha256"],record["validation"]["alpha"],fold["test"]) == (
            ref["fold"],ref["sha256"],ref["alpha"],ref["test"])
    return record


def verify():
    verify_inputs()
    assert REF["matrix_sha256"] == PREVIOUS["matrix_sha256"]
    assert REF["channel1_sha256"] == digest(SOURCE/"channel1.npy")
    assert REF["backend"] == backend.REV
    assert PREVIOUS["params"] == grid.fit.PARAMS
    assert PREVIOUS["columns"] == {str(k):v for k,v in grid.COLUMNS.items()}
    for f in vintages():
        for w in (WIDTHS if f["fold"] < 4 else (12,)):
            checked(f,w)
    print("24 archived boosters and all splits matched.",flush=True)


def train():
    assert __debug__
    WORK.mkdir(exist_ok=True,parents=True)
    verify()
    for j,f in enumerate(vintages()[:8]):
        for w in (7,22,27):
            p = resolve(f,w)
            if p.exists() and p.with_suffix(".json").exists():
                checked(f,w)
                continue
            print("START",j+1,w,f["test"],flush=True)
            base = grid.prepared(f,12 if w == 7 else 22)
            tasks = ["fit"] if (base/"ready.json").exists() else ["prepare","fit"]
            for task in tasks:
                subprocess.run([sys.executable,"-B","-u",__file__,task,str(j),str(w)],check=True)
            checked(f,w)


if __name__ == "__main__":
    if len(sys.argv) == 1:
        train()
    else:
        j,width = map(int,sys.argv[2:])
        assert 0 <= j < 8 and width in (7,22,27)
        fold = vintages()[j]
        if sys.argv[1] == "fit":
            grid.fit_one(fold,width)
        elif width == 7:
            grid.make_basic(fold)
        else:
            from extended import prepare
            prepare(fold)
