# apps/ai – các mô hình AI của Octoflow (Python)

Mã huấn luyện/đánh giá và dịch vụ mô hình. **AI chỉ đưa ra gợi ý/cảnh báo, không bao giờ tự sửa tồn kho** (Go kiểm đầu ra rồi mới áp chính sách).
Mọi bộ dữ liệu ở đây là **mô phỏng** trừ khi ghi khác; số liệu từ mô phỏng không phải bằng chứng về sàn thật.

| Thư mục | Nội dung | Trạng thái |
|---|---|---|
| `sync_health/` | Sync Health Monitor: luật tay, Isolation Forest, LOF, bộ kết hợp | Xong, xem `docs/ai/sync-health-monitor/` |
| `forecast/` | Dịch vụ dự báo nhu cầu 7 ngày (SES + cổng chọn mô hình), `ex02.py` so sánh naive/ARIMA/LSTM | Dịch vụ xong; EX02 chưa chạy chính thức, xem `docs/ai/forecast/` |
| `buffer/` | Policy Dynamic Safety Buffer (tham chiếu) và mô phỏng EX03 | Xong, xem `docs/ai/buffer/` |
| `reservation_lock/` | Reservation Lock: phát hiện sóng đơn (Poisson / IF) và vòng đời session lock | Xong, xem `docs/ai/reservation-lock/` |

## Chạy
```
cd apps/ai
pip install -r requirements.txt
python -m pytest -q                                  # 63 test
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
