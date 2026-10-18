# P0-4 — Đề xuất cập nhật `docs/plan/Plan.xlsx`

`Plan.xlsx` **không được sửa tự động**. Đây là bản đề xuất thay đổi trạng thái để người phụ trách
duyệt và áp dụng thủ công. Mọi thay đổi đều là hạ trạng thái (Đã xong → Đang làm) theo kết quả
audit mã nguồn P0-4: các bug toàn vẹn số liệu báo cáo (`net/gross` gộp nghĩa, filter lệch phạm vi,
`dead_before_period` luôn bằng 0, SKU chỉ có đơn hủy trả NULL, tỉ trọng kênh làm tròn thiếu, cộng
đa tiền tệ) chứng minh phần báo cáo **chưa** đạt "Xong khi".

Snapshot đối chiếu: nhánh `main`, SHA `6cb45b2e` (Giai đoạn A audit). Công việc P0-4 thực hiện trên
nhánh `fix/p0-4-report-metric-integrity` (stack trên `fix/p0-3-ats-publish-drift`).

## Thay đổi đề xuất

| Sheet | Ô | Nội dung ô | Hiện tại | Đề xuất | Lý do |
| --- | --- | --- | --- | --- | --- |
| `LICH_LAM_VIEC` | `E20` (Trạng thái — Hoàng) | "Hủy/trả đơn và báo cáo cơ bản" | Đã xong | **Đang làm** | Phần báo cáo của việc này chưa đạt: nhãn `gross/net` misleading, filter channel/category không áp lên headline, `dead_before_period` luôn 0, SKU chỉ-có-đơn-hủy lỗi NULL, tỉ trọng kênh có thể cộng thiếu 100, và số tiền bị cộng xuyên đơn vị tiền tệ. P0-4 đang sửa. |
| `TASK_PHAT_SINH` | `D14` (Trạng thái — PS-11) | "API summary 7d/30d/90d và dashboard nối dữ liệu" | Đã xong | **Đang làm** | Cùng phạm vi báo cáo ở trên; API summary còn các bug toàn vẹn số liệu cần sửa và test lại (FAIL→PASS) trước khi trở lại "Đã xong". |

## Ghi chú cần xác nhận

- Hàng 20 của `LICH_LAM_VIEC` có **hai** việc trong cùng ngày: `C4/C5` ("Hủy/trả đơn và báo cáo cơ
  bản", Hoàng) và `C6/C7` ("Danh sách đơn và dashboard", Huy). Đề xuất trên áp cho ô **`E20`** vì
  đây là việc chứa "báo cáo". Nếu audit cũng tính việc dashboard của Huy là chưa xong, cần đổi thêm
  `G20` (Trạng thái — Huy) Đã xong → Đang làm. Chờ người duyệt xác nhận.
- Không đổi các mục P0-1/P0-2/P0-3 trong tài liệu này (thuộc artifact của P0-3).

## Điều kiện để chuyển lại "Đã xong"

- L20 (`E20`) và PS-11 (`D14`) chỉ trở lại "Đã xong" khi P0-4 được review/merge và có bằng chứng:
  test FAIL→PASS, `smoke-analytics.mjs` PASS trên build mới, OpenAPI/TS/UI đồng bộ, migration VND
  guard có Up/Down test.
- Giữ nguyên nguyên tắc: không tự suy trạng thái từ "đã có code"; minh chứng gắn với commit/CI.
