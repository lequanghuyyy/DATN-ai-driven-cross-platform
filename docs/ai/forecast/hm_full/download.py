"""Download only the H&M article and transaction tables. Verify all eight files."""
import hashlib
import json
import time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

import requests

BASE = "https://huggingface.co"
DATASET = "dinhlnd1610/HM-Personalized-Fashion-Recommendations"
REV = "c335faf3386d3c760997c37ba4cc1b0d90265c1f"
OUT = Path(__file__).resolve().parent
CACHE = OUT.parents[3] / "apps/ai/results/hm_all"


def digest(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def fetch(info):
    source, size, expected = info["name"], info["bytes"], info["sha256"]
    path = CACHE / source
    path.parent.mkdir(exist_ok=True, parents=True)
    if path.exists() and digest(path) == expected:
        return
    tmp = path.with_suffix(".partial")
    for attempt in range(5):
        try:
            start = tmp.stat().st_size if tmp.exists() else 0
            if start < size:
                url = f"{BASE}/datasets/{DATASET}/resolve/{REV}/{source}"
                with requests.get(url, headers={"Range": f"bytes={start}-"}, stream=True, timeout=(20, 90)) as r:
                    r.raise_for_status()
                    if r.status_code == 206 and not r.headers["Content-Range"].startswith(f"bytes {start}-"):
                        raise ValueError("wrong byte range")
                    with tmp.open("ab" if r.status_code == 206 else "wb") as f:
                        for block in r.iter_content(512 * 1024):
                            f.write(block)
            if tmp.stat().st_size != size:
                raise ValueError("unexpected file size")
            if digest(tmp) != expected:
                tmp.unlink()
                raise ValueError("SHA256 mismatch")
            tmp.replace(path)
            print("Verified", source, size, flush=True)
            return
        except (OSError, ValueError) as e:
            print(source, type(e).__name__, "attempt", attempt + 1, flush=True)
            if attempt == 4:
                raise
            time.sleep(2**attempt)


if __name__ == "__main__":
    res = requests.get(f"{BASE}/api/datasets/{DATASET}/revision/{REV}?blobs=true", timeout=30)
    res.raise_for_status()
    assert res.json()["sha"] == REV
    files = [{"name": f["rfilename"], "bytes": f["size"], "sha256": f["lfs"]["sha256"]}
             for f in res.json()["siblings"] if f["rfilename"].startswith(("transactions/", "articles/"))]
    assert len(files) == 8
    with ThreadPoolExecutor(3) as pool:
        list(pool.map(fetch, files))
    (OUT / "source.json").write_text(json.dumps(
        dict(dataset=DATASET, revision=REV, files=files), indent=2) + "\n", encoding="utf-8")
