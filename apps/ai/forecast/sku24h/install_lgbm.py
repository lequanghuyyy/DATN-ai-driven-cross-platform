"""Cài mô hình LightGBM + độ phân tán NB của nghiên cứu ai01 vào thư mục models/ của dịch vụ (thư mục này không commit).

    python -m forecast.sku24h.install_lgbm --booster <lgbm.txt> --dispersion <phan_tan.json> [--out apps/ai/models]

Chép booster thành `sku24h_lgbm_hm.txt` và ghi tệp đi kèm `sku24h_lgbm_hm.json` (cột, sha256, độ phân tán theo dạng đã
chọn trong `form`). Từ chối booster sai cột hoặc không phải mục tiêu Poisson. Dịch vụ nạp mô hình ở lần gọi đầu, nên
cài xong phải khởi động lại. Đặt `SKU24H_LGBM` để trỏ tới booster ở chỗ khác (tệp đi kèm = cùng đường dẫn, đuôi .json).
"""
from __future__ import annotations

import argparse
import hashlib
import json
import re
from pathlib import Path

from .features import GBM_COLUMNS
from .lgbm import LgbmModel, sidecar

NAME = "sku24h_lgbm_hm"
RESEARCH_NAMES = {"lgbm": "lgbm", "mean7": "tb7", "poisson": "pois"}  # tên ở dịch vụ -> tên trong phan_tan.json


def chosen_dispersion(phan_tan: dict) -> tuple[dict, dict]:
    """Tham số [a, b] theo dạng đã chọn trên validation cho từng mô hình, kèm tên dạng."""
    form = {k: phan_tan["form"][r] for k, r in RESEARCH_NAMES.items()}
    return {k: phan_tan["disp"][r][form[k]] for k, r in RESEARCH_NAMES.items()}, form


def install(booster: Path, dispersion: Path, out: Path, meta: dict | None = None) -> Path:
    import lightgbm as lgb
    raw, dtext = Path(booster).read_bytes(), Path(dispersion).read_bytes()
    b = lgb.Booster(model_str=raw.decode("utf-8"))
    if b.feature_name() != GBM_COLUMNS:
        raise ValueError(f"booster có cột {b.feature_name()}, dịch vụ cần {GBM_COLUMNS}")
    if not re.search(rb"^objective=poisson\b", raw, re.M):
        raise ValueError("booster không phải mục tiêu Poisson")
    phan_tan = json.loads(dtext.decode("utf-8"))
    disp, form = chosen_dispersion(phan_tan)
    meta = {**(meta or {}), "booster_file": Path(booster).name, "num_trees": b.num_trees(), "feature_dtype": "float32",
            "dispersion_file": Path(dispersion).name, "dispersion_sha256": hashlib.sha256(dtext).hexdigest(), "dispersion_form": form,
            "research_names": RESEARCH_NAMES}
    out = Path(out)
    out.mkdir(parents=True, exist_ok=True)
    target = out / f"{NAME}.txt"
    target.write_bytes(raw)
    target.with_suffix(".json").write_text(json.dumps(sidecar(raw, disp, meta), indent=1, ensure_ascii=False), encoding="utf-8")
    LgbmModel.load(target)  # đọc lại đúng đường mà dịch vụ dùng
    return target


def main(argv=None) -> None:
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--booster", type=Path, required=True, help="lgbm.txt của nghiên cứu")
    ap.add_argument("--dispersion", type=Path, required=True, help="phan_tan.json của nghiên cứu")
    ap.add_argument("--out", type=Path, default=Path(__file__).resolve().parents[2] / "models")
    ap.add_argument("--source", default="hm", help="bộ dữ liệu đã train (ghi vào meta)")
    ap.add_argument("--label", default=None, help="nhãn bằng chứng (ghi vào meta)")
    a = ap.parse_args(argv)
    target = install(a.booster, a.dispersion, a.out, {"source": a.source, **({"label": a.label} if a.label else {})})
    side = json.loads(target.with_suffix(".json").read_text(encoding="utf-8"))
    print(f"đã cài {target} ({side['meta']['num_trees']} cây, sha256 {side['sha256']})")
    print(f"độ phân tán: {side['dispersion']}")


if __name__ == "__main__":
    main()
