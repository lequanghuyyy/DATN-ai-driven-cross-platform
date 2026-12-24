"""Create immutable run directories. Changing code or data invalidates a run."""
from itertools import product
import hashlib
import json
import platform
import subprocess
import sys
from importlib.metadata import version

from prepare import ROOT, HM, OUT, MODEL, save

ARMS = "S0 S1 S2 R1 R2 R3 M0 M1 G0 G1 V GT MT R5pct R2unit R3unit R2G R3G".split()
DOC = ROOT / "docs/ai/stock-mode/evaluation"
ENGINE = ROOT / "apps/api/cmd/stockeval"
RULES = ROOT / "apps/api/internal/modules/ai"


def digest(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def config(pilot):
    grid = product([11] if pilot else range(11, 15), [1] if pilot else range(3),
                   [False] if pilot else [False, True], [300, 3600] if pilot else [30, 300, 3600, -1])
    return dict(Days=28 if pilot else 56, Offset=0 if pilot else 28, Groups=128 if pilot else 4637,
                Conditions=[dict(Seed=s, Level=l, Delay=max(30, d), Burst=b, Outage=d < 0) for s, l, b, d in grid],
                Arms=ARMS, start="2020-07-01" if pilot else "2020-07-29", k=5, alpha=0.24253659839174654,
                primary_r=3, sensitivity=[1, 10, 30], bootstrap=dict(seed=20261224, draws=9999),
                primary=["G1-"+x for x in ["G0", "M1", "R1", "R2", "R3", "S2"]],
                transfer=["GT-S2", "GT-MT"], descriptive=["G1-V", "G1-S0", "G1-S1", "M1-M0", "G0-M0",
                "interaction", "G1-R5pct", "G1-R2unit", "G1-R3unit", "G1-R2G", "G1-R3G"],
                fields="request delivered over blocked empty writes moves units wait_ms waiting split_days changes eligible flipped zero_reserve stocked receipts closing missing".split())


def freeze(name):
    pilot = name == "pilot"
    cfg = config(pilot)
    run = OUT / name
    run.mkdir(exist_ok=True)
    if (run/"config.json").exists():
        assert json.loads((run/"config.json").read_text()) == cfg, "run id already used"
    save(run/"config.json", cfg)
    if pilot:
        return
    paths = [MODEL, MODEL.with_suffix(".json"), DOC / "PROTOCOL.md", ROOT/"ml-forecasting/ai02/may_ai02.py",
             ROOT/"docs/ai/forecast/hm_full/model22_significance/inference.py",
             *[ROOT/f"ml-forecasting/{p}/out/ket_qua_test.json" for p in ("ai01", "ai02")],
             *[HM / p for p in ("q.npy", "channel1.npy", "channel2.npy", "meta.npz")],
             *[OUT / p for p in ("forest.json", "panel.json", "reference.json", "events.json")],
             *[ENGINE / p for p in ("events.go", "main.go", "model.go", "policy.go")],
             *[RULES / p for p in ("stock_mode.go", "stock_split.go", "stock_mode_service.go", "exposure.go", "allocation.go", "buffer.go")],
             *[ROOT / "ml-forecasting/stock-mode-eval" / p for p in ("prepare.py", "freeze.py")]]
    hashes = {p.relative_to(ROOT).as_posix(): digest(p) for p in paths}
    hashes["config.json"] = digest(run / "config.json")
    if (run / "lock.json").exists():
        assert json.loads((run/"lock.json").read_text())["sha256"] == hashes, "frozen inputs changed"
        return
    assert not list(run.glob("*.gz"))
    cmd = lambda *args: subprocess.check_output(args, cwd=ROOT/"apps/api", text=True).strip()
    lock = dict(run=name, base=cmd("git", "rev-parse", "HEAD"), go=cmd("go", "version"),
                python=platform.python_version(), packages={k: version(k) for k in ["numpy", "lightgbm", "numba"]},
                sha256=hashes)
    for path in [run/"lock.json", DOC/"lock.json"]:
        path.write_text(json.dumps(lock, indent=2)+"\n", encoding="utf8")
    (DOC/"config.json").write_bytes((run/"config.json").read_bytes())


if __name__ == "__main__":
    freeze(sys.argv[1])
