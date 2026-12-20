"""Ghi mã băm của protocol, code, dữ liệu, mô hình AI-01 dùng lại và các lựa chọn TRƯỚC khi chạy test.  python khoa.py
Từ chối khoá nếu đã có bất kỳ tệp kết quả test nào của AI-02."""
import hashlib, json, sys, time
from pathlib import Path

HERE = Path(__file__).resolve().parent
OUT = HERE / "out"
FILES = ["PROTOCOL.md", "b1_du_lieu.py", "b2_ti_le.py", "b3_mo_phong.py", "b4_bao_cao.py", "may_ai02.py", "kiem_may.py", "kiem_du_lieu.py", "chon.py", "chay_test.sh", "chay_val.sh",
         "out/chon.json", "out/ti_le_chon.json", "out/them_val.json", "out/du_lieu.json", "out/m5x_panel.npz", "out/m5_pred_test2.npz",
         "../ai01/a2_train.py", "../ai01/a3_mo_phong.py", "../ai01/may_mo_phong.py", "../ai01/out/KHOA_PROTOCOL.json",
         "../ai01/out/hm_panel.npz", "../ai01/out/m5_panel.npz", "../ai01/out/hm_pred_test.npz", "../ai01/out/m5_pred_val.npz", "../ai01/out/hm_pred_val.npz",
         "../ai01/out/m5_models/lgbm.txt", "../ai01/out/m5_models/phan_tan.json", "../ai01/out/m5_models/pois.json", "../ai01/out/m5_models/nb2.json"]
TEST = [f"out/{d}_sim_test.npz" for d in ("hm", "m5ca", "m5tx", "m5wi")] + ["out/ti_le_test.json", "out/KET_QUA_TEST.md"]

found = [t for t in TEST if (HERE / t).exists()]
if found:
    sys.exit(f"KHÔNG khoá: đã có tệp test {found}")
if (OUT / "KHOA_PROTOCOL.json").exists():
    sys.exit("KHÔNG khoá: đã khoá rồi")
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
