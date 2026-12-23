"""Deterministic research listing generation. Truth is always a separate sidecar."""
from __future__ import annotations

import copy
import random
import re
import string
import uuid
from functools import lru_cache
from collections import Counter, defaultdict

from .io import digest, source_tokens, require
from .split import assign_families, SPLITS
from . import __version__

CHANNELS = ("shopify", "woocommerce", "lazada", "tiki")
SIZE_GROUPS = {"Garment Upper body", "Garment Lower body", "Garment Full body", "Nightwear"}
FEATURES = {"title", "description", "brand", "category", "color", "size", "size_state", "size_system", "model", "pack", "gtin", "sku"}
TYPE_VI = {"T-shirt": "Áo thun", "Top": "Áo kiểu", "Vest top": "Áo ba lỗ", "Sweater": "Áo len",
           "Trousers": "Quần dài", "Shorts": "Quần ngắn", "Dress": "Đầm", "Skirt": "Chân váy", "Shirt": "Áo sơ mi"}
COLOR_VI = {"black": "đen", "white": "trắng", "dark blue": "xanh navy", "blue": "xanh dương",
            "red": "đỏ", "grey": "xám", "beige": "be", "green": "xanh lá", "pink": "hồng"}


def opaque(rng):
    return str(uuid.UUID(int=rng.getrandbits(128), version=4))


@lru_cache(maxsize=8)
def redaction_pattern(forbidden):
    return re.compile("|".join(re.escape(token) for token in sorted(forbidden, key=lambda x: (-len(x), x))) or r"(?!)", re.IGNORECASE)


def clean(value, forbidden):
    return " ".join(redaction_pattern(frozenset(forbidden)).sub(" ", str(value or "")).split())


def feature_record(listing):
    """The ONLY text/attribute projection allowed into a matcher/embedding encoder."""
    require(set(listing["features"]) == FEATURES, "unexpected model feature/answer field")
    return copy.deepcopy(listing["features"])


def pair_relation(left, right):
    if left["cohort"] != right["cohort"]:
        return "uncertain"
    if left["variant_id"] is None or right["variant_id"] is None:
        return "uncertain"
    return "same" if left["variant_id"] == right["variant_id"] else "different"


def conflict_reason(left, right):
    if left["sku"] and left["sku"] == right["sku"]:
        return "same_sku_different_identity"
    for key in ("color", "size", "model", "pack"):
        if left[key] is not None and right[key] is not None and left[key] != right[key]:
            return key + "_conflict"
    return "different_identity"


def make_pairs(listings, truth, rng):
    records = {row["listing_id"]: row for row in listings}
    identities = {row["listing_id"]: row for row in truth}
    buckets, groups = defaultdict(list), defaultdict(list)
    for row in truth:
        buckets[(row["split"], row["cohort"])].append(row)
        if row["variant_id"]:
            groups[(row["split"], row["cohort"], row["variant_id"])].append(row)
    result, seen = [], set()

    def add(a, b, reason, hard):
        if a["listing_id"] == b["listing_id"]:
            return
        left, right = sorted((a["listing_id"], b["listing_id"]))
        if (left, right) in seen:
            return
        seen.add((left, right))
        label = pair_relation(identities[left], identities[right])
        result.append({"pair_id": opaque(rng), "left_id": left, "right_id": right, "split": a["split"],
                       "cohort": a["cohort"], "label": label, "fit_eligible": label != "uncertain",
                       "hard_negative": hard and label == "different", "reason": reason, "label_origin": "synthetic_physical_truth"})

    for group in groups.values():
        for i, left in enumerate(group):
            for right in group[i + 1:]:
                if records[left["listing_id"]]["channel"] != records[right["listing_id"]]["channel"]:
                    add(left, right, "same_source_physical_identity", False)
    for bucket in buckets.values():
        families = defaultdict(list)
        for row in bucket:
            families[row["family_id"]].append(row)
        for left in bucket:
            candidates = [r for r in families[left["family_id"]] if r["listing_id"] != left["listing_id"]]
            if left["variant_id"] is None:
                for right in candidates[:2]:
                    add(left, right, "identity_not_resolved", False)
                continue
            negatives = [r for r in candidates if r["variant_id"] is not None and r["variant_id"] != left["variant_id"]]
            rng.shuffle(negatives)
            for right in negatives[:8 if left["cohort"] == "hard" else 2]:
                a = {"sku": records[left["listing_id"]]["features"]["sku"], **left["identity_attributes"]}
                b = {"sku": records[right["listing_id"]]["features"]["sku"], **right["identity_attributes"]}
                add(left, right, conflict_reason(a, b), True)
            other_families = [family for family in families if family != left["family_id"]]
            if other_families:
                right = rng.choice(families[rng.choice(other_families)])
                if right["variant_id"]:
                    add(left, right, "easy_other_family", False)
    return sorted(result, key=lambda p: p["pair_id"])


def prepare_catalog(catalog, assets, audit, seed=20261213, ratios=(0.7, 0.15, 0.15), synthesize_sizes=True):
    catalog = sorted(catalog, key=lambda p: str(p["id"]))
    assignment, split_report = assign_families(catalog, assets, seed, ratios)
    forbidden = source_tokens(catalog)
    rng, id_rng = random.Random(seed), random.Random(seed ^ 0xA10302)
    family_ids = {str(p["id"]): opaque(id_rng) for p in catalog}
    asset_ids = {sha: opaque(id_rng) for sha in sorted(assets)}
    listings, truth = [], []

    def emit(product, variant, cohort, channels=CHANNELS, size=None, model=None, pack=1, physical=None, ambiguous=False):
        physical = physical or opaque(id_rng)
        color = clean(variant.get("color_description") or variant.get("color"), forbidden) or None
        color_vi = COLOR_VI.get((color or "").casefold(), color or "màu chưa rõ")
        name = clean(product.get("name"), forbidden)
        ptype = clean(product.get("product_type", "Apparel"), forbidden)
        name_vi = TYPE_VI.get(ptype, "Thời trang " + ptype)
        size_value = size if size is not None else variant.get("size")
        missing_sku_channel = rng.choice(channels)
        for channel in channels:
            listing_id = opaque(id_rng)
            sku = None if channel == missing_sku_channel else "".join(rng.choices(string.ascii_uppercase, k=16))
            forms = [f"{name} {color or ''} {size_value or ''}", f"{name_vi} {color_vi} cỡ {size_value or ''}",
                     f"{size_value or ''} / {color or ''} / {name}", f"{color_vi} – {name_vi} {name} – {size_value or ''}"]
            index = CHANNELS.index(channel)
            features = {"title": " ".join(forms[index].split()),
                "description": clean(product.get("description", ""), forbidden) + [" Everyday style.", " Dễ phối đồ.", " Xin xem kỹ thuộc tính.", " Please check the options."][index],
                "brand": clean(product.get("brand", ""), forbidden), "category": product.get("category", "APPAREL"),
                "color": color_vi if index in (1, 3) else color, "size": size_value,
                "size_state": "missing" if size_value is None else "synthetic" if size is not None else "convention",
                "size_system": "INT" if size is not None else "source_convention", "model": model, "pack": pack, "gtin": None, "sku": sku}
            if ambiguous:
                features.update(size=None, size_state="missing", model=None, pack=None)
            image_sha = rng.choice(product["_assets"]) if product.get("_assets") else None
            listings.append({"listing_id": listing_id, "channel": channel, "features": features,
                             "image_refs": [asset_ids[image_sha]] if image_sha else [], "image_level": "parent"})
            truth.append({"listing_id": listing_id, "source": audit["source"], "source_family_id": str(product["id"]),
                "source_variant_id": str(variant["id"]), "source_article_id": str(variant.get("article_id", "")),
                "family_id": family_ids[str(product["id"])], "variant_id": None if ambiguous else physical,
                "split": assignment[str(product["id"])], "cohort": cohort,
                "identity_granularity": "source_color_variant" if cohort == "base" else "synthetic_physical_variant",
                "identity_attributes": {"color": color, "size": size_value, "model": model, "pack": pack},
                "size_synthetic": size is not None, "annotation": "uncertain" if ambiguous else "generator_identity"})
        return physical

    for product in catalog:
        for variant in sorted(product["variants"], key=lambda v: str(v["id"])):
            emit(product, variant, "base")
            if synthesize_sizes and product.get("product_group") in SIZE_GROUPS:
                for size in ("S", "M", "L", "XL"):
                    emit(product, variant, "size", size=size)
    # Separate hard pools: no answer, model/pack/size conflicts and genuinely ambiguous observations.
    for split in SPLITS:
        selected = [p for p in catalog if assignment[str(p["id"])] == split]
        for product in selected[:max(1, len(selected) // 10)]:
            variant = min(product["variants"], key=lambda v: str(v["id"]))
            sized = product.get("product_group") in SIZE_GROUPS
            emit(product, variant, "hard", CHANNELS[:2], size="M" if sized else None, model="Everyday", pack=1)
            emit(product, variant, "hard", ("lazada",), size="M" if sized else None, model="Studio", pack=1)
            emit(product, variant, "hard", ("tiki",), size="M" if sized else None, model="Everyday", pack=2)
            emit(product, variant, "hard", ("lazada",), size="L" if sized else None, model="Everyday" if sized else "Travel", pack=1)
            emit(product, variant, "hard", ("woocommerce",), size="M" if sized else None, ambiguous=True)
    # Adversarial exact SKU is assigned independently of identity, only within the same split.
    for split in SPLITS:
        rows = [row for row in truth if row["split"] == split and row["cohort"] == "hard" and row["variant_id"]]
        if len(rows) >= 3:
            collision = "".join(rng.choices(string.ascii_uppercase, k=16))
            index = {row["listing_id"]: row for row in listings}
            for row in (rows[0], rows[2]):
                index[row["listing_id"]]["features"]["sku"] = collision
    bundle = {"listings": sorted(listings, key=lambda row: row["listing_id"]), "truth": sorted(truth, key=lambda row: row["listing_id"]),
        "pairs": make_pairs(listings, truth, rng),
        "assets": [{"asset_id": asset_ids[sha], "split": assignment[str(next(p["id"] for p in catalog if sha in p["_assets"]))], **assets[sha]} for sha in sorted(assets)],
        "manifest": {"schema_version": "1.0.0", "pipeline_version": __version__, "onboarding_contract_version": "2.0.0",
            "seed": seed, "source": audit["source"], "input_audit": audit, "split": split_report,
            "forbidden_tokens": sorted(forbidden), "family_assignments": {family_ids[k]: value for k, value in assignment.items()},
            "sizes_synthetic": synthesize_sizes, "restriction": "synthetic_fixture" if audit["source"] == "synthetic" else "local_research_only",
            "annotations": {"human_independent_review": "NOT_RUN", "reviewers_required": 2}, "model_training": "NOT_RUN"}}
    return bundle


def summarize(bundle):
    listing_map = {row["listing_id"]: row for row in bundle["listings"]}
    groups = defaultdict(set)
    for row in bundle["truth"]:
        if row["variant_id"]:
            groups[(row["split"], row["cohort"], row["variant_id"])].add(listing_map[row["listing_id"]]["channel"])
    known = [row for row in bundle["truth"] if row["variant_id"]]
    no_match = sum(len(groups[(row["split"], row["cohort"], row["variant_id"])]) == 1 for row in known)
    summary = {"listings": len(bundle["listings"]), "pairs": len(bundle["pairs"]),
        "by_source": dict(Counter(row["source"] for row in bundle["truth"])),
        "by_split_cohort": dict(Counter(f"{r['split']}/{r['cohort']}" for r in bundle["truth"])),
        "pairs_by_split_label": dict(Counter(f"{r['split']}/{r['label']}" for r in bundle["pairs"])),
        "hard_negative_reasons": dict(Counter(r["reason"] for r in bundle["pairs"] if r["hard_negative"])),
        "missing_fields": {key: sum(row["features"][key] is None for row in bundle["listings"]) for key in ["sku", "color", "size", "model", "gtin", "pack"]},
        "without_image": sum(not row["image_refs"] for row in bundle["listings"]),
        "known_queries": len(known), "no_match_queries": no_match, "no_match_rate": no_match / len(known) if known else None}
    if bundle["manifest"]["split"]["policy"] == "official_offer_disjoint":
        summary.update(no_match_queries=None, no_match_rate=None, no_match_protocol="NOT_DEFINED_FOR_PAIRWISE_BENCHMARK")
    else:
        summary["no_match_by_cohort"] = {}
        for cohort in sorted({row["cohort"] for row in known}):
            rows = [row for row in known if row["cohort"] == cohort]
            absent = sum(len(groups[(row["split"], cohort, row["variant_id"])]) == 1 for row in rows)
            summary["no_match_by_cohort"][cohort] = {"known_queries": len(rows), "no_match_queries": absent, "rate": absent / len(rows)}
    return summary


def logical_hash(bundle):
    return digest({"listings": bundle["listings"], "truth": bundle["truth"], "pairs": bundle["pairs"],
                   "assets": [{k: v for k, v in row.items() if k != "read_path"} for row in bundle["assets"]],
                   "families": bundle["manifest"]["family_assignments"], "seed": bundle["manifest"]["seed"]})
