"""Sinh MỘT file notebook tự đủ cho Colab: nhúng mã nguồn, tự tải dữ liệu, chạy cả quy trình v2."""
import json
import pathlib

ROOT = pathlib.Path(__file__).resolve().parents[1]
OUT = ROOT / "colab" / "octoflow_forecast_colab.ipynb"

SOURCES = ["features", "baselines", "train", "exp_common", "prepare", "prepare_m5", "run_baselines",
           "run_chronos", "run_lgb", "run_nn", "run_gru", "run_ets", "analyze_v2", "analyze_interim"]


def md(text):
    return {"cell_type": "markdown", "metadata": {}, "source": text.strip("\n").splitlines(True)}


def code(text):
    return {"cell_type": "code", "metadata": {}, "execution_count": None, "outputs": [], "source": text.strip("\n").splitlines(True)}


tuned = json.loads((ROOT / "results/tuning.json").read_text(encoding="utf-8"))["best"]["params"]
protocol = (ROOT / "PROTOCOL_v2.md").read_text(encoding="utf-8")

cells = [
    md("""
# Octoflow – huấn luyện & đánh giá mô hình dự báo nhu cầu 7 ngày theo SKU (v2)

**Một file duy nhất, tự đủ.** Không cần upload gì: notebook tự ghi mã nguồn, tự tải dữ liệu
(UCI Online Retail II, M5/Walmart, Chronos-Bolt) rồi chạy toàn bộ quy trình theo giao thức bên dưới.

**Cách chạy:** Runtime → Change runtime type → **GPU (T4)** → Runtime → **Run all**.

| Việc | Thiết bị |
|---|---|
| Mạng nơ-ron (Conv1d + MLP), GRU, Chronos-Bolt | GPU |
| LightGBM, ETS, chuẩn hoá dữ liệu | CPU (Colab free chỉ ~2 vCPU) |

LightGBM chạy **nền** song song với GPU để không chờ nhau. Thời gian dự kiến trên Colab free: khoảng 1–1,5 giờ,
phần lớn là LightGBM. Để nhanh gấp đôi, notebook lấy mẫu ngày gốc huấn luyện của tập A theo bước 2 (`A_STRIDE=2`);
đặt `A_STRIDE=1` ở ô 1 nếu muốn dùng hết (chậm hơn, đúng với bản chạy ở máy).

Kết quả cuối: `results/v2_analysis.json` và bảng in ở ô "Phân tích", kèm file `results_v2.zip` tự tải về.
"""),
    code("""
import os
import torch
os.environ['A_STRIDE'] = '2'      # 1 = dùng mọi ngày gốc (chậm hơn)
!nvidia-smi -L
print('torch', torch.__version__, '| CUDA:', torch.cuda.is_available())
assert torch.cuda.is_available(), 'Chưa bật GPU: Runtime > Change runtime type > T4 GPU'
os.makedirs('/content/ml/src', exist_ok=True)
%cd /content/ml
"""),
    code("""
!pip -q install lightgbm pyarrow statsmodels openpyxl chronos-forecasting
"""),
    md("## Giao thức đánh giá (viết trước khi chạy bất kỳ mô hình nào của v2)\n\n" + protocol),
    md("## Mã nguồn\nMỗi ô dưới đây ghi một file vào `/content/ml/src/`. Chạy lần lượt, không cần sửa."),
]

for name in SOURCES:
    src = (ROOT / "src" / f"{name}.py").read_text(encoding="utf-8")
    cells.append(code(f"%%writefile src/{name}.py\n{src}"))

cells += [
    md("## Siêu tham số cây LightGBM\nĐã chọn bằng tìm ngẫu nhiên 10 cấu hình trên **validation** của tập A fold 0 (ở máy); không tinh chỉnh lại theo từng dataset."),
    code("import json, os\nos.makedirs('results', exist_ok=True)\n"
         f"json.dump({{'best': {{'params': {json.dumps(tuned)}}}}}, open('results/tuning.json', 'w'))\nprint(open('results/tuning.json').read())"),
    md("## 1. Tải dữ liệu\n* UCI Online Retail II (CC BY 4.0) – huấn luyện và chọn mô hình\n* M5 Walmart (bản mirror Nixtla) – kiểm tra **ngoài miền**, chưa từng được nhìn khi thiết kế mô hình"),
    code("""
!mkdir -p data/raw data/m5 data/processed
!curl -sL -o data/raw/online_retail_ii.zip "https://archive.ics.uci.edu/static/public/502/online+retail+ii.zip"
!curl -sL -o data/m5/m5.zip "https://github.com/Nixtla/m5-forecasts/raw/main/datasets/m5.zip"
!ls -la data/raw data/m5
"""),
    md("## 2. Chuẩn hoá dữ liệu (≈ 3–5 phút)"),
    code("""
!PYTHONUTF8=1 python src/prepare.py
!PYTHONUTF8=1 python src/prepare_m5.py
"""),
    md("## 3. Baseline: trung bình 91 ngày, SES, TSB (cũng dựng bảng đặc trưng cho mọi fold)"),
    code("""
!python src/run_baselines.py
"""),
    md("## 4. LightGBM (CPU) chạy nền – tiến độ ở `lgb.log`\nGồm LightGBM kỳ vọng + hai phân vị 0.1/0.9 cho từng fold, và bản zero-shot (huấn luyện chỉ trên A rồi áp lên M5)."),
    code("""
!nohup python src/run_lgb.py > lgb.log 2>&1 &
print('đã khởi chạy LightGBM nền; xem tiến độ: !tail lgb.log')
"""),
    md("## 5. Chronos-Bolt zero-shot (GPU)"),
    code("""
!python src/run_chronos.py 2>&1 | grep -v -i warn | tail -12
"""),
    md("### 5b. Phân tích tạm: Chronos + SES (không huấn luyện gì, vài giây)\n"
       "Chọn trọng số/ngưỡng chỉ trên validation của A fold 0 rồi kiểm 4 tiêu chí đã khoá trên cả 4 tập. Đây là mô hình v2.0.0 đã được kiểm định."),
    code("""
!python src/analyze_interim.py
"""),
    md("## 6. Mạng nơ-ron Conv1d + MLP (GPU, 3 seed)"),
    code("""
!python src/run_nn.py 2>&1 | grep -v -i warn | tail -12
"""),
    md("## 7. GRU (nn.GRU với cuDNN, GPU)"),
    code("""
!python src/run_gru.py 2>&1 | grep -v -i warn | tail -30
"""),
    md("## 8. ETS trên mẫu 600 dòng (CPU, tuỳ chọn)\nBỏ comment nếu còn thời gian; chạy vài phút."),
    code("""
# !python src/run_ets.py 2>&1 | tail -10
"""),
    md("## 9. Chờ LightGBM xong"),
    code("""
import subprocess, time
while subprocess.run(['pgrep', '-f', 'run_lgb.py'], capture_output=True).stdout.strip():
    time.sleep(20)
!tail -15 lgb.log
"""),
    md("## 10. Phân tích theo giao thức\nChọn thành viên ensemble và mô hình cuối **chỉ trên validation của A fold 0**; "
       "test của A và toàn bộ M5 chỉ để báo cáo. Có kèm kiểm tra các tiêu chí đạt đã đặt trước."),
    code("""
!python src/analyze_v2.py
"""),
    md("## 11. Tải kết quả về máy"),
    code("""
!zip -qr results_v2.zip results preds models_v2 lgb.log
from google.colab import files
files.download('results_v2.zip')
"""),
]

nb = {"cells": cells,
      "metadata": {"accelerator": "GPU", "colab": {"provenance": [], "name": "octoflow_forecast_colab.ipynb"},
                   "kernelspec": {"display_name": "Python 3", "name": "python3"}, "language_info": {"name": "python"}},
      "nbformat": 4, "nbformat_minor": 5}
OUT.write_text(json.dumps(nb, ensure_ascii=False, indent=1), encoding="utf-8")
print(f"{OUT}  {OUT.stat().st_size/1024:.0f} KB, {len(cells)} ô")
