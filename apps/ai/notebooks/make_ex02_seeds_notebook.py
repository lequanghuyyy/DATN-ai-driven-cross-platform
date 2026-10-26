"""Sinh notebook Colab cho EX02-seeds (LSTM nhỏ huấn luyện với 6 seed, so với SES/naive). Chạy: python notebooks/make_ex02_seeds_notebook.py"""
import json
import pathlib

HERE = pathlib.Path(__file__).resolve().parent
AI = HERE.parent
REPO = AI.parents[1]
OUT = HERE / "octoflow_ex02_seeds.ipynb"
FILES = ["__init__.py", "baselines.py", "core.py", "emulate.py", "ex02.py", "features.py", "model.py", "panel.py", "prior.py", "shop_calendar.py", "train.py",
         "prepare/prepare_m5.py", "prepare/prepare_hm.py"]
SEEDS = [0, 1, 2, 3, 4, 5]


def md(t):
    return {"cell_type": "markdown", "metadata": {}, "source": t.strip("\n").splitlines(True)}


def code(t):
    return {"cell_type": "code", "metadata": {}, "execution_count": None, "outputs": [], "source": t.strip("\n").splitlines(True)}


protocol = (REPO / "docs/ai/forecast/PROTOCOL_EX02_seeds.md").read_text(encoding="utf-8")
seeds_py = repr(SEEDS)
cells = [
    md("""
# Octoflow – EX02-seeds: LSTM nhỏ có bền theo seed huấn luyện không?
**Chọn Runtime → Change runtime type → T4 GPU.** Huấn luyện 6 seed × 2 nguồn (mỗi lần 15–60 giây), rồi đánh giá 30 lần rút (không chạy ARIMA nên nhanh): tổng khoảng 20–30 phút, phần lớn là tải dữ liệu.
Cuối cùng tự tải `results_ex02_seeds.zip`; gửi file đó lại.
"""),
    code("""
USE_HM = True   # đặt False nếu không có tài khoản Kaggle (khi đó chỉ chạy M5)
SEEDS = %s
import os
os.makedirs('/content/ai/forecast/prepare', exist_ok=True)
%%cd /content/ai
!pip -q install statsmodels lightgbm scikit-learn pyarrow joblib
!pip -q install -U kaggle
import torch; print('GPU:', torch.cuda.is_available(), torch.cuda.get_device_name(0) if torch.cuda.is_available() else '')
""" % seeds_py),
    md("## Giao thức\n\n" + protocol),
    md("## Mã nguồn (gói `forecast`)"),
]
for f in FILES:
    cells.append(code(f"%%writefile forecast/{f}\n" + (AI / "forecast" / f).read_text(encoding="utf-8")))
cells += [
    md("## 1. Dữ liệu M5 (panel B và D)"),
    code("""
!mkdir -p data/m5 models results
!curl -sL -o data/m5/m5.zip "https://github.com/Nixtla/m5-forecasts/raw/main/datasets/m5.zip"
!PYTHONUTF8=1 python forecast/prepare/prepare_m5.py B
!PYTHONUTF8=1 python forecast/prepare/prepare_m5.py D
"""),
    md("## 2. M5: huấn luyện 6 seed và đánh giá"),
    code("""
import subprocess, sys
def sh(cmd):
    r = subprocess.run(cmd.split(), capture_output=True, text=True, env={**os.environ, 'PYTHONUTF8': '1'})
    print('\\n'.join((r.stdout + r.stderr).strip().splitlines()[-4:]))
for s in SEEDS:
    sh(f'python -m forecast.ex02 train-lstm --source m5 --seed {s} --out models/lstm_m5_s{s}.pt')
files = ' '.join(f'models/lstm_m5_s{s}.pt' for s in SEEDS)
sh(f'python -m forecast.ex02 run --source m5 --lstm {files} --no-arima --seeds 101..130 --out results/ex02s_m5.json')
"""),
    md("""
## 3. H&M (tuỳ chọn, cần Kaggle)
Đăng nhập kaggle.com → trang rules của `h-and-m-personalized-fashion-recommendations` → **I Understand and Accept**; tạo token: kaggle.com → Settings → API → **Create New Token** (đời mới trả về một chuỗi `KGAT_...`; đời cũ trả về file `kaggle.json`). Cách dễ nhất: trong Colab bấm biểu tượng chìa khoá bên trái → Add new secret → tên `KAGGLE_API_TOKEN`, giá trị là chuỗi token, bật *Notebook access*; hoặc cứ để trống, ô code sẽ hỏi bạn dán token.
"""),
    code("""
if USE_HM:
    import getpass, pathlib
    home = pathlib.Path.home() / '.kaggle'
    token = os.environ.get('KAGGLE_API_TOKEN', '')
    if not token:
        try:                                   # Colab: biểu tượng chìa khoá ở thanh trái → Add new secret, tên KAGGLE_API_TOKEN, bật Notebook access
            from google.colab import userdata
            token = userdata.get('KAGGLE_API_TOKEN') or ''
        except Exception:
            token = ''
    if not token and not (home / 'kaggle.json').exists():
        token = getpass.getpass('Dán Kaggle API token (chuỗi bắt đầu bằng KGAT_) rồi Enter; để trống nếu bạn có file kaggle.json cũ: ').strip()
    if token:
        os.environ['KAGGLE_API_TOKEN'] = token            # kaggle CLI đời mới đọc biến này; các lệnh ! bên dưới thừa hưởng
        home.mkdir(exist_ok=True); (home / 'access_token').write_text(token); (home / 'access_token').chmod(0o600)
    elif not (home / 'kaggle.json').exists():
        from google.colab import files                    # token kiểu cũ: tải file kaggle.json lên
        up = files.upload(); home.mkdir(exist_ok=True)
        (home / 'kaggle.json').write_bytes(next(iter(up.values()))); (home / 'kaggle.json').chmod(0o600)
    !mkdir -p data/hm_raw
    !kaggle competitions download -c h-and-m-personalized-fashion-recommendations -f articles.csv -p data/hm_raw
    !kaggle competitions download -c h-and-m-personalized-fashion-recommendations -f transactions_train.csv -p data/hm_raw
    !cd data/hm_raw && for f in *.zip; do [ -e "$f" ] && unzip -oq "$f" && rm "$f"; done; ls -la
    assert pathlib.Path('data/hm_raw/transactions_train.csv').exists(), 'Thiếu file H&M: kiểm tra đã bấm Accept ở trang rules và token đúng'
    !PYTHONUTF8=1 python forecast/prepare/prepare_hm.py --transactions data/hm_raw/transactions_train.csv --articles data/hm_raw/articles.csv --out data/hm 2>&1 | tail -30
"""),
    code("""
if USE_HM:
    for s in SEEDS:
        sh(f'python -m forecast.ex02 train-lstm --source hm --seed {s} --out models/lstm_hm_s{s}.pt')
    files_hm = ' '.join(f'models/lstm_hm_s{s}.pt' for s in SEEDS)
    sh(f'python -m forecast.ex02 run --source hm --lstm {files_hm} --no-arima --seeds 101..130 --out results/ex02s_hm.json')
"""),
    md("## 4. Báo cáo và tải kết quả"),
    code("""
import glob
ins = sorted(glob.glob('results/ex02s_*.json'))
!PYTHONUTF8=1 python -m forecast.ex02 report --inputs {' '.join(ins)} --out results/ex02s_report.json
!zip -qr results_ex02_seeds.zip results models/*.json 2>/dev/null; ls -la results_ex02_seeds.zip
from google.colab import files
files.download('results_ex02_seeds.zip')
"""),
]
nb = {"cells": cells, "metadata": {"colab": {"provenance": [], "name": "octoflow_ex02_seeds.ipynb", "gpuType": "T4"}, "accelerator": "GPU",
                                   "kernelspec": {"display_name": "Python 3", "name": "python3"}, "language_info": {"name": "python"}}, "nbformat": 4, "nbformat_minor": 5}
OUT.write_text(json.dumps(nb, ensure_ascii=False, indent=1), encoding="utf-8")
print(OUT, f"{OUT.stat().st_size / 1024:.0f} KB", len(cells), "ô")
