import csv, json, platform, math, statistics, sys
from pathlib import Path
from collections import defaultdict
root=Path(__file__).resolve().parent
rows=[]
for s in (root,root/"seeds-101-130"):
    rows.extend(csv.DictReader((s/"paired_runs.csv").open()))
data=defaultdict(lambda:defaultdict(dict))
for r in rows:
    data[(r["scenario"],r["stock"],r["latency"])][int(r["seed"])][r["method"]]=r
methods=["recency_weighted","mean7","poisson7"]
stats=["sold","lost_while_stock","oversold"]
summary=[]
for (scenario,stock,latency),seeds in sorted(data.items()):
    assert len(seeds)==60
    row=dict(scenario=scenario,stock=stock,latency=latency,n=60)
    for metric in stats:
        for method in methods:
            row[f"{metric}_{method}"]=round(statistics.mean(int(d[method][metric]) for d in seeds.values()),4)
        for challenger,ref in [(methods[2],methods[0]),(methods[2],methods[1]),(methods[1],methods[0])]:
            v=[int(d[challenger][metric])-int(d[ref][metric]) for d in seeds.values()]
            delta=statistics.mean(v)
            half=2.001*statistics.stdev(v)/math.sqrt(len(v))
            key=f"{metric}_{challenger}_minus_{ref}"
            for name,value in [(key,delta),(key+"_low95",delta-half),(key+"_high95",delta+half)]:
                row[name]=round(value,4)
    summary.append(row)
with (root/"combined_summary.csv").open("w",newline="") as f:
    w=csv.DictWriter(f,fieldnames=summary[0].keys())
    w.writeheader(); w.writerows(summary)
totals={m:{"runs":sum(r["method"]==m for r in rows),"oversold_units":sum(int(r["oversold"]) for r in rows if r["method"]==m),"accepted_units":sum(int(r["sold"])+int(r["oversold"]) for r in rows if r["method"]==m), "runs_with_overselling":sum(int(r["oversold"])>0 for r in rows if r["method"]==m)} for m in methods}
print(json.dumps(totals,indent=2))
(root/"sim_totals.json").write_text(json.dumps(totals,indent=2),encoding="utf-8")
