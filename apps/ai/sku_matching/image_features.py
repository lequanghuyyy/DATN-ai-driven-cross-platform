"""Local image evidence. Paths and asset identities never enter numeric features."""
import hashlib
import io
import json
from pathlib import Path
import subprocess
import time

import numpy as np
from PIL import Image, UnidentifiedImageError

from .io import require
from .pair_features import FEATURE_NAMES as BASE_NAMES, validate_matrix as validate_base
from .pair_models import sha_file
from .retrieval_contract import content_hash
from .retrieval_index import package_versions

VERSION = "1.0.0"
PIN = json.loads(Path(__file__).with_name("image-model-pin.json").read_text(encoding="utf-8"))
IMAGE_NAMES = ["image_cosine", "image_available", "image_missing_any", "image_missing_both", "image_error_any",
               "image_parent_any", "image_parent_both", "image_byte_duplicate", "image_pixel_duplicate", "image_level_unknown_any"]
FEATURE_NAMES = BASE_NAMES + IMAGE_NAMES
SCHEMA = {"version": VERSION, "columns": FEATURE_NAMES, "dtype": "float64", "base_columns": BASE_NAMES,
          "max_images": 4, "aggregation": "mean of unit vectors then L2; content hashes deduplicated within listing",
          "missing_policy": "exact corresponding frozen M2 calibrated probability when image_available=0",
          "image_bounds": {name: [-1, 1] if name == "image_cosine" else [0, 1] for name in IMAGE_NAMES}}
SCHEMA_SHA = content_hash(SCHEMA)
RUNTIME = package_versions(("numpy", "Pillow", "onnxruntime"))


def validate_matrix(values, columns=FEATURE_NAMES):
    require(list(columns) == FEATURE_NAMES, "image feature schema/order mismatch")
    values = np.asarray(values)
    require(values.dtype == np.float64 and values.ndim == 2 and values.shape[1] == len(FEATURE_NAMES), "image matrix dtype/shape mismatch")
    validate_base(values[:, :len(BASE_NAMES)])
    require(np.isfinite(values).all(), "nonfinite image matrix")
    for i, name in enumerate(IMAGE_NAMES, len(BASE_NAMES)):
        lo, hi = SCHEMA["image_bounds"][name]
        require(((values[:, i] >= lo-1e-10) & (values[:, i] <= hi+1e-10)).all(), "image feature outside bounds")
        if name != "image_cosine":
            require(np.isin(values[:, i], [0., 1.]).all(), "image flag must be binary")
    absent = values[:, FEATURE_NAMES.index("image_available")] == 0
    require((values[absent, FEATURE_NAMES.index("image_cosine")] == 0).all(), "absent images cannot have cosine")
    return values


def read_image(asset, root):
    """Only explicitly authorized local files, actual bytes AND decoded RGB hash."""
    path = Path(asset["read_path"]).resolve()
    require(path.is_relative_to(Path(root).resolve()), "image path outside authorized root")
    try:
        data = path.read_bytes()
        with Image.open(io.BytesIO(data)) as opened:
            require(opened.width * opened.height <= 40_000_000, "image exceeds pixel limit")
            rgb = opened.convert("RGB")
        pixels = rgb.width.to_bytes(8, "big") + rgb.height.to_bytes(8, "big") + rgb.tobytes()
        hashes = {"byte_sha256": hashlib.sha256(data).hexdigest(), "pixel_sha256": hashlib.sha256(pixels).hexdigest()}
        require(all(hashes[k] == asset[k] for k in hashes), "image content differs from dataset manifest")
        return rgb, hashes, None
    except (OSError, UnidentifiedImageError, Image.DecompressionBombError) as error:
        return None, {}, type(error).__name__


def audit_images(bundle, root, splits):
    """Audit pixels before encoding; reject cross-split copies rather than discard test rows."""
    seen = {"byte_sha256": {}, "pixel_sha256": {}}
    rows, counts = {}, {"readable": 0, "errors": 0, "cross_split_duplicates": 0}
    for asset in bundle["assets"]:
        if asset["split"] not in splits:
            continue
        rgb, hashes, error = read_image(asset, root)
        counts["errors" if error else "readable"] += 1
        rows[asset["asset_id"]] = {"split": asset["split"], **hashes, "error": error}
        for kind, value in hashes.items():
            require(value not in seen[kind] or seen[kind][value] == asset["split"], "actual image duplicate crosses dataset splits")
            seen[kind][value] = asset["split"]
    return rows, counts


class ImageEncoder:
    def __init__(self, model_dir, cache_dir):
        self.root, self.cache = Path(model_dir).resolve(), Path(cache_dir).resolve()
        repo = Path(__file__).resolve().parents[3]
        if self.cache.is_relative_to(repo):
            require(subprocess.run(["git", "check-ignore", "-q", "--", str(self.cache/"_image_cache_probe")], cwd=repo, capture_output=True).returncode == 0, "image embedding cache must be gitignored")
        self.cache.mkdir(parents=True, exist_ok=True)
        for name, meta in PIN["files"].items():
            path = (self.root/name).resolve()
            require(path.is_relative_to(self.root) and path.stat().st_size == meta["bytes"] and sha_file(path) == meta["sha256"], "image encoder checksum/path mismatch")
        import onnxruntime as ort
        options = ort.SessionOptions()
        options.intra_op_num_threads, options.inter_op_num_threads = 2, 1
        self.session = ort.InferenceSession(str(self.root/PIN["variant"]), options, providers=["CPUExecutionProvider"])
        self.fingerprint = content_hash({"pin": PIN, "runtime": RUNTIME, "preprocess": "short-edge-floor; bicubic; center-floor; RGB; NCHW float32 v1"})
        self.hits, self.encodes, self.seconds = 0, 0, 0.

    @staticmethod
    def preprocess(rgb):
        shortest = PIN["processor"]["size"]["shortest_edge"]
        width, height = rgb.size
        if width <= height:
            resized = (shortest, int(shortest*height/width))
        else:
            resized = (int(shortest*width/height), shortest)
        rgb = rgb.resize(resized, Image.Resampling.BICUBIC)
        size = PIN["processor"]["crop_size"]
        x, y = (rgb.width-size["width"])//2, (rgb.height-size["height"])//2
        rgb = rgb.crop((x, y, x+size["width"], y+size["height"]))
        array = np.asarray(rgb, dtype=np.float32)*PIN["processor"]["rescale_factor"]
        array = (array - np.array(PIN["processor"]["image_mean"], np.float32))/np.array(PIN["processor"]["image_std"], np.float32)
        return array.transpose(2, 0, 1)[None].astype(np.float32)

    def encode(self, rgb, hashes):
        key = content_hash({"pixels": hashes["pixel_sha256"], "model": self.fingerprint})
        path, side = self.cache/(key+".npy"), self.cache/(key+".json")
        if path.exists() and side.exists() and json.loads(side.read_text()).get("context") == self.fingerprint and json.loads(side.read_text())["sha256"] == sha_file(path):
            vector = np.load(path, allow_pickle=False)
            require(vector.shape == (512,) and np.isfinite(vector).all() and abs(np.linalg.norm(vector)-1) < 1e-5, "invalid cached image vector")
            self.hits += 1
            return vector
        started = time.perf_counter()
        outputs = self.session.run(["image_embeds"], {"pixel_values": self.preprocess(rgb)})
        vector = np.asarray(outputs[0][0], dtype=np.float64)
        require(vector.shape == (512,) and np.isfinite(vector).all() and np.linalg.norm(vector) > 0, "invalid image encoder output")
        vector /= np.linalg.norm(vector)
        self.seconds += time.perf_counter()-started
        self.encodes += 1
        np.save(path, vector, allow_pickle=False)
        side.write_text(json.dumps({"sha256": sha_file(path), "context": self.fingerprint}))
        return vector


class ImageFeatures:
    def __init__(self, bundle, root, encoder, splits):
        self.audit, self.audit_counts = audit_images(bundle, root, splits)
        assets = {row["asset_id"]: row for row in bundle["assets"]}
        truth = {row["listing_id"]: row for row in bundle["truth"]}
        self.records, vectors = {}, {}
        for listing in bundle["listings"]:
            if truth[listing["listing_id"]]["split"] not in splits:
                continue
            refs = sorted(listing["image_refs"])[:SCHEMA["max_images"]]
            usable = [key for key in refs if not self.audit[key]["error"]]
            for key in usable:
                if key not in vectors and encoder is not None:
                    rgb, hashes, _ = read_image(assets[key], root)
                    vectors[key] = encoder.encode(rgb, hashes)
            unique = {self.audit[key]["pixel_sha256"]: vectors[key] for key in usable if key in vectors}
            vector = np.mean(list(unique.values()), axis=0) if unique else None
            if vector is not None:
                norm = np.linalg.norm(vector)
                vector = vector/norm if norm > 1e-12 else None
            self.records[listing["listing_id"]] = {"vector": vector, "missing": not refs, "error": any(self.audit[k]["error"] for k in refs),
                "level": listing.get("image_level"), "bytes": {self.audit[k]["byte_sha256"] for k in usable}, "pixels": {self.audit[k]["pixel_sha256"] for k in usable}}

    def pair(self, left, right, force_missing=False):
        a, b = self.records[left], self.records[right]
        available = not force_missing and a["vector"] is not None and b["vector"] is not None
        return [float(np.clip(a["vector"] @ b["vector"], -1, 1)) if available else 0., float(available),
                float(force_missing or a["missing"] or b["missing"]), float(force_missing or a["missing"] and b["missing"]),
                float(a["error"] or b["error"]), float(a["level"] == "parent" or b["level"] == "parent"), float(a["level"] == b["level"] == "parent"),
                float(not force_missing and bool(a["bytes"] & b["bytes"])), float(not force_missing and bool(a["pixels"] & b["pixels"])),
                float(a["level"] not in {"parent", "variant"} or b["level"] not in {"parent", "variant"})]

    def append(self, base, pairs, force_missing=False):
        validate_base(base)
        require(len(base) == len(pairs), "image/base pair count mismatch")
        extra = np.asarray([self.pair(a, b, force_missing) for a, b in pairs], dtype=np.float64).reshape(-1, len(IMAGE_NAMES))
        return validate_matrix(np.hstack((base, extra)))
