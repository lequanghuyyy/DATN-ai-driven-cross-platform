# Kết quả Sync Health Monitor (MÔ PHỎNG)

Giao thức: `PROTOCOL.md` (đặt trước, có một sửa đổi ghi lại sau khi lặp trên tập xác thực seed 901–940 và trước khi mở tập kiểm). Dữ liệu thô: `results.json`, `results_opm3.json`. Mã: `apps/ai/sync_health/`.
Tập kiểm: seed 101–160, 60 ngày chạy, 86.400 cửa sổ, 263 sự kiện lỗi, 191 âm tính khó (131 đợt đơn tăng, 60 lần tạm dừng triển khai). Mở một lần.

## Kết quả chính (12 đơn/phút)

| Bộ phát hiện | Phát hiện mọi lỗi | Phát hiện lỗi tinh tế | Báo sai/ngày | Báo sai khi đơn tăng đột biến | Độ trễ trung vị | AUROC |
|---|---|---|---|---|---|---|
| Luật tay (baseline) | 68,1% | 44,7% | 2,48 | 10,7% | 2 cửa sổ | – |
| **Isolation Forest** | 69,6% | **67,8%** | 1,98 | **0%** | 2 cửa sổ | 0,979 |
| LOF | 38,8% | 15,1% | 0,95 | 0% | 1 cửa sổ | 0,906 |
| Kết hợp (IF hoặc luật tay) | **94,3%** | 90,1% | 3,67 | 10,7% | 2 cửa sổ | – |

Theo loại lỗi (phát hiện): luật tay – outage 100%, latency 100%, stuck 100%, drift 70%, storm 43%, partial 9%; **IF – outage 100%, latency 2%, stuck 100%, drift 20%, storm 100%, partial 100%**; kết hợp – 100% mọi loại trừ drift 70%.
Thời gian chấm: IF 0,02 ms/cửa sổ.

## Tiêu chí đặt trước (áp cho Isolation Forest)
1. Phát hiện ≥ 90% với ≤ 2 báo sai/ngày: **TRƯỢT** (phát hiện 69,6%; báo sai 1,98 đạt).
2. Tốt hơn luật tay ở lỗi tinh tế, CI 90% của hiệu loại 0: **ĐẠT** (hiệu +0,131 đến +0,331).
3. Báo sai trên đợt đơn tăng ≤ 5%: **ĐẠT** (0%).
4. Độ trễ trung vị ≤ 3 cửa sổ: **ĐẠT** (2).

## Điều cần nói thẳng
* **Isolation Forest bỏ sót gần như mọi lỗi độ trễ (2%)** và một phần lỗi `drift` (20%): các lỗi này chỉ làm lệch 1–2 trên 10 đặc trưng, mà Isolation Forest yếu với lệch đơn biến. Luật tay bắt lỗi độ trễ 100%. Hai phương pháp bổ sung nhau; bộ kết hợp đạt 94,3% nhưng đổi lại 3,67 báo sai/ngày. Đây là khuyến nghị cho bản demo, không phải bằng chứng "AI thắng luật".
* **Luật tay báo sai nhiều** (2,48/ngày) với ngưỡng cố định trên cửa sổ trượt: đúng đặc tính của ngưỡng đặt tay trên độ trễ có đuôi nặng.
* **Độ nhạy shop nhỏ (3 đơn/phút) kém hẳn**: IF chỉ phát hiện 30,8% (lỗi tinh tế 15,8%), luật tay 70,0% nhưng 6,3 báo sai/ngày, bộ kết hợp 72,6%. Tiêu chí 2 trượt ở mức này (hiệu −0,42 đến −0,27). Cửa sổ ít sự kiện làm các tỉ lệ nhiễu; shop thật ít đơn cần cửa sổ dài hơn hoặc tín hiệu "nhịp tim" định kỳ, chưa làm.
* **"Phát hiện" ở đây đo độ phủ các lỗi do chính bộ sinh tạo**, không phải lỗi thật của sàn. Chỉ độ trễ bình thường lấy từ log thật của harness (142 lần đẩy thành công). Độ tin cậy thật cần log sàn hoặc sandbox.
* Điểm bất thường là điểm xếp hạng, không phải xác suất; monitor chỉ cảnh báo, không có đường nào sửa tồn.
