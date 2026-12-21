#!/usr/bin/env bash
# Chạy bước test MỘT LẦN, sau khi đã khoá protocol (khoa_protocol.py). Dùng: bash chay_test.sh
set -u
cd "$(dirname "$0")"
PY=../.venv/Scripts/python.exe
[ -f out/KHOA_PROTOCOL.json ] || { echo "Chưa khoá protocol"; exit 1; }
step() { echo "[$(date +%H:%M:%S)] $*"; }
step "dự báo H&M";  $PY -X utf8 a2_train.py hm test > out/log_a2_hm_test.txt 2>&1 || { echo "LỖI a2 hm"; exit 1; }
step "dự báo M5";   $PY -X utf8 a2_train.py m5 test > out/log_a2_m5_test.txt 2>&1 || { echo "LỖI a2 m5"; exit 1; }
for s in hm m5ca m5tx m5wi; do
  step "mô phỏng $s"; $PY -X utf8 a3_mo_phong.py $s test > out/log_sim_${s}_test.txt 2>&1 || { echo "LỖI a3 $s"; exit 1; }
done
step "báo cáo";     $PY -X utf8 a4_bao_cao.py > out/log_bao_cao_test.txt 2>&1 || { echo "LỖI a4"; exit 1; }
step "XONG_TEST"
