# Dataset của đồ án

Hai bộ dữ liệu gốc nặng và có điều kiện sử dụng riêng nên không đưa lên Git. Các link dưới đây trỏ đúng phiên bản nhóm đã dùng.

| Dataset | Dùng để | Dung lượng | Link tải | Nguồn gốc |
|---|---|---:|---|---|
| **H&M Personalized Fashion Recommendations** | Huấn luyện và đánh giá dự báo 24 giờ, mô phỏng tồn kho | 904 MB | [Hugging Face, bản cố định](https://huggingface.co/datasets/dinhlnd1610/HM-Personalized-Fashion-Recommendations/tree/c335faf3386d3c760997c37ba4cc1b0d90265c1f) | [Kaggle](https://www.kaggle.com/competitions/h-and-m-personalized-fashion-recommendations/data) |
| **M5 Forecasting (Walmart)** | Kiểm tra lại kết luận trên dữ liệu khác | 50 MB | [m5.zip](https://github.com/Nixtla/m5-forecasts/raw/main/datasets/m5.zip) | [Kaggle](https://www.kaggle.com/competitions/m5-forecasting-accuracy/data) |

## Dữ liệu có sẵn trong repo

| Dữ liệu | Nội dung |
|---|---|
| [daily_units.csv](../research/hm-demo/daily_units.csv) | Số bán theo ngày của 183 SKU H&M, 41.005 dòng |
| [catalog.json](../docs/data/catalog-hm/catalog.json) | Danh mục demo 120 sản phẩm, 183 SKU |
| [evidence/experiments](../evidence/experiments/README.md) | Nhật ký tám lần thử nghiệm đồng bộ tồn kho |

## Tải H&M

Chạy từ thư mục gốc của repo. Script tải tám tệp, kiểm tra SHA-256 và tải tiếp được nếu bị ngắt giữa chừng.

```powershell
py -3.12 -m pip install requests==2.31.0
py -3.12 datasets/hm-original/download.py
```

Dữ liệu nằm trong `apps/ai/results/hm_all/`. Thêm `--check` để chỉ kiểm tra các tệp đã có. [Chi tiết từng tệp](hm-original/README.md).

## Tải M5

```powershell
New-Item -ItemType Directory -Force ml-forecasting/data/m5
curl.exe -L -o ml-forecasting/data/m5/m5.zip https://github.com/Nixtla/m5-forecasts/raw/main/datasets/m5.zip
Get-FileHash ml-forecasting/data/m5/m5.zip -Algorithm SHA256
```

Mã SHA-256 cần khớp: `cc704ba15d6802f8262e6ec7d4c6041e4ad6366a94365e8c84f721e450eed774`

## Chạy lại thí nghiệm

| Thí nghiệm | Cần dataset | Cách chạy |
|---|---|---|
| So sánh bốn mô hình trên toàn bộ H&M | H&M | [hm_full](../docs/ai/forecast/hm_full/README.md) |
| Phép thử chọn tồn chung hoặc chia riêng | H&M và M5 | Gộp dữ liệu bằng `python ml-forecasting/ai01/a0_gop_hm.py`, rồi theo [hướng dẫn phép thử](../ml-forecasting/ai01/README.md) |
| Phép thử chia lại hạn mức | Kết quả của phép thử trên | [Hướng dẫn chia lại hạn mức](../ml-forecasting/ai02/README.md) |

Hai phép thử cuối cần thêm các thư viện trong `ml-forecasting/requirements.txt` và `numba`.
