"""Sinh notebook Colab cho EX02 (LSTM nhỏ + ARIMA + baseline trên M5 và H&M). Chạy: python notebooks/make_ex02_notebook.py"""
import json
import pathlib

HERE = pathlib.Path(__file__).resolve().parent
AI = HERE.parent
REPO = AI.parents[1]
OUT = HERE / "octoflow_ex02_forecast_compare.ipynb"
FILES = ["__init__.py", "baselines.py", "core.py", "emulate.py", "ex02.py", "features.py", "model.py", "panel.py", "prior.py", "shop_calendar.py", "train.py",
         "prepare/prepare_m5.py", "prepare/prepare_hm.py"]
# Kết quả v5/v6 (cùng seed 101-130) để đối chiếu pipeline có cổng; chỉ giữ seed và WAPE.
PIPE = {}
for key, f in (("m5", "v5_emulation_prior.json"), ("hm", "v6_emulation_hm.json")):
    src = pathlib.Path("D:/Coding/Js/DATN/ml-forecasting/results") / f
    if src.exists():
        PIPE[key] = {"draws": [{"seed": d["seed"], "wape_final": d["wape_final"]} for d in json.loads(src.read_text(encoding="utf-8"))["draws"]]}


def md(t):
    return {"cell_type": "markdown", "metadata": {}, "source": t.strip("\n").splitlines(True)}


def code(t):
    return {"cell_type": "code", "metadata": {}, "execution_count": None, "outputs": [], "source": t.strip("\n").splitlines(True)}


protocol = (REPO / "docs/ai/forecast/PROTOCOL_EX02.md").read_text(encoding="utf-8")
cells = [
    md("""
# Octoflow – EX02: so sánh mô hình dự báo (naive / SES / MA91 / ARIMA / LSTM nhỏ)
**Chọn Runtime → Change runtime type → T4 GPU** (LSTM nhỏ chạy cả trên CPU nhưng GPU nhanh hơn). Tổng thời gian khoảng 40–60 phút, phần lớn là ARIMA trên CPU.
Notebook làm đúng `PROTOCOL_EX02` (bên dưới, viết trước khi chạy): huấn luyện LSTM **chỉ trên panel B**, đánh giá **panel D, 30 lần rút seed 101–130**, cùng chia dữ liệu như v5/v6.
Cuối cùng tự tải `results_ex02.zip`; gửi file đó lại.
"""),
    code("""
USE_HM = True   # đặt False nếu bạn không có tài khoản Kaggle (khi đó chỉ chạy M5)
import os
os.makedirs('/content/ai/forecast/prepare', exist_ok=True)
%cd /content/ai
!pip -q install statsmodels lightgbm scikit-learn pyarrow joblib
!pip -q install -U kaggle
import torch; print('GPU:', torch.cuda.is_available(), torch.cuda.get_device_name(0) if torch.cuda.is_available() else '')
"""),
    md("## Giao thức EX02\n\n" + protocol),
    md("## Mã nguồn (gói `forecast`)"),
]
for f in FILES:
    cells.append(code(f"%%writefile forecast/{f}\n" + (AI / "forecast" / f).read_text(encoding="utf-8")))
cells += [
    md("## Kết quả pipeline v5/v6 để đối chiếu (cùng seed)"),
    code("import json, pathlib\npathlib.Path('results').mkdir(exist_ok=True)\nPIPE = json.loads(%r)\nfor k, v in PIPE.items():\n    pathlib.Path(f'results/pipeline_{k}.json').write_text(json.dumps(v))\nprint({k: len(v['draws']) for k, v in PIPE.items()})" % json.dumps(PIPE)),
    md("## 1. Dữ liệu M5 và panel B/C/D"),
    code("""
!mkdir -p data/m5 models results
!curl -sL -o data/m5/m5.zip "https://github.com/Nixtla/m5-forecasts/raw/main/datasets/m5.zip"
!PYTHONUTF8=1 python forecast/prepare/prepare_m5.py B
!PYTHONUTF8=1 python forecast/prepare/prepare_m5.py C
!PYTHONUTF8=1 python forecast/prepare/prepare_m5.py D
"""),
    md("## 2. LSTM nhỏ trên M5 (chỉ panel B)"),
    code("!PYTHONUTF8=1 python -m forecast.ex02 train-lstm --source m5 --out models/lstm_m5.pt 2>&1 | tail -12"),
    md("## 3. EX02 trên M5 (panel D, 30 lần rút)"),
    code("!PYTHONUTF8=1 python -m forecast.ex02 run --source m5 --lstm models/lstm_m5.pt --seeds 101..130 --jobs 2 --out results/ex02_m5.json 2>&1 | tail -35"),
    md("""
## 4. H&M (tuỳ chọn, cần Kaggle)
Trước khi chạy: đăng nhập kaggle.com → mở trang rules của cuộc thi `h-and-m-personalized-fashion-recommendations` → **I Understand and Accept**; tạo token: kaggle.com → Settings → API → **Create New Token** (đời mới trả về một chuỗi `KGAT_...`; đời cũ trả về file `kaggle.json`). Cách dễ nhất: trong Colab bấm biểu tượng chìa khoá bên trái → Add new secret → tên `KAGGLE_API_TOKEN`, giá trị là chuỗi token, bật *Notebook access*; hoặc cứ để trống, ô code sẽ hỏi bạn dán token.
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
    !PYTHONUTF8=1 python -m forecast.ex02 train-lstm --source hm --out models/lstm_hm.pt 2>&1 | tail -12
    !PYTHONUTF8=1 python -m forecast.ex02 run --source hm --lstm models/lstm_hm.pt --seeds 101..130 --jobs 2 --out results/ex02_hm.json 2>&1 | tail -35
"""),
    md("## 5. Báo cáo và tải kết quả"),
    code("""
import glob
ins = sorted(glob.glob('results/ex02_m5.json') + glob.glob('results/ex02_hm.json'))
pipes = ' '.join(f'{k}=results/pipeline_{k}.json' for k in ('m5', 'hm') if os.path.exists(f'results/pipeline_{k}.json'))
!PYTHONUTF8=1 python -m forecast.ex02 report --inputs {' '.join(ins)} --pipeline {pipes} --out results/ex02_report.json
!zip -qr results_ex02.zip results models/lstm_m5.pt models/lstm_m5.json models/lstm_hm.pt models/lstm_hm.json 2>/dev/null; ls -la results_ex02.zip
from google.colab import files
files.download('results_ex02.zip')
"""),
]
nb = {"cells": cells, "metadata": {"colab": {"provenance": [], "name": "octoflow_ex02_forecast_compare.ipynb", "gpuType": "T4"}, "accelerator": "GPU",
                                   "kernelspec": {"display_name": "Python 3", "name": "python3"}, "language_info": {"name": "python"}}, "nbformat": 4, "nbformat_minor": 5}
OUT.write_text(json.dumps(nb, ensure_ascii=False, indent=1), encoding="utf-8")
print(OUT, f"{OUT.stat().st_size / 1024:.0f} KB", len(cells), "ô; pipeline:", {k: len(v['draws']) for k, v in PIPE.items()})
