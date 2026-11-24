# Trạng thái các hạng mục AI trong `Plan.xlsx`: bản đối chiếu với mã

Đối chiếu ngày 2026-11-18. **Chưa sửa `docs/plan/Plan.xlsx`**: file đang được mở trong Excel (có `~$Plan.xlsx`) và là tài liệu dùng chung, nên bản này chỉ liệt kê đề nghị để người giữ file cập nhật. "Bằng chứng" là mã hoặc tài liệu trong repo, không phải lời khẳng định.

| Dòng (LICH_LAM_VIEC) | Hạng mục | Trạng thái trong file | Trạng thái thực tế | Bằng chứng |
|---|---|---|---|---|
| 46 | Danh mục mô hình và chọn theo tính năng | Đang làm | **Đã xong** | `modules/ai/settings.go`, bảng `ai_feature_settings`, tab "Chọn mô hình" |
| 47 | API cấu hình và gọi mô hình | Đã xong | Đã xong (trước đây chỉ đọc biến môi trường; nay lưu được, có lịch sử) | `PUT /api/v1/ai/settings/{feature}`, `settings_integration_test.go` |
| 48 | Phục vụ mô hình Python nội bộ | Chưa làm | **Đã xong** | `apps/ai/forecast/serve.py`, `sync_health/serve.py`, `local.go` |
| 49 | Tích hợp API mô hình bên ngoài | Chưa làm | **Một phần**: có mã `provider.go` và test với máy chủ giả; chưa thử với nhà cung cấp thật vì không có khoá | `provider.go`, `ai_integration_test.go` |
| 50 | Fallback an toàn và audit AI | Đã xong | Đã xong; nay audit ghi thêm lựa chọn được yêu cầu | `ai_forecast_runs.requested_option` |
| 51 | Demo đổi model và đặc tả session policy | Chưa làm | **Một phần**: đổi được phương pháp dự báo/chia hàng/giám sát/hàng đệm trên giao diện; đặc tả session policy (Reservation Lock) không làm trong ứng dụng | `docs/ai/FEATURES.md` mục 2 và 3 |
| 52 | Nghiệm thu tích hợp mô hình tuần 7 | Chưa làm | Có thể nghiệm thu phần chọn mô hình và fallback | `FEATURES.md` mục 5 |
| 53 | Policy Dynamic Safety Buffer | Chưa làm | **Đã xong** (bản Go, 270 vector vàng, mặc định tắt) | `buffer.go`, `buffer_golden_test.go` |
| 54 | Tích hợp buffer và publish | Chưa làm | **Một phần**: tích hợp thành gợi ý với độ trễ đo thật; **không có đường áp dụng** ghi `safety_buffer` | `bufferselect.go` |
| 56 | Cảnh báo và session lock giới hạn | Chưa làm | **Một phần**: monitor đã tích hợp (hai phương án); session lock chỉ có bản mô phỏng Python, không đưa vào ứng dụng | `syncmonitor.go`, `channelprofile.go`, `apps/ai/reservation_lock` |
| 57–59 | Kiểm xung đột chính sách, demo burst, nghiệm thu AI tuần 8 | Chưa làm | Chưa làm (phụ thuộc session lock) | |
| 62 | EX03: So sánh chính sách buffer | Chưa làm | **Đã chạy** bản mô phỏng Python (fixed/statistical, chưa có LSTM/optimizer) | `docs/ai/buffer/RESULTS.md` |
| (không có dòng) | EX02: LSTM so với SES | – | **Đã chạy** (M5, H&M, 6 seed) | `docs/ai/forecast/RESULTS_EX02*.md` |
| (không có dòng) | EX-ALLOC, EX-ALLOC-2: chia hàng theo kênh | – | **Đã chạy** (24 ô, 30 seed mỗi lần, giao thức viết trước) | `docs/ai/allocation/` |
| 61, 63–66 | EX01, EX05, EX07 và rà tái lập chéo | Chưa làm | Chưa làm cho phần AI. EX01 có số liệu thăm dò trong bộ chạy Go, chưa theo giao thức | `apps/api/cmd/experiment` |

Hạng mục AI không có trong kế hoạch gốc mà đã làm: chia hàng theo kênh, phương án giám sát `channel_profile`, playground thử mô hình (`apps/ai/playground`).

Hạng mục đã bỏ khỏi phạm vi, nên ghi rõ là hướng mở rộng: Reservation Lock trong ứng dụng, API dự báo ngoài với khoá thật, SKU Matcher, EX06 (SKU mới và nhu cầu bị che), EX08 (chi phí mô hình).
