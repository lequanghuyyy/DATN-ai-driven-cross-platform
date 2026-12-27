# Hồ sơ mô hình AI của Octoflow

> **Cập nhật 27/12/2026.** Các bảng dưới đây lập trước khi có AI-01 (dự báo nhu cầu 24 giờ theo SKU) và AI-02 (chọn tồn chung hay chia riêng, tính hạn mức). Xem [mô hình của AI-01](forecast/hm_full/final/README.md) và [AI-02](stock-mode/README.md). AI-02 có thể tự áp dụng khi nhập hàng, đây là mặc định khi đủ điều kiện. Mô hình vẫn không ghi vào tồn kho: Go lập kế hoạch phân bổ, kiểm tra rồi mới đổi số trên kênh.

Tất cả mô hình **chỉ đưa ra gợi ý hoặc cảnh báo; không mô hình nào được ghi vào tồn kho**. Go gọi mô hình, kiểm đầu ra, rồi áp dụng chính sách và ghi audit. Mọi số liệu đánh giá dưới đây có nguồn ở thư mục `docs/ai/*` và đã được đặt giao thức trước khi mở tập kiểm. Chưa mô hình nào được đánh giá trên đơn hàng thật của shop.

| | Dự báo nhu cầu | Sync Health Monitor | Phát hiện sóng đơn (Reservation Lock) | Policy Dynamic Safety Buffer |
|---|---|---|---|---|
| Mã | `apps/ai/forecast` | `apps/ai/sync_health` | `apps/ai/reservation_lock` | `apps/ai/buffer/policy.py` |
| Việc làm | Tổng bán 7 ngày kế tiếp theo SKU + khoảng 80% + `q95` | Cảnh báo đồng bộ tồn kho giữa lõi và kênh bất thường | Phát hiện đợt sóng đơn trên một biến thể; đề xuất session lock | Đề xuất lượng buffer từ dự báo và độ trễ đồng bộ |
| Phương pháp mặc định | **SES** (α=0,1) + khoảng từ phần dư; mô hình học (GLM, LightGBM, prior) chỉ thay SES khi thắng trên validation của shop (cổng 0,98) | Isolation Forest (300 cây) + luật tay; LOF để so sánh | **Kiểm Poisson** trên tốc độ nền từ dự báo (IF không dùng được) | Công thức phân vị nhị thức âm; **mặc định tắt (buffer = 0)** |
| Dữ liệu huấn luyện | Lịch sử bán của shop (≥ 148 ngày để chọn mô hình); chưa có → artifact SES mặc định | Log đồng bộ **mô phỏng** (độ trễ bình thường lấy từ log harness thật) | Không huấn luyện (kiểm thống kê); IF huấn luyện trên luồng đơn mô phỏng chỉ để so sánh | Không huấn luyện |
| Đánh giá | M5 và H&M thu nhỏ shop, 30 lần rút, pre-registered | 60 ngày mô phỏng, 263 sự kiện lỗi tiêm | 60 luồng 3 giờ + 300 kịch bản chính sách (mô phỏng) | EX03: 100 ngày chạy mô phỏng × 4 độ trễ × 2 chế độ |
| Kết quả chính | M5: tỉ lệ WAPE trung vị 0,968 vs SES (đạt); **H&M thời trang: 1,000 (không thắng SES)**, độ lệch +30% (pipeline v6, trước khi có LSTM); EX02: LSTM nhỏ 0,713–0,741 trên H&M và 0,932–0,936 trên M5 (6 seed) | IF bắt 69,6% lỗi (lỗi tinh tế 67,8% vs luật tay 44,7%), **bỏ sót lỗi độ trễ**; kết hợp IF+luật 94,3% với 3,67 báo sai/ngày | Poisson: 100% livestream trong ~66 giây, báo sai `blip` 0,7%; IF báo sai `blip` 95% | Bán quá tồn hiếm (≤ 1,2/1000 đơn); buffer chỉ có lợi khi đồng bộ ≥ 60 phút và phạt ≳ 25× |
| Artifact | `artifacts/forecast/default/manifest.json` (SES); bản đã huấn luyện do `forecast.train` ghi, có `manifest.json` (phiên bản, hash dữ liệu, ngưỡng, cờ `simulated_data`) | `artifacts/sync_health/iforest.joblib` (có trong git; tái tạo 35 giây) + `iforest.json` (sha256, ngưỡng, đặc trưng) | Không có (kiểm thống kê) | Không có |
| Dự phòng khi lỗi | Mô hình lỗi/không có → SES; SKU 14–55 ngày → `ses_fallback`; < 14 ngày → bỏ qua | Không có artifact hợp lệ → không cảnh báo, không chặn đồng bộ | Không mở lock | Dự báo hỏng/quá cũ/không có → buffer 0 |
| Giới hạn đã biết | Pipeline v6 không thắng SES trên thời trang (LSTM của EX02 thì thắng, trên dữ liệu H&M); không dự báo trong ngày; nhu cầu bị che khi hết hàng chưa tách | Lỗi là lỗi do bộ sinh tiêm; ít đơn (3/phút) thì IF bắt chỉ 31% | Lock đúng đặc tả làm giảm tổng bán ở đồng bộ ngắn và tăng bán quá tồn | Không hiệu lực ở shop nhỏ đồng bộ nhanh; buffer dùng dự báo LSTM chưa thử |
| Kiểm thử | 18 test dịch vụ + 5 test EX02 | 17 test | 10 test | 13 test |

## Chính sách chia hàng theo kênh (`ai.allocation`)

| | |
|---|---|
| Mã | `apps/api/internal/modules/ai/allocation.go` (tính, không DB), `allocservice.go` (đọc dữ liệu, kiểm, ghi audit) |
| Việc làm | Đề xuất tỉ lệ giữ hàng cho từng kênh online của một biến thể; trả về đúng thân yêu cầu của `POST /api/v1/inventory/allocations/preview` |
| Lựa chọn | `fixed` (giữ cấu hình, không đề xuất) · `recent_share` (tỉ trọng bán 28 ngày) · `recency_weighted` (ngày gần nặng hơn, nửa sau 7 ngày; kênh chập chờn giảm một nửa) |
| Loại | Chính sách thống kê. **Không phải mô hình học**, không huấn luyện |
| Đầu vào | Số bán theo kênh (28 ngày, từ `orders.channel_code`), tình trạng kênh (luật `channel_profile`), trạng thái kênh trên nền tảng, tồn còn bán được, POS dành riêng |
| Bộ kiểm | Tổng hạn ngạch ≤ tồn còn bán được trừ POS dành riêng; kênh lỗi/mất kết nối/báo động không nhận hàng; trọng số trong khoảng; kênh phải thuộc biến thể. Vi phạm là HTTP 422 và không lưu |
| Đánh giá | EX-ALLOC và EX-ALLOC-2 (mô phỏng, 24 ô, 30 seed mỗi lần): thắng chia đều ở ô tồn sát có nhu cầu lệch, hoà khi cân bằng hoặc tồn dư, không gây thêm bán vượt tồn. Bán thêm 0,3–0,6%, giảm 3–5 lần số khách bị từ chối khi kho còn hàng |
| Đã thử và bỏ | `forecast_risk` (thêm hàng đệm theo độ trễ từng kênh): không ngăn được bán vượt tồn vì mô hình không có bán vượt tồn, chỉ làm mất đơn. Mã còn để tái hiện kết quả, không cho chọn |
| Giới hạn | Mô phỏng, nhu cầu Poisson độc lập giữa kênh, độ trễ đo hoàn hảo; chưa có số liệu shop thật. Dự báo không đổi tỉ lệ chia; chỉ cho `cover_days` |
| Ghi vào tồn kho | Không. Duyệt qua luồng xem trước và thực thi có sẵn (quản trị viên) |

## Giới hạn số hiển thị theo từng kênh (`ExposureReserves`), đã đánh giá, chưa tích hợp

`modules/ai/exposure.go`: cho kho dùng chung, mỗi kênh giữ lại một lượng bằng phân vị 90% (nhị thức âm, như hàng đệm) số đơn vị các kênh KHÁC bán trong khoảng độ trễ p95 của kênh đó. EX-ALLOC-3 (mô phỏng, 27 ô, 30 seed): đưa bán nhầm của kho dùng chung về gần 0 và mất ít đơn hơn hàng đệm chung hiện có (ví dụ 1,8 so với 407 đơn vị ở 6000 đơn vị/ngày, một kênh trễ 60 phút). Chưa tích hợp vì hệ thống chỉ đẩy một con số tồn chung cho mọi kênh; chia hạn ngạch riêng (`partition`) đạt kết quả tương đương mà không cần thay đổi đó. Nhu cầu Poisson, độ trễ đo hoàn hảo; chưa có số liệu thật.

## Giám sát đồng bộ: phương án `channel_profile`

Luật đọc được so độ trễ p95 và tỉ lệ lỗi của 30 phút gần nhất với mức nền 7 ngày của chính kênh đó (`channelprofile.go`): báo động khi tỉ lệ lỗi ≥ 50%, hoặc p95 gấp 5 lần nền và ≥ 10 giây; theo dõi khi tỉ lệ lỗi ≥ 20%, hoặc p95 gấp 3 lần nền và ≥ 5 giây. Dưới 5 lần đẩy gần đây thì "ít hoạt động", không phải "ổn". Chỉ đo độ trễ khi có ít nhất 20 lần đẩy thành công. Số đo đến từ `sync_jobs.latency_ms`, ghi cho job thành công trên kênh mô phỏng. Chưa được đánh giá bằng thí nghiệm có lỗi tiêm; các ngưỡng là luật đơn giản, không phải kết quả tối ưu hoá.

## Chọn phương pháp theo tính năng

Dự báo có bốn lựa chọn: `auto` (cổng của shop), `ses`, `naive` và `lstm`. `lstm` chỉ chạy khi dịch vụ Python nạp được trọng số (`SHOP_LSTM_PATH`, kèm `<tên>.json` ghi sha256; sai hoặc thiếu sha thì không nạp và dịch vụ báo `lstm_error` ở `/health`). Go hỏi `/health` để biết lựa chọn nào dùng được; nếu dịch vụ mất trọng số sau khi đã chọn thì dự báo báo lỗi, không bao giờ thay bằng SES gắn nhãn LSTM. Số đo trên shop thật: `docs/ai/forecast/RESULTS_SERVING_BACKTEST.md`.

Bốn tính năng (dự báo, chia hàng, giám sát, hàng đệm) có danh mục lựa chọn trong `modules/ai/settings.go`, lưu theo tính năng ở bảng `ai_feature_settings` kèm lịch sử. Xem `docs/ai/FEATURES.md` mục 2.

## Phiên bản và truy vết
* Dự báo: `model_id=octoflow-shop-forecast`, `version` ghi trong `manifest.json` (hash dữ liệu huấn luyện, `ses_alpha`, thành viên, `final`, `c`, phân vị phần dư, `simulated_data`).
* Sync Health Monitor: `model_id=octoflow-sync-health`, `version=sync-health/1.0.0`, lược đồ đặc trưng `sync-health-features/v1`, sha256 artifact; điểm là điểm xếp hạng, **không phải xác suất** (`scores_are_probabilities=false`).
* Hợp đồng đầu vào/đầu ra có test cho đầu vào sai (giá trị âm, NaN, ngày sai, vượt giới hạn kích thước). Mã chạy lại được: các lệnh trong `apps/ai/README.md`, seed cố định.

## Việc chưa làm (ghi rõ để không tính là hoàn thành)
* Bản tổng hợp chức năng và trạng thái đúng nhất: **`docs/ai/FEATURES.md`** (2026-11-17). Đọc tài liệu đó trước khi trích bất kỳ số nào dưới đây.
* EX02 đã chạy (2026-10-25): LSTM nhỏ thắng SES trên M5 (6/6 seed, ~7%) và H&M (6/6 seed, ~26–29%); là ứng viên của cổng chọn mô hình, xem `docs/ai/forecast/RESULTS_EX02.md`. Chưa tích hợp API provider ngoài.
* Chưa có doanh số thật của shop Việt Nam (dữ liệu đang dùng là H&M công khai và mô phỏng).
* Chia hàng theo kênh (`ai.allocation`) đã có mã và thực nghiệm mô phỏng (EX-ALLOC, EX-ALLOC-2); chưa kiểm trên dữ liệu shop thật.
* EX04 (bật/tắt từng module), EX06 (SKU mới và nhu cầu bị che), EX08 (chi phí mô hình) chưa chạy.

## Tích hợp vào ứng dụng (cập nhật 2026-10-26)

| Mô hình | Cách tích hợp | Kiểm soát phía Go | Chưa làm / giới hạn |
|---|---|---|---|
| Dự báo nhu cầu | `AI_LOCAL_URL` → `LocalProvider` gửi chuỗi bán theo ngày của mọi biến thể; `GET /api/v1/ai/recommendations` | Bộ kiểm đầu ra (`guard.go`): từ chối SKU lạ/trùng, số không hữu hạn, khoảng bị đảo, sai tầm nhìn, phương pháp lạ, mức cao bất thường; từ chối được báo cáo. Dự phòng sang mô hình ngoài chỉ khi dịch vụ cục bộ sập hoặc quá hạn. Mỗi lần gọi ghi `ai_forecast_runs/items` | Trên shop H&M thật, cổng chọn SES (LSTM hoà SES đã chỉnh), nên dịch vụ đang chạy SES chỉnh α. Chưa có backtest tự động so `ai_forecast_items` với doanh số sau đó |
| Dynamic Safety Buffer | Bản Go của `buffer/policy.py` (`buffer.go`), đối chiếu 270 vector vàng sinh từ Python; gắn vào từng dự báo như gợi ý. Người bán chọn Tắt hoặc Động; ở chế độ Động độ trễ là p95 đo thật của kênh chậm nhất (`sync_jobs.latency_ms`, cần ≥ 20 mẫu), nếu không đo được thì dùng `AI_SYNC_DELAY_SECONDS` và gắn nhãn `configured` | Mặc định tắt (EX03); ngay cả khi chọn Động vẫn chỉ bật khi độ trễ ≥ 3600 giây và hệ số phạt (tham số người bán đặt, 1–1000) ≥ 25; không bao giờ vượt `on_hand - reserved`; hết hạn sau 1 giờ | Chỉ là gợi ý: không có nút áp dụng và không ghi `safety_buffer`. Độ trễ đo trên kênh mô phỏng |
| Sync Health Monitor | `AI_SYNC_HEALTH_URL` → `GET /api/v1/ai/sync-health`; Go tính đặc trưng từ log đồng bộ, Python chấm điểm. Người bán có thể chọn thay bằng `channel_profile` (không cần Python) | Chỉ đọc; không chấm cửa sổ trống; điểm là điểm xếp hạng; lỗi dịch vụ là lỗi 502, không phải "bình thường" | Huấn luyện trên log mô phỏng; chưa kiểm trên kênh thật. Bỏ sót lỗi độ trễ nếu dùng riêng IF (xem PROTOCOL) |
| Reservation Lock | **Chưa tích hợp** | – | Mô phỏng cho thấy lock đúng đặc tả làm giảm tổng bán khi đồng bộ ngắn và không được khuyến nghị bật mặc định; chỉ có bản Python (`reservation_lock/`) và đặc tả |
