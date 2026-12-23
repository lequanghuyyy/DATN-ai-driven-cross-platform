"""Synthetic fixtures only: positive controls and adversarial leakage regressions."""
import copy
import csv
import hashlib
import json
from pathlib import Path

import pytest

from sku_matching.__main__ import main
from sku_matching.artifacts import load_bundle, save_bundle
from sku_matching.dataset import prepare_catalog, logical_hash, feature_record, FEATURES
from sku_matching.dataset import summarize
from sku_matching.external import prepare_wdc
from sku_matching.io import DatasetError, load_catalog, load_articles
from sku_matching.labels import consensus
from sku_matching.validation import validate_bundle

FIXTURE = Path(__file__).resolve().parents[1] / "sku_matching/fixtures"


@pytest.fixture
def bundle():
    catalog, assets, audit = load_catalog(FIXTURE / "catalog.json", images_root=FIXTURE / "images", source="synthetic")
    result = prepare_catalog(catalog, assets, audit)
    validate_bundle(result)
    return result


def test_base_counts_and_free_preserved_in_source():
    path = FIXTURE / "catalog.json"
    before = hashlib.sha256(path.read_bytes()).hexdigest()
    catalog, assets, audit = load_catalog(path, images_root=FIXTURE / "images", source="synthetic")
    dataset = prepare_catalog(catalog, assets, audit)
    assert sum(row["cohort"] == "base" for row in dataset["truth"]) == audit["variants"] * 4 == 72
    assert all(v["size"] == "FREE" for product in catalog for v in product["variants"])
    assert {r["features"]["size"] for r in dataset["listings"] if r["features"]["size_state"] == "synthetic"} == {"S", "M", "L", "XL"}
    assert hashlib.sha256(path.read_bytes()).hexdigest() == before


def test_reproducible_after_reordering_source_and_across_outputs(tmp_path):
    catalog, assets, audit = load_catalog(FIXTURE / "catalog.json", images_root=FIXTURE / "images", source="synthetic")
    left = prepare_catalog(catalog, assets, audit)
    reordered = copy.deepcopy(catalog[::-1])
    for product in reordered:
        product["variants"].reverse()
    right = prepare_catalog(reordered, assets, audit)
    assert logical_hash(left) == logical_hash(right)
    a, b = save_bundle(left, tmp_path / "a"), save_bundle(right, tmp_path / "b")
    assert a["logical_sha256"] == b["logical_sha256"] and a["file_sha256"] == b["file_sha256"]
    assert load_bundle(tmp_path / "a")["manifest"]["validation"]["status"] == "PASS"


def test_shared_pixels_connect_families_before_split(tmp_path):
    catalog = json.loads((FIXTURE / "catalog.json").read_text())
    # Different bytes/path/encoding whitespace; identical decoded RGB pixels.
    (tmp_path / "a.ppm").write_text("P3\n1 1\n255\n1 2 3\n")
    (tmp_path / "b.ppm").write_text("P3\n# alternative encoding\n1 1\n255\n1   2   3\n")
    for i, product in enumerate(catalog):
        product["images"] = ["a.ppm"] if i == 0 else ["b.ppm"] if i == 1 else []
    path = tmp_path / "catalog.json"
    path.write_text(json.dumps(catalog))
    records, assets, audit = load_catalog(path, images_root=tmp_path, source="synthetic")
    data = prepare_catalog(records, assets, audit)
    identities = {row["source_family_id"]: row["split"] for row in data["truth"]}
    assert identities[catalog[0]["id"]] == identities[catalog[1]["id"]]
    assert len(assets) == 2 and len({a["pixel_sha256"] for a in assets.values()}) == 1
    assert data["manifest"]["split"]["connected_components"] == 11
    validate_bundle(data)
    data["assets"][1]["split"] = "test" if data["assets"][0]["split"] != "test" else "train"
    with pytest.raises(DatasetError, match="image"):
        validate_bundle(data)


@pytest.mark.parametrize("endpoint", ["left_id", "right_id"])
def test_both_pair_endpoints_must_be_in_the_pair_split(bundle, endpoint):
    pair = next(p for p in bundle["pairs"] if p["split"] == "train" and p["cohort"] == "base")
    other = next(t for t in bundle["truth"] if t["split"] == "test" and t["cohort"] == "base")
    pair[endpoint] = other["listing_id"]
    with pytest.raises(DatasetError, match="endpoint crosses splits"):
        validate_bundle(bundle)


def test_family_cross_split_is_rejected(bundle):
    train = next(t for t in bundle["truth"] if t["split"] == "train")
    other = next(t for t in bundle["truth"] if t["split"] == "test")
    other.update(family_id=train["family_id"], variant_id=None)
    with pytest.raises(DatasetError, match="family crosses"):
        validate_bundle(bundle)


@pytest.mark.parametrize("field", ["source_variant_id", "source_article_id", "source_family_id"])
def test_source_record_cross_split_is_rejected(bundle, field):
    train = next(t for t in bundle["truth"] if t["split"] == "train")
    other = next(t for t in bundle["truth"] if t["split"] == "test")
    other[field] = train[field]
    with pytest.raises(DatasetError, match="source record crosses"):
        validate_bundle(bundle)


def test_reversed_duplicate_and_contradictory_labels_fail(bundle):
    pair = bundle["pairs"][0]
    pair["label"] = "different" if pair["label"] == "same" else "same"
    with pytest.raises(DatasetError, match="contradictory"):
        validate_bundle(bundle)
    pair["label"] = "same" if pair["label"] == "different" else "different"
    duplicate = copy.deepcopy(pair)
    duplicate["left_id"], duplicate["right_id"] = duplicate["right_id"], duplicate["left_id"]
    duplicate["pair_id"] = "new-pair"
    bundle["pairs"].append(duplicate)
    with pytest.raises(DatasetError, match="duplicate/reversed"):
        validate_bundle(bundle)


def test_uncertain_never_enters_fit(bundle):
    uncertain = next(p for p in bundle["pairs"] if p["label"] == "uncertain")
    uncertain["fit_eligible"] = True
    with pytest.raises(DatasetError, match="uncertain pair"):
        validate_bundle(bundle)


@pytest.mark.parametrize("field", ["source_family_id", "source_variant_id", "source_article_id", "family_id", "variant_id"])
def test_raw_or_truth_identity_cannot_enter_text_embeddings(bundle, field):
    truth = next(row for row in bundle["truth"] if row["variant_id"])
    listing = next(row for row in bundle["listings"] if row["listing_id"] == truth["listing_id"])
    listing["features"]["description"] += " " + truth[field]
    bundle["manifest"]["forbidden_tokens"] = []
    with pytest.raises(DatasetError, match="identity leaked"):
        validate_bundle(bundle)


def test_no_path_or_answer_columns_in_feature_projection(bundle):
    record = bundle["listings"][0]
    assert set(feature_record(record)) == FEATURES
    assert not {"image_refs", "listing_id", "split", "variant_id", "read_path"}.intersection(feature_record(record))
    record["features"]["label"] = "same"
    with pytest.raises(DatasetError, match="feature/answer"):
        feature_record(record)


def test_image_ids_are_never_text_encoder_inputs(bundle):
    for listing in bundle["listings"]:
        assert all(asset not in json.dumps(feature_record(listing)) for asset in listing["image_refs"])
    record = next(row for row in bundle["listings"] if row["image_refs"])
    record["features"]["description"] += " " + record["image_refs"][0]
    with pytest.raises(DatasetError, match="identity leaked"):
        validate_bundle(bundle)


def test_hard_cases_include_size_color_model_pack_exact_sku_and_no_answer(bundle):
    reasons = {p["reason"] for p in bundle["pairs"] if p["hard_negative"]}
    assert {"size_conflict", "color_conflict", "model_conflict", "pack_conflict", "same_sku_different_identity"} <= reasons
    assert any(t["cohort"] == "hard" and t["variant_id"] is None for t in bundle["truth"])
    assert any(len({r["listing_id"] for r in bundle["truth"] if r["variant_id"] == t["variant_id"]}) == 1 for t in bundle["truth"] if t["variant_id"])


def test_checksum_tamper_and_no_overwrite(bundle, tmp_path):
    path = tmp_path / "out"
    save_bundle(bundle, path)
    with pytest.raises(DatasetError, match="new/empty"):
        save_bundle(bundle, path)
    (path / "pairs.jsonl").write_text("{}\n")
    with pytest.raises(DatasetError, match="checksum"):
        load_bundle(path)


def test_restricted_output_cannot_be_written_into_tracked_code(bundle):
    bundle["manifest"]["restriction"] = "local_research_only"
    with pytest.raises(DatasetError, match="gitignored"):
        save_bundle(bundle, FIXTURE.parent / "restricted-output-must-not-exist")
    assert not (FIXTURE.parent / "restricted-output-must-not-exist").exists()


def test_original_articles_csv_preserves_zeroes_without_sales_or_images(tmp_path):
    path = tmp_path / "articles.csv"
    fields = ["article_id", "product_code", "prod_name", "product_group_name", "product_type_name", "colour_group_name", "detail_desc"]
    with path.open("w", encoding="utf-8-sig", newline="") as stream:
        writer = csv.DictWriter(stream, fieldnames=fields)
        writer.writeheader()
        writer.writerow(dict(zip(fields, ["0000123401", "0001234", "Field tee", "Garment Upper body", "T-shirt", "Navy", "Soft cotton"])))
    records, assets, audit = load_articles(path)
    assert records[0]["id"] == "0001234" and records[0]["variants"][0]["article_id"] == "0000123401"
    assert not assets and audit["variants"] == 1
    assert records[0]["variants"][0]["size"] == "FREE"


def wdc_files(tmp_path):
    raw = tmp_path / "raw"
    raw.mkdir()
    paths = {}
    for i, split in enumerate(("train", "validation", "test")):
        row = {"id_left": 10 * i + 1, "id_right": 10 * i + 2, "cluster_id_left": 100, "cluster_id_right": 100,
               "title_left": "Orchard cotton tee", "title_right": "Cotton Orchard tee", "brand_left": "Orchard", "brand_right": "Orchard", "label": 1}
        path = raw / f"{split}.jsonl"
        path.write_text(json.dumps(row) + "\n")
        paths[split] = path
    return paths


def test_wdc_keeps_original_splits_and_reports_seen_entities_separately(tmp_path):
    data = prepare_wdc(wdc_files(tmp_path))
    result = validate_bundle(data)
    assert result["family_policy"] == "official_offer_disjoint" and result["family_overlap"] == 1
    assert len(data["listings"]) == 6
    assert {p["split"] for p in data["pairs"]} == {"train", "validation", "test"}
    assert save_bundle(data, tmp_path / "out")["summary"]["no_match_rate"] is None


def test_wdc_duplicate_offer_across_splits_is_rejected(tmp_path):
    paths = wdc_files(tmp_path)
    paths["test"].write_bytes(paths["train"].read_bytes())
    with pytest.raises(DatasetError, match="official splits"):
        prepare_wdc(paths)


def test_two_independent_reviews_and_disagreement():
    rows = [{"left_id": "a", "right_id": "b", "reviewer_id": "reviewer-a", "label": "same"}]
    assert consensus(rows)[0]["label"] == "uncertain"
    assert not consensus(rows)[0]["fit_eligible"]
    rows.append({"left_id": "b", "right_id": "a", "reviewer_id": "reviewer-b", "label": "different"})
    assert consensus(rows)[0]["needs_adjudication"]
    rows[1]["label"] = "same"
    assert consensus(rows)[0]["fit_eligible"]
    with pytest.raises(DatasetError, match="duplicate vote"):
        consensus(rows + [rows[0]])
    with pytest.raises(DatasetError, match="not negative"):
        consensus([{**rows[0], "label": ""}])


def test_cli_prepare_and_manifest(tmp_path, capsys):
    out = tmp_path / "out"
    assert main(["prepare", "--source", "synthetic", "--catalog", str(FIXTURE / "catalog.json"),
                 "--images-root", str(FIXTURE / "images"), "--out", str(out)]) == 0
    result = json.loads(capsys.readouterr().out)
    assert len(result["logical_sha256"]) == 64
    assert main(["manifest", "--dataset", str(out)]) == 0
    assert json.loads(capsys.readouterr().out)["logical_sha256"] == result["logical_sha256"]


def test_catalog_csv_bom_identity_consistency_and_missing_rows(tmp_path):
    catalog = json.loads((FIXTURE / "catalog.json").read_text())
    rows = []
    for p in catalog:
        for v in p["variants"]:
            rows.append({"uuid_bien_the": v["id"], "uuid_san_pham": p["id"], "master_sku": p["master_sku"], "sku_bien_the": v["sku"],
                         "mau_ascii": v["color"], "ten_mau": v["color_description"], "size": v["size"], "ma_article_H&M": v["article_id"], "gia_vnd": str(v["price_minor"])})
    path = tmp_path / "catalog.csv"

    def write(values):
        with path.open("w", encoding="utf-8-sig", newline="") as stream:
            writer = csv.DictWriter(stream, fieldnames=list(rows[0]))
            writer.writeheader()
            writer.writerows(values)

    write(rows)
    assert load_catalog(FIXTURE / "catalog.json", path, source="synthetic")[2]["csv"]["status"] == "PASS"
    write(rows[:-1])
    with pytest.raises(DatasetError, match="coverage mismatch"):
        load_catalog(FIXTURE / "catalog.json", path, source="synthetic")


def test_duplicate_source_identity_and_image_escape_rejected(tmp_path):
    catalog = json.loads((FIXTURE / "catalog.json").read_text())
    catalog[1]["variants"][0]["id"] = catalog[0]["variants"][0]["id"]
    path = tmp_path / "catalog.json"
    path.write_text(json.dumps(catalog))
    with pytest.raises(DatasetError, match="duplicate variant ID"):
        load_catalog(path)
    catalog[0]["images"] = ["../escaped.ppm"]
    path.write_text(json.dumps(catalog))
    with pytest.raises(DatasetError, match="image path escapes"):
        load_catalog(path, images_root=tmp_path)


def test_cli_original_route_does_not_require_sales_or_remote_download(tmp_path, capsys):
    path = tmp_path / "articles.csv"
    path.write_text("article_id,product_code,prod_name,product_group_name,product_type_name,colour_group_name\n0000123401,0001234,Field tee,Garment Upper body,T-shirt,Navy\n")
    before = path.read_bytes()
    assert main(["prepare", "--source", "hm-original", "--articles", str(path), "--out", str(tmp_path / "out")]) == 0
    assert json.loads(capsys.readouterr().out)["summary"]["by_source"]["hm_original"] > 0
    assert path.read_bytes() == before


def test_cli_two_csv_reviewers(tmp_path, capsys):
    paths = []
    for reviewer in ("a", "b"):
        path = tmp_path / f"{reviewer}.csv"
        path.write_text(f"reviewer_id,left_id,right_id,label\n{reviewer},left,right,same\n")
        paths.extend(["--reviews", str(path)])
    assert main(["review-labels", *paths, "--out", str(tmp_path / "consensus")]) == 0
    assert json.loads(capsys.readouterr().out)["fit_eligible"] == 1


def test_wdc_negative_label_and_cluster_conflict(tmp_path):
    paths = wdc_files(tmp_path)
    row = json.loads(paths["train"].read_text())
    row.update(cluster_id_right=101, label=0, is_hard_negative=True)
    paths["train"].write_text(json.dumps(row) + "\n")
    data = prepare_wdc(paths)
    assert any(pair["hard_negative"] and pair["label"] == "different" for pair in data["pairs"])
    validate_bundle(data)
    row["label"] = 1
    paths["train"].write_text(json.dumps(row) + "\n")
    with pytest.raises(DatasetError, match="contradicts"):
        prepare_wdc(paths)


def test_wdc_exception_cannot_disable_hm_family_leakage_checks(bundle):
    bundle["manifest"]["split"]["policy"] = "official_offer_disjoint"
    with pytest.raises(DatasetError, match="only valid for WDC"):
        validate_bundle(bundle)


def add_private_feature(bundle, attack):
    data = copy.deepcopy(bundle)
    target = next(row for row in data["truth"] if row["variant_id"])
    listing = next(row for row in data["listings"] if row["listing_id"] == target["listing_id"])
    asset = data["assets"][0]
    if attack in {"variant_id", "family_id", "source_variant_id", "source_family_id"}:
        listing["features"]["sku"] = "PREFIX-" + target[attack].upper() + "-SUFFIX"
    elif attack == "listing_id":
        listing["features"]["sku"] = "PREFIX-" + listing["listing_id"] + "-SUFFIX"
    elif attack == "asset_id":
        listing["features"]["sku"] = "PREFIX-" + asset["asset_id"] + "-SUFFIX"
    elif attack == "pair_id":
        listing["features"]["sku"] = "PREFIX-" + data["pairs"][0]["pair_id"] + "-SUFFIX"
    elif attack == "uuid_adjacent_hex":
        listing["features"]["sku"] = "dead" + target["variant_id"] + "beef"
    elif attack in {"overlap_variant_id", "overlap_family_id"}:
        listing["features"]["sku"] = "aaaaaaaa-bbbb-cccc-dddd-eeee" + target[attack.removeprefix("overlap_")]
    elif attack == "byte_sha256":
        listing["features"]["description"] += " " + asset["byte_sha256"]
    elif attack == "pixel_sha256":
        listing["features"]["description"] += " dead" + asset["pixel_sha256"].upper() + "beef"
    else:
        path = asset["read_path"]
        if attack == "read_path_slashes":
            path = path.replace("\\", "/").upper()
        elif attack == "read_path_escaped":
            path = path.replace("\\", "\\\\")
        listing["features"]["description"] += " prefix-" + path + "-suffix"
    return data


def assert_private_feature_rejected_everywhere(bundle, tmp_path, poisoned, reason):
    with pytest.raises(DatasetError, match=reason):
        validate_bundle(poisoned)
    with pytest.raises(DatasetError, match=reason):
        save_bundle(poisoned, tmp_path / "must-not-be-written")
    assert not (tmp_path / "must-not-be-written").exists()

    # Recompute every integrity value, so load must reject semantic leakage,
    # rather than accidentally passing the test only because a checksum is stale.
    out = tmp_path / "disk"
    manifest = save_bundle(bundle, out)
    payload = "".join(json.dumps(row, ensure_ascii=False, sort_keys=True) + "\n" for row in poisoned["listings"]).encode()
    (out / "listings.jsonl").write_bytes(payload)
    poisoned["manifest"] = copy.deepcopy(manifest)
    poisoned["manifest"]["file_sha256"]["listings.jsonl"] = hashlib.sha256(payload).hexdigest()
    poisoned["manifest"]["logical_sha256"] = logical_hash(poisoned)
    poisoned["manifest"]["summary"] = summarize(poisoned)
    (out / "split_manifest.json").write_text(json.dumps(poisoned["manifest"]), encoding="utf-8")
    with pytest.raises(DatasetError, match=reason):
        load_bundle(out)


@pytest.mark.parametrize("attack", ["variant_id", "family_id", "listing_id", "asset_id", "pair_id", "source_variant_id", "source_family_id",
                                   "uuid_adjacent_hex", "byte_sha256", "pixel_sha256", "read_path", "read_path_slashes", "read_path_escaped"])
def test_review_r1_private_values_rejected_in_memory_save_and_rehashed_load(bundle, tmp_path, attack):
    poisoned = add_private_feature(bundle, attack)
    reason = "private asset hash/path leaked" if attack in {"byte_sha256", "pixel_sha256", "read_path", "read_path_slashes", "read_path_escaped"} else "identity leaked"
    assert_private_feature_rejected_everywhere(bundle, tmp_path, poisoned, reason)


@pytest.mark.parametrize("field", ["variant_id", "family_id"])
def test_review_r2_overlapping_uuid_rejected_in_memory_save_and_rehashed_load(bundle, tmp_path, field):
    poisoned = add_private_feature(bundle, "overlap_" + field)
    assert_private_feature_rejected_everywhere(bundle, tmp_path, poisoned, "identity leaked")


@pytest.mark.parametrize("control", ["unknown_uuid", "longer_gtin", "public_url", "unknown_digest", "overlapping_unknown_uuid"])
def test_review_r1_valid_sku_attributes_save_and_load(bundle, tmp_path, control):
    features = bundle["listings"][0]["features"]
    if control == "unknown_uuid":
        features["sku"] = "RETAIL-aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee-NAVY"
    elif control == "overlapping_unknown_uuid":
        features["sku"] = "aaaaaaaa-bbbb-cccc-dddd-eeee" + "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
    elif control == "longer_gtin":
        token = next(value for value in bundle["manifest"]["forbidden_tokens"] if value.isdecimal() and len(value) == 6)
        body = "99" + token + "1234"
        features["gtin"] = body + str((-sum(int(c) * (1 if i % 2 == 0 else 3) for i, c in enumerate(body))) % 10)
        features["model"] = "Studio/2026 Alpha-M"
    elif control == "public_url":
        features["description"] += " See https://shop.example/items/navy-top for care instructions."
        features["sku"] = "ORCHARD/NAVY-M"
    else:
        features["model"] = "abcdef" * 10 + "abcd"
        assert features["model"] not in {a[key] for a in bundle["assets"] for key in ("byte_sha256", "pixel_sha256")}
    validate_bundle(bundle)
    save_bundle(bundle, tmp_path / "valid")
    assert load_bundle(tmp_path / "valid")["listings"][0]["features"] == features
