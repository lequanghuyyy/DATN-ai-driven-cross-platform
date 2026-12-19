# Chạy thử phần AI trên máy, không qua Docker

Đã chạy đủ các bước này ngày 2026-11-22 trên Windows với Postgres cài sẵn (cổng 5432). Mục tiêu: có một hệ thống chạy thật để thử các màn hình AI.

## 0. Một schema riêng, không đụng dữ liệu dev

Nếu tài khoản DB không tạo được database mới, dùng một schema riêng. Mọi lệnh dưới đây dùng chung biến `PGOPTIONS` để cùng trỏ vào schema đó (đã kiểm với `dbtool`, `goose` và API):

```bash
export APP_ENV=development
export DB_USER=... DB_PASSWORD=... DB_NAME=... DB_PORT=5432     # lấy từ .env (POSTGRES_*)
export PGOPTIONS="-c search_path=ai_demo"
# tạo schema một lần: CREATE SCHEMA ai_demo;   (psql, hoặc một chương trình Go nhỏ dùng pgx)
```

Nếu có thể tạo database riêng thì đặt `DB_NAME` sang database đó và bỏ `PGOPTIONS`.

**Lưu ý khi gộp AI-01 với AI-03.** Nhánh này giữ các migration AI-03 đến `00148`. Năm migration từ nhánh AI-01 được đánh số lại từ `00124–00128` thành `00149–00153`. Có thể chạy `dbtool up` trên schema mới hoặc schema theo lịch sử AI-03. Nếu đã chạy các migration AI-01 theo số cũ trên một schema riêng, hãy giữ nguyên schema đó và tạo schema mới để chạy thử bản gộp. Goose chỉ nhận diện phiên bản theo số nên có thể bỏ qua các bước AI-03 trùng số.

## 1. Dữ liệu

```bash
cd apps/api
go run ./cmd/dbtool up                          # áp các migration còn thiếu, gồm AI-01 đến 00153
go run ./cmd/dbtool seed-hm                     # danh mục H&M: 120 sản phẩm, 183 biến thể
go run ./cmd/dbtool seed-hm-history --sales PATH/sales_daily.csv --end 2026-11-21   # đơn quá khứ (doanh số H&M thật, dịch ngày); thêm --fill-gap để không trống các ngày cuối, --replace để nhập lại
go run ./cmd/dbtool seed-hm-stock --weeks 3     # tồn đầu kỳ
go run ./cmd/dbtool seed-ai-demo --variants 8   # 3 kênh mô phỏng, đơn chia theo kênh, lịch sử giao hàng bịa (có gắn nhãn demo); thêm --reset-today nếu nhập lịch sử sau 8:00 sáng
# tuỳ chọn: giả lập một kênh bị lỗi để xem chốt chặn của AI
go run ./cmd/dbtool seed-ai-demo --variants 8 --degrade shop-c
# Trên 2 kênh thật đã kết nối (Shopify, WooCommerce), bỏ 3 kênh mô phỏng; dữ liệu đơn và giao hàng là dữ liệu tổng hợp:
go run ./cmd/dbtool seed-ai-demo --variants 8 --channels shopify,woocommerce --retire-simulated
go run ./cmd/dbtool seed-ai-demo --variants 8 --channels shopify,woocommerce --degrade woocommerce   # WooCommerce lỗi: bộ chặn loại nó khỏi đề xuất
AUTH_PASSWORD='<mật khẩu từ 12 ký tự>' go run ./cmd/dbtool create-user admin@demo.test ADMIN
AUTH_PASSWORD='<mật khẩu từ 12 ký tự>' go run ./cmd/dbtool create-user staff@demo.test STAFF
```

`seed-ai-demo` chia đơn nhập từ H&M cho ba kênh theo tỉ lệ 55/30/15 và ghi các bản ghi giao hàng **bịa** để có độ trễ p95 (shop-a khoảng 1,8 giây, shop-b khoảng 9 giây, shop-c khoảng 2 phút). Đây là dữ liệu demo, không phải số đo của kênh nào. Lệnh chạy lại được: không ghi thêm gì lần hai (trừ `--degrade`).

## 2. Dịch vụ

Mỗi dòng một cửa sổ terminal:

> Cổng 8090 là của cửa hàng WooCommerce local (`WORDPRESS_PORT`), nên dịch vụ dự báo AI chạy ở **8092**.


```bash
cd apps/ai
SHOP_MODEL_DIR=artifacts/forecast/shop-hm SHOP_LSTM_PATH=artifacts/forecast/lstm/lstm_hm.pt python -m uvicorn forecast.serve:app --host 127.0.0.1 --port 8092
python -m uvicorn sync_health.serve:app --port 8091

cd apps/api
HTTP_ADDR=127.0.0.1:8080 WEB_ORIGINS=http://127.0.0.1:5173 AI_LOCAL_URL=http://127.0.0.1:8092 AI_SYNC_HEALTH_URL=http://127.0.0.1:8091 go run ./cmd/server

cd apps/seller
npm run dev            # http://127.0.0.1:5173
```

Python dùng môi trường có `torch` (ví dụ `.venv-gpu`). Bỏ `SHOP_LSTM_PATH` thì lựa chọn LSTM bị khoá kèm lý do.

Mô hình 24 giờ (Poisson và LightGBM, dùng cho gợi ý tồn chung / chia riêng) có sẵn trong `apps/ai/models/` khi pull về; không cần cài. Thiếu tệp thì gợi ý vẫn chạy bằng trung bình 7 ngày, và lựa chọn LightGBM bị khoá kèm lý do. Thay bằng mô hình huấn luyện lại: xem `docs/ai/stock-mode/README.md` mục 5.

Dữ liệu bán dùng để bơm demo (`seed-hm-history --sales .../sales_daily.csv`) không có trong repo vì thuộc bộ dữ liệu H&M; máy nào cần thì lấy tệp `ml-forecasting/data/shop_hm/sales_daily.csv` từ người có nó.

## 3. Thử gì

Đăng nhập quản trị, vào **Trợ lý AI**:

1. **Dự báo:** bảng dự báo 183 SKU; đổi sang tab **Chọn mô hình**, chọn LSTM, lưu, quay lại: cột phương pháp đổi thành "LSTM nhỏ".
2. **Chia hàng:** chọn một trong 8 SKU, tạo đề xuất, xem trước. Với `--degrade shop-c`, shop-c bị loại và hàng dồn cho hai kênh còn lại.
3. **Giám sát đồng bộ:** đổi giữa "Isolation Forest + luật" và "Độ trễ và tỉ lệ lỗi từng kênh".
4. **Hàng đệm:** chọn "Động theo độ trễ đo thật"; gợi ý vẫn bằng 0 vì độ trễ đo được (khoảng 2 phút) chưa tới ngưỡng 60 phút của EX03.
5. **Tồn chung / chia riêng:** nhập lịch sử với `--end <hôm qua> --replace --fill-gap` và chạy `seed-ai-demo --variants 8 --reset-today` (không thì dự báo hôm nay vẫn là bản cũ), mở tab, bấm "Tính lại"; với tồn đầu kỳ đủ 3 tuần bán, mọi sản phẩm được gợi ý tồn chung. Chạy `node scripts/ai01-stock-mode-demo.mjs --apply` (cần `SMOKE_AUTH_EMAIL`, `SMOKE_AUTH_PASSWORD` của tài khoản quản trị) để hạ tồn vài sản phẩm bán chạy xuống còn 2 cái qua API điều chỉnh tồn, rồi xem các dòng đó chuyển sang gợi ý chia riêng. Bấm "Vì sao?" để xem lý do. Với kênh mô phỏng, nút đổi chế độ báo "Chưa đổi được" (kênh chưa nối sàn thật). Chi tiết: `docs/ai/stock-mode/README.md`.

## 4. Giới hạn của môi trường này (không phải của AI)

- **Không thực thi được phân bổ với kênh mô phỏng.** Kiến trúc hiện tại chỉ cho thực thi kế hoạch phân bổ với kênh có kết nối thật (Shopify, WooCommerce, eBay, Lazada); xem trước báo `MAPPING_INVALID` và `TRACKING_NOT_READY` cho `shop-a/b/c`. Xem trước và đề xuất vẫn đúng.
- Các thay đổi tồn kho sẽ xếp hàng chờ "kế hoạch phân bổ hiện tại" và thử lại liên tục (ghi nhật ký cảnh báo); bình thường với cấu hình này.
- `dbtool seed-channels` (lệnh cũ) lỗi trên `main` vì điều kiện chỉ mục kênh đã đổi ở migration 00103; dùng `seed-ai-demo` thay thế.
