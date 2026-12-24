# Chạy phần AI trên máy

Phần AI cần lịch sử bán để dự báo, nên dùng một cửa hàng demo riêng dựng từ dữ liệu H&M. Cửa hàng này có 120 sản phẩm, 183 SKU, 60 ngày bán gần nhất và hai kênh mô phỏng. Nó tách hẳn với database thường và không kết nối sàn thật.

## 1. Chuẩn bị dữ liệu

Số bán và ảnh sản phẩm thuộc bộ dữ liệu H&M nên không nằm trong Git. Có hai cách lấy:

- **Nhận từ nhóm** thư mục `octoflow_hm_products`, gồm `catalog.json`, `du_lieu_ban_hang/sales_daily.csv` và `anh_san_pham/`. Dùng cho cách A.
- **Tự tạo số bán từ Kaggle** bằng [notebook chọn danh mục](../../scripts/catalog-hm/octoflow_hm_catalog.ipynb). Lấy file `sales_daily.csv` trong kết quả. Dùng cho cách B.

Chỉ cần file số bán là phần AI chạy được. Thiếu ảnh thì sản phẩm hiện không có hình.

## 2. Cách A: chạy bằng Docker

Cần Docker Desktop và Python có Pillow. Từ thư mục gốc:

```powershell
python scripts/catalog-hm/prepare_demo.py --src D:/duong-dan/octoflow_hm_products
docker compose --env-file .hm-demo/runtime.env -p hm-unified -f compose.hm.yaml up -d --build
```

Mở **http://127.0.0.1:15179/ai**. Đăng nhập bằng `admin@hm.example`, mật khẩu là giá trị `HM_ADMIN_PASSWORD` trong file `.hm-demo/runtime.env`. File này chỉ nằm trên máy của bạn.

Tạm dừng bằng `docker compose --env-file .hm-demo/runtime.env -p hm-unified -f compose.hm.yaml stop`. Xem thêm [hướng dẫn cửa hàng demo H&M](../data/catalog-hm/README.md).

## 3. Cách B: chạy không cần Docker

Cần PostgreSQL 17, Go 1.26.8, Node.js 24, Python 3.12 và [goose v3.27.3](../../apps/api/db/README.md#chạy-trên-máy-đã-cài-go).

**Bước 1.** Tạo database trống tên đúng là `hm_demo`. Lệnh khởi tạo từ chối mọi tên khác để không ghi đè cửa hàng đang có.

**Bước 2.** Đặt file số bán vào `\hm\sales.csv` ở gốc ổ đĩa chứa repo. Ví dụ repo ở ổ D thì đặt tại `D:\hm\sales.csv`. Ảnh nếu có thì đặt trong `D:\hm\images`, mỗi ảnh tên `<article_id>.jpg`.

**Bước 3.** Mở PowerShell tại `apps/api`, tạo dữ liệu rồi chạy API:

```powershell
$env:APP_ENV = "development"; $env:HM_DEMO = "true"
$env:DB_HOST = "127.0.0.1"; $env:DB_PORT = "5432"; $env:DB_NAME = "hm_demo"
$env:DB_USER = "<tài khoản>"; $env:DB_PASSWORD = "<mật khẩu>"; $env:DB_SSLMODE = "disable"
$env:AUTH_PASSWORD = "<mật khẩu đăng nhập, từ 12 ký tự>"
go run ./cmd/dbtool up
go run ./cmd/dbtool init-hm-demo

$env:HTTP_ADDR = "127.0.0.1:8080"; $env:WEB_ORIGINS = "http://localhost:5173,http://127.0.0.1:5173"
$env:AI_LOCAL_URL = "http://127.0.0.1:8092"; $env:AI_SYNC_HEALTH_URL = "http://127.0.0.1:8091"
$env:INVENTORY_SYNC_MODE = "eda"; $env:ORDER_LOAD_ENABLED = "true"
go run ./cmd/server
```

**Bước 4.** Mở hai cửa sổ PowerShell tại `apps/ai`, mỗi cửa sổ chạy một dịch vụ:

```powershell
py -3.12 -m pip install -r requirements-serve.txt
$env:SHOP_MODEL_DIR = "artifacts/forecast/shop-hm"
py -3.12 -m uvicorn forecast.serve:app --host 127.0.0.1 --port 8092
```

```powershell
py -3.12 -m uvicorn sync_health.serve:app --host 127.0.0.1 --port 8091
```

**Bước 5.** Tại `apps/seller`:

```powershell
npm ci
$env:VITE_HM_DEMO = "true"
npm run dev
```

Mở **http://localhost:5173/ai**, đăng nhập bằng `admin@hm.example` và mật khẩu đã đặt ở `AUTH_PASSWORD`.

Khi khởi tạo xong, lệnh `init-hm-demo` báo 120 sản phẩm, 183 biến thể, 1.621 dòng bán theo ngày với 4.508 chiếc và hai kênh mô phỏng. Chạy lại lệnh không nạp trùng dữ liệu.

## 4. Thử gì

Vào **Trợ lý AI**:

1. **Dự báo:** xem dự báo của 183 SKU, đổi giữa 24 giờ, 7, 14 và 30 ngày. Dự báo 24 giờ dùng LightGBM. Các SKU chưa đủ 7 ngày bán được báo thiếu dữ liệu.
2. **Tồn chung / chia riêng:** mở **Vì sao?** để xem lý do và số lượng từng kênh. Chọn một SKU có gợi ý, duyệt rồi chờ trạng thái **Đã đúng**. Với kênh mô phỏng, hệ thống ghi số tồn mới rồi đọc lại như kênh thật.
3. **Mô phỏng H&M** trong phần Dự báo 24 giờ: đổi số tồn, số bán và tỷ trọng kênh của một SKU để xem gợi ý thay đổi. Xem [các bước chi tiết](../data/catalog-hm/README.md#thử-bán-và-dự-báo).
4. **Chia hàng giữa kênh:** tạo đề xuất cho một SKU đang bán trên hai kênh rồi xem trước kế hoạch.
5. **Theo dõi đồng bộ:** xem tình trạng từng kênh.
6. **Cài đặt AI:** đổi phương án dự báo, chế độ tồn kho và hàng dự phòng. Phương án chưa sẵn sàng bị khoá kèm lý do.

Kỳ dự báo tính từ 08:00 hôm nay đến 08:00 hôm sau theo giờ Việt Nam.

## 5. Mô hình đi kèm

| Dùng cho | Mô hình | Vị trí |
|---|---|---|
| Dự báo 24 giờ, mặc định | LightGBM 22 đặc trưng + NB2, bản `hm_x22_last_walk_f0` | `apps/ai/models/` |
| Dự báo 24 giờ, để so sánh | Poisson, trung bình 7 ngày | `apps/ai/models/` |
| Dự báo 7 đến 30 ngày | Làm trơn hàm mũ (SES), naive | `apps/ai/artifacts/forecast/shop-hm/` |
| Dự báo 7 đến 30 ngày, tùy chọn | LSTM | `apps/ai/artifacts/forecast/lstm/` |
| Giám sát đồng bộ | Isolation Forest | `apps/ai/artifacts/sync_health/` |

Mô hình có sẵn khi tải repo, không cần huấn luyện lại. Muốn dùng LSTM, cài thêm `torch` và đặt `SHOP_LSTM_PATH=artifacts/forecast/lstm/lstm_hm.pt` trước khi chạy dịch vụ dự báo. Không có LSTM thì lựa chọn đó bị khoá, các phần khác vẫn chạy.

Nếu LightGBM không nạp được, dự báo 24 giờ tự chuyển sang trung bình 7 ngày và ghi rõ lý do. Xem [cách nạp và kiểm tra mô hình](stock-mode/README.md#5-nạp-và-kiểm-tra-mô-hình).

## 6. Lưu ý

- Số bán là lịch sử H&M thật được dịch ngày về hiện tại. Số tồn, tỷ trọng kênh và độ trễ là dữ liệu mô phỏng. Không dùng kết quả này để nói về doanh thu của một cửa hàng.
- API từ chối chạy khi database demo được mở như cửa hàng thường, hoặc khi bật kết nối sàn thật cùng `HM_DEMO=true`.
- Các lệnh `seed-hm-history`, `seed-hm-stock` và `seed-ai-demo --hm-simulated` chỉ chạy trong database `hm_demo`. Lệnh `init-hm-demo` đã gọi sẵn các bước này.
- Cổng 8090 dành cho cửa hàng WooCommerce thử nghiệm, vì vậy dịch vụ dự báo dùng cổng 8092.
