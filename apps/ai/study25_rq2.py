"""Read frozen task06 artifacts only; emit aggregate RQ2 diagnostics, never refit."""
import argparse
import json
import math
import random
from collections import defaultdict
from pathlib import Path
from study25 import SEED, require, sha, write, quantile

PRED_SHA = "f42f50c10cf967a3885cd08adbac7d594a4b66ecc1556889a988664f4a2cf77f"
PROTOCOL_SHA = "52b1204a14e0483592a6fb4f9d614611b657fc0f93c9309a73ae6fc6aac4fa2a"
RESULT_SHA = "079310b8dd095c40846953e9fc9e8620d263fd634d00423d1bbd14b2fa6492f3"
DATA_SHA = "e0bbf41022ac806806575fbe372a0444a5d13998fb0e2a843f5e7c0e5b08dfcd"

def interval(values):
    return [quantile(values, .025), quantile(values, .975)]

def precision_bootstrap(endpoints,repetitions=1000):
    """A cluster interval needs at least two independent family/image units."""
    components = sorted({f for edges in endpoints.values() for a,b,c in edges for f in [a,b]})
    if len(components)<2:
        return {"paired_family_image_component_95":[None,None],"components":len(components),"valid_bootstrap_samples":0,"ci_status":"NOT_ESTABLISHED","ci_reason":"INSUFFICIENT_COMPONENTS"}
    rng = random.Random(SEED); deltas=[]
    for _ in range(repetitions if components else 0):
        weights = {f:0 for f in components}
        for f in rng.choices(components,k=len(components)): weights[f]+=1
        ps=[]
        for m in ["M2b","M3b"]:
            num=den=0
            for a,b,correct in endpoints[m]:
                w=weights[a] if a==b else weights[a]*weights[b]
                if correct is not None: den+=w;num+=w*(correct is True)
            ps.append(num/den if den else None)
        if all(p is not None for p in ps): deltas.append(ps[1]-ps[0])
    return {"paired_family_image_component_95":interval(deltas),"components":len(components),"valid_bootstrap_samples":len(deltas),"ci_status":"ESTIMATED" if deltas else "NOT_ESTABLISHED","ci_reason":"" if deltas else "NO_RESOLVED_BOOTSTRAP_SAMPLES"}

def analyze(dataset, predictions, report_path, protocol_path, trusted_results, repetitions=1000):
    require(sha(predictions) == PRED_SHA and sha(protocol_path) == PROTOCOL_SHA and sha(trusted_results) == RESULT_SHA, "frozen06 anchor mismatch")
    report = json.loads(Path(report_path).read_text(encoding="utf-8")); trusted = json.loads(Path(trusted_results).read_text(encoding="utf-8"))
    require(set(report) == set(trusted)-{"sealed_protocol_file_sha256","adoption","performance"} and all(report[k] == trusted[k] for k in report), "evaluation report differs from accepted task06 results")
    require(report["split"] == "test" and report["protocol_sha256"] == PROTOCOL_SHA and report["dataset_logical_sha256"] == DATA_SHA and not report["high_enabled"], "split/lineage/high mismatch")
    # Validate serialized dataset bytes without ever exporting source rows/images.
    dataset = Path(dataset)
    from sku_matching.artifacts import load_bundle
    validated = load_bundle(dataset)
    manifest = validated["manifest"]
    require(manifest["logical_sha256"] == DATA_SHA, "dataset identity mismatch")
    for name, digest in manifest["file_sha256"].items():
        require(Path(name).name == name and sha(dataset/name) == digest, "dataset byte mismatch")
    load = lambda name: [json.loads(line) for line in (dataset/name).read_text(encoding="utf-8").splitlines() if line]
    truth = {r["listing_id"]: r for r in load("group_truth.jsonl")}; records = {r["listing_id"]: r for r in load("listings.jsonl")}
    parent = {r["family_id"]: r["family_id"] for r in truth.values()}
    def root(k):
        while parent[k] != k: k = parent[k]
        return k
    shared = {}
    for a in load("images.jsonl"):
        families = {truth[k]["family_id"] for k,r in records.items() if a["asset_id"] in r["image_refs"]}
        for f in sorted(families):
            for kind in ["byte_sha256", "pixel_sha256"]:
                key = kind, a[kind]
                if key in shared: parent[root(f)] = root(shared[key])
                shared[key] = f
    rows = [json.loads(line) for line in Path(predictions).read_text(encoding="utf-8").splitlines() if line]
    groups = defaultdict(dict)
    for r in rows:
        if r["model_id"] not in {"M2b", "M3b"} or r["ablation"]: continue
        q = r["query_id"]; t = truth[q]
        require(t["split"] == "test" and t["cohort"] == r["cohort"] and r["write_eligible"] is False, "prediction split/scope mismatch")
        require(r["mode"] in {"cross_channel", "to_core_proxy"}, "unknown mode")
        require(r["mode"] != "to_core_proxy" or records[q]["channel"] != "shopify", "invalid core proxy query")
        ids = [x["candidate_id"] for x in r["ranking"]]
        require(len(ids) == len(set(ids)) and len(ids) <= 20, "duplicate/oversized rank")
        for x in r["ranking"]:
            candidate = truth[x["candidate_id"]]; channel = records[x["candidate_id"]]["channel"]
            require(candidate["split"] == "test" and candidate["cohort"] == t["cohort"] and channel != records[q]["channel"] and (r["mode"] != "to_core_proxy" or channel == "shopify"), "candidate outside authorized scope")
            require(math.isfinite(x["score"]) and 0 <= x["score"] <= 1, "invalid score")
        key = r["mode"], r["cohort"], r["missing_images"]
        require((r["model_id"],q) not in groups[key], "duplicate prediction")
        groups[key][r["model_id"],q] = r
    output = []
    for (mode, cohort, forced), group in sorted(groups.items()):
        queries = {q for m,q in group if m == "M2b"}; require(queries == {q for m,q in group if m == "M3b"}, "unpaired query populations")
        expected = {k for k,t in truth.items() if t["split"] == "test" and t["cohort"] == cohort and (mode != "to_core_proxy" or records[k]["channel"] != "shopify")}
        require(queries == expected, "missing queries")
        known = sorted(q for q in queries if truth[q]["variant_id"] is not None)
        # Fixed50% query review budget, declared secondary descriptive estimand.
        # No score threshold is selected, and runtime policy remains frozen06.
        available = {m: [q for q in known if group[m,q]["ranking"]] for m in ["M2b","M3b"]}
        k = min(len(known)//2, *(len(v) for v in available.values()))
        selected = {m: sorted(available[m], key=lambda q: (-group[m,q]["ranking"][0]["score"], q))[:k] for m in available}
        stats = {}; endpoints = {}
        for model in available:
            edges = []; counts = {"correct": 0, "unresolved": 0, "size_errors": 0, "color_errors": 0, "missing_image_queries": 0, "missing_image_errors": 0}
            for q in selected[model]:
                target = group[model,q]["ranking"][0]["candidate_id"]; a,b = truth[q],truth[target]
                correct = None if b["variant_id"] is None else a["variant_id"] == b["variant_id"]
                edges.append((root(a["family_id"]),root(b["family_id"]),correct))
                counts["correct"] += correct is True; counts["unresolved"] += correct is None
                for field in ["size","color"]:
                    av,bv = a["identity_attributes"].get(field), b["identity_attributes"].get(field)
                    counts[field+"_errors"] += bool(correct is False and av is not None and bv is not None and str(av).casefold() != str(bv).casefold())
                missing = forced or not records[q]["image_refs"]
                counts["missing_image_queries"] += missing; counts["missing_image_errors"] += missing and correct is False
            counts.update(selected=k, known_queries=len(known), coverage=k/len(known) if known else None, precision=counts["correct"]/(k-counts["unresolved"]) if k>counts["unresolved"] else None)
            stats[model]=counts; endpoints[model]=edges
        ci = precision_bootstrap(endpoints,repetitions)
        primary = report["protocols"][mode+"/"+cohort]["all_images_missing" if forced else "guarded"]
        output.append({"mode":mode,"cohort":cohort,"forced_missing_images":forced,"equal_budget":stats,"delta_precision":stats["M3b"]["precision"]-stats["M2b"]["precision"] if all(stats[m]["precision"] is not None for m in stats) else None,**ci,"frozen06_performance":{m:primary[m]["performance"] for m in stats},"frozen06_review_policy":{m:primary[m]["review"] for m in stats}})
    return {"version":"1.0.1","status":"OFFLINE_FROZEN06_REANALYSIS","split":"test","predictions_sha256":PRED_SHA,"dataset_sha256":DATA_SHA,"protocol_sha256":PROTOCOL_SHA,"primary_pair_delta_f1_reused":report["bootstrap"]["deltas"]["M3b"],"sampled_pair_f1_reused":{m:report["pairs"][m]["f1_at_0_5"] for m in ["M2b","M3b"]},"pair_slices_reused":{m:report["pairs"][m]["slices"] for m in ["M2b","M3b"]},"secondary_fixed_review_budget":output,"bootstrap":{"seed":SEED,"repetitions":repetitions,"minimum_components":2,"unit":"family joined by duplicate byte/pixel image; both query/target endpoints, paired draws; selection fixed before resampling"},"pool_check":{"authorized_split_cohort_channel_ids":"PASS","query_population_pairing":"PASS","same_full_union":"Inherited from accepted task06 sealed shared evaluator, not independently reconstructable: full pool-ID hash was not persisted, only top20 ranks and pool edge counts."},"limitations":["Generated labels/channels/sizes on restricted local H&M catalog; not an independent real-world test.","Secondary50% review budget is post-hoc descriptive, not frozen runtime threshold and not confirmatory evidence.","Different photo refs do not establish camera-angle change; unobserved angles NOT_RUN.","Latency values reused from task06 warm CPU measurements, exclude startup/encoding; new reanalysis time is not inference or human time.","CI for sampled-pair F1 reused from sealed06 report; no model or threshold fitting here."],"high_enabled":False,"write_eligible":False}

def main():
    p=argparse.ArgumentParser(description=__doc__)
    for n in ["dataset","predictions","report","protocol","trusted-results","out"]: p.add_argument("--"+n,type=Path,required=True)
    a=p.parse_args(); require(not a.out.exists(),"output exists")
    a.out.parent.mkdir(parents=True,exist_ok=True)
    for source in [a.dataset,a.predictions,a.report,a.protocol,a.trusted_results]: require(a.out.resolve()!=source.resolve() and not a.out.resolve().is_relative_to(a.dataset.resolve()),"output overlaps input")
    result=analyze(a.dataset,a.predictions,a.report,a.protocol,a.trusted_results);write(a.out,result)
    print(json.dumps({"status":result["status"],"primary":result["primary_pair_delta_f1_reused"],"secondary_protocols":len(result["secondary_fixed_review_budget"])}))
if __name__=="__main__":main()
