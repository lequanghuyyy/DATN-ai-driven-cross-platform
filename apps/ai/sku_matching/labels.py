"""Two independent, pseudonymous reviews; disagreement is uncertain, never negative."""
from collections import defaultdict

from .io import require


def consensus(reviews):
    votes = defaultdict(dict)
    for row in reviews:
        require(row.get("reviewer_id") and row.get("left_id") and row.get("right_id"), "reviewer and pair IDs are required")
        require(row["left_id"] != row["right_id"], "cannot annotate a self pair")
        require(row.get("label") in {"same", "different", "uncertain"}, "missing labels are not negative")
        key = tuple(sorted((row["left_id"], row["right_id"])))
        require(row["reviewer_id"] not in votes[key], "duplicate vote by the same reviewer")
        votes[key][row["reviewer_id"]] = row["label"]
    result = []
    for (left, right), decisions in sorted(votes.items()):
        values = set(decisions.values())
        agreed = len(decisions) >= 2 and len(values) == 1
        label = next(iter(values)) if agreed else "uncertain"
        result.append({"left_id": left, "right_id": right, "label": label, "fit_eligible": agreed and label != "uncertain",
                       "reviewer_count": len(decisions), "needs_adjudication": not agreed or label == "uncertain"})
    return result
