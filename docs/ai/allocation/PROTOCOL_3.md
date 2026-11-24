# Giao thức EX-ALLOC-3: kho dùng chung, độ trễ và bán nhầm

Viết 2026-11-18, **trước khi chạy**. Hai thí nghiệm trước (`PROTOCOL.md`, `PROTOCOL_2.md`) đo chính sách chia hàng khi mỗi kênh có **hạn ngạch riêng**; trong mô hình đó bán nhầm gần như không thể xảy ra, nên không đo được giá trị của việc biết độ trễ. Đây mới là chỗ đề tài của thầy (đồng bộ tồn kho đa kênh) có vấn đề thật: **kho dùng chung**, mỗi kênh hiển thị số tồn của lần đồng bộ trước, nên một kênh có thể bán thêm khi kho thật đã hết.

## 1. Câu hỏi

> Khi các kênh cùng hiển thị tồn dùng chung và đồng bộ có độ trễ, giới hạn số hiển thị của từng kênh theo tốc độ bán của các kênh khác và độ trễ đo được của kênh đó có giảm bán nhầm mà không mất nhiều đơn không? Ở lưu lượng đơn và độ trễ nào thì có lợi?

## 2. Các nhánh

| Nhánh | Là gì |
|---|---|
| `pool` | Cách hiện tại: mỗi kênh hiển thị toàn bộ tồn nó biết. Mốc so sánh. |
| `global_buffer` | Chính sách hàng đệm hiện có: một lượng đệm chung cho mọi kênh, tính từ tổng tốc độ bán và **độ trễ lớn nhất** (phân vị nhị thức âm 90%, như `buffer.go`). |
| `ai_cap` | Mới: mỗi kênh `c` hiển thị `tồn_biết_được − R_c`, với `R_c` là phân vị 90% (nhị thức âm, phân tán 4) của số đơn vị **các kênh khác** bán trong khoảng thời gian bằng độ trễ p95 của kênh `c`. Hàm `ai.ExposureReserves`. |
| `partition` | Chia hạn ngạch riêng theo `recency_weighted` (EX-ALLOC-2). Không bán nhầm theo cấu trúc, nhưng có thể mất đơn. Chỉ để tham chiếu. |

Tốc độ bán mỗi kênh trong `global_buffer` và `ai_cap` được ước lượng từ **số bán thực của 7 ngày gần nhất** (cập nhật mỗi ngày). Độ trễ p95 coi như đo hoàn hảo (có lợi cho hai nhánh này).

## 3. Mô hình mô phỏng

- 3 kênh, kho dùng chung, bước 10 giây, 14 ngày; 28 ngày lịch sử để ước lượng tốc độ ban đầu.
- Nhu cầu mỗi kênh là Poisson theo kịch bản. Mỗi bước, kênh `c` biết tồn của kho tại thời điểm `t - d` (độ trễ `d` lấy mẫu log-chuẩn σ = 0,8, trung vị = p95 / 3,73, mẫu mới mỗi bước) và trừ đi số đơn chính nó đã bán kể từ đó. Số hiển thị là số đó trừ phần đệm của nhánh.
- Một đơn bán thành công khi số hiển thị > 0. Nếu kho thật đã hết thì **bán nhầm** (không tính vào số bán). Nếu số hiển thị bằng 0 thì mất đơn (tính là "mất đơn khi kho còn hàng" nếu kho còn).
- Nhánh `partition` dùng đúng mô hình của EX-ALLOC-2 (chia lại mỗi 24 giờ).

## 4. Điều kiện thí nghiệm

Tổng nhu cầu mỗi ngày: **60, 600, 6000** đơn vị (shop nhỏ, vừa, lớn). Tồn ban đầu = 0,95 × 14 × nhu cầu mỗi ngày (tồn sát, vì ở tồn dư không có lúc hết hàng nên không có bán nhầm).

| Kịch bản | Tỉ lệ (a/b/c) | Ghi chú |
|---|---|---|
| `balanced` | 34/33/33 | |
| `skewed` | 60/30/10 | |
| `skewed_live` | 60/30/10 | Livestream: kênh `a` nhân 6 lần trong 90 phút vào 20:00 ngày 3 và 9 |

Độ trễ p95: `fast` (15 giây cả ba), `medium` (5 phút cả ba), `slow_one` (15 giây, 15 giây, 60 phút).

Tổng: 3 kịch bản × 3 lưu lượng × 3 độ trễ = 27 ô, 4 nhánh, **30 seed (201–230)**, ghép cặp theo seed.

## 5. Thước đo và quy tắc

Như giao thức 1: giá trị ròng = số bán − r × bán nhầm với **r = 3 (chính)** và r = 25 (độ nhạy); thắng/thua/hoà theo khoảng tin cậy 95% của hiệu ghép cặp.

## 6. Giả thuyết (cố định trước khi chạy)

Cho các ô được nêu; so với `pool`.

- **H7** — Ở lưu lượng 60/ngày, `ai_cap` **hoà** `pool` về giá trị ròng r=3 ở cả 9 ô (shop nhỏ không có gì để sửa).
- **H8** — Ở lưu lượng 6000/ngày với độ trễ `medium` và `slow_one` (6 ô), `pool` **có bán nhầm** (khoảng tin cậy của trung bình bán nhầm nằm trên 0).
- **H9** — Ở 6 ô đó, `ai_cap` bán nhầm **ít hơn** `pool` (khoảng tin cậy loại trừ 0) **và** thắng về giá trị ròng r=25.
- **H10** — Ở 6 ô đó, `ai_cap` **không thua** `global_buffer` về giá trị ròng r=25.
- **H11** — Ở lưu lượng 6000/ngày với độ trễ `fast` (3 ô), `ai_cap` **hoà** `pool` về giá trị ròng r=3.

Giá trị ròng r=3 ở H9 **không** được dự đoán (hàng đệm có thể mất đơn nhiều hơn số bán nhầm tránh được ở mức phạt thấp); báo cáo ghi kết quả r=3 ở mọi ô, kể cả khi âm.

## 7. Quyết định sau thí nghiệm (cố định trước)

- Nếu H9 được ủng hộ: phần giới hạn hiển thị theo kênh được ghi là có giá trị ở lưu lượng và độ trễ mà H9 nêu, và mới xét đưa vào ứng dụng dưới dạng gợi ý (hệ thống hiện chỉ có một hàng đệm chung, nên đưa vào cần thay đổi cách đẩy tồn, ngoài phạm vi AI).
- Nếu H9 không được ủng hộ: kết luận là chính sách theo độ trễ không giúp ở điều kiện đã thử; ghi vào báo cáo như một kết quả âm. Không chỉnh tham số để thử lại.

## 8. Giới hạn đã biết

Mô phỏng; Poisson độc lập giữa kênh; độ trễ đo hoàn hảo; mỗi lần cập nhật tồn là một mẫu độ trễ độc lập (không có lần đẩy thất bại, không có hàng đợi tắc nghẽn); không có huỷ đơn hay trả hàng. Lưu lượng 6000/ngày là giả định để xem điểm bắt đầu có lợi, không phải số liệu của shop nào.

## 9. Chạy lại

```
cd apps/api
go run ./cmd/allocsim -experiment 3 -protocol ../../docs/ai/allocation/PROTOCOL_3.md \
    -out ../../docs/ai/allocation/results/allocsim3.json -md ../../docs/ai/allocation/RESULTS_3.md
```
