# Hướng AI đã chốt của Octoflow

Chốt 2026-11-17. Tài liệu này thay cho các mô tả rải rác trong `MODEL_CARDS.md`, các `PROTOCOL*.md` và `Plan.xlsx`. Khi có mâu thuẫn, tài liệu này là bản đúng.

## 1. Quyết định

**AI của Octoflow làm một việc: đề xuất mỗi kênh bán nên được giữ bao nhiêu tồn, dựa trên nhu cầu và độ trễ đồng bộ của chính kênh đó.** Người bán duyệt, rồi luồng xem trước và thực thi có sẵn trên `main` đưa đề xuất vào hệ thống. AI không bao giờ ghi vào tồn kho.

Lý do chọn:

1. **Đúng đề tài của thầy** (báo cáo 26/09): đồng bộ tồn kho đa kênh. AI tích hợp vào backend, backend gọi mô hình, kiểm đầu ra và áp chính sách; người dùng chọn mô hình cho từng tính năng.
2. **Khớp kiến trúc thật**: `main` đã có `QuotaPolicy` (tỉ trọng theo kênh), `allocation_plans`, hạn ngạch POS riêng, `POST /api/v1/inventory/allocations/preview` (nhận `weights` theo kênh) và `/{planId}/execute`. AI chỉ cần cấp đầu vào cho bước preview.
3. **Khớp bằng chứng đã đo**: LSTM chỉ hoà với SES đã chỉnh trên shop thật (0,563 so với 0,568), nên độ chính xác dự báo không phải nơi tạo ra giá trị. Giá trị nằm ở quyết định chia hàng, và đó là chỗ chưa ai đo.

## 2. Phương pháp

Hai mô hình nhỏ và một quy tắc quyết định:

| Bước | Việc | Loại | Dữ liệu |
|---|---|---|---|
| 1 | Dự báo nhu cầu tổng của SKU (7 ngày), rồi chia theo tỉ trọng bán gần đây của từng kênh | Chuỗi thời gian + thống kê | Đơn hàng theo kênh |
| 2 | Dự đoán độ trễ đồng bộ p95 và nguy cơ lỗi của từng kênh | Ước lượng phân vị, học có giám sát | `sync_jobs.latency_ms`, `sync_job_attempts`, `reconciliation_attempts` |
| 3 | Quy tắc newsvendor: số giữ cho kênh = nhu cầu trong khoảng thời gian số liệu kênh còn cũ + dự phòng theo phân vị; kênh đang báo động bị giảm phần | Quy tắc thống kê | Đầu ra bước 1 và 2 |

```
Đơn theo kênh ──► (1) nhu cầu từng kênh ─┐
Log đồng bộ ────► (2) độ trễ/lỗi từng kênh ─┼─► (3) ĐỀ XUẤT tỉ trọng + buffer
                                           │            │
                                           │   người bán duyệt
                                           │            │
                              preview → execute → outbox → connector (có sẵn)
```

Bước 3 là chính sách thống kê dùng dự báo, không phải mô hình học mới. Báo cáo không gọi nó là mạng nơ-ron.

## 3. Giữ, sửa, bỏ

| Thành phần | Quyết định | Ghi chú |
|---|---|---|
| Dự báo SES + cổng chọn mô hình (`apps/ai/forecast`) | **Giữ làm nền** | LSTM chỉ là ứng viên của cổng, không đứng ở tiêu đề |
| Giám sát đồng bộ (`apps/ai/sync_health`) | **Sửa** | Isolation Forest chỉ còn là phương án đối chứng; thêm ước lượng độ trễ/lỗi theo kênh (bước 2) |
| Dynamic Safety Buffer | **Sửa, thành tham số của phân bổ** | Thay độ trễ nhập tay (`AI_SYNC_DELAY_SECONDS`) bằng p95 đo từ `sync_jobs.latency_ms`; mặc định vẫn tắt (EX03) |
| Phân bổ theo kênh | **Làm mới** | Chưa có mã |
| Chọn mô hình theo tính năng | **Làm trước** | Yêu cầu trực tiếp của GVHD; hiện `GET /api/v1/ai/features` chỉ đọc biến môi trường |
| Reservation Lock + phát hiện sóng đơn | **Bỏ khỏi sản phẩm** | Giữ trong báo cáo như kết quả âm: lock chỉ có lợi khi đồng bộ ≈ 5 phút |
| API dự báo ngoài, SKU Matcher, EX06, EX08 | **Bỏ khỏi phạm vi** | Ghi là hướng mở rộng |

## 4. Chọn mô hình theo tính năng (cũng là các phương án đối chứng)

| Tính năng | Lựa chọn trong giao diện |
|---|---|
| Dự báo | SES đã chỉnh (mặc định) · Naive · ARIMA · LSTM (chỉ khi qua cổng) |
| Phân bổ | Cố định theo tỉ lệ cấu hình (hiện tại) · Theo tỉ trọng bán gần đây · Theo dự báo kèm phân vị và độ trễ |
| Giám sát đồng bộ | Isolation Forest · Isolation Forest + luật tay · Ước lượng độ trễ/lỗi theo kênh |
| Buffer | Tắt (mặc định) · Động theo độ trễ đo thật |

Mỗi lần chạy ghi vào audit cả *mô hình được yêu cầu* lẫn *mô hình thực chạy* (khác nhau khi có dự phòng).

## 5. Câu hỏi nghiên cứu và cách đo

> Dự đoán nhu cầu và độ trễ từng kênh để chia tồn có giảm đơn bị từ chối và bán vượt tồn so với chia cố định không, và ở độ trễ đồng bộ nào thì có lợi?

- **Thước đo:** đơn bị từ chối khi kho còn hàng (fill rate), bán vượt tồn, tồn nhàn rỗi, độ trễ đồng bộ p50/p95.
- **Kịch bản:** mở rộng bộ chạy `apps/api/cmd/experiment` (đã có seed, hash đầu vào, `stale-channel`, `contention`, `traffic`): nhu cầu cân bằng, lệch kênh, lệch kênh kèm livestream.
- **Quy tắc:** viết giao thức trước khi chạy; tối thiểu 5 seed; báo cả kết quả âm.
- **Đối chứng:** cố định · tỉ trọng gần đây · dự báo + phân vị · dự báo + phân vị + độ trễ.

## 6. Các điểm yếu đã biết (phải sửa hoặc nói rõ)

| # | Vấn đề | Cách xử lý |
|---|---|---|
| 1 | Chọn mô hình theo tính năng chỉ đọc, trong khi `Plan.xlsx` ghi "Đã xong" | Làm thật; sửa trạng thái |
| 2 | Buffer dùng độ trễ nhập tay, không dùng `sync_jobs.latency_ms` | Nối p95 đo thật; nếu thưa thì dùng mặc định và ghi rõ |
| 3 | `latency_ms` chỉ ghi cho job thành công, trên kênh mô phỏng | Ghi rõ "đo trên kênh mô phỏng" |
| 4 | Bộ chạy thí nghiệm chưa có nhánh AI, chỉ có `SafetyBuffer` cố định | Thêm nhánh AI vào bộ chạy |
| 5 | Dữ liệu mẫu trên giao diện nêu tên mô hình không tồn tại | Thay bằng tên thật |
| 6 | `Plan.xlsx` sai trạng thái theo cả hai chiều | Rà lại từng dòng |
| 7 | Chưa có doanh số thật của shop; Giám sát huấn luyện trên log mô phỏng | Ghi rõ trong mọi bảng kết quả |
| 8 | Nhánh `feat/ai-playground` cũ hơn `origin/main` 157 commit | Hợp nhất trước khi viết mã |

## 7. Lịch đến mốc đóng tính năng 29/11 (còn 12 ngày)

| Ngày | Việc |
|---|---|
| 0 | Hợp nhất nhánh với `main` |
| 1–2 | Lưu lựa chọn mô hình theo tính năng (bảng, API đặt/đọc, lịch sử, audit, giao diện) |
| 2–4 | Hàm đề xuất phân bổ kèm bộ kiểm (tổng ≤ ATS, không đụng phần POS, không dồn vào kênh đang lỗi); nối độ trễ đo thật |
| 4–5 | Giao thức thí nghiệm; thêm kịch bản lệch kênh vào bộ chạy |
| 5–8 | Chạy thí nghiệm, phân tích |
| 8–10 | API đề xuất và màn hình duyệt (dùng lại preview/execute) |
| 10–12 | Tài liệu, model card, slide, `Plan.xlsx` |

Nếu trễ, cắt **màn hình duyệt** trước. Kết quả thí nghiệm và việc chọn mô hình là hai thứ được chấm.

## 8. Điều phải nói đúng khi báo cáo

1. Lợi ích của chia theo nhu cầu và độ trễ **chưa được đo** tính đến 17/11. Nếu không hơn chia cố định thì đó vẫn là kết luận hợp lệ.
2. Mọi số liệu đến từ mô phỏng hoặc dữ liệu công khai (M5, H&M), **chưa phải doanh số thật của shop Việt Nam**; độ trễ đo thật là của kênh mô phỏng.
3. Dự báo thắng cách đoán đơn giản trên dữ liệu công khai nhưng **hoà** trên shop H&M thật; hệ thống đang chạy SES đã chỉnh.
4. Lock **không được khuyến nghị bật**; đó là kết quả, không phải thiếu sót.
5. AI không ghi vào tồn kho; có test kiểm điều này.
