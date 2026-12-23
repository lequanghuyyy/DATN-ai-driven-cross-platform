"""Build a test-only Go bridge against the pinned production sources, never patch them."""
import json
import os
from pathlib import Path
import struct
import subprocess
import sys

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[4]
API = ROOT/"apps/api"
AI = API/"internal/modules/ai"
WORK = ROOT/"apps/ai/results/hm_all/stock_mode_go"
EXE = WORK/"advice.test.exe"
REV = "180ca63cee082b89f23b29eb048a04221c178e99"
sys.path.insert(0, str(HERE.parent/"simulation_four"))
os.environ["NUMBA_NUM_THREADS"] = "4"


def build():
    WORK.mkdir(exist_ok=True, parents=True)
    files = ("stock_mode.go", "stock_mode_test.go", "sku_transfer.go", "stock_mode_service.go",
             "stock_mode_service_test.go", "testdata/stock_mode_golden.json")
    for name in files:
        path = AI/name
        ref = subprocess.check_output(["git", "show", REV+":"+path.relative_to(ROOT).as_posix()], cwd=ROOT)
        assert path.read_bytes().replace(b"\r\n", b"\n") == ref.replace(b"\r\n", b"\n")
    mapping = {str(AI/"hm_bridge_test.go"): str(HERE/"bridge_test.go")}
    overlay = WORK/"overlay.json"
    overlay.write_text(json.dumps({"Replace": mapping}), encoding="utf-8")
    subprocess.run(["go","test","-mod=readonly","-p","2","-overlay",str(overlay),"-c",
                    "-o",str(EXE),"./internal/modules/ai"], cwd=API, check=True)
    subprocess.run([str(EXE), "-test.v", "-test.run",
                    "^Test(StockMode|DemandTail|SplitQuota|HMServiceParity)"], cwd=AI, check=True)
    count = len(json.loads((AI/files[-1]).read_text())["cases"])
    assert count == 369
    print("Golden cases:", count, flush=True)


class Bridge:
    def __enter__(self):
        self.proc = subprocess.Popen([str(EXE), "-test.run=^TestHMBridge$", "-test.timeout=0"],
                                     cwd=AI, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                                     env=dict(os.environ, HM_PIPE="1", GOMAXPROCS="4", GOMEMLIMIT="140MiB"))
        return self

    def predict(self, rows):
        import numpy as np
        n = len(rows)
        if n == 0:
            return np.empty(0, np.uint16)
        assert rows.shape == (n, 68) and rows.dtype == np.uint16 and rows.flags.c_contiguous
        self.proc.stdin.write(struct.pack("<I", n))
        self.proc.stdin.write(memoryview(rows).cast("B"))
        self.proc.stdin.flush()
        raw = self.proc.stdout.read(2*n)
        if len(raw) != 2*n:
            raise RuntimeError("Go bridge terminated")
        return np.frombuffer(raw, dtype="<u2")

    def __exit__(self, *args):
        self.proc.stdin.close()
        tail = self.proc.stdout.read()
        if self.proc.wait() != 0 or tail.strip() != b"PASS":
            raise RuntimeError(tail)


if __name__ == "__main__":
    build()
