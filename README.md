# OctoFlow

**Nghiên cứu và xây dựng nền tảng đồng bộ tồn kho đa kênh thích ứng dựa trên dự báo nhu cầu bằng học máy**

Đồ án tốt nghiệp, Khoa Công nghệ Thông tin, Trường Đại học Tôn Đức Thắng.
Sinh viên: Đào Nguyễn Hoàng, Lê Quang Huy. Giảng viên hướng dẫn: TS. Lê Văn Vang.

[Dataset](#1-dataset) · [Chạy phần mềm](#2-chạy-phần-mềm) · [Thử mô hình dự báo](#3-thử-mô-hình-dự-báo) · [Kết quả](#4-kết-quả-chính) · [Đối chiếu báo cáo với mã nguồn](#5-đối-chiếu-báo-cáo-với-mã-nguồn) · [Báo cáo đồ án](docs/bao-cao/Bao-cao-tot-nghiep-rut-gon.docx)

Một cửa hàng bán cùng một mặt hàng trên nhiều kênh như Shopify, WooCommerce, Lazada và Tiki. OctoFlow giữ một số tồn chung cho mỗi SKU, nhận đơn từ các kênh và cập nhật lại số tồn. Mô hình học máy dự báo lượng bán trong 24 giờ tới. Từ dự báo đó, hệ thống gợi ý cho các kênh và quầy **dùng chung tồn** hay **chia riêng hạn mức**. Người quản lý duyệt gợi ý mỗi sáng. Khi máy chủ đã bật đồng bộ tồn tự động và có dịch vụ dự báo, hệ thống mặc định tự áp dụng gợi ý lúc nhập thêm hàng. Có thể đổi chế độ này trong **Trợ lý AI → Cài đặt AI**.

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

So sánh trên 224 ngày cuối của H&M, gồm 20.859.823 lượt SKU–ngày. Hai chỉ số càng thấp càng tốt. Cột điểm lấy từ Bảng A.1 của báo cáo, mỗi phương pháp dùng hệ số quyết định k đã chọn riêng.

| Phương pháp | Sai số dự báo (WAPE) | Điểm thiệt hại, k riêng |
|---|---:|---:|
| Trung bình 7 ngày (Mean7) | 79,57% | **3.139** |
| Hồi quy Poisson | 63,47% | 3.226 |
| Hồi quy nhị thức âm (NB2) | 65,28% | 3.880 |
| **LightGBM + NB2**, dùng trong OctoFlow | **60,77%** | 3.410 |

LightGBM dự báo chính xác nhất, giảm 18,80 điểm phần trăm WAPE so với Mean7. Mean7 là bản có làm trơn dùng khi phân bổ tồn. Trung bình bảy ngày không làm trơn có WAPE 65,07%, nên so với bản này LightGBM giảm 4,30 điểm. Khi mỗi phương pháp dùng k riêng, điểm thiệt hại của LightGBM cao hơn Mean7 271 điểm nhưng chênh lệch chưa có ý nghĩa thống kê (khoảng tin cậy 95% từ −321 đến +828). Khi cả bốn cùng dùng phân phối NB2 và k = 5, LightGBM có điểm thấp nhất, giảm 6,25% so với Mean7 (khoảng tin cậy 95% từ 5,02% đến 7,57%, Bảng 5.5 của báo cáo).

Phần lớn lợi ích đến từ quy tắc phân bổ. So với luôn dùng chung tồn, quy tắc dùng Mean7 đã giảm 58,1% điểm thiệt hại, còn dùng LightGBM giảm 60,7%. Lợi ích rõ khi kênh đồng bộ chậm và gần như không có khi độ trễ chỉ vài chục giây. Tính quầy là một nơi bán giảm 20,5% điểm thiệt hại so với chỉ tính kênh trực tuyến, chủ yếu khi đồng bộ chậm. Với hai kênh trực tuyến và độ trễ 300 giây, cách này kém hơn 2,8% (Bảng 5.7–5.8). Phần tồn kho là mô phỏng trên lịch sử bán, chưa phải kết quả kinh doanh của một cửa hàng.

## 5. Đối chiếu báo cáo với mã nguồn

| Nội dung trong báo cáo | Nguồn trong repo |
|---|---|
| Thử nghiệm đồng bộ, mục 5.1 và 5.2, Bảng 5.1 | [evidence/experiments](evidence/experiments/README.md) |
| Phép thử dự báo và chọn chế độ tồn trên mẫu H&M, M5, Bảng 5.2–5.3 | [Kết quả, thư mục ai01](ml-forecasting/ai01/out/KET_QUA_TEST.md) |
| Phép thử chia lại hạn mức, Bảng 5.4 | [Kết quả, thư mục ai02](ml-forecasting/ai02/out/KET_QUA_TEST.md) |
| Mô phỏng 224 ngày với cùng k = 5, Bảng 5.5 | [Quy trình, số đếm và kết quả](docs/ai/stock-mode/rolling224/README.md) |
| Tính quầy là một nơi bán, Bảng 5.7–5.8 | [Kết quả tính quầy](docs/ai/stock-mode/counter/README.md) |
| WAPE của bốn phương pháp ở Bảng 5.5 và điểm thiệt hại với k riêng ở Bảng A.1 | [Tổng hợp nghiên cứu H&M](docs/ai/forecast/hm_full/final/README.md) |
| Mô hình LightGBM 22 đặc trưng | [Tệp mô hình](apps/ai/models/sku24h_lgbm_hm.json) · [Mã phục vụ dự báo](apps/ai/forecast/sku24h/serve24.py) |
| Quy tắc chọn tồn chung hoặc chia riêng | [stock_mode.go](apps/api/internal/modules/ai/stock_mode.go) |

Đề tài nghiên cứu hai chức năng AI: **dự báo nhu cầu 24 giờ** và **chọn chế độ tồn, chia hạn mức**. Phần mềm còn có **ghép SKU giữa các kênh** và một số chức năng phụ: dự báo 7–30 ngày, chia theo số bán gần đây, cảnh báo đồng bộ bất thường, soạn nội dung sản phẩm. Các chức năng này không quyết định chế độ tồn và chưa được đánh giá trong báo cáo. Báo cáo gọi trung bình bảy ngày có làm trơn là Mean7, mã thí nghiệm trong `ml-forecasting/ai01` ghi là `tb7`. Hai thư mục `ml-forecasting/ai01` và `ai02` là hai phép thử của chức năng chọn chế độ tồn: chọn dùng chung hay chia riêng, và chia lại hạn mức mỗi sáng. Các bảng và ảnh màn hình không in trong báo cáo nằm ở [phụ lục chi tiết](docs/ai/PHU_LUC_CHI_TIET.pdf).

## 6. Cấu trúc mã nguồn

```text
apps/
  api/          API Go, nghiệp vụ và cơ sở dữ liệu PostgreSQL
  seller/       Ứng dụng người bán (React, TypeScript), bản di động bằng Capacitor
  ai/           Dịch vụ dự báo và giám sát đồng bộ (Python, FastAPI)
  desktop/      Ứng dụng Windows và macOS (Electron)
datasets/       Link và script tải dataset
ml-forecasting/ Phép thử chọn chế độ tồn (ai01) và chia lại hạn mức (ai02)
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

```powershell
cd apps/ai; py -3.12 -m pip install -r requirements.txt; py -3.12 -m pytest
```

Kiểm thử API cần Go 1.26.8. Lệnh `go test ./...` chỉ chạy các ca không cần cơ sở dữ liệu. Để chạy thêm các ca tích hợp, tạo một PostgreSQL trống dành riêng cho kiểm thử:

```powershell
docker run -d --name octoflow-test -e POSTGRES_USER=datt -e POSTGRES_PASSWORD=datt-test -e POSTGRES_DB=datt -p 55432:5432 postgres:17-alpine
$env:APP_ENV="test"; $env:DB_HOST="127.0.0.1"; $env:DB_PORT="55432"; $env:DB_NAME="datt"; $env:DB_USER="datt"; $env:DB_PASSWORD="datt-test"
$env:DATABASE_URL="postgres://datt:datt-test@127.0.0.1:55432/datt?sslmode=disable"
cd apps/api; go test -tags integration -timeout 90m ./...
```

Mỗi ca tích hợp tự tạo cơ sở dữ liệu riêng nên cả bộ chạy khá lâu. Không trỏ các biến trên vào cơ sở dữ liệu đang dùng. Kết quả ngày 27/12/2026 nằm ở Phụ lục C của báo cáo.

## 8. Tài liệu khác

- [Đặc tả yêu cầu phần mềm](docs/SRS.md) và [hồ sơ nghiệp vụ](docs/business-handover/README.md)
- [Cơ sở dữ liệu và migration](apps/api/db/README.md)
- [Đối chiếu và ghép sản phẩm giữa các kênh](docs/ai/AI-03-HUONG_DAN.md)
- Kết nối kênh: [Shopify](docs/integrations/shopify-integration.md), [WooCommerce](docs/integrations/woocommerce-integration.md), [Lazada](docs/integrations/lazada-integration.md), [Tiki](docs/integrations/tiki-integration.md)
- [Đóng gói ứng dụng Windows, macOS, Android và iOS](docs/da-nen-tang.md)
