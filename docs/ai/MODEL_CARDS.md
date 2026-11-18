# Hồ sơ mô hình AI của Octoflow

Tất cả mô hình **chỉ đưa ra gợi ý hoặc cảnh báo; không mô hình nào được ghi vào tồn kho**. Go gọi mô hình, kiểm đầu ra, rồi áp dụng chính sách và ghi audit. Mọi số liệu đánh giá dưới đây có nguồn ở thư mục `docs/ai/*` và đã được đặt giao thức trước khi mở tập kiểm. Chưa mô hình nào được đánh giá trên đơn hàng thật của shop.

| | Dự báo nhu cầu | Sync Health Monitor | Phát hiện sóng đơn (Reservation Lock) | Policy Dynamic Safety Buffer |
|---|---|---|---|---|
| Mã | `apps/ai/forecast` | `apps/ai/sync_health` | `apps/ai/reservation_lock` | `apps/ai/buffer/policy.py` |
| Việc làm | Tổng bán 7 ngày kế tiếp theo SKU + khoảng 80% + `q95` | Cảnh báo đồng bộ tồn kho giữa lõi và kênh bất thường | Phát hiện đợt sóng đơn trên một biến thể; đề xuất session lock | Đề xuất lượng buffer từ dự báo và độ trễ đồng bộ |
| Phương pháp mặc định | **SES** (α=0,1) + khoảng từ phần dư; mô hình học (GLM, LightGBM, prior) chỉ thay SES khi thắng trên validation của shop (cổng 0,98) | Isolation Forest (300 cây) + luật tay; LOF để so sánh | **Kiểm Poisson** trên tốc độ nền từ dự báo (IF không dùng được) | Công thức phân vị nhị thức âm; **mặc định tắt (buffer = 0)** |
| Dữ liệu huấn luyện | Lịch sử bán của shop (≥ 148 ngày để chọn mô hình); chưa có → artifact SES mặc định | Log đồng bộ **mô phỏng** (độ trễ bình thường lấy từ log harness thật) | Không huấn luyện (kiểm thống kê); IF huấn luyện trên luồng đơn mô phỏng chỉ để so sánh | Không huấn luyện |
| Đánh giá | M5 và H&M thu nhỏ shop, 30 lần rút, pre-registered | 60 ngày mô phỏng, 263 sự kiện lỗi tiêm | 60 luồng 3 giờ + 300 kịch bản chính sách (mô phỏng) | EX03: 100 ngày chạy mô phỏng × 4 độ trễ × 2 chế độ |
| Kết quả chính | M5: tỉ lệ WAPE trung vị 0,968 vs SES (đạt); **H&M thời trang: 1,000 (không thắng SES)**, độ lệch +30% (pipeline v6, trước khi có LSTM); EX02: LSTM nhỏ 0,713–0,741 trên H&M và 0,932–0,936 trên M5 (6 seed) | IF bắt 69,6% lỗi (lỗi tinh tế 67,8% vs luật tay 44,7%), **bỏ sót lỗi độ trễ**; kết hợp IF+luật 94,3% với 3,67 báo sai/ngày | Poisson: 100% livestream trong ~66 giây, báo sai `blip` 0,7%; IF báo sai `blip` 95% | Bán quá tồn hiếm (≤ 1,2/1000 đơn); buffer chỉ có lợi khi đồng bộ ≥ 60 phút và phạt ≳ 25× |
| Artifact | `artifacts/forecast/default/manifest.json` (SES); bản đã huấn luyện do `forecast.train` ghi, có `manifest.json` (phiên bản, hash dữ liệu, ngưỡng, cờ `simulated_data`) | `artifacts/sync_health/iforest.joblib` (không commit, tái tạo 35 giây) + `iforest.json` (sha256, ngưỡng, đặc trưng) | Không có (kiểm thống kê) | Không có |
| Dự phòng khi lỗi | Mô hình lỗi/không có → SES; SKU 14–55 ngày → `ses_fallback`; < 14 ngày → bỏ qua | Không có artifact hợp lệ → không cảnh báo, không chặn đồng bộ | Không mở lock | Dự báo hỏng/quá cũ/không có → buffer 0 |
| Giới hạn đã biết | Pipeline v6 không thắng SES trên thời trang (LSTM của EX02 thì thắng, trên dữ liệu H&M); không dự báo trong ngày; nhu cầu bị che khi hết hàng chưa tách | Lỗi là lỗi do bộ sinh tiêm; ít đơn (3/phút) thì IF bắt chỉ 31% | Lock đúng đặc tả làm giảm tổng bán ở đồng bộ ngắn và tăng bán quá tồn | Không hiệu lực ở shop nhỏ đồng bộ nhanh; buffer dùng dự báo LSTM chưa thử |
| Kiểm thử | 18 test dịch vụ + 5 test EX02 | 17 test | 10 test | 13 test |

## Phiên bản và truy vết
* Dự báo: `model_id=octoflow-shop-forecast`, `version` ghi trong `manifest.json` (hash dữ liệu huấn luyện, `ses_alpha`, thành viên, `final`, `c`, phân vị phần dư, `simulated_data`).
* Sync Health Monitor: `model_id=octoflow-sync-health`, `version=sync-health/1.0.0`, lược đồ đặc trưng `sync-health-features/v1`, sha256 artifact; điểm là điểm xếp hạng, **không phải xác suất** (`scores_are_probabilities=false`).
* Hợp đồng đầu vào/đầu ra có test cho đầu vào sai (giá trị âm, NaN, ngày sai, vượt giới hạn kích thước). Mã chạy lại được: các lệnh trong `apps/ai/README.md`, seed cố định.

## Việc chưa làm (ghi rõ để không tính là hoàn thành)
* Bản tổng hợp chức năng và trạng thái đúng nhất: **`docs/ai/FEATURES.md`** (2026-11-17). Đọc tài liệu đó trước khi trích bất kỳ số nào dưới đây.
* EX02 đã chạy (2026-10-25): LSTM nhỏ thắng SES trên M5 (6/6 seed, ~7%) và H&M (6/6 seed, ~26–29%); là ứng viên của cổng chọn mô hình, xem `docs/ai/forecast/RESULTS_EX02.md`. Chưa tích hợp API provider ngoài.
* Chưa có doanh số thật của shop Việt Nam (dữ liệu đang dùng là H&M công khai và mô phỏng).
* Chưa có chức năng phân bổ thông minh (`ai.allocation`): chưa có mã, chưa có thực nghiệm.
* EX04 (bật/tắt từng module), EX06 (SKU mới và nhu cầu bị che), EX08 (chi phí mô hình) chưa chạy.

## Tích hợp vào ứng dụng (cập nhật 2026-10-26)

| Mô hình | Cách tích hợp | Kiểm soát phía Go | Chưa làm / giới hạn |
|---|---|---|---|
| Dự báo nhu cầu | `AI_LOCAL_URL` → `LocalProvider` gửi chuỗi bán theo ngày của mọi biến thể; `GET /api/v1/ai/recommendations` | Bộ kiểm đầu ra (`guard.go`): từ chối SKU lạ/trùng, số không hữu hạn, khoảng bị đảo, sai tầm nhìn, phương pháp lạ, mức cao bất thường; từ chối được báo cáo. Dự phòng sang mô hình ngoài chỉ khi dịch vụ cục bộ sập hoặc quá hạn. Mỗi lần gọi ghi `ai_forecast_runs/items` | Trên shop H&M thật, cổng chọn SES (LSTM hoà SES đã chỉnh), nên dịch vụ đang chạy SES chỉnh α. Chưa có backtest tự động so `ai_forecast_items` với doanh số sau đó |
| Dynamic Safety Buffer | Bản Go của `buffer/policy.py` (`buffer.go`), đối chiếu 270 vector vàng sinh từ Python; gắn vào từng dự báo như gợi ý | Mặc định tắt (buffer 0, EX03); chỉ bật khi `AI_SYNC_DELAY_SECONDS` ≥ 3600 và `AI_OVERSELL_PENALTY_RATIO` ≥ 25; không bao giờ vượt `on_hand - reserved`; hết hạn sau 1 giờ | Chỉ là gợi ý: không có nút áp dụng và không ghi `safety_buffer` |
| Sync Health Monitor | `AI_SYNC_HEALTH_URL` → `GET /api/v1/ai/sync-health`; Go tính đặc trưng từ log đồng bộ, Python chấm điểm | Chỉ đọc; không chấm cửa sổ trống; điểm là điểm xếp hạng; lỗi dịch vụ là lỗi 502, không phải "bình thường" | Huấn luyện trên log mô phỏng; chưa kiểm trên kênh thật. Bỏ sót lỗi độ trễ nếu dùng riêng IF (xem PROTOCOL) |
| Reservation Lock | **Chưa tích hợp** | – | Mô phỏng cho thấy lock đúng đặc tả làm giảm tổng bán khi đồng bộ ngắn và không được khuyến nghị bật mặc định; chỉ có bản Python (`reservation_lock/`) và đặc tả |
