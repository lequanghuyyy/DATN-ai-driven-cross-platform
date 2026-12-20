#!/usr/bin/env bash
# Chạy tập test của AI-02 MỘT lần, sau khi đã khoá (khoa.py). Kiểm mã băm trước khi chạy.
cd "$(dirname "$0")"
PY=../.venv/Scripts/python.exe
$PY -X utf8 - <<'PYEOF' || exit 1
import hashlib, json, sys
from pathlib import Path
k = json.loads(Path("out/KHOA_PROTOCOL.json").read_text(encoding="utf-8"))
bad = []
for f, want in k["sha256"].items():
    if f == "PROTOCOL.md":
        continue        # chỉ được thêm phần kết quả vào cuối sau test; trước test vẫn kiểm bên dưới
    m = hashlib.sha256(Path(f).read_bytes()).hexdigest()
    if m != want:
        bad.append(f)
p = hashlib.sha256(Path("PROTOCOL.md").read_bytes()).hexdigest()
if p != k["sha256"]["PROTOCOL.md"]:
    bad.append("PROTOCOL.md")
if bad:
    sys.exit(f"Mã băm khác khi khoá: {bad}")
print("mã băm khớp khi khoá", k["khoa_luc"])
PYEOF
for s in m5ca m5tx m5wi hm; do
  echo "[$(date +%H:%M:%S)] test $s"
  $PY -X utf8 b3_mo_phong.py $s test > out/log_sim_${s}_test.txt 2>&1 || { echo "LỖI $s"; exit 1; }
done
$PY -X utf8 b2_ti_le.py test > out/log_ti_le_test.txt 2>&1 || { echo "LỖI tỉ lệ"; exit 1; }
$PY -X utf8 b4_bao_cao.py test > out/log_bao_cao_test.txt 2>&1 || { echo "LỖI báo cáo"; exit 1; }
echo "[$(date +%H:%M:%S)] XONG_TEST"
