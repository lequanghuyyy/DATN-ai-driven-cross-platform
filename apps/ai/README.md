# apps/ai – các mô hình AI của Octoflow (Python)

Mã huấn luyện/đánh giá và dịch vụ mô hình. **AI chỉ đưa ra gợi ý/cảnh báo, không bao giờ tự sửa tồn kho** (Go kiểm đầu ra rồi mới áp chính sách).
Mọi bộ dữ liệu ở đây là **mô phỏng** trừ khi ghi khác; số liệu từ mô phỏng không phải bằng chứng về sàn thật.

| Thư mục | Nội dung | Trạng thái |
|---|---|---|
| `sync_health/` | Sync Health Monitor: luật tay, Isolation Forest, LOF, bộ kết hợp | Xong, xem `docs/ai/sync-health-monitor/` |
| `forecast/` | Dự báo 24 giờ theo SKU (AI-01, `sku24h/`, LightGBM + NB2), dịch vụ dự báo nhu cầu 7 ngày (SES + cổng chọn mô hình), `ex02.py` so sánh naive/ARIMA/LSTM | Dịch vụ xong, EX02 đã chạy (LSTM là ứng viên của cổng), xem `docs/ai/forecast/` |
| `sku_matching/` | AI03-02: chuẩn bị dataset listing, chia family/ảnh trước sinh cặp, manifest và kiểm rò rỉ | Pipeline offline v0.1.2; xem [hướng dẫn](sku_matching/README.md), dữ liệu H&M dẫn xuất chỉ lưu local trong đường dẫn gitignored |
| `buffer/` | Policy Dynamic Safety Buffer (tham chiếu) và mô phỏng EX03 | Xong, xem `docs/ai/buffer/` |
| `reservation_lock/` | Reservation Lock: phát hiện sóng đơn (Poisson / IF) và vòng đời session lock | Xong, xem `docs/ai/reservation-lock/` |

## Chạy
```
cd apps/ai
pip install -r requirements.txt
python -m pytest -q                                  # toàn bộ test trong tests/, số lượng xem ở dòng cuối kết quả
python -m sync_health.evaluate --out ../../docs/ai/sync-health-monitor/results.json --save-model artifacts/sync_health/iforest.joblib
```
Seed cố định nên kết quả và artifact tái tạo được (khoảng 35 giây). `artifacts/sync_health/iforest.joblib` (pickle, khoảng 5,5 MB) có trong git cùng `iforest.json` (manifest + sha256); dịch vụ kiểm sha256 trước khi mở. Chạy lại lệnh trên sẽ ghi đè cả hai tệp; các `*.joblib` khác không commit.
`Monitor.load` từ chối nạp nếu sha256 không khớp manifest.

## Dùng
```python
from sync_health import Monitor
m = Monitor.load("artifacts/sync_health/iforest.joblib")
m.score_rows([{...10 đặc trưng của các cửa sổ 60 giây liên tiếp...}])   # -> score, over_threshold, alarm, explanation
```
Điểm là điểm xếp hạng, không phải xác suất. Báo động cần 2 cửa sổ liên tiếp vượt ngưỡng.

Reservation Lock: `python -m reservation_lock.evaluate --out ../../docs/ai/reservation-lock/results.json` (khoảng 30 giây; `--validate` dùng tập xác thực, `--sync`/`--peak-mult`/`--scale` để quét độ nhạy).

Dự báo: `uvicorn forecast.serve:app --port 8090` (artifact mặc định chỉ SES). EX02: mở `notebooks/octoflow_ex02_forecast_compare.ipynb` trên Colab (tạo lại bằng `python notebooks/make_ex02_notebook.py`).

## Chạy cùng API Go (dự báo thật cho shop)
Python chỉ phục vụ mô hình; Go (`apps/api/internal/modules/ai`) quyết định gọi, kiểm đầu ra, ghi audit và hiển thị. AI không ghi tồn.

```
# 1. dữ liệu: danh mục H&M + lịch sử bán (xem docs/data/catalog-hm/README.md)
cd apps/api
go run ./cmd/dbtool up
go run ./cmd/dbtool seed-hm
go run ./cmd/dbtool seed-hm-history --sales PATH/sales_daily.csv     # đơn quá khứ; --end YYYY-MM-DD, --replace để nạp lại
go run ./cmd/dbtool seed-hm-stock --weeks 3                          # tồn đầu kỳ cho demo; chỉ nâng các số dư đang bằng 0

# 2. dịch vụ dự báo (artifact đã huấn luyện cho shop H&M; cổng chọn SES vì LSTM không thắng SES đã chỉnh trên shop này)
cd apps/ai
SHOP_MODEL_DIR=artifacts/forecast/shop-hm uvicorn forecast.serve:app --port 8090
#    thêm SHOP_LSTM_PATH=artifacts/forecast/lstm/lstm_hm.pt để người bán chọn được LSTM (cạnh file phải có lstm_hm.json ghi sha256)

#    Dự báo 24 giờ dùng POST /forecast/skus. auto chọn LightGBM 22 đặc trưng + NB2, dự phòng Mean7.
#    Bản hm_x22_last_walk_f0 gồm models/sku24h_lgbm_hm.txt và .json từ e10b47a1, 240 cây, α = 0,2425366.
#    Có thể đặt SKU24H_LGBM trỏ đến tệp cây khác. Khởi động lại dịch vụ để nạp cả cặp tệp.
#    GET /health liệt kê sku24h_methods. Kiểm tra method, model_version, model_sha256 và fallback_reason
#    trong kết quả từng SKU để xác định phương pháp thực dùng. Go giữ nguyên dự báo đã chốt trong kỳ.
#    Gợi ý buổi sáng mặc định cần duyệt; khi nhập hàng Go có thể tự áp dụng (docs/ai/stock-mode/README.md). Go dùng k = 5 cho đúng bản bàn giao và giữ cấu hình cũ cho các nguồn khác.

# 2b. dịch vụ giám sát đồng bộ (artifacts/sync_health/iforest.joblib có sẵn trong git; tạo lại bằng `python -m sync_health.evaluate ... --save-model artifacts/sync_health/iforest.joblib`)
uvicorn sync_health.serve:app --port 8091

# 3. API Go trỏ tới các dịch vụ
AI_LOCAL_URL=http://127.0.0.1:8090 AI_SYNC_HEALTH_URL=http://127.0.0.1:8091 go run ./cmd/server
#   tuỳ chọn: AI_BASE_URL + AI_API_KEY (mô hình ngoài, chỉ làm dự phòng khi dịch vụ cục bộ sập)
#   tuỳ chọn: AI_SYNC_DELAY_SECONDS và AI_OVERSELL_PENALTY_RATIO (bật gợi ý buffer; mặc định tắt theo EX03)
```
Yêu cầu `POST /forecast` có trường tuỳ chọn `method`: `auto` (mặc định, mô hình mà cổng của shop đã chọn), `ses` (ép SES đã chỉnh cho mọi SKU đủ 14 ngày) hoặc `naive` (lặp lại tổng 7 ngày gần nhất) hoặc `lstm` (cần `SHOP_LSTM_PATH`; thiếu thì trả 409 `lstm_not_loaded`, không thay bằng phương pháp khác). `GET /health` liệt kê các `methods` dùng được. Người bán chọn ở giao diện; Go chuyển xuống đây và ghi lựa chọn vào audit. Giá trị khác bị từ chối (422).

Huấn luyện lại artifact cho một shop: `python -m forecast.train --sales sales_daily.csv --variants variants.csv --out artifacts/forecast/<shop> [--lstm artifacts/forecast/lstm/lstm_hm.pt]`.
Mỗi lần gọi `GET /api/v1/ai/recommendations` ghi một dòng `ai_forecast_runs` (kèm `ai_forecast_items` cho các dự báo đã qua bộ kiểm); `run_id` có trong phản hồi.
`GET /api/v1/ai/sync-health?minutes=30` tính 10 đặc trưng cho từng cửa sổ 60 giây của mỗi kênh từ `sync_jobs`, `sync_job_attempts`, `reconciliation_attempts`, gửi các cửa sổ có hoạt động tới `/score` và trả trạng thái từng kênh (alarm / watch / ok / idle). Cửa sổ không có lần đẩy nào và không có việc chờ không được chấm điểm (mô hình học từ lưu lượng liên tục nên cửa sổ trống sẽ bị coi là "cũ" và báo động giả). Chỉ đọc: báo động không tự thử lại, tạm dừng hay sửa gì.

## Playground: giao diện để thử các mô hình
```
cd apps/ai
python -m playground          # mở http://127.0.0.1:8765  (--port, --no-browser)
```
Chạy cục bộ, chỉ lắng nghe 127.0.0.1, không ghi vào DB của ứng dụng. Năm tab:
* **Dự báo nhu cầu:** tạo chuỗi bán mô phỏng (7 SKU mẫu + 1 SKU tự chỉnh bằng thanh trượt), tải CSV (`date,sku,qty`) hoặc nạp doanh số shop H&M; kéo "ngày cắt" để so dịch vụ dự báo thật (`forecast.serve`) với naive, SES, trung bình 91 ngày, ARIMA, LSTM và số thực tế sau đó.
* **Gợi ý buffer:** đổi tồn, dự báo, độ trễ đồng bộ, mức phạt và xem buffer thay đổi theo chính sách thật (`buffer.policy`).
* **Giám sát đồng bộ:** tạo log 60 giây với lỗi (ngừng nhận, trễ, bão thử lại, lệch tồn, lỗi một phần), chỉnh tay cửa sổ cuối, xem điểm, ngưỡng, báo động và nguyên nhân.
* **Phát hiện sóng đơn & lock:** mô phỏng livestream hoặc sóng tăng chậm, xem Poisson và luật cứng phát hiện lúc nào, và giá trị của session lock.
* **Chạy test:** chạy `pytest` của từng mô hình ngay trên trang.

Doanh số H&M được tìm theo biến môi trường `PLAYGROUND_SALES` hoặc `apps/ai/data/shop_hm/sales_daily.csv`. Monitor dùng `artifacts/sync_health/iforest.joblib`; thiếu file này thì tự huấn luyện nhanh khi dùng lần đầu và ghi rõ trên trang.
