"""Read the repo simulator, run additional policies through Go overlays, write paired results."""
import csv
import json
import math
import os
from pathlib import Path
import statistics as stats
import subprocess
import sys
import tempfile

OUT = Path(__file__).resolve().parent
ROOT = Path(sys.argv[1]).resolve() if len(sys.argv) > 1 else Path.cwd()
API = ROOT / "apps/api"
SIM = API / "internal/modules/ai/allocsim"
START = int(sys.argv[2]) if len(sys.argv) > 2 else 1
RESULT = OUT if START == 1 else OUT / f"seeds-{START}-{START+29}"
RESULT.mkdir(exist_ok=True)

def simulation():
    with tempfile.TemporaryDirectory() as tmp:
        folder = Path(tmp)
        sim = SIM / "sim.go"
        tests = SIM / "sim_test.go"
        original = sim.read_text(encoding="utf-8")
        marker = "var out [channelCount]int\n\tswitch policy {"
        assert original.count(marker) == 1
        dispatch = '''var out [channelCount]int
    if policy == "mean7" || policy == "poisson7" {
        today := params.HistDays + now * step / 86400
        return probeQuotas(policy, coreStock, today, daily)
    }
    switch policy {'''
        (folder / "sim.go").write_text(original.replace(marker, dispatch) + (OUT / "policies.go.txt").read_text(encoding="utf-8"), encoding="utf-8")
        (folder / "sim_test.go").write_text(tests.read_text(encoding="utf-8") + (OUT / "probe_test.go.txt").read_text(encoding="utf-8").replace("Seeds(30)",f"SeedsFrom({START}, 30)"), encoding="utf-8")
        overlay = folder / "overlay.json"
        overlay.write_text(json.dumps({"Replace": {str(sim): str(folder/"sim.go"), str(tests): str(folder/"sim_test.go")}}), encoding="utf-8")
        run = subprocess.run(["go","test","-overlay",str(overlay),"-run","^TestFeasibilityGrid$","-parallel","4","-v","-count=1","./internal/modules/ai/allocsim"], cwd=API, text=True, capture_output=True)
        if run.returncode:
            print(run.stdout[-4000:], run.stderr[-4000:])
            raise SystemExit(run.returncode)
        rows = [line.split("PROBE,")[1].split(",") for line in run.stdout.splitlines() if "PROBE," in line]
    rows.sort(key=lambda r:(r[0],r[1],r[2],int(r[3]),r[4]))
    assert len(rows) == 24*30*3
    cols = "scenario stock latency seed method demand sold lost_while_stock oversold idle".split()
    with (RESULT/"paired_runs.csv").open("w", newline="") as f:
        w=csv.writer(f); w.writerow(cols); w.writerows(rows)
    by_key = {}
    for s,stock,lat,seed,method,*numbers in rows:
        by_key.setdefault((s,stock,lat),{}).setdefault(int(seed),{})[method] = tuple(map(int,numbers))
    with (RESULT/"paired_summary.csv").open("w",newline="") as f:
        w=csv.writer(f)
        w.writerow(["scenario","stock","latency","comparison","sold_diff","sold_low95","sold_high95","lost_diff","lost_low95","lost_high95","oversold_diff"])
        for key,seeds in sorted(by_key.items()):
            for challenger, ref in [("mean7","recency_weighted"),("poisson7","mean7"),("poisson7","recency_weighted")]:
                diffs = [[a[challenger][i]-a[ref][i] for a in seeds.values()] for i in (1,2,3)]
                values=[]
                for d in diffs[:2]:
                    m=stats.mean(d); margin=2.04523*stats.stdev(d)/math.sqrt(len(d))
                    values.extend([m,m-margin,m+margin])
                w.writerow([*key,challenger+" - "+ref,*[round(x,4) for x in values],round(stats.mean(diffs[2]),4)])
    print(f"{len(rows)} runs, {len(by_key)} cells, paired across 30 seeds")
if __name__ == "__main__":
    simulation()
