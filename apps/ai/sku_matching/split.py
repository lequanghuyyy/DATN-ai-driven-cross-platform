"""Split connected families before listing/pair augmentation."""
import math
import random

from .io import require

SPLITS = ("train", "validation", "test")


def assign_families(catalog, assets, seed, ratios=(0.7, 0.15, 0.15)):
    require(len(ratios) == 3 and all(r > 0 for r in ratios) and abs(sum(ratios) - 1) < 1e-9, "split ratios must be positive and sum to 1")
    parent = {str(p["id"]): str(p["id"]) for p in catalog}

    def find(key):
        while parent[key] != key:
            parent[key] = parent[parent[key]]
            key = parent[key]
        return key

    image_owner = {}
    for product in catalog:
        family = str(product["id"])
        for sha in product.get("_assets", []):
            for identity in (sha, assets[sha]["pixel_sha256"]):
                if identity in image_owner:
                    left, right = sorted((find(family), find(image_owner[identity])))
                    parent[right] = left
                image_owner[identity] = family
    groups = {}
    for family in sorted(parent):
        groups.setdefault(find(family), []).append(family)
    components = list(groups.values())
    random.Random(seed).shuffle(components)
    components.sort(key=lambda values: -len(values))
    exact = [len(catalog) * ratio for ratio in ratios]
    targets = [math.floor(n) for n in exact]
    for i in sorted(range(3), key=lambda i: (-(exact[i] - targets[i]), i))[:len(catalog) - sum(targets)]:
        targets[i] += 1
    counts, assignment = [0, 0, 0], {}
    for component in components:
        selected = max(range(3), key=lambda i: (targets[i] - counts[i], -i))
        counts[selected] += len(component)
        assignment.update({family: SPLITS[selected] for family in component})
    return assignment, {"ratios": dict(zip(SPLITS, ratios)), "target_families": dict(zip(SPLITS, targets)),
                        "actual_families": dict(zip(SPLITS, counts)), "connected_components": len(components),
                        "largest_component": max(map(len, components)), "policy": "family_and_image_component_disjoint"}
