"""Collect observed test outcomes, without turning old reports or test names into acceptance.

Run from repo root: py -X utf8 .../collect.py --out apps/ai/results/ai03-26/summary.json
No DB, credentials, network, model fitting or source mutation.
"""
import argparse
from collections import Counter
import hashlib
import json
from pathlib import Path
import re
import xml.etree.ElementTree as ET


def digest(p):
    return hashlib.sha256(p.read_bytes()).hexdigest()


def go_result(p):
    tests, packages, failures, skipped = {}, {}, [], []
    running = set()
    incomplete = False
    for line in p.read_text(encoding="utf-8-sig").splitlines():
        try:
            e = json.loads(line)
        except json.JSONDecodeError:
            incomplete = True
            continue
        action, test, package = e.get("Action"), e.get("Test"), e.get("Package", "")
        if action == "run" and test:
            running.add(package + "/" + test)
        if action not in {"pass", "fail", "skip"}:
            continue
        if test:
            running.discard(package + "/" + test)
            tests[package + "/" + test] = action
            if action == "fail":
                failures.append({"package": package, "test": test})
            if action == "skip":
                skipped.append({"package": package, "test": test})
        else:
            packages[package] = action
    return {"counts_including_subtests": dict(Counter(tests.values())),
            "root_test_counts": dict(Counter(v for k, v in tests.items() if "/Test" in k and "/" not in k.split("/Test", 1)[1])),
            "package_counts": dict(Counter(packages.values())), "failed_tests": failures,
            "skipped_tests": skipped, "truncated_line": incomplete,
            "unfinished_tests": sorted(running), "test_outcomes": tests}


def verbose_result(p):
    results = {}
    for line in p.read_text(encoding="utf-8-sig").splitlines():
        m = re.match(r"\s*--- (PASS|FAIL|SKIP): (\S+)", line)
        if m:
            results[m[2]] = m[1]
    return {"counts_including_subtests": dict(Counter(results.values())), "test_outcomes": results}


def collect(root):
    result = {"version": "1.0.0", "scope": "Observed offline executions only; manual AT assertion review is separate.", "files": {}}
    paths = [root / "apps/ai/results/ai03-26-go-unit.jsonl"]
    paths += list((root / "apps/ai/results/ai03-26").glob("go-*.jsonl"))
    for p in paths:
        if p.exists():
            result["files"][p.relative_to(root).as_posix()] = {"sha256": digest(p), **go_result(p)}
    for name in ["acceptance-targeted.log", "acceptance-targeted-final.log", "acceptance-seed-final.log", "matcher-go.log"]:
        p = root / "apps/ai/results/ai03-26" / name
        if p.exists():
            result["files"][p.relative_to(root).as_posix()] = {"sha256": digest(p), **verbose_result(p)}
    for p in (root / "apps/ai/results/ai03-26").glob("python-*.xml"):
        tree = ET.parse(p)
        tests = tree.findall(".//testcase")
        states = Counter("error" if t.find("error") is not None else "fail" if t.find("failure") is not None else "skip" if t.find("skipped") is not None else "pass" for t in tests)
        result["files"][p.relative_to(root).as_posix()] = {"sha256": digest(p), "counts": dict(states), "total": len(tests)}
    return result


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--root", type=Path, default=Path.cwd())
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    args.out.parent.mkdir(parents=True, exist_ok=True)
    args.out.write_text(json.dumps(collect(args.root.resolve()), ensure_ascii=True, sort_keys=True, indent=2) + "\n", encoding="utf-8")
