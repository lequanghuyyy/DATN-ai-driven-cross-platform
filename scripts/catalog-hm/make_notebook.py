"""Sinh notebook Colab chọn sản phẩm H&M cho shop. Chạy: python make_notebook.py"""
import json
import pathlib

HERE = pathlib.Path(__file__).resolve().parent
OUT = HERE / "octoflow_hm_catalog.ipynb"


def md(t):
    return {"cell_type": "markdown", "metadata": {}, "source": t.strip("\n").splitlines(True)}


def code(t):
    return {"cell_type": "code", "metadata": {}, "execution_count": None, "outputs": [], "source": t.strip("\n").splitlines(True)}


cells = [
    md("""
# Octoflow – chọn sản phẩm thời trang cho shop từ dataset H&M
Notebook chọn khoảng 120 sản phẩm (nhiều màu) từ H&M Personalized Fashion Recommendations, kèm **ảnh** và **lịch sử bán thật** của đúng các mã đó.
Không cần GPU (Runtime bất kỳ). Thời gian khoảng 15–25 phút (tải 3,5 GB giao dịch rồi gộp theo ngày). Cuối cùng tự tải `hm_catalog.zip`; gửi file đó lại.

**Trước khi chạy:** (1) kaggle.com → trang cuộc thi `h-and-m-personalized-fashion-recommendations` → rules → **I Understand and Accept**;
(2) kaggle.com → Settings → API → **Create New Token** (chuỗi `KGAT_...`, hoặc file `kaggle.json` kiểu cũ).
Dán token: trong Colab bấm biểu tượng chìa khoá bên trái → Add new secret → tên `KAGGLE_API_TOKEN`, bật *Notebook access*; hoặc để trống, ô code sẽ hỏi.
"""),
    code("""
import os, pathlib, getpass
!pip -q install -U kaggle pandas pyarrow
home = pathlib.Path.home() / '.kaggle'
token = os.environ.get('KAGGLE_API_TOKEN', '')
if not token:
    try:
        from google.colab import userdata
        token = userdata.get('KAGGLE_API_TOKEN') or ''
    except Exception:
        token = ''
if not token and not (home / 'kaggle.json').exists():
    token = getpass.getpass('Dán Kaggle API token (KGAT_...) rồi Enter; để trống nếu có file kaggle.json cũ: ').strip()
if token:
    os.environ['KAGGLE_API_TOKEN'] = token
    home.mkdir(exist_ok=True); (home / 'access_token').write_text(token); (home / 'access_token').chmod(0o600)
elif not (home / 'kaggle.json').exists():
    from google.colab import files
    up = files.upload(); home.mkdir(exist_ok=True)
    (home / 'kaggle.json').write_bytes(next(iter(up.values()))); (home / 'kaggle.json').chmod(0o600)
"""),
    md("## 1. Tải bảng sản phẩm và giao dịch"),
    code("""
!mkdir -p hm_raw
!kaggle competitions download -c h-and-m-personalized-fashion-recommendations -f articles.csv -p hm_raw
!kaggle competitions download -c h-and-m-personalized-fashion-recommendations -f transactions_train.csv -p hm_raw
!cd hm_raw && for f in *.zip; do [ -e "$f" ] && unzip -oq "$f" && rm "$f"; done; ls -la
assert pathlib.Path('hm_raw/transactions_train.csv').exists(), 'Thiếu file: kiểm tra đã bấm Accept ở trang rules và token đúng (401 = token sai, 403 = chưa Accept)'
"""),
    md("## 2. Mã chọn sản phẩm"),
    code("%%writefile select_hm_catalog.py\n" + (HERE / "select_hm_catalog.py").read_text(encoding="utf-8")),
    md("## 3. Chọn sản phẩm, gộp lịch sử bán, tải ảnh"),
    code("!PYTHONUTF8=1 python select_hm_catalog.py --transactions hm_raw/transactions_train.csv --articles hm_raw/articles.csv --out hm_catalog --fetch-images 2>&1 | tail -60"),
    md("## 4. Đóng gói và tải về"),
    code("""
!du -sh hm_catalog; find hm_catalog/images -type f | wc -l
!zip -qr hm_catalog.zip hm_catalog && ls -la hm_catalog.zip
from google.colab import files
files.download('hm_catalog.zip')
"""),
]
nb = {"cells": cells, "metadata": {"colab": {"provenance": [], "name": "octoflow_hm_catalog.ipynb"}, "kernelspec": {"display_name": "Python 3", "name": "python3"},
                                   "language_info": {"name": "python"}}, "nbformat": 4, "nbformat_minor": 5}
OUT.write_text(json.dumps(nb, ensure_ascii=False, indent=1), encoding="utf-8")
print(OUT, f"{OUT.stat().st_size / 1024:.0f} KB", len(cells), "ô")
