#!/usr/bin/env bash
# Chạy lưới validation của AI-02 cho cả bốn bộ, lần lượt (mỗi lượt dùng hết nhân CPU).
cd "$(dirname "$0")"
PY=../.venv/Scripts/python.exe
for s in hm m5ca m5tx m5wi; do
  echo "[$(date +%H:%M:%S)] validation $s"
  $PY -X utf8 b3_mo_phong.py $s val > out/log_sim_${s}_val.txt 2>&1 || { echo "LỖI $s"; exit 1; }
done
echo "[$(date +%H:%M:%S)] XONG_VAL"
