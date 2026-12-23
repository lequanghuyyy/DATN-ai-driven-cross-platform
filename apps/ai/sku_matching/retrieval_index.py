"""Train-only lexical state and a pinned, local CPU ONNX sentence encoder."""
import hashlib
import importlib.metadata
import json
from pathlib import Path
import time

import numpy as np
from sklearn.feature_extraction.text import TfidfVectorizer

from .artifacts import check_output
from .dataset import feature_record
from .io import require
from .normalization import NORMALIZATION_VERSION, literal_text
from .retrieval_contract import CONFIG, PROJECTION_VERSION, RETRIEVAL_VERSION, content_hash, feature_text

PIN = Path(__file__).with_name("retrieval-model-pin.json")


def package_versions(names):
    result = {}
    for name in names:
        try:
            result[name] = importlib.metadata.version(name)
        except importlib.metadata.PackageNotFoundError:
            result[name] = "unavailable"
    return result


class LexicalIndex:
    def __init__(self, state):
        require(state["version"] == RETRIEVAL_VERSION and state["projection_version"] == PROJECTION_VERSION, "lexical index version mismatch")
        require(state.get("runtime_versions") == package_versions(("numpy", "scipy", "scikit-learn")), "lexical runtime version mismatch; refit on train")
        self.state = state
        self.fingerprint = content_hash(state)
        vocabulary, idf = state["vocabulary"], np.asarray(state["idf"], dtype=np.float64)
        require(set(vocabulary.values()) == set(range(len(vocabulary))) and len(idf) == len(vocabulary) and len(idf) > 0 and np.isfinite(idf).all() and (idf >= 1).all(), "invalid lexical vocabulary/IDF")
        self.vectorizer = TfidfVectorizer(analyzer="char_wb", ngram_range=tuple(CONFIG["ngram_range"]), lowercase=False, vocabulary=vocabulary, dtype=np.float64)
        self.vectorizer.idf_ = idf

    @classmethod
    def fit(cls, bundle):
        from .validation import validate_bundle
        from .dataset import logical_hash
        validate_bundle(bundle)
        dataset_hash = logical_hash(bundle)
        require(bundle["manifest"].get("logical_sha256", dataset_hash) == dataset_hash, "dataset logical hash mismatch before fit")
        records = {row["listing_id"]: row for row in bundle["listings"]}
        texts = [literal_text(feature_text(feature_record(records[row["listing_id"]]))) for row in sorted(bundle["truth"], key=lambda r: r["listing_id"]) if row["split"] == "train"]
        require(bool(texts) and any(texts), "no train documents for TF-IDF")
        vectorizer = TfidfVectorizer(analyzer="char_wb", ngram_range=tuple(CONFIG["ngram_range"]), lowercase=False, dtype=np.float64)
        vectorizer.fit(texts)
        return cls({"version": RETRIEVAL_VERSION, "projection_version": PROJECTION_VERSION, "normalization_version": NORMALIZATION_VERSION,
                    "dataset_logical_sha256": dataset_hash, "fit_split": "train", "fit_documents": len(texts),
                    "runtime_versions": package_versions(("numpy", "scipy", "scikit-learn")),
                    "fit_text_sha256": content_hash(texts), "config": CONFIG, "vocabulary": vectorizer.vocabulary_, "idf": vectorizer.idf_.tolist()})

    def transform(self, texts):
        return self.vectorizer.transform([literal_text(value) for value in texts])

    def save(self, out):
        path = check_output(out, True)
        path.mkdir(parents=True, exist_ok=True)
        (path / "lexical.json").write_text(json.dumps({"sha256": self.fingerprint, "state": self.state}, sort_keys=True, ensure_ascii=False) + "\n", encoding="utf-8")

    @classmethod
    def load(cls, path, dataset_hash=None):
        saved = json.loads((Path(path) / "lexical.json").read_text(encoding="utf-8"))
        require(saved["sha256"] == content_hash(saved["state"]), "lexical state checksum mismatch")
        require(saved["state"]["fit_split"] == "train" and saved["state"]["config"] == CONFIG and saved["state"]["normalization_version"] == NORMALIZATION_VERSION, "lexical fit policy/version mismatch")
        if dataset_hash is not None:
            require(saved["state"]["dataset_logical_sha256"] == dataset_hash, "lexical dataset hash mismatch")
        return cls(saved["state"])


class EncoderUnavailable(RuntimeError):
    pass


class OnnxEncoder:
    """No network, remote code, pickle or arbitrary model selection at inference."""
    def __init__(self, directory, cache_dir=None):
        self.status = "READY"
        self.encode_seconds = 0.0
        self.cache_hits = 0
        self.cache_rebuilds = 0
        self.pin = json.loads(PIN.read_text(encoding="utf-8"))
        self.runtime_versions = package_versions(("numpy", "onnxruntime", "tokenizers"))
        self.fingerprint = content_hash(self.pin)
        self.directory = Path(directory) if directory else None
        self.cache_dir = Path(cache_dir).resolve() if cache_dir else None
        try:
            if self.directory is None:
                raise EncoderUnavailable("MODEL_NOT_CONFIGURED")
            for name, metadata in self.pin["files"].items():
                path = self.directory / name
                if not path.is_file():
                    raise EncoderUnavailable("MODEL_FILE_MISSING")
                with path.open("rb") as stream:
                    digest = hashlib.file_digest(stream, "sha256").hexdigest()
                if digest != metadata["sha256"]:
                    raise EncoderUnavailable("MODEL_HASH_MISMATCH")
            import onnxruntime as ort
            from tokenizers import Tokenizer
            options = ort.SessionOptions()
            options.intra_op_num_threads = 2
            options.inter_op_num_threads = 1
            self.session = ort.InferenceSession(str(self.directory / self.pin["variant"]), sess_options=options, providers=["CPUExecutionProvider"])
            self.tokenizer = Tokenizer.from_file(str(self.directory / "tokenizer.json"))
            self.tokenizer.enable_truncation(max_length=CONFIG["max_length"])
            self.tokenizer.enable_padding(pad_id=0, pad_token="[PAD]")
        except (ImportError, OSError, EncoderUnavailable) as error:
            self.status = str(error) if isinstance(error, EncoderUnavailable) else "MODEL_DEPENDENCY_OR_FILE_UNAVAILABLE"
        except Exception:
            # An installed provider/tokenizer may still fail to initialize.
            self.status = "MODEL_LOAD_ERROR"

    def encode(self, texts):
        if self.status != "READY":
            raise EncoderUnavailable(self.status)
        if self.cache_dir:
            import subprocess
            repo = Path(__file__).resolve().parents[3]
            if self.cache_dir.resolve().is_relative_to(repo):
                require(subprocess.run(["git", "check-ignore", "-q", "--", str(self.cache_dir / "_cache_probe")], cwd=repo, capture_output=True).returncode == 0, "embedding cache must be gitignored")
        started = time.perf_counter()
        key = content_hash({"texts": texts, "model": self.fingerprint, "encoder_version": RETRIEVAL_VERSION, "projection": PROJECTION_VERSION,
                            "normalization": NORMALIZATION_VERSION, "runtime_versions": self.runtime_versions, "config": CONFIG})
        path = self.cache_dir / (key + ".npz") if self.cache_dir else None
        if path and path.exists():
            try:
                with np.load(path, allow_pickle=False) as saved:
                    vectors = saved["vectors"]
                    valid = vectors.shape == (len(texts), 384) and np.isfinite(vectors).all() and str(saved["key"].item()) == key and str(saved["sha256"].item()) == hashlib.sha256(vectors.tobytes()).hexdigest()
                    if valid:
                        self.cache_hits += 1
                        self.encode_seconds += time.perf_counter() - started
                        return vectors
            except (OSError, ValueError, KeyError):
                pass
            self.cache_rebuilds += 1
        batches = []
        for offset in range(0, len(texts), CONFIG["batch_size"]):
            tokens = self.tokenizer.encode_batch(texts[offset:offset + CONFIG["batch_size"]])
            arrays = {"input_ids": np.asarray([item.ids for item in tokens], dtype=np.int64),
                      "attention_mask": np.asarray([item.attention_mask for item in tokens], dtype=np.int64),
                      "token_type_ids": np.asarray([item.type_ids for item in tokens], dtype=np.int64)}
            inputs = {item.name: arrays[item.name] for item in self.session.get_inputs()}
            try:
                hidden = self.session.run(None, inputs)[0]
            except Exception as error:
                self.status = "MODEL_INFERENCE_ERROR"
                raise EncoderUnavailable(self.status) from error
            mask = arrays["attention_mask"][:, :, None].astype(np.float32)
            vectors = (hidden * mask).sum(axis=1) / np.maximum(mask.sum(axis=1), 1)
            vectors /= np.maximum(np.linalg.norm(vectors, axis=1, keepdims=True), 1e-12)
            batches.append(vectors.astype(np.float32))
        result = np.concatenate(batches) if batches else np.empty((0, 384), dtype=np.float32)
        require(result.shape == (len(texts), 384) and np.isfinite(result).all(), "invalid embedding output")
        if path:
            self.cache_dir.mkdir(parents=True, exist_ok=True)
            np.savez_compressed(path, vectors=result, key=np.array(key), sha256=np.array(hashlib.sha256(result.tobytes()).hexdigest()))
        self.encode_seconds += time.perf_counter() - started
        return result
