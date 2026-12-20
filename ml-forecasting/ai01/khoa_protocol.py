"""Ghi mã băm của protocol, code, mô hình và các lựa chọn TRƯỚC khi chạy test.  python khoa_protocol.py
Từ chối khoá nếu đã có bất kỳ tệp kết quả test nào."""
import hashlib, json, sys, time
from pathlib import Path

HERE = Path(__file__).resolve().parent
OUT = HERE / "out"
FILES = ["PROTOCOL.md", "a1_du_lieu.py", "a2_train.py", "a3_mo_phong.py", "a4_bao_cao.py", "may_mo_phong.py", "kiem_may_mo_phong.py", "kiem_dac_trung.py",
         "out/de_xuat.json", "out/hm_chon.json", "out/m5ca_chon.json", "out/m5tx_chon.json", "out/m5wi_chon.json",
         "out/hm_panel.npz", "out/m5_panel.npz", "out/hm_pred_val.npz", "out/m5_pred_val.npz",
         "out/hm_models/pois.json", "out/hm_models/nb2.json", "out/hm_models/lgbm.txt", "out/hm_models/phan_tan.json",
         "out/m5_models/pois.json", "out/m5_models/nb2.json", "out/m5_models/lgbm.txt", "out/m5_models/phan_tan.json"]
TEST = [f"out/{d}_pred_test.npz" for d in ("hm", "m5")] + [f"out/{d}_du_bao_test.json" for d in ("hm", "m5")] + [f"out/{d}_sim_test.npz" for d in ("hm", "m5ca", "m5tx", "m5wi")]

found = [t for t in TEST if (HERE / t).exists()]
if found:
    sys.exit(f"KHÔNG khoá: đã có tệp test {found}")
h = {}
for f in FILES:
    m = hashlib.sha256()
    with open(HERE / f, "rb") as fh:
        for blk in iter(lambda: fh.read(1 << 20), b""):
            m.update(blk)
    h[f] = m.hexdigest()
rec = {"khoa_luc": time.strftime("%Y-%m-%d %H:%M:%S"), "chua_co_tep_test": True, "sha256": h}
(OUT / "KHOA_PROTOCOL.json").write_text(json.dumps(rec, indent=1, ensure_ascii=False), encoding="utf-8")
print(json.dumps(rec, indent=1, ensure_ascii=False))
