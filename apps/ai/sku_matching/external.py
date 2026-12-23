"""Read native WDC Products pairs locally, preserving official offer-disjoint splits."""
import gzip
import hashlib
import json
import random
from pathlib import Path

from .dataset import clean, opaque
from .io import require
from . import __version__


def prepare_wdc(paths, seed=20261213):
    offers, raw_pairs, forbidden = {}, [], set()
    for split, path in paths.items():
        path = Path(path)
        opener = gzip.open if path.suffix == ".gz" else open
        with opener(path, "rt", encoding="utf-8-sig") as stream:
            for line in stream:
                if not line.strip():
                    continue
                pair = json.loads(line)
                require(type(pair.get("label")) is int and pair["label"] in (0, 1), "WDC pair requires an explicit binary label")
                keys = []
                for side in ("left", "right"):
                    raw_id, cluster = pair.get("id_" + side), pair.get("cluster_id_" + side)
                    require(type(raw_id) in (int, str) and type(cluster) in (int, str), "WDC native id/cluster_id columns missing or non-exact")
                    key = str(raw_id)
                    value = {"split": split, "cluster": str(cluster), **{name: pair.get(name + "_" + side) for name in ("title", "brand", "description")}}
                    require(key not in offers or offers[key] == value, "WDC offer crosses official splits or changes attributes")
                    offers[key] = value
                    keys.append(key)
                    forbidden.update(token for token in (key, str(cluster)) if len(token) >= 6)
                require(pair["label"] == int(offers[keys[0]]["cluster"] == offers[keys[1]]["cluster"]), "WDC label contradicts provided cluster identity")
                raw_pairs.append((split, keys, pair["label"], bool(pair.get("is_hard_negative", False))))
    require(offers and set(paths) == {"train", "validation", "test"}, "provide one WDC variant with train/validation/test files")
    rng = random.Random(seed)
    ids = {key: opaque(rng) for key in sorted(offers)}
    families = {key: opaque(rng) for key in sorted({value["cluster"] for value in offers.values()})}
    listings, truth, pairs = [], [], []
    for key, value in sorted(offers.items()):
        features = {"title": clean(value["title"], forbidden), "description": clean(value["description"], forbidden),
            "brand": clean(value["brand"], forbidden), "category": "unknown", "color": None, "size": None,
            "size_state": "missing", "size_system": "unknown", "model": None, "pack": None, "gtin": None, "sku": None}
        listings.append({"listing_id": ids[key], "channel": "wdc_unknown_shop", "features": features, "image_refs": [], "image_level": "unknown"})
        truth.append({"listing_id": ids[key], "source": "wdc_products", "source_family_id": value["cluster"], "source_variant_id": key,
            "source_article_id": "", "family_id": families[value["cluster"]], "variant_id": families[value["cluster"]],
            "split": value["split"], "cohort": "wdc_official", "identity_granularity": "provided_benchmark_entity",
            "identity_attributes": {"color": None, "size": None, "model": None, "pack": None},
            "size_synthetic": False, "annotation": "provided_cluster_label_not_independent_human_review"})
    for split, keys, label, hard in raw_pairs:
        left, right = sorted(ids[key] for key in keys)
        pairs.append({"pair_id": opaque(rng), "left_id": left, "right_id": right, "split": split, "cohort": "wdc_official",
            "label": "same" if label else "different", "fit_eligible": True, "hard_negative": hard and not label,
            "reason": "provided_hard_negative" if hard and not label else "provided_label", "label_origin": "wdc_original_split"})
    return {"listings": sorted(listings, key=lambda r: r["listing_id"]), "truth": sorted(truth, key=lambda r: r["listing_id"]),
        "pairs": sorted(pairs, key=lambda r: r["pair_id"]), "assets": [],
        "manifest": {"schema_version": "1.0.0", "pipeline_version": __version__, "onboarding_contract_version": "2.0.0", "seed": seed,
            "source": "wdc_products", "restriction": "local_research_only", "forbidden_tokens": sorted(forbidden),
            "family_assignments": {}, "split": {"policy": "official_offer_disjoint", "unseen_entities": "USE_ORIGINAL_VARIANT_CONFIGURATION"},
            "input_audit": {"files": {split: hashlib.sha256(Path(path).read_bytes()).hexdigest() for split, path in paths.items()}},
            "annotations": {"human_independent_review": "NOT_RUN", "origin": "WDC native labels"}, "model_training": "NOT_RUN"}}
