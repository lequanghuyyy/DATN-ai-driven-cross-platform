"""AI03-25: local study kit and descriptive paired analysis, never an inference service."""
import argparse
import csv
import hashlib
import json
import math
import random
import re
import uuid
from collections import Counter, defaultdict
from datetime import datetime, timedelta, timezone
from pathlib import Path

VERSION = "1.0.1"
SEED = 20261215
FIELDS = ["participant_id", "cell", "packet", "condition", "data_kind", "participant_group", "status", "start_utc", "end_utc", "network_wait_s", "clicks", "candidates_viewed", "corrections", "remaining_errors", "correct_verified"]
CELLS = {1: [("manual", "A"), ("ai03", "B")], 2: [("ai03", "B"), ("manual", "A")], 3: [("manual", "B"), ("ai03", "A")], 4: [("ai03", "A"), ("manual", "B")]}

def require(ok, message):
    if not ok:
        raise ValueError(message)

def sha(path):
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()

def write(path, value):
    Path(path).write_text(json.dumps(value, ensure_ascii=False, sort_keys=True, indent=2, allow_nan=False)+"\n", encoding="utf-8")

def csv_write(path, fields, rows):
    with Path(path).open("w", encoding="utf-8", newline="") as f:
        w = csv.DictWriter(f, fieldnames=fields, lineterminator="\n"); w.writeheader(); w.writerows(rows)

def quantile(values, q):
    if not values:
        return None
    v = sorted(values); x = (len(v)-1)*q; i = int(x)
    return v[i] + (v[min(i+1, len(v)-1)]-v[i])*(x-i)

def summary(values):
    return {"n": len(values), "median": quantile(values, .5), "q1": quantile(values, .25), "q3": quantile(values, .75), "iqr": quantile(values, .75)-quantile(values, .25) if values else None}

def prepare(out):
    out = Path(out); require(not out.exists() or not any(out.iterdir()), "use a new/empty output directory")
    out.mkdir(parents=True, exist_ok=True)
    kinds = ["exact", "aliases", "size_conflict", "color_conflict", "missing_size", "no_match", "duplicate_channel", "model_unavailable"]
    answers = []
    for packet, title, color in [("A", "Áo Sao", "NAVY"), ("B", "Áo Mây", "GREEN")]:
        rows, candidates = [], []
        for index, kind in enumerate(kinds, 1):
            base = str(uuid.uuid5(uuid.NAMESPACE_URL,f"authored-study25/{packet}/core/{index}"))
            candidates.append({"core_id": base,"sku":f"CORE-{packet}{index}","image":f"images/{packet}-{index}.svg", "name": f"{title} {index}", "size": "M", "color": color})
            if kind in {"size_conflict", "color_conflict"}:
                candidates.append({"core_id": base+"-ALT","sku":f"CORE-{packet}{index}-ALT","image":f"images/{packet}-{index}.svg", "name": f"{title} {index}", "size": "L" if kind == "size_conflict" else "M", "color": "GRAY" if kind == "color_conflict" else color})
            (out/"images").mkdir(exist_ok=True)
            shade_svg = "#183354" if packet == "A" else "#27634d"
            (out/f"images/{packet}-{index}.svg").write_text(f'<svg xmlns="http://www.w3.org/2000/svg" width="160" height="160"><rect width="160" height="160" fill="#eee"/><path d="M50 28 L72 20 L88 20 L110 28 L140 65 L119 84 L108 70 L108 140 L52 140 L52 70 L41 84 L20 65 Z" fill="{shade_svg}"/><circle cx="80" cy="85" r="{8+index}" fill="#eee"/></svg>',encoding="utf-8")
            for channel_index, channel in enumerate(["shopify", "woocommerce", "lazada", "tiki"] + (["woocommerce"] if kind == "duplicate_channel" else [])):
                ident = str(uuid.uuid5(uuid.NAMESPACE_URL,f"authored-study25/{packet}/listing/{index}/{channel_index}"))
                size = "L" if kind == "size_conflict" and channel_index == 3 else "M"
                if kind == "missing_size" and channel_index == 3: size = ""
                if kind == "no_match": size = "S"
                shade = "GRAY" if kind == "color_conflict" and channel_index == 3 else color
                sku = "" if (index+channel_index)%4 == 0 else f"CORE-{packet}{index}" if kind == "exact" else f"{packet}-{channel_index+1}-ALIAS-{index}"
                rows.append({"listing_id": ident, "channel": channel, "account": f"authored-{channel}", "title": f"{title} {index}", "sku": sku, "size": size, "color": shade, "pack": 1, "image":f"images/{packet}-{index}.svg", "synthetic": True})
                action, target = "match", base
                if kind in {"size_conflict", "color_conflict"} and channel_index == 3: target += "-ALT"
                if kind == "missing_size" and channel_index == 3: action, target = "verify", ""
                if kind == "no_match": action, target = "create", "NEW-"+packet
                if kind == "duplicate_channel" and channel_index == 4: action, target = "reconcile", ""
                if not sku and action != "reconcile": action, target = "verify", ""
                answers.append({"packet": packet, "listing_id": ident, "action": action, "target_id": target})
        write(out/f"packet-{packet}.json", {"version": VERSION, "restriction": "synthetic_authored_CC0", "packet": packet, "listings": rows, "core_candidates": candidates})
        csv_write(out/f"packet-{packet}.csv", list(rows[0]), rows)
    csv_write(out/"facilitator-key.csv", list(answers[0]), answers)
    csv_write(out/"answers-template.csv", ["packet", "listing_id", "action", "target_id"], [])
    csv_write(out/"observations-template.csv", FIELDS, [])
    schedule = [{"participant_id": f"P{i:03d}", "cell": (i-1)%4+1, "period_1": "/".join(CELLS[(i-1)%4+1][0]), "period_2": "/".join(CELLS[(i-1)%4+1][1])} for i in range(1, 17)]
    csv_write(out/"allocation.csv", list(schedule[0]), schedule)
    demo = []
    for person in range(1, 7):
        cell = (person-1)%4+1; at = datetime(2026, 12, 15, tzinfo=timezone.utc)
        for period, (condition, packet) in enumerate(CELLS[cell]):
            if person == 5 and period == 1: continue
            duration = 0 if person == 6 and condition == "manual" else 120 if condition == "manual" else 90
            row = dict(zip(FIELDS, [f"S{person:03d}", cell, packet, condition, "synthetic", "synthetic_actor", "complete", at.isoformat(), (at+timedelta(seconds=duration)).isoformat(), 0 if duration == 0 else 10, 20, 10, 1, 0, "true"]))
            demo.append(row); at += timedelta(minutes=10)
    csv_write(out/"synthetic-observations.csv", FIELDS, demo)
    signature = {}
    for packet in "AB":
        data = json.loads((out/f"packet-{packet}.json").read_text(encoding="utf-8"))
        signature[packet] = {"rows": len(data["listings"]), "cases": {kind: 5 if kind == "duplicate_channel" else 4 for kind in kinds}, "channels": dict(Counter(r["channel"] for r in data["listings"])), "missing_sku": sum(not r["sku"] for r in data["listings"])}
    require(signature["A"] == signature["B"], "non-equivalent packets")
    write(out/"kit-manifest.json", {"version": VERSION, "restriction": "synthetic_authored_CC0", "equivalence": signature, "files": {p.relative_to(out).as_posix(): sha(p) for p in sorted(out.rglob("*")) if p.is_file()}})
    return signature

def grade(key_path, answer_path, packet):
    def load(path):
        with Path(path).open(encoding="utf-8-sig", newline="") as f: return list(csv.DictReader(f))
    gold = {r["listing_id"]: r for r in load(key_path) if r["packet"] == packet}
    require(gold and packet in {"A", "B"}, "unknown packet")
    rows = load(answer_path); require(all(r["packet"] == packet for r in rows), "mixed answer packet")
    require(len({r["listing_id"] for r in rows}) == len(rows), "duplicate answer")
    require(all(r["listing_id"] in gold for r in rows), "unknown listing answer")
    answers = {r["listing_id"]: r for r in rows}
    errors = [k for k, g in gold.items() if k not in answers or any(answers[k][f] != g[f] for f in ("action", "target_id"))]
    return {"packet": packet, "remaining_errors": len(errors), "incorrect_listing_ids": errors, "correct_verified": not errors, "human_timing": "NOT_MEASURED_BY_GRADER"}

def rq1(path):
    with Path(path).open(encoding="utf-8-sig", newline="") as f:
        reader = csv.DictReader(f); require(reader.fieldnames == FIELDS, "unexpected observation columns"); rows = list(reader)
    if not rows: return {"version":VERSION,"status": "NOT_RUN", "human_participants": 0, "paired_participants": 0}
    require(len({r["data_kind"] for r in rows}) == 1 and rows[0]["data_kind"] in {"human", "synthetic"}, "separate human and synthetic data")
    people = defaultdict(dict); all_values = defaultdict(list); completion = Counter()
    attempted_values = defaultdict(list); outcome_counts = defaultdict(Counter)
    for r in rows:
        pid = r["participant_id"]; require(re.fullmatch(r"[PS][0-9]{3,6}", pid) is not None, "use anonymous participant ID")
        require(r["participant_group"] in {"team_member","external_volunteer","external_seller","synthetic_actor"}, "unknown participant group")
        require((r["data_kind"]=="synthetic") == (r["participant_group"]=="synthetic_actor"), "source/group mismatch")
        condition = r["condition"]; cell = int(r["cell"])
        require(cell in CELLS and (condition, r["packet"]) in CELLS[cell], "assignment mismatch")
        require(condition not in people[pid], "duplicate participant condition")
        for f in ["clicks", "candidates_viewed", "corrections", "remaining_errors"]:
            require(str(int(r[f])) == r[f] and int(r[f]) >= 0, "invalid count")
        require(r["status"] in {"complete", "timeout", "aborted"} and r["correct_verified"] in {"true", "false"}, "invalid outcome")
        complete = r["status"] == "complete" and r["correct_verified"] == "true" and int(r["remaining_errors"]) == 0
        if r["status"] == "complete": require(complete, "completion requires verified correct answer")
        start = end = None
        wall = wait = None
        if r["start_utc"] and r["end_utc"] and r["network_wait_s"]:
            start, end = (datetime.fromisoformat(r[f].replace("Z", "+00:00")) for f in ["start_utc", "end_utc"])
            require(start.tzinfo is not None and end.tzinfo is not None, "timezone required")
            wall = (end-start).total_seconds(); wait = float(r["network_wait_s"])
            require(math.isfinite(wait) and 0 <= wait <= wall, "invalid wait or duration")
        v = {"wall_s": wall, "network_wait_s": wait, "active_s": wall-wait if wall is not None else None, **{f: int(r[f]) for f in ["clicks", "candidates_viewed", "corrections", "remaining_errors"]}}
        people[pid][condition] = (r, complete, v, start, end)
        completion[condition+"_attempted"] += 1; completion[condition+"_correct"] += complete
        outcome_counts[condition][r["status"]] += 1
        for f,x in v.items():
            if x is not None: attempted_values[condition+"/"+f].append(x)
        if complete:
            for f, x in v.items():
                if x is not None: all_values[condition+"/"+f].append(x)
    excluded = Counter(); savings = []; minutes_saved=[]; paired = 0; paired_values = defaultdict(list)
    for pid, conditions in people.items():
        if len(conditions) != 2: excluded["missing_condition"] += 1; continue
        m, a = conditions["manual"], conditions["ai03"]
        require(m[0]["cell"] == a[0]["cell"] and m[0]["participant_group"] == a[0]["participant_group"], "inconsistent participant assignment")
        if m[2]["active_s"] is None or a[2]["active_s"] is None: excluded["missing_timing"] += 1; continue
        ordered = [conditions[c] for c, p in CELLS[int(m[0]["cell"])]]
        require(ordered[1][3] >= ordered[0][4], "order/overlap mismatch")
        if not (m[1] and a[1]): excluded["incomplete_pair"] += 1; continue
        if m[2]["active_s"] == 0: excluded["zero_manual_denominator"] += 1; continue
        for condition, value in [("manual",m),("ai03",a)]:
            for f,x in value[2].items(): paired_values[condition+"/"+f].append(x)
        minutes_saved.append((m[2]["active_s"]-a[2]["active_s"])/60)
        paired += 1; savings.append(100*(m[2]["active_s"]-a[2]["active_s"])/m[2]["active_s"])
    return {"version":VERSION,"metrics_all_attempts":{c+"/"+f:summary(attempted_values[c+"/"+f]) for c in ["manual","ai03"] for f in ["wall_s","network_wait_s","active_s","clicks","candidates_viewed","corrections","remaining_errors"]},"attempt_outcomes":{c:{state:outcome_counts[c][state] for state in ["complete","timeout","aborted"]} for c in ["manual","ai03"]},"status": "SYNTHETIC_DEMONSTRATION_ONLY" if rows[0]["data_kind"] == "synthetic" else "HUMAN_DESCRIPTIVE", "human_participants": len(people) if rows[0]["data_kind"] == "human" else 0, "participants": len(people), "paired_participants": paired, "excluded_pairs": dict(excluded), "completion": {c: {"attempted": completion[c+"_attempted"], "correct": completion[c+"_correct"], "assigned":len(people),"rate": completion[c+"_correct"]/len(people),"attempt_completion_rate":completion[c+"_correct"]/completion[c+"_attempted"] if completion[c+"_attempted"] else None} for c in ["manual", "ai03"]}, "metrics_correct_attempts": {k: summary(v) for k, v in all_values.items()}, "metrics_paired_complete":{k:summary(v) for k,v in paired_values.items()},"paired_active_minutes_saved":summary(minutes_saved),"paired_active_savings_percent": summary(savings), "team_only": all(r["participant_group"] == "team_member" for r in rows), "conclusion": "No population or causal conclusion; synthetic times are not participant measurements."}

def main():
    p = argparse.ArgumentParser(description=__doc__); sub = p.add_subparsers(dest="command", required=True)
    a = sub.add_parser("prepare"); a.add_argument("--out", type=Path, required=True)
    a = sub.add_parser("rq1"); a.add_argument("--observations", type=Path, required=True); a.add_argument("--out", type=Path, required=True)
    a = sub.add_parser("grade"); a.add_argument("--key", type=Path, required=True); a.add_argument("--answers", type=Path, required=True); a.add_argument("--packet", choices=["A", "B"], required=True)
    args = p.parse_args()
    if args.command == "prepare": result = prepare(args.out)
    elif args.command == "grade": result = grade(args.key, args.answers, args.packet)
    else:
        require(args.out.resolve() != args.observations.resolve(), "output overlaps input"); result = rq1(args.observations); write(args.out, result)
    print(json.dumps(result, ensure_ascii=False, allow_nan=False))

if __name__ == "__main__": main()
