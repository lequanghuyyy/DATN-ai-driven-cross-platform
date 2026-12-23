"""Image evidence, frozen M2 fallback, group safety, artifacts and heldout gate."""
import copy
import json
from pathlib import Path
from types import SimpleNamespace

import numpy as np
import pytest
from PIL import Image

from sku_matching.artifacts import save_bundle
from sku_matching.dataset import logical_hash, prepare_catalog
from sku_matching.image_cli import PROTOCOL, code_hashes, evaluate, verify_seal
from sku_matching.image_evaluation import cluster_metrics, components, evaluate_scope, pair_bootstrap
from sku_matching.image_features import BASE_NAMES, FEATURE_NAMES, ImageEncoder, ImageFeatures, audit_images, read_image, validate_matrix
from sku_matching.image_fixture import create
from sku_matching.image_models import IDS, ImageRegistry, fit_models, save_models
from sku_matching.io import DatasetError, image_info, load_catalog
from sku_matching.pair_features import PairFeatureBuilder, pair_xy, selected_pairs
from sku_matching.pair_models import TrustedRegistry, fit_models as fit_base, save_registry, sha_file, write_json
from sku_matching.retrieval_contract import CandidateScope, content_hash, rule_snapshot
from sku_matching.retrieval import checked_gate
from sku_matching.retrieval_evaluation import dataset_scope
from sku_matching.retrieval_index import LexicalIndex


class FixtureEncoder:
    """Not a quality benchmark; deterministic visual mean embedding for unit tests."""
    def encode(self, rgb, hashes):
        values = np.asarray(rgb).mean(axis=(0, 1)).astype(float)
        return values/np.linalg.norm(values)


@pytest.fixture(scope="module")
def data(tmp_path_factory):
    root = create(tmp_path_factory.mktemp("images")/"fixture")
    products, assets, audit = load_catalog(root/"catalog.json", images_root=root/"images", source="synthetic")
    bundle = prepare_catalog(products, assets, audit)
    bundle["manifest"]["logical_sha256"] = logical_hash(bundle)
    index = LexicalIndex.fit(bundle)
    builder = PairFeatureBuilder(bundle, index, None)
    pairs = selected_pairs(bundle, "train")
    base, labels = pair_xy(builder, pairs)
    images = ImageFeatures(bundle, root/"images", FixtureEncoder(), ("train", "validation"))
    matrix = images.append(base, [(p["left_id"], p["right_id"]) for p in pairs])
    fallbacks = fit_base(base, labels)[0]
    models = fit_models(matrix, labels, fallbacks)[0]
    return root, bundle, images, matrix, labels, models, fallbacks


def test_image_features_symmetric_numeric_and_no_paths_or_ids(data):
    _, bundle, images, matrix, _, _, _ = data
    pair = selected_pairs(bundle, "train")[0]
    a, b = pair["left_id"], pair["right_id"]
    assert images.pair(a, b) == images.pair(b, a)
    assert matrix.shape[1] == 48 and matrix.dtype == np.float64
    assert not {"path", "asset_id", "family_id", "variant_id", "label", "sales"} & set(FEATURE_NAMES)
    assert len(BASE_NAMES) == 38


@pytest.mark.parametrize("attack", ["nan", "inf", "dtype", "width", "order", "flag", "bounds", "missing_cosine"])
def test_invalid_image_feature_rejected(data, attack):
    values = data[3][:2].copy(); columns = FEATURE_NAMES
    if attack == "nan": values[0, -1] = np.nan
    elif attack == "inf": values[0, -1] = np.inf
    elif attack == "dtype": values = values.astype(np.float32)
    elif attack == "width": values = values[:, :-1]
    elif attack == "order": columns = FEATURE_NAMES[::-1]
    elif attack == "flag": values[0, -1] = .5
    elif attack == "bounds": values[0, 38] = -1.1
    else: values[0, 39] = 0.; values[0, 38] = .9
    with pytest.raises(DatasetError): validate_matrix(values, columns)


@pytest.mark.parametrize("name", IDS)
def test_all_missing_or_encoder_unavailable_is_exact_frozen_M2(data, name):
    _, bundle, images, matrix, _, models, fallbacks = data
    missing = matrix.copy(); missing[:, 38:40] = 0.; missing[:, 40:42] = 1.
    models[name].calibration = {"method": "sigmoid", "a": .7, "b": -.2}
    assert np.array_equal(models[name].predict(missing), fallbacks[name.replace("M3", "M2")].predict(missing[:, :38]))


def test_no_missing_image_is_counted_as_duplicate(data):
    images = copy.deepcopy(data[2]); ids = list(images.records)[:2]
    for identity in ids:
        images.records[identity].update(vector=None, missing=True, bytes=set(), pixels=set())
    values = dict(zip(FEATURE_NAMES[38:], images.pair(*ids)))
    assert values["image_missing_both"] == 1 and values["image_available"] == 0
    assert values["image_byte_duplicate"] == values["image_pixel_duplicate"] == 0


def test_parent_image_shared_across_sizes_does_not_prove_variant(data):
    _, bundle, images, _, _, _, _ = data
    records = {r["listing_id"]: r for r in bundle["listings"]}
    pairs = selected_pairs(bundle, "train")
    pair = next(p for p in pairs if p["label"] == "different" and set(records[p["left_id"]]["image_refs"]) & set(records[p["right_id"]]["image_refs"]))
    assert images.pair(pair["left_id"], pair["right_id"])[7:9] == [1., 1.]
    assert images.pair(pair["left_id"], pair["right_id"])[6] == 1.


def test_same_image_verified_different_size_is_blocked_independently(data):
    _, bundle, images, _, _, _, _ = data
    scope = dataset_scope(bundle, "train", "size", "cross_channel")
    records = {row["listing_id"]: row for row in bundle["listings"]}
    a, b = next((a, b) for a in scope.queries for b in scope.candidates_for(a)
                if set(records[a]["image_refs"]) & set(records[b]["image_refs"]) and records[a]["features"]["size"] != records[b]["features"]["size"])
    left, right = copy.deepcopy(scope.records[a]), copy.deepcopy(scope.records[b])
    for row in (left, right):
        row["attribute_sources"]["size"] = {"source": "option", "verified": True}
        row["features"]["size_state"] = "verified"
    assert images.pair(a, b)[8] == 1
    verdict = checked_gate(rule_snapshot(left), rule_snapshot(right))
    assert verdict["hard_conflict"] is True and "SIZE_CONFLICT" in verdict["reason_codes"]


def test_ranker_rejects_candidate_outside_scope_before_scoring(data):
    scope = dataset_scope(data[1], "train", "base", "cross_channel")
    document = copy.deepcopy(scope.document); document["query_ids"] = [scope.queries[0]]
    scope = CandidateScope(document)
    rows = [{"query_id": scope.queries[0], "scope_sha256": scope.fingerprint, "candidate_pool_ids": ["outside"], "raw_pool_ids": ["outside"]}]
    with pytest.raises(DatasetError, match="authorized scope"):
        evaluate_scope(scope, rows, None, None, {}, {}, "cross_channel", "base")


def test_missing_and_corrupt_are_distinct(tmp_path):
    broken = tmp_path/"broken.ppm"; broken.write_bytes(b"not an image")
    fake = {"read_path": str(broken), "byte_sha256": "x", "pixel_sha256": "x"}
    assert read_image(fake, tmp_path)[2] == "UnidentifiedImageError"
    fake["read_path"] = str(tmp_path/"missing.ppm")
    assert read_image(fake, tmp_path)[2] == "FileNotFoundError"


def test_actual_content_and_path_enforced(tmp_path):
    path = tmp_path/"original.ppm"; Image.new("RGB", (5, 4), "red").save(path)
    asset = image_info(tmp_path, "original.ppm")
    assert read_image(asset, tmp_path)[0].size == (5, 4)
    with pytest.raises(DatasetError, match="authorized root"): read_image(asset, tmp_path/"other")
    Image.new("RGB", (5, 4), "blue").save(path)
    with pytest.raises(DatasetError, match="content differs"): read_image(asset, tmp_path)


@pytest.mark.parametrize("duplicate", ["byte", "pixel"])
def test_actual_cross_split_copy_blocked_even_when_bytes_differ(tmp_path, duplicate):
    image = Image.new("RGB", (4, 5), (17, 88, 33))
    image.save(tmp_path/"a.ppm")
    if duplicate == "byte": (tmp_path/"b.ppm").write_bytes((tmp_path/"a.ppm").read_bytes())
    else: image.save(tmp_path/"b.ppm", format="PNG")
    assets = [image_info(tmp_path, name) | {"asset_id": name, "split": split} for name, split in (("a.ppm", "train"), ("b.ppm", "test"))]
    with pytest.raises(DatasetError, match="duplicate crosses"): audit_images({"assets": assets}, tmp_path, ("train", "test"))


def test_preprocessor_shape_rgb_and_normalization():
    rgb = Image.new("RGB", (300, 200), "white")
    values = ImageEncoder.preprocess(rgb)
    assert values.shape == (1, 3, 224, 224) and values.dtype == np.float32 and np.isfinite(values).all()
    assert values[0, 0, 0, 0] == pytest.approx((1-.48145466)/.26862954, abs=1e-6)


@pytest.mark.parametrize("attack", ["none", "changed_bytes", "wrong_context", "rehashed_nonfinite", "rehashed_shape"])
def test_content_model_cache_and_corruption_handling(tmp_path, attack):
    class Session:
        calls = 0
        def run(self, names, values):
            self.calls += 1
            return [np.arange(1., 513.)[None]]
    encoder = ImageEncoder.__new__(ImageEncoder)
    encoder.cache = tmp_path; encoder.fingerprint = "pinned-model-preprocess-runtime"
    encoder.session = Session(); encoder.hits = encoder.encodes = 0; encoder.seconds = 0.
    rgb = Image.new("RGB", (300, 220), "red")
    hashes = {"pixel_sha256": "content-key"}
    first = encoder.encode(rgb, hashes)
    path = next(tmp_path.glob("*.npy")); side = path.with_suffix(".json")
    if attack == "changed_bytes": path.write_bytes(b"broken")
    elif attack == "wrong_context": write_json(side, {"sha256": sha_file(path), "context": "other-model"})
    elif attack in {"rehashed_nonfinite", "rehashed_shape"}:
        np.save(path, np.full(512, np.nan) if attack == "rehashed_nonfinite" else np.zeros(511), allow_pickle=False)
        write_json(side, {"sha256": sha_file(path), "context": encoder.fingerprint})
        with pytest.raises(DatasetError, match="cached image vector"): encoder.encode(rgb, hashes)
        return
    second = encoder.encode(rgb, hashes)
    assert np.array_equal(first, second)
    assert encoder.session.calls == (1 if attack == "none" else 2)
    assert encoder.hits == (1 if attack == "none" else 0)
    encoder.fingerprint = "different-model"
    encoder.encode(rgb, hashes)
    assert encoder.session.calls == (2 if attack == "none" else 3)


def test_native_registry_roundtrip_and_exact_fallback(data, tmp_path):
    _, _, _, matrix, _, models, fallbacks = data
    m2 = tmp_path/"m2"; m2sha = save_registry(m2, fallbacks, {}, frozen=True)
    base_registry = TrustedRegistry(m2, m2sha, True)
    m3 = tmp_path/"m3"; digest = save_models(m3, models, {}, m2sha)
    registry = ImageRegistry(m3, digest, base_registry)
    for name in IDS:
        assert np.max(np.abs(models[name].predict(matrix)-registry.load(name).predict(matrix))) <= 1e-12
    assert not list(m3.rglob("*.pkl"))
    with pytest.raises(DatasetError, match="registry checksum"): ImageRegistry(m3, "0"*64, base_registry)
    (m3/"M3b.txt").write_text("changed")
    with pytest.raises(DatasetError, match="artifact checksum"): ImageRegistry(m3, digest, base_registry)


@pytest.mark.parametrize("attack", ["code", "protocol", "registry", "digest"])
def test_changed_sealed_protocol_rejected_before_test(tmp_path, attack):
    sealed = {"frozen_before_test": True, "protocol": copy.deepcopy(PROTOCOL), "code_sha256": code_hashes(), "registry_sha256": "a"*64, "m2_registry_sha256": "b"*64}
    if attack == "code": sealed["code_sha256"]["image_cli.py"] = "wrong"
    if attack == "protocol": sealed["protocol"]["seed"] = 3
    if attack == "registry": sealed["registry_sha256"] = "changed"
    path = tmp_path/"protocol.json"; write_json(path, sealed)
    args = SimpleNamespace(protocol=path, trusted_protocol_sha=sha_file(path) if attack != "digest" else "0"*64, trusted_registry_sha="a"*64, trusted_m2_sha="b"*64)
    with pytest.raises(DatasetError): verify_seal(args)


def test_heldout_requires_optin_before_dataset_read(tmp_path):
    args = SimpleNamespace(split="test", allow_heldout_test=False)
    with pytest.raises(DatasetError, match="explicit opt-in"): evaluate(args, tmp_path/"out")
    args.allow_heldout_test = True; args.protocol = None; args.trusted_protocol_sha = None
    with pytest.raises(DatasetError, match="trusted sealed protocol"): evaluate(args, tmp_path/"out")


def test_complete_link_never_joins_unsupported_A_B_C(data):
    bundle = data[1]
    scope = dataset_scope(bundle, "train", "base", "cross_channel")
    ids = []
    for channel in ("shopify", "woocommerce", "lazada"):
        ids.append(next(k for k, r in scope.records.items() if r["channel"] == channel))
    truth = {r["listing_id"]: r for r in bundle["truth"]}
    stats = cluster_metrics(scope, [(ids[0], ids[1], .99), (ids[1], ids[2], .98)], truth, .5)
    assert stats["listings_in_non_singletons"] == 2


def test_guard_ablation_cannot_bypass_group_check_in_guarded_mode(data):
    bundle = data[1]; scope = dataset_scope(bundle, "train", "base", "cross_channel")
    document = copy.deepcopy(scope.document)
    ids = [next(r["listing_id"] for r in document["records"] if r["channel"] == channel) for channel in ("shopify", "woocommerce")]
    for row in document["records"]:
        if row["listing_id"] in ids:
            row["features"]["model"] = "Galaxy S24" if row["listing_id"] == ids[0] else "Galaxy S24+"
            row["attribute_sources"] = {"model": {"source": "option", "verified": True}}
    scope = CandidateScope(document)
    truth = {r["listing_id"]: r for r in bundle["truth"]}
    assert cluster_metrics(scope, [(ids[0], ids[1], .999)], truth, .5, True)["listings_in_non_singletons"] == 0
    assert cluster_metrics(scope, [(ids[0], ids[1], .999)], truth, .5, False)["listings_in_non_singletons"] == 2


def test_bootstrap_reproducible_includes_both_endpoints(data):
    _, bundle, images, matrix, labels, models, fallbacks = data
    truth = components(bundle, images.audit)
    pairs = selected_pairs(bundle, "train")
    scores = {name: model.predict(matrix) for name, model in models.items()} | {name: model.predict(matrix[:, :38]) for name, model in fallbacks.items()}
    first = pair_bootstrap(pairs, truth, labels, scores, repetitions=30)
    assert first == pair_bootstrap(pairs, truth, labels, scores, repetitions=30)
    assert first["components"] > 1 and "cross endpoint count product" in first["method"]


def test_notebook_clean_and_no_automatic_mount_or_private_upload():
    path = Path(__file__).resolve().parents[1]/"notebooks/AI03-06-image-experiment.ipynb"
    notebook = json.loads(path.read_text(encoding="utf-8"))
    codes = [cell for cell in notebook["cells"] if cell["cell_type"] == "code"]
    assert all(cell["execution_count"] is None and cell["outputs"] == [] for cell in codes)
    source = "".join("".join(cell["source"]) for cell in codes)
    assert "MOUNT_DRIVE = False" in source and "self_authored_fixture" in source
    assert "workflow(OUT" in source and "files.upload" not in source
