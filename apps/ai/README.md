# apps/ai – các mô hình AI của Octoflow (Python)

Mã huấn luyện/đánh giá và dịch vụ mô hình. **AI chỉ đưa ra gợi ý/cảnh báo, không bao giờ tự sửa tồn kho** (Go kiểm đầu ra rồi mới áp chính sách).
Mọi bộ dữ liệu ở đây là **mô phỏng** trừ khi ghi khác; số liệu từ mô phỏng không phải bằng chứng về sàn thật.

| Thư mục | Nội dung | Trạng thái |
|---|---|---|
| `sync_health/` | Sync Health Monitor: luật tay, Isolation Forest, LOF, bộ kết hợp | Xong, xem `docs/ai/sync-health-monitor/` |
| `forecast/` | Dịch vụ dự báo nhu cầu 7 ngày (SES + cổng chọn mô hình), `ex02.py` so sánh naive/ARIMA/LSTM | Dịch vụ xong, EX02 đã chạy (LSTM là ứng viên của cổng), xem `docs/ai/forecast/` |
| `buffer/` | Policy Dynamic Safety Buffer (tham chiếu) và mô phỏng EX03 | Xong, xem `docs/ai/buffer/` |
| `reservation_lock/` | Reservation Lock: phát hiện sóng đơn (Poisson / IF) và vòng đời session lock | Xong, xem `docs/ai/reservation-lock/` |

## Chạy
```
cd apps/ai
pip install -r requirements.txt
python -m pytest -q                                  # 82 test
python -m sync_health.evaluate --out ../../docs/ai/sync-health-monitor/results.json --save-model artifacts/sync_health/iforest.joblib
```
Seed cố định nên kết quả và artifact tái tạo được (khoảng 35 giây). File `*.joblib` không commit (pickle, 5,7MB); chỉ commit `iforest.json` (manifest + sha256).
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

# 2b. dịch vụ giám sát đồng bộ (artifact .joblib không commit: tạo bằng `python -m sync_health.evaluate ... --save-model artifacts/sync_health/iforest.joblib`)
uvicorn sync_health.serve:app --port 8091

# 3. API Go trỏ tới các dịch vụ
AI_LOCAL_URL=http://127.0.0.1:8090 AI_SYNC_HEALTH_URL=http://127.0.0.1:8091 go run ./cmd/server
#   tuỳ chọn: AI_BASE_URL + AI_API_KEY (mô hình ngoài, chỉ làm dự phòng khi dịch vụ cục bộ sập)
#   tuỳ chọn: AI_SYNC_DELAY_SECONDS và AI_OVERSELL_PENALTY_RATIO (bật gợi ý buffer; mặc định tắt theo EX03)
```
Huấn luyện lại artifact cho một shop: `python -m forecast.train --sales sales_daily.csv --variants variants.csv --out artifacts/forecast/<shop> [--lstm artifacts/forecast/lstm/lstm_hm.pt]`.
Mỗi lần gọi `GET /api/v1/ai/recommendations` ghi một dòng `ai_forecast_runs` (kèm `ai_forecast_items` cho các dự báo đã qua bộ kiểm); `run_id` có trong phản hồi.
`GET /api/v1/ai/sync-health?minutes=30` tính 10 đặc trưng cho từng cửa sổ 60 giây của mỗi kênh từ `sync_jobs`, `sync_job_attempts`, `reconciliation_attempts`, gửi các cửa sổ có hoạt động tới `/score` và trả trạng thái từng kênh (alarm / watch / ok / idle). Cửa sổ không có lần đẩy nào và không có việc chờ không được chấm điểm (mô hình học từ lưu lượng liên tục nên cửa sổ trống sẽ bị coi là "cũ" và báo động giả). Chỉ đọc: báo động không tự thử lại, tạm dừng hay sửa gì.
