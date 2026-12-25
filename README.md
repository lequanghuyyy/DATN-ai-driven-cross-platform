# OctoFlow

**Nghiên cứu và xây dựng nền tảng đồng bộ tồn kho đa kênh thích ứng dựa trên nhu cầu bằng học máy**

Đồ án tốt nghiệp, Khoa Công nghệ Thông tin, Trường Đại học Tôn Đức Thắng.
Sinh viên: Đào Nguyễn Hoàng, Lê Quang Huy. Giảng viên hướng dẫn: TS. Lê Văn Vang.

[Dataset](#1-dataset) · [Chạy phần mềm](#2-chạy-phần-mềm) · [Thử mô hình dự báo](#3-thử-mô-hình-dự-báo) · [Kết quả](#4-kết-quả-chính) · [Đối chiếu báo cáo với mã nguồn](#5-đối-chiếu-báo-cáo-với-mã-nguồn) · Báo cáo: [bản đầy đủ](docs/bao-cao/Bao-cao-tot-nghiep_chua_rut_gon.docx), [bản rút gọn](docs/bao-cao/Bao-cao-tot-nghiep.docx)

Một cửa hàng bán cùng một mặt hàng trên nhiều kênh như Shopify, WooCommerce, Lazada và Tiki. OctoFlow giữ một số tồn chung cho mỗi SKU, nhận đơn từ các kênh và cập nhật lại số tồn. Mô hình học máy dự báo lượng bán trong 24 giờ tới. Từ dự báo đó, hệ thống gợi ý cho các kênh **dùng chung tồn** hay **chia riêng hạn mức**, và người quản lý duyệt trước khi áp dụng.

## 1. Dataset

Hai dataset gốc nặng nên nhóm để link tải thay vì đưa lên Git.

| Dataset | Dung lượng | Link tải | Nguồn gốc |
|---|---:|---|---|
| **H&M**, 31.788.324 giao dịch trong 734 ngày | 904 MB | [Hugging Face](https://huggingface.co/datasets/dinhlnd1610/HM-Personalized-Fashion-Recommendations/tree/c335faf3386d3c760997c37ba4cc1b0d90265c1f) | [Kaggle](https://www.kaggle.com/competitions/h-and-m-personalized-fashion-recommendations/data) |
| **M5 (Walmart)**, số bán theo ngày của 10 cửa hàng | 50 MB | [m5.zip](https://github.com/Nixtla/m5-forecasts/raw/main/datasets/m5.zip) | [Kaggle](https://www.kaggle.com/competitions/m5-forecasting-accuracy/data) |

Repo có sẵn [số bán theo ngày của 183 SKU H&M](research/hm-demo/daily_units.csv) và [danh mục demo 120 sản phẩm](docs/data/catalog-hm/catalog.json). Xem [cách tải, kiểm tra và chạy lại thí nghiệm](datasets/README.md).

**Không cần tải dataset để chạy phần mềm hoặc thử mô hình.** Mô hình đã huấn luyện nằm sẵn trong `apps/ai/models/`.

## 2. Chạy phần mềm

Cần Git, [Node.js 24](https://nodejs.org) và [Docker Desktop](https://www.docker.com/products/docker-desktop/). Mở PowerShell:

```powershell
git clone https://github.com/lequanghuyyy/DATN-ai-driven-cross-platform.git
cd DATN-ai-driven-cross-platform
node scripts/setup.mjs
docker compose up --build -d --wait
docker compose run --rm dbtools seed
docker compose run --rm -e AUTH_PASSWORD="Octoflow-Demo-2026" dbtools create-user admin@demo.test ADMIN
```

Mở **http://localhost:5173** và đăng nhập bằng `admin@demo.test`, mật khẩu `Octoflow-Demo-2026`. Đây là tài khoản vừa tạo trên máy chạy thử, có thể đổi mật khẩu ngay trong lệnh (tối thiểu 12 ký tự). Sản phẩm mẫu có tồn bằng 0, vào **Kho** để nhập số lượng trước khi thử bán hàng.

| Dịch vụ | Địa chỉ |
|---|---|
| Ứng dụng người bán | http://localhost:5173 |
| API | http://localhost:8080/api/v1/openapi.json |
| Cửa hàng WooCommerce thử nghiệm | http://localhost:8090 |

Dừng hệ thống bằng `docker compose down`, dữ liệu vẫn được giữ. Nếu có dịch vụ không chạy, xem `docker compose logs --tail=100 api web db migrate`.

Cấu hình trên chạy các chức năng bán hàng và tồn kho, chưa bật dịch vụ dự báo. Để xem gợi ý tồn kho ngay trên giao diện, làm theo [hướng dẫn chạy phần AI](docs/ai/RUN_LOCAL.md). Phần này cần thêm file số bán H&M không nằm trong Git. Kết nối với sàn thật tắt mặc định và cần tài khoản của từng sàn.

## 3. Thử mô hình dự báo

Cần Python 3.12. Từ thư mục gốc của repo:

```powershell
cd apps/ai
py -3.12 -m pip install -r requirements-serve.txt
$env:SHOP_MODEL_DIR = "artifacts/forecast/shop-hm"
py -3.12 -m uvicorn forecast.serve:app --port 8092
```

Mở cửa sổ PowerShell khác, gửi số bán 14 ngày gần nhất của một SKU:

```powershell
$body = '{"cutoff":"2020-08-18T01:00:00Z","items":[{"key":"AO-DEN-M","history":[3,1,0,2,4,1,2,3,5,2,1,0,2,4],"weekday":2}]}'
(Invoke-RestMethod -Method Post http://localhost:8092/forecast/skus -ContentType application/json -Body $body).results | Select-Object method, model_version, expected, p10, p50, p90
```

Kết quả đúng là phương pháp `lgbm_nb`, bản `hm_x22_last_walk_f0`, dự báo khoảng **2,94 chiếc** trong 24 giờ, khoảng P10–P90 từ 0 đến 6 chiếc.

## 4. Kết quả chính

Nhóm so sánh bốn mô hình trên 224 ngày cuối của H&M, từ 12/02 đến 22/09/2020. Sai số dự báo dùng 20.859.823 lượt SKU–ngày đủ lịch sử. Mô phỏng phân bổ dùng 15.491 SKU với 3.123.316 yêu cầu gốc. Cả hai chỉ số càng thấp càng tốt.

| Dự báo | Sai số dự báo (WAPE) | Điểm thiệt hại trên 1.000 yêu cầu |
|---|---:|---:|
| Trung bình 7 ngày có làm trơn (Mean7) | 79,57% | 0,31642 |
| Hồi quy Poisson | 63,47% | 0,31036 |
| Hồi quy nhị thức âm (NB2) | 65,28% | 0,31771 |
| **LightGBM** | **60,77%** | **0,29665** |

LightGBM giảm WAPE 18,80 điểm phần trăm so với Mean7. Khi bốn mô hình cùng dùng NB2 để tính rủi ro và cùng quy tắc phân bổ (k = 5, r = 3), LightGBM giảm **6,25% điểm thiệt hại** so với Mean7. Khoảng tin cậy 95% của mức giảm từ 5,02% đến 7,57%. Chênh lệch tuyệt đối là 0,01976 điểm trên 1.000 yêu cầu trong mô phỏng. Nhóm chưa đo số tiền tiết kiệm tại cửa hàng.

[Phép thử chọn k riêng](docs/ai/forecast/hm_full/model22_k_search/PHAN_BIEN_MEAN7_LIGHTGBM.md) ở Bảng B.5 so sánh cấu hình trên mẫu khác. Khi đó LightGBM cao hơn Mean7 271 điểm tổng cộng, với khoảng tin cậy 95% từ −321 đến +828. Chưa đủ bằng chứng để phân biệt hai cấu hình.

## 5. Đối chiếu báo cáo với mã nguồn

| Nội dung trong báo cáo | Nguồn trong repo |
|---|---|
| Thử nghiệm đồng bộ, Bảng 5.1–5.8 | [evidence/experiments](evidence/experiments/README.md) |
| Dự báo và chọn chế độ tồn trên mẫu H&M, M5, Bảng 5.10–5.11 | [Kết quả AI-01](ml-forecasting/ai01/out/KET_QUA_TEST.md) |
| Chia lại hạn mức, Bảng 5.12 | [Kết quả AI-02](ml-forecasting/ai02/out/KET_QUA_TEST.md) |
| So sánh bốn phương pháp, Bảng 5.13 và Hình 5.1 | [Dự báo H&M](docs/ai/forecast/hm_full/final/README.md) · [Phân bổ trên 224 ngày](docs/ai/stock-mode/rolling224/README.md) |
| Mô hình LightGBM 22 đặc trưng | [Tệp mô hình](apps/ai/models/sku24h_lgbm_hm.json) · [Mã phục vụ dự báo](apps/ai/forecast/sku24h/serve24.py) |
| Quy tắc chọn tồn chung hoặc chia riêng | [stock_mode.go](apps/api/internal/modules/ai/stock_mode.go) |

## 6. Cấu trúc mã nguồn

```text
apps/
  api/          API Go, nghiệp vụ và cơ sở dữ liệu PostgreSQL
  seller/       Ứng dụng người bán (React, TypeScript), bản di động bằng Capacitor
  ai/           Dịch vụ dự báo và giám sát đồng bộ (Python, FastAPI)
  desktop/      Ứng dụng Windows và macOS (Electron)
datasets/       Link và script tải dataset
ml-forecasting/ Thí nghiệm AI-01 và AI-02
research/       Các nghiên cứu bổ sung
evidence/       Nhật ký thử nghiệm đồng bộ
docs/           Báo cáo, đặc tả và hướng dẫn
```

## 7. Chạy kiểm thử

```powershell
cd apps/seller; npm ci; npm run test
```

```powershell
cd apps/api; go test ./...
```

Kiểm thử API cần Go 1.26.8.

## 8. Tài liệu khác

- [Đặc tả yêu cầu phần mềm](docs/SRS.md) và [hồ sơ nghiệp vụ](docs/business-handover/README.md)
- [Cơ sở dữ liệu và migration](apps/api/db/README.md)
- [Đối chiếu và ghép sản phẩm giữa các kênh (AI-03)](docs/ai/AI-03-HUONG_DAN.md)
- Kết nối kênh: [Shopify](docs/integrations/shopify-integration.md), [WooCommerce](docs/integrations/woocommerce-integration.md), [Lazada](docs/integrations/lazada-integration.md), [Tiki](docs/integrations/tiki-integration.md)
- [Đóng gói ứng dụng Windows, macOS, Android và iOS](docs/da-nen-tang.md)
