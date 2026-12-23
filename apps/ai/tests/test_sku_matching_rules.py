"""Independent expected cases plus full output parity with the Go authority."""
import copy
import itertools
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys

import pytest

from sku_matching.normalization import FIELDS, normalize_snapshot
from sku_matching.rules import REASONS_VI, check_batch, compare_group, compare_pair

ROOT = Path(__file__).resolve().parents[3]
FIXTURE = ROOT / "docs/ai/listing-allocation/ai03/normalization/fixtures-v1.json"
CASES = json.loads(FIXTURE.read_text(encoding="utf-8"))


@pytest.mark.parametrize("case", CASES["expected"]["normalizations"], ids=lambda c: c["snapshot"] + "/" + c["field"])
def test_shared_normalization(case):
    result = normalize_snapshot(CASES["snapshots"][case["snapshot"]])["fields"][case["field"]]
    assert {key: result[key] for key in ("value", "state", "trusted", "warnings")} == {key: case[key] for key in ("value", "state", "trusted", "warnings")}


@pytest.mark.parametrize("key", CASES["pairs"])
def test_shared_pair_gate(key):
    left, right = [CASES["snapshots"][item] for item in CASES["pairs"][key]]
    result = compare_pair(left, right)
    assert {field: result[field] for field in CASES["expected"]["pairs"][key]} == CASES["expected"]["pairs"][key]
    assert set(result["reason_codes"]) <= REASONS_VI.keys()
    assert compare_pair(right, left) == result | {"left_id": right["listing_id"], "right_id": left["listing_id"]}


@pytest.mark.parametrize("key", CASES["groups"])
def test_shared_group_gate(key):
    result = compare_group([CASES["snapshots"][item] for item in CASES["groups"][key]])
    expected = CASES["expected"]["groups"][key]
    assert len(result["pairs"]) == expected["pair_count"]
    assert {field: result[field] for field in expected if field != "pair_count"} == {field: value for field, value in expected.items() if field != "pair_count"}


@pytest.mark.parametrize("order", list(itertools.permutations(CASES["groups"]["bridge_conflict"])))
def test_missing_intermediate_size_cannot_bridge_hard_conflict(order):
    result = compare_group([CASES["snapshots"][item] for item in order])
    assert len(result["pairs"]) == 3
    assert result["hard_conflict"] and not result["eligible"]
    assert result["reason_codes"] == ["REQUIRED_SIZE_MISSING", "SIZE_CONFLICT"]


def test_raw_evidence_and_external_identifiers_are_preserved():
    original = copy.deepcopy(CASES)
    for key, snapshot in CASES["snapshots"].items():
        result = normalize_snapshot(snapshot)
        assert result["raw"] == snapshot
        result["raw"]["attributes"].clear()
        assert snapshot == original["snapshots"][key]
    assert CASES == original


def test_internal_conflicts_stay_blocked_when_required_fields_are_empty():
    for key in ("sku_exact_color_conflict", "same_parent_image_size_conflict", "internal_reliable_conflict", "combo_kind", "r1_model_plus"):
        left, right = [CASES["snapshots"][item] for item in CASES["pairs"][key]]
        result = compare_pair(left, right, ())
        assert result["hard_conflict"] and not result["eligible"]


@pytest.mark.parametrize("key", CASES["review"]["r3_title_cases"])
def test_review_title_syntax_keeps_title_untrusted(key):
    result = normalize_snapshot(CASES["snapshots"][key])["fields"]["size"]
    title = [e for e in result["evidence"] if e["source"] == "title"]
    assert title and all(not e["verified"] for e in title)
    assert result["state"] == "ambiguous" and not result["trusted"]
    assert "TITLE_OPTION_CONFLICT" in result["warnings"]


@pytest.mark.parametrize("bad", ["version", "field", "unknown_pair", "three_endpoints", "unknown_group", "invalid_attribute"])
def test_malformed_batch_rejected(bad):
    document = copy.deepcopy(CASES)
    if bad == "version":
        document["version"] = "future"
    elif bad == "field":
        document["required_fields"] = ["price"]
    elif bad == "unknown_pair":
        document["pairs"]["new"] = ["base", "outside"]
    elif bad == "three_endpoints":
        document["pairs"]["new"] = ["base", "same_vi", "tiki"]
    elif bad == "unknown_group":
        document["groups"]["new"] = ["outside"]
    else:
        document["snapshots"]["base"]["attributes"][0]["raw"] = 123
    with pytest.raises((ValueError, KeyError, TypeError)):
        check_batch(document)


def test_full_python_go_evidence_and_gate_parity():
    if shutil.which("go") is None:
        pytest.skip("Go toolchain unavailable; both implementations still have shared expectations")
    result = subprocess.run(["go", "run", "./cmd/variantcheck", "--input", str(FIXTURE)], cwd=ROOT / "apps/api", capture_output=True, text=True, encoding="utf-8", check=True, timeout=180)
    actual = json.loads(result.stdout)
    assert actual == check_batch(CASES)
    assert set(actual["normalizations"]["base"]) == set(FIELDS)


def test_python_cli_emits_utf8_even_with_legacy_windows_pipe_encoding():
    result = subprocess.run([sys.executable, "-m", "sku_matching.rules_check", "--input", str(FIXTURE)],
                            cwd=ROOT / "apps/ai", env=os.environ | {"PYTHONIOENCODING": "cp1252"},
                            capture_output=True, encoding="utf-8", check=True)
    assert json.loads(result.stdout) == check_batch(CASES)


def test_python_cli_rejects_future_version(tmp_path):
    path = tmp_path / "batch.json"
    path.write_text(json.dumps(CASES | {"version": "future"}), encoding="utf-8")
    result = subprocess.run([sys.executable, "-m", "sku_matching.rules_check", "--input", str(path)],
                            cwd=ROOT / "apps/ai", capture_output=True, encoding="utf-8")
    assert result.returncode == 2 and not result.stdout
    assert "unsupported normalization version" in result.stderr
