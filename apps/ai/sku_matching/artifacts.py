"""Write restricted research outputs only outside Git or into an ignored directory."""
import hashlib
import json
import subprocess
from pathlib import Path

from .dataset import logical_hash, summarize
from .io import read_json, require
from .validation import validate_bundle

FILES = {"listings": "listings.jsonl", "pairs": "pairs.jsonl", "truth": "group_truth.jsonl", "assets": "images.jsonl"}


def check_output(path, restricted, inputs=()):
    path = Path(path).resolve()
    require(not path.exists() or path.is_dir() and not any(path.iterdir()), "output directory must be new/empty")
    for source in inputs:
        source = Path(source).resolve()
        require(path != source and (not path.is_relative_to(source) if source.is_dir() else path != source.parent), "output must not replace a source file/directory")
    if restricted:
        repo = Path(__file__).resolve().parents[3]
        if path.is_relative_to(repo):
            result = subprocess.run(["git", "check-ignore", "-q", "--", str(path / "_dataset_probe")], cwd=repo, capture_output=True)
            require(result.returncode == 0, "restricted output inside Git must use a gitignored directory")
    return path


def save_bundle(bundle, out, inputs=()):
    restricted = bundle["manifest"]["restriction"] != "synthetic_fixture"
    out = check_output(out, restricted, inputs)
    bundle["manifest"]["validation"] = validate_bundle(bundle)
    bundle["manifest"]["summary"] = summarize(bundle)
    bundle["manifest"]["logical_sha256"] = logical_hash(bundle)
    out.mkdir(parents=True, exist_ok=True)
    file_hashes = {}
    for key, filename in FILES.items():
        data = "".join(json.dumps(row, sort_keys=True, ensure_ascii=False, allow_nan=False) + "\n" for row in bundle[key]).encode()
        (out / filename).write_bytes(data)
        file_hashes[filename] = hashlib.sha256(data).hexdigest()
    bundle["manifest"]["file_sha256"] = file_hashes
    (out / "split_manifest.json").write_text(json.dumps(bundle["manifest"], sort_keys=True, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    return bundle["manifest"]


def load_bundle(path):
    path = Path(path)
    manifest = read_json(path / "split_manifest.json")
    result = {"manifest": manifest}
    for key, filename in FILES.items():
        data = (path / filename).read_bytes()
        require(hashlib.sha256(data).hexdigest() == manifest["file_sha256"][filename], "artifact checksum mismatch")
        result[key] = [json.loads(line) for line in data.decode("utf-8").splitlines() if line]
    validate_bundle(result)
    require(logical_hash(result) == manifest["logical_sha256"], "logical dataset hash mismatch")
    require(summarize(result) == manifest["summary"], "dataset summary differs from contents")
    return result
