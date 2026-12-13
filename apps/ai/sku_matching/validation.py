"""Fail closed on split, label or feature leakage, including BOTH pair endpoints."""
from collections import defaultdict

from .dataset import FEATURES, feature_record, pair_relation
from .io import require
from .leakage import FeatureLeakageGuard


def validate_bundle(bundle):
    manifest = bundle["manifest"]
    strict_family = manifest["split"]["policy"] != "official_offer_disjoint"
    require(manifest["split"]["policy"] in {"official_offer_disjoint", "family_and_image_component_disjoint"}, "unknown split policy")
    require(strict_family or manifest["source"] == "wdc_products", "official split exception is only valid for WDC")
    listings = {row["listing_id"]: row for row in bundle["listings"]}
    truth = {row["listing_id"]: row for row in bundle["truth"]}
    require(len(listings) == len(bundle["listings"]) and len(truth) == len(bundle["truth"]), "duplicate listing identity")
    require(set(listings) == set(truth), "listing/truth coverage differs")
    assets = {row["asset_id"]: row for row in bundle["assets"]}
    require(len(assets) == len(bundle["assets"]), "duplicate asset identity")
    family_splits, source_splits, image_splits, physical = defaultdict(set), defaultdict(set), defaultdict(set), {}
    forbidden = {token.casefold() for token in manifest["forbidden_tokens"] if len(token) >= 6}
    forbidden.update(listings)
    forbidden.update(assets)
    forbidden.update(pair["pair_id"] for pair in bundle["pairs"])
    for row in truth.values():
        forbidden.add(row["family_id"])
        for key in ("source_family_id", "source_variant_id", "source_article_id"):
            if len(row[key]) >= 6:
                forbidden.add(row[key].casefold())
        if row["variant_id"]:
            forbidden.add(row["variant_id"])
    for asset in assets.values():
        for sha in (asset["byte_sha256"], asset["pixel_sha256"]):
            image_splits[sha].add(asset["split"])
    guard = FeatureLeakageGuard(forbidden, assets.values())
    for listing_id, row in listings.items():
        target = truth[listing_id]
        require(target["source"] == manifest["source"], "source provenance differs from split protocol")
        require(target["split"] in {"train", "validation", "test"}, "unknown split")
        family_splits[target["family_id"]].add(target["split"])
        source_splits[(target["source"], "variant", target["source_variant_id"])].add(target["split"])
        if target["source_article_id"]:
            source_splits[(target["source"], "article", target["source_article_id"])].add(target["split"])
        if strict_family:
            source_splits[(target["source"], "family", target["source_family_id"])].add(target["split"])
        if target["variant_id"]:
            identity = (target["family_id"], target["cohort"], target["identity_attributes"])
            require(target["variant_id"] not in physical or physical[target["variant_id"]] == identity, "physical identity spans families/cohorts")
            physical[target["variant_id"]] = identity
        features = feature_record(row)
        require(set(features) == FEATURES, "unexpected model feature field")
        for key, value in features.items():
            if key == "pack":
                require(value is None or type(value) is int and value >= 1, "invalid pack feature")
            else:
                require(value is None or isinstance(value, str), "non-scalar model feature")
        guard.check(features)
        for asset_id in row["image_refs"]:
            require(asset_id in assets and assets[asset_id]["split"] == target["split"], "image linked across splits or unknown asset")
    require(all(len(values) == 1 for values in image_splits.values()), "duplicate image bytes/pixels across splits")
    require(all(len(values) == 1 for values in source_splits.values()), "source record crosses train/validation/test")
    if strict_family:
        require(all(len(values) == 1 for values in family_splits.values()), "family crosses train/validation/test")
        require({key: next(iter(values)) for key, values in family_splits.items()} == manifest["family_assignments"], "family assignment manifest differs")
    seen, pair_ids = {}, set()
    for pair in bundle["pairs"]:
        require(pair["left_id"] in listings and pair["right_id"] in listings and pair["left_id"] != pair["right_id"], "unknown/self pair endpoint")
        left, right = truth[pair["left_id"]], truth[pair["right_id"]]
        require(pair["split"] == left["split"] == right["split"], "pair endpoint crosses splits")
        require(pair["cohort"] == left["cohort"] == right["cohort"], "pair endpoint crosses identity-granularity cohorts")
        require(pair["label"] == pair_relation(left, right), "contradictory physical-identity label")
        require(pair["fit_eligible"] == (pair["label"] != "uncertain"), "uncertain pair cannot enter fit")
        require(not pair["hard_negative"] or pair["label"] == "different", "hard-negative flag contradicts label")
        key = tuple(sorted((pair["left_id"], pair["right_id"])))
        require(key not in seen and pair["pair_id"] not in pair_ids, "duplicate/reversed/conflicting pair")
        seen[key] = pair["label"]
        pair_ids.add(pair["pair_id"])
    return {"status": "PASS", "family_policy": manifest["split"]["policy"], "pair_endpoints_checked": 2 * len(bundle["pairs"]),
            "images_checked": len(assets), "family_overlap": sum(len(v) > 1 for v in family_splits.values())}
