# OctoFlow

**Nghiên cứu và xây dựng nền tảng đồng bộ tồn kho đa kênh thích ứng dựa trên dự báo nhu cầu bằng học máy**

| | |
|---|---|
| Đồ án tốt nghiệp | Khoa Công nghệ Thông tin, Trường Đại học Tôn Đức Thắng, năm 2026 |
| Sinh viên | Đào Nguyễn Hoàng (52300024), Lê Quang Huy (52300029) |
| Giảng viên hướng dẫn | TS. Lê Văn Vang |

**Mục lục:** [1. Giới thiệu](#1-giới-thiệu) · [2. Công nghệ](#2-công-nghệ) · [3. Cấu trúc mã nguồn](#3-cấu-trúc-mã-nguồn) · [4. Cách chạy](#4-cách-chạy) · [5. Dùng thử](#5-dùng-thử) · [6. Kiểm thử](#6-kiểm-thử) · [7. Dữ liệu và mô hình](#7-dữ-liệu-và-mô-hình) · [8. Kết quả chính](#8-kết-quả-chính) · [9. Đối chiếu báo cáo với mã nguồn](#9-đối-chiếu-báo-cáo-với-mã-nguồn) · [10. Lỗi thường gặp](#10-lỗi-thường-gặp)

## 1. Giới thiệu

Một cửa hàng bán cùng một mặt hàng trên nhiều kênh như Shopify, WooCommerce, Lazada và Tiki. OctoFlow giữ một số tồn chung cho mỗi SKU, nhận đơn từ các kênh và cập nhật lại số tồn. Mô hình học máy dự báo lượng bán trong 24 giờ tới. Từ dự báo đó, hệ thống gợi ý cho các kênh và quầy **dùng chung tồn** hay **chia riêng hạn mức**, rồi người quản lý duyệt.

**Chức năng quản lý:** sản phẩm và biến thể, kho và phiếu nhập, bán tại quầy, đơn hàng và trả hàng, kết nối kênh bán, đồng bộ và đối soát tồn, báo cáo, phân quyền quản trị viên và nhân viên.

**Ba chức năng AI:**

1. **Dự báo nhu cầu 24 giờ** cho từng SKU (LightGBM kết hợp phân phối nhị thức âm).
2. **Chọn chế độ tồn và chia hạn mức**: dùng chung tồn hay chia riêng cho từng nơi bán.
3. **Ghép SKU giữa các kênh**: gợi ý các mã cùng một mặt hàng, người bán xác nhận.

## 2. Công nghệ

| Phần | Công nghệ |
|---|---|
| Máy chủ | Go 1.26, chi, PostgreSQL 17, SQL sinh mã bằng sqlc, migration bằng goose |
| Ứng dụng người bán | React 19, TypeScript 5.9, Vite 7, Tailwind CSS 4 |
| Dịch vụ AI | Python 3.12, FastAPI, LightGBM, scikit-learn |
| Di động, máy tính | Capacitor 8 (Android, iOS), Electron (Windows, macOS) |
| Triển khai | Docker Compose |

```text
Ứng dụng người bán (React)  ──REST, SSE──►  Máy chủ OctoFlow (Go)  ──SQL──►  PostgreSQL
                                                  │          │
                                       dự báo 24 giờ        ghi, đọc lại tồn và nhận đơn
                                                  ▼          ▼
                                       Dịch vụ AI (Python)   Shopify, WooCommerce, Lazada, Tiki
```

## 3. Cấu trúc mã nguồn

```text
OctoFlow/
├── apps/
│   ├── api/                 Máy chủ Go
│   │   ├── cmd/             Chương trình chạy: server, dbtool (migration, dữ liệu mẫu, tài khoản)
│   │   ├── db/              160 file migration và các câu truy vấn SQL
│   │   └── internal/
│   │       ├── modules/     Nghiệp vụ, mỗi thư mục là một phần (bảng bên dưới)
│   │       ├── platform/    Kết nối cơ sở dữ liệu, hàng đợi sự kiện, dữ liệu mẫu
│   │       └── transport/   Định tuyến HTTP và đặc tả OpenAPI
│   ├── seller/              Ứng dụng người bán
│   │   ├── src/features/    Màn hình theo từng chức năng
│   │   ├── src/api/         Mã gọi API, kiểu dữ liệu sinh từ OpenAPI
│   │   └── android/, ios/   Vỏ ứng dụng di động
│   ├── ai/                  Dịch vụ AI
│   │   ├── forecast/        Dự báo nhu cầu, phần 24 giờ nằm trong sku24h/
│   │   ├── sku_matching/    Ghép SKU giữa các kênh
│   │   ├── sync_health/     Theo dõi tình trạng đồng bộ
│   │   ├── models/          Mô hình 24 giờ đã huấn luyện
│   │   └── tests/
│   └── desktop/             Ứng dụng Windows và macOS
├── ml-forecasting/          Mã thí nghiệm: ai01 chọn chế độ tồn, ai02 chia lại hạn mức
├── datasets/                Link và script tải dataset gốc
├── research/hm-demo/        Số bán theo ngày của 183 SKU, dùng để chạy thử
├── docs/                    Đặc tả yêu cầu, hướng dẫn và số liệu thí nghiệm
├── scripts/                 Script cài đặt, tạo dữ liệu, đóng gói
├── docker/                  Cấu hình phụ cho container
├── compose.yaml             Bản cơ bản, có WooCommerce thử nghiệm
├── compose.hm.yaml          Cửa hàng demo có đủ dữ liệu và AI
├── compose.ai03.yaml        Bật thêm dịch vụ ghép SKU
└── .env.example             Mẫu cấu hình
```

Các phần chính trong `apps/api/internal/modules`:

| Thư mục | Nghiệp vụ |
|---|---|
| `auth` | Đăng nhập, phiên và phân quyền |
| `products`, `pricing` | Sản phẩm, biến thể và giá |
| `inventory`, `receiving`, `reservations` | Tồn kho, phiếu nhập và giữ hàng |
| `orders`, `pos`, `posquota` | Đơn hàng, trả hàng, bán tại quầy và hạn mức quầy |
| `channels`, `syncing` | Kênh bán, đồng bộ, đối soát và kế hoạch phân bổ |
| `shopify`, `woocommerce`, `lazada`, `tiki`, `ebay` | Kết nối từng sàn |
| `ai` | Gọi dự báo, chọn chế độ tồn (`stock_mode.go`), chia hạn mức (`stock_split.go`) |
| `onboarding` | Quét danh mục kênh và duyệt ghép SKU |
| `reports` | Báo cáo |

## 4. Cách chạy

Mở PowerShell tại thư mục gốc của mã nguồn. Chọn một trong ba cách.

| Cách | Cần cài | Có gì |
|---|---|---|
| [4.1. Docker, cửa hàng demo có AI](#41-docker-cửa-hàng-demo-có-ai-nên-dùng) **(nên dùng)** | Docker Desktop, Node.js 24 | 120 sản phẩm, 60 ngày bán, hai kênh mô phỏng, dự báo và gợi ý tồn |
| [4.2. Docker, bản cơ bản](#42-docker-bản-cơ-bản) | Docker Desktop, Node.js 24 | Quản lý bán hàng và kho, có cửa hàng WooCommerce thử nghiệm |
| [4.3. Không dùng Docker](#43-không-dùng-docker) | PostgreSQL 17 trở lên, Go 1.26.8, Node.js 24, Python 3.12 | Như cách 4.1 |

### 4.1. Docker, cửa hàng demo có AI (nên dùng)

```powershell
node scripts/catalog-hm/demo-data.mjs
docker compose --env-file .hm-demo/runtime.env -p hm-unified -f compose.hm.yaml up -d --build
```

Lần đầu cần Internet và mất vài phút để tải image. Mở **http://127.0.0.1:15179**, đăng nhập:

- Tài khoản: `admin@hm.example`
- Mật khẩu: giá trị `HM_ADMIN_PASSWORD` trong file `.hm-demo/runtime.env`

Xem mật khẩu bằng lệnh `Get-Content .hm-demo/runtime.env`. Dừng bằng `docker compose --env-file .hm-demo/runtime.env -p hm-unified -f compose.hm.yaml stop`.

### 4.2. Docker, bản cơ bản

```powershell
node scripts/setup.mjs
docker compose up --build -d --wait
docker compose run --rm dbtools seed
docker compose run --rm -e AUTH_PASSWORD="Octoflow-Demo-2026" dbtools create-user admin@demo.test ADMIN
```

Mở **http://localhost:5173**, đăng nhập bằng `admin@demo.test`, mật khẩu `Octoflow-Demo-2026`. Đây là tài khoản vừa tạo trên máy chạy thử, có thể đổi mật khẩu ngay trong lệnh (tối thiểu 12 ký tự). Sản phẩm mẫu có tồn bằng 0, vào **Kho** nhập số lượng trước khi thử bán.

| Dịch vụ | Địa chỉ |
|---|---|
| Ứng dụng người bán | http://localhost:5173 |
| Đặc tả API | http://localhost:8080/api/v1/openapi.json |
| Cửa hàng WooCommerce thử nghiệm | http://localhost:8090 |

Dừng bằng `docker compose down`, dữ liệu vẫn được giữ. Kết nối với sàn thật tắt mặc định. Muốn bật, điền khóa của từng sàn vào `.env` theo hướng dẫn [Shopify](docs/integrations/shopify-integration.md), [WooCommerce](docs/integrations/woocommerce-integration.md), [Lazada](docs/integrations/lazada-integration.md), [Tiki](docs/integrations/tiki-integration.md).

### 4.3. Không dùng Docker

**Bước 1. Tạo dữ liệu và cơ sở dữ liệu.** Tên cơ sở dữ liệu phải đúng là `hm_demo`.

```powershell
node scripts/catalog-hm/demo-data.mjs
go install github.com/pressly/goose/v3/cmd/goose@v3.27.3
psql -U postgres -c "CREATE DATABASE hm_demo"
```

**Bước 2. Chạy máy chủ.** Thay mật khẩu PostgreSQL của máy vào `DB_PASSWORD`. `AUTH_PASSWORD` là mật khẩu đăng nhập ứng dụng.

```powershell
$env:HM_SALES_FILE = "$PWD/.hm-demo/sales_daily.csv"
cd apps/api
$env:APP_ENV = "development"; $env:HM_DEMO = "true"
$env:DB_HOST = "127.0.0.1"; $env:DB_PORT = "5432"; $env:DB_NAME = "hm_demo"; $env:DB_SSLMODE = "disable"
$env:DB_USER = "postgres"; $env:DB_PASSWORD = "<mật khẩu PostgreSQL>"
$env:AUTH_PASSWORD = "Octoflow-Demo-2026"
go run ./cmd/dbtool up
go run ./cmd/dbtool init-hm-demo

$env:HTTP_ADDR = "127.0.0.1:8080"; $env:WEB_ORIGINS = "http://localhost:5173,http://127.0.0.1:5173"
$env:AI_LOCAL_URL = "http://127.0.0.1:8092"; $env:AI_SYNC_HEALTH_URL = "http://127.0.0.1:8091"
$env:INVENTORY_SYNC_MODE = "eda"; $env:ORDER_LOAD_ENABLED = "true"
go run ./cmd/server
```

**Bước 3. Chạy hai dịch vụ AI**, mỗi dịch vụ một cửa sổ PowerShell, đều bắt đầu từ thư mục gốc:

```powershell
cd apps/ai
py -3.12 -m pip install -r requirements-serve.txt
$env:SHOP_MODEL_DIR = "artifacts/forecast/shop-hm"
py -3.12 -m uvicorn forecast.serve:app --host 127.0.0.1 --port 8092
```

```powershell
cd apps/ai
py -3.12 -m uvicorn sync_health.serve:app --host 127.0.0.1 --port 8091
```

**Bước 4. Chạy ứng dụng người bán** trong một cửa sổ khác:

```powershell
cd apps/seller
npm ci
$env:VITE_HM_DEMO = "true"
npm run dev
```

Mở **http://localhost:5173**, đăng nhập bằng `admin@hm.example` và mật khẩu ở `AUTH_PASSWORD`.

## 5. Dùng thử

Các bước dưới đây dùng cửa hàng demo ở cách 4.1 hoặc 4.3.

1. **Kho:** xem tồn của 183 SKU. Vào **Nhập hàng** lập phiếu cho một SKU rồi xem tồn khả dụng thay đổi.
2. **Bán tại quầy:** tạo một đơn. Tồn giảm và sổ biến động kho có thêm một dòng.
3. **Trợ lý AI → Dự báo:** xem dự báo 24 giờ của từng SKU kèm khoảng P10–P90. SKU chưa đủ 7 ngày bán được báo thiếu dữ liệu.
4. **Trợ lý AI → Tồn chung / chia riêng:** mở **Vì sao?** để xem lý do và số lượng từng nơi bán. Bấm **Nên đổi**, chọn **Duyệt SKU** rồi chờ khoảng 15 giây đến khi hiện **Đã đúng**. Hệ thống ghi tồn lên kênh mô phỏng và đọc lại để đối chiếu.
5. **Đồng bộ:** xem lịch sử ghi tồn, số lần thử lại và kết quả đọc lại.

Ghép SKU cần ba thư mục mô hình riêng không kèm trong mã nguồn. Cách chuẩn bị nằm trong [hướng dẫn ghép SKU](docs/ai/AI-03-HUONG_DAN.md). Hướng dẫn chi tiết cho phần AI nằm trong [chạy phần AI trên máy](docs/ai/RUN_LOCAL.md).

**Thử riêng mô hình dự báo.** Khi dịch vụ dự báo ở cổng 8092 đang chạy (cách 4.3, bước 3), gửi số bán 14 ngày gần nhất của một SKU:

```powershell
$body = '{"cutoff":"2020-08-18T01:00:00Z","items":[{"key":"AO-DEN-M","history":[3,1,0,2,4,1,2,3,5,2,1,0,2,4],"weekday":2}]}'
(Invoke-RestMethod -Method Post http://localhost:8092/forecast/skus -ContentType application/json -Body $body).results | Select-Object method, model_version, expected, p10, p50, p90
```

Kết quả đúng là phương pháp `lgbm_nb`, bản `hm_x22_last_walk_f0`, dự báo khoảng **2,94 chiếc**, khoảng P10–P90 từ 0 đến 6 chiếc.

## 6. Kiểm thử

Mỗi khối lệnh bắt đầu từ thư mục gốc.

```powershell
cd apps/api; go test ./...
```

```powershell
cd apps/seller; npm ci; npm run test
```

```powershell
cd apps/ai; py -3.12 -m pip install -r requirements.txt; py -3.12 -m pytest
```

Kết quả ngày 27/12/2026: Go đạt 614 trong 617 ca, Seller đạt 680 ca, Python đạt 617 trong 631 ca. Các ca còn lại được bỏ qua vì cần tệp hoặc môi trường riêng, không có ca nào sai. Trên máy không có dữ liệu nghiên cứu H&M, Python bỏ qua thêm một ca (đạt 616).

Các ca tích hợp cần goose và một PostgreSQL trống dành riêng cho kiểm thử:

```powershell
docker run -d --name octoflow-test -e POSTGRES_USER=datt -e POSTGRES_PASSWORD=datt-test -e POSTGRES_DB=datt -p 55432:5432 postgres:17-alpine
$env:APP_ENV="test"; $env:DB_HOST="127.0.0.1"; $env:DB_PORT="55432"; $env:DB_NAME="datt"; $env:DB_USER="datt"; $env:DB_PASSWORD="datt-test"
$env:DATABASE_URL="postgres://datt:datt-test@127.0.0.1:55432/datt?sslmode=disable"
cd apps/api; go test -tags integration -timeout 90m ./...
```

Mỗi ca tích hợp tự tạo dữ liệu riêng nên cả bộ chạy khá lâu. Không trỏ các biến trên vào cơ sở dữ liệu đang dùng.

## 7. Dữ liệu và mô hình

**Không cần tải dataset để chạy phần mềm.** Số bán dùng để chạy thử và mô hình đã huấn luyện có sẵn trong mã nguồn.

| Tệp | Nội dung |
|---|---|
| [research/hm-demo/daily_units.csv](research/hm-demo/daily_units.csv) | Số bán theo ngày của 183 SKU H&M |
| [docs/data/catalog-hm/catalog.json](docs/data/catalog-hm/catalog.json) | Danh mục demo 120 sản phẩm |
| `apps/ai/models/` | LightGBM 22 đặc trưng cho dự báo 24 giờ |
| `apps/ai/artifacts/` | Tham số dự báo nhiều ngày và mô hình theo dõi đồng bộ |

Hai dataset gốc dùng để huấn luyện và đánh giá:

| Dataset | Dung lượng | Link tải | Nguồn gốc |
|---|---:|---|---|
| **H&M**, 31.788.324 giao dịch trong 734 ngày | 904 MB | [Hugging Face](https://huggingface.co/datasets/dinhlnd1610/HM-Personalized-Fashion-Recommendations/tree/c335faf3386d3c760997c37ba4cc1b0d90265c1f) | [Kaggle](https://www.kaggle.com/competitions/h-and-m-personalized-fashion-recommendations/data) |
| **M5 (Walmart)**, số bán theo ngày của 10 cửa hàng | 50 MB | [m5.zip](https://github.com/Nixtla/m5-forecasts/raw/main/datasets/m5.zip) | [Kaggle](https://www.kaggle.com/competitions/m5-forecasting-accuracy/data) |

Cách tải, kiểm tra và chạy lại thí nghiệm nằm trong [datasets/README.md](datasets/README.md).

## 8. Kết quả chính

So sánh trên 224 ngày cuối của H&M, gồm 20.859.823 lượt SKU–ngày. Hai chỉ số càng thấp càng tốt. Cột điểm lấy từ Bảng A.1 của báo cáo, mỗi phương pháp dùng hệ số quyết định k đã chọn riêng.

| Phương pháp | Sai số dự báo (WAPE) | Điểm thiệt hại, k riêng |
|---|---:|---:|
| Trung bình 7 ngày có làm trơn (Mean7) | 79,57% | **3.139** |
| Hồi quy Poisson | 63,47% | 3.226 |
| Hồi quy nhị thức âm (NB2) | 65,28% | 3.880 |
| **LightGBM + NB2**, dùng trong OctoFlow | **60,77%** | 3.410 |

- LightGBM dự báo chính xác nhất. Trung bình bảy ngày không làm trơn có WAPE 65,07%, nên so với bản này LightGBM giảm 4,30 điểm phần trăm.
- Khi mỗi phương pháp dùng k riêng, điểm thiệt hại của LightGBM cao hơn Mean7 271 điểm, chênh lệch chưa có ý nghĩa thống kê (khoảng tin cậy 95% từ −321 đến +828).
- Khi cả bốn cùng dùng phân phối NB2 và k = 5, LightGBM có điểm thấp nhất, giảm 6,25% so với Mean7 (khoảng tin cậy 95% từ 5,02% đến 7,57%, Bảng 5.5).
- Phần lớn lợi ích đến từ quy tắc phân bổ. So với luôn dùng chung tồn, quy tắc dùng Mean7 giảm 58,1% điểm thiệt hại, dùng LightGBM giảm 60,7%. Lợi ích rõ khi kênh đồng bộ chậm và gần như không có khi độ trễ chỉ vài chục giây.
- Tính quầy là một nơi bán giảm 20,5% điểm thiệt hại so với chỉ tính kênh trực tuyến. Với hai kênh trực tuyến và độ trễ 300 giây, cách này kém hơn 2,8% (Bảng 5.7–5.8).

Phần tồn kho là mô phỏng trên lịch sử bán, chưa phải kết quả kinh doanh của một cửa hàng.

## 9. Đối chiếu báo cáo với mã nguồn

| Nội dung trong báo cáo | Vị trí |
|---|---|
| Quy tắc chọn tồn chung hoặc chia riêng, mục 3.4 và 4.5 | [stock_mode.go](apps/api/internal/modules/ai/stock_mode.go) |
| Chia hạn mức theo từng chiếc | [stock_split.go](apps/api/internal/modules/ai/stock_split.go) |
| Mô hình LightGBM 22 đặc trưng | [Tệp mô hình](apps/ai/models/sku24h_lgbm_hm.json) · [Mã phục vụ dự báo](apps/ai/forecast/sku24h/serve24.py) |
| Thử nghiệm đồng bộ, mục 5.1 và 5.2, Bảng 5.1 | [evidence/experiments](evidence/experiments/README.md) |
| Dự báo và chọn chế độ tồn trên mẫu H&M, M5, Bảng 5.2–5.3 | [Kết quả, thư mục ai01](ml-forecasting/ai01/out/KET_QUA_TEST.md) |
| Chia lại hạn mức, Bảng 5.4 | [Kết quả, thư mục ai02](ml-forecasting/ai02/out/KET_QUA_TEST.md) |
| Mô phỏng 224 ngày với cùng k = 5, Bảng 5.5 | [Quy trình, số đếm và kết quả](docs/ai/stock-mode/rolling224/README.md) |
| Tính quầy là một nơi bán, Bảng 5.7–5.8 | [Kết quả tính quầy](docs/ai/stock-mode/counter/README.md) |
| WAPE của bốn phương pháp ở Bảng 5.5, điểm thiệt hại với k riêng ở Bảng A.1 | [Tổng hợp nghiên cứu H&M](docs/ai/forecast/hm_full/final/README.md) |
| Các bảng và ảnh màn hình không in trong báo cáo | [Phụ lục chi tiết](docs/ai/PHU_LUC_CHI_TIET.pdf) |

Mã thí nghiệm trong `ml-forecasting/ai01` ghi trung bình bảy ngày có làm trơn là `tb7`, báo cáo gọi là Mean7.

## 10. Lỗi thường gặp

| Hiện tượng | Cách xử lý |
|---|---|
| Docker báo cổng đã được dùng | Với cách 4.2, đổi `WEB_PORT`, `API_PORT`, `POSTGRES_PORT` hoặc `WORDPRESS_PORT` trong `.env` rồi chạy lại |
| Một dịch vụ không chạy | Xem `docker compose logs --tail=100 api web db migrate` |
| `init-hm-demo` từ chối chạy | Tên cơ sở dữ liệu phải là `hm_demo` và chưa có dữ liệu khác |
| `migration command failed` | Chưa cài goose hoặc goose chưa nằm trong PATH. Thư mục mặc định là `%USERPROFILE%\go\bin` |
| Trang dự báo báo dịch vụ tạm ngừng | Kiểm tra http://127.0.0.1:8092/health và biến `AI_LOCAL_URL` |
| Sản phẩm demo không có ảnh | Ảnh thuộc bộ dữ liệu H&M nên không kèm theo. Các chức năng khác không bị ảnh hưởng |

**Tài liệu khác:** [đặc tả yêu cầu](docs/SRS.md) · [cơ sở dữ liệu](apps/api/db/README.md) · [đóng gói Windows, macOS, Android, iOS](docs/da-nen-tang.md)
